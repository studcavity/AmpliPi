// Package api is the updater's HTTP API on port 5001. Every endpoint with serious impact needs an RFC 9421 signature from an
// enrolled key (see okf/architecture/network-security.md); only health, the page, the display owner and the enrollment entry
// points are open. There are no cookies, sessions, bearer tokens or API keys.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/daemon"
	"github.com/studcavity/AmpliPi/os/updater/host"
)

const maxBody = 1 << 20

// healthBudget bounds how long /healthcheck waits for the container's state (a variable so a test can shorten it).
var healthBudget = 3 * time.Second

// Server serves the API for a daemon.
type Server struct {
	D      *daemon.Daemon
	Static fs.FS // the page and its scripts (embedded in the binary)
	// PowerDelay is how long after answering the host is rebooted or powered off.
	PowerDelay time.Duration
}

type handler func(w http.ResponseWriter, r *http.Request, id *auth.Identity)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, auth.ErrUnauthorized), errors.Is(err, auth.ErrBadLogin):
		code = http.StatusUnauthorized
	case errors.Is(err, auth.ErrRateLimited):
		code = http.StatusTooManyRequests
	case errors.Is(err, daemon.ErrBadRequest):
		code = http.StatusBadRequest
	case errors.Is(err, daemon.ErrBusy), errors.Is(err, auth.ErrNoDisplay), errors.Is(err, host.ErrNoDisplay), errors.Is(err, auth.ErrNoPairing),
		errors.Is(err, auth.ErrTooSoon), errors.Is(err, auth.ErrLastKey):
		code = http.StatusConflict
		if errors.Is(err, auth.ErrTooSoon) {
			code = http.StatusTooManyRequests
		}
	case errors.Is(err, auth.ErrBadCode):
		code = http.StatusForbidden
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// signed wraps a handler with the signature check. allowContainer lets the running container's per-start key through.
func (s *Server) signed(allowContainer bool, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		id, err := s.D.Verifier.Verify(r, clientIP(r), allowContainer)
		if err != nil {
			log.Printf("api: %s %s from %s: %v", r.Method, r.URL.Path, clientIP(r), err)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"}) // the reason stays in the log
			return
		}
		h(w, r, id)
	}
}

// open wraps a handler that needs no signature but limits its body.
func open(h func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		h(w, r)
	}
}

func decode(r *http.Request, v any, allowEmpty bool) error {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		if allowEmpty {
			return nil
		}
		return errors.New("a JSON body is required")
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func bad(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

// Handler is the whole API.
func (s *Server) Handler() http.Handler {
	d := s.D
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthcheck", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), healthBudget) // a hung lxc-info must not hold the answer past the 5 s promise
		defer cancel()
		cs := d.M.Status(ctx)
		cont := host.Check{OK: cs.State == "running", Detail: "container " + cs.State + ", installed " + cs.Installed}
		h := d.Cfg.Host.Healthy(d.Cfg.Version, cont)
		code := http.StatusOK
		if h.Status != "ok" {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, h)
	})
	mux.HandleFunc("GET /api/display", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"owner": d.State.Get().DisplayOwner})
	})
	if s.Static != nil {
		files := http.FileServerFS(s.Static)
		mux.Handle("GET /{$}", files)
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(mustSub(s.Static, "static"))))
	}

	// enrollment entry points (open)
	mux.HandleFunc("POST /login", open(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Password  string `json:"password"`
			Name      string `json:"name"`
			PublicKey string `json:"public_key"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		c, err := d.Enroller.Login(clientIP(r), in.Password, in.Name, in.PublicKey)
		if err != nil {
			if errors.Is(err, auth.ErrBadLogin) || errors.Is(err, auth.ErrRateLimited) {
				fail(w, err)
			} else {
				bad(w, err)
			}
			return
		}
		writeJSON(w, 200, publicClient(c))
	}))
	mux.HandleFunc("POST /api/pair/start", open(func(w http.ResponseWriter, r *http.Request) {
		if err := d.Enroller.StartPairing(); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 202, map[string]string{"status": "the code is on the display"})
	}))
	mux.HandleFunc("POST /api/pair", open(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name      string `json:"name"`
			Alg       string `json:"alg"`
			PublicKey string `json:"public_key"`
			Code      string `json:"code"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		c, err := d.Enroller.Pair(clientIP(r), in.Name, in.Alg, in.PublicKey, in.Code)
		if err != nil {
			if strings.HasPrefix(err.Error(), "invalid") {
				bad(w, err)
			} else {
				fail(w, err)
			}
			return
		}
		writeJSON(w, 200, publicClient(c))
	}))

	// signed
	mux.HandleFunc("GET /api/status", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		writeJSON(w, 200, d.Status(r.Context()))
	}))
	mux.HandleFunc("PUT /api/settings", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		next := d.Settings.Get()
		if err := decode(r, &next, false); err != nil {
			bad(w, err)
			return
		}
		if err := d.SetSettings(next); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, d.Settings.Get())
	}))
	mux.HandleFunc("POST /api/container/check", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		s.start(w, "check", func(ctx context.Context) error { return d.Check(ctx, d.Settings.Get().AutoUpdate.Container) })
	}))
	mux.HandleFunc("POST /api/container/apply", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Version string `json:"version"`
		}
		if err := decode(r, &in, true); err != nil {
			bad(w, err)
			return
		}
		s.start(w, "apply", func(ctx context.Context) error { return d.Apply(ctx, in.Version) })
	}))
	mux.HandleFunc("POST /api/container/restart", s.signed(true, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		s.start(w, "restart", d.Restart)
	}))
	mux.HandleFunc("POST /api/container/rollback", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			RestoreConfig *bool `json:"restore_config"`
		}
		if err := decode(r, &in, false); err != nil || in.RestoreConfig == nil {
			bad(w, errors.New(`restore_config (true or false) is required`))
			return
		}
		restore := *in.RestoreConfig
		s.start(w, "rollback", func(ctx context.Context) error { return d.Rollback(ctx, restore) })
	}))
	mux.HandleFunc("POST /api/container/unblacklist", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Version string `json:"version"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		if err := d.Unblacklist(in.Version); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("POST /api/os/check", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		s.start(w, "os-check", func(ctx context.Context) error { return d.CheckOS(ctx, d.Settings.Get().AutoUpdate.OS) })
	}))
	mux.HandleFunc("POST /api/os/apply", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Version string `json:"version"`
		}
		if err := decode(r, &in, true); err != nil {
			bad(w, err)
			return
		}
		s.start(w, "os-apply", func(ctx context.Context) error { return d.ApplyOS(ctx, in.Version) })
	}))
	mux.HandleFunc("POST /api/os/unblacklist", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Version string `json:"version"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		if err := d.UnblacklistOS(in.Version); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("GET /api/unverified", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		writeJSON(w, 200, d.Held())
	}))
	mux.HandleFunc("POST /api/unverified/apply", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Kind         string `json:"kind"`
			Version      string `json:"version"`
			SHA256Prefix string `json:"sha256_prefix"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		// checked here too, so a wrong prefix is a 400 now and not a failed background operation
		if _, err := d.CheckUnverified(in.Kind, in.Version, in.SHA256Prefix); err != nil {
			fail(w, err)
			return
		}
		s.start(w, "apply-unverified", func(ctx context.Context) error {
			return d.ApplyUnverified(ctx, in.Kind, in.Version, in.SHA256Prefix)
		})
	}))
	power := func(action string) http.HandlerFunc {
		return s.signed(true, func(w http.ResponseWriter, r *http.Request, id *auth.Identity) {
			log.Printf("api: %s requested by %s (%s)", action, id.Name, id.KeyID)
			writeJSON(w, 202, map[string]string{"status": action + " in progress"})
			delay := s.PowerDelay
			go func() {
				time.Sleep(delay) // lets the response leave first
				if err := d.Power.Do(context.Background(), action); err != nil {
					log.Printf("api: %s: %v", action, err)
				}
			}()
		})
	}
	mux.HandleFunc("POST /api/host/reboot", power("reboot"))
	mux.HandleFunc("POST /api/host/poweroff", power("poweroff"))
	mux.HandleFunc("POST /api/password", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Current string `json:"current"`
			New     string `json:"new"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		if err := d.ChangePassword(r.Context(), in.Current, in.New); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("GET /api/keys", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var out []map[string]any
		for _, c := range d.Clients.List() {
			out = append(out, publicClient(c))
		}
		writeJSON(w, 200, out)
	}))
	mux.HandleFunc("POST /api/keys", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			Name      string `json:"name"`
			Alg       string `json:"alg"`
			PublicKey string `json:"public_key"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		c, err := d.Clients.Add(in.Name, in.Alg, in.PublicKey, "api")
		if err != nil {
			bad(w, err)
			return
		}
		writeJSON(w, 200, publicClient(c))
	}))
	mux.HandleFunc("DELETE /api/keys/{id}", s.signed(false, func(w http.ResponseWriter, r *http.Request, id *auth.Identity) {
		if err := d.Clients.Remove(r.PathValue("id"), id.KeyID); err != nil {
			if errors.Is(err, errNotExist) {
				writeJSON(w, 404, map[string]string{"error": "no such key"})
				return
			}
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("GET /api/ssh-keys", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		keys, err := d.SSHKeys()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"authorized_keys": keys})
	}))
	mux.HandleFunc("PUT /api/ssh-keys", s.signed(false, func(w http.ResponseWriter, r *http.Request, _ *auth.Identity) {
		var in struct {
			AuthorizedKeys string `json:"authorized_keys"`
		}
		if err := decode(r, &in, false); err != nil {
			bad(w, err)
			return
		}
		if err := d.SetSSHKeys(in.AuthorizedKeys); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	}))

	return noCookies(dated(mux))
}

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		return f
	}
	return sub
}

// dated sets Date on every response (clients correct their clock from it).
func dated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// noCookies makes sure nothing in this server ever sets a cookie.
func noCookies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&cookieStripper{ResponseWriter: w}, r)
	})
}

type cookieStripper struct{ http.ResponseWriter }

func (c *cookieStripper) WriteHeader(code int) {
	c.Header().Del("Set-Cookie")
	c.ResponseWriter.WriteHeader(code)
}

func (c *cookieStripper) Write(b []byte) (int, error) {
	c.Header().Del("Set-Cookie")
	return c.ResponseWriter.Write(b)
}

func (s *Server) start(w http.ResponseWriter, kind string, f func(ctx context.Context) error) {
	if err := s.D.Go(kind, f); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 202, map[string]string{"status": kind + " started"})
}

// publicClient is what the API shows about an enrolled key: public data only.
func publicClient(c auth.Client) map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "alg": c.Alg, "public_key": c.PublicKey, "added": c.Added, "via": c.Via}
}

var errNotExist = os.ErrNotExist
