// Package daemon ties the updater together: release checks and auto-update, the container lifecycle, the password sync and the
// operations the HTTP API starts. The api package only translates HTTP to these calls.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/container"
	"github.com/studcavity/AmpliPi/os/updater/host"
	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Config is everything the daemon needs from its environment; tests replace the pieces that touch the machine.
type Config struct {
	Version     string
	Paths       container.Paths
	Host        host.Config
	Arch        string // amd64 or arm64
	GitHubAPI   string
	HTTP        *http.Client
	FreeSpace   func(dir string) (uint64, error)
	SquashKeys  string // /etc/amplipi-updater/keys
	SSHKeysFile string // /data/host/ssh/pi_authorized_keys
	L           container.LXC
	R           run.Runner
	Display     host.Display
	OS          host.OSManager
	Clock       container.Clock
	Now         func() time.Time
	// Test seams of the container manager.
	Privileged bool
	Chown      bool
	Quota      func(dir string, others []string) error
	Health     func(ctx context.Context, ip string) error
	HostIP     func() (string, error)
	Node       func(path string) (uint32, uint32, bool)
}

// Operation is the long-running thing the API started (apply, restart, rollback, check).
type Operation struct {
	Kind    string    `json:"kind"`
	State   string    `json:"state"` // running, done or failed
	Error   string    `json:"error,omitempty"`
	Started time.Time `json:"started"`
}

// Daemon is the updater.
type Daemon struct {
	Cfg      Config
	Settings *state.SettingsStore
	State    *state.Store
	Auth     *auth.Store
	Clients  *auth.Clients
	Verifier *auth.Verifier
	Enroller *auth.Enroller
	Syncer   *auth.Syncer
	M        *container.Manager
	Mon      *container.Monitor
	Fetcher  *release.Fetcher
	Power    host.Power
	Display  host.Display
	OS       host.OSManager

	// NewSource makes the release source from the settings (replaced in tests).
	NewSource func(state.Source) (release.Source, error)

	mu          sync.Mutex
	op          *Operation
	ops         sync.WaitGroup
	trigger     chan struct{}
	lastErr     string
	lastCheck   time.Time
	available   string
	needsOS     string
	skipped     map[string]string
	availableOS string
	osMu        sync.Mutex
	noImage     bool
	pwReport    auth.Report
}

// New opens the stores and builds the daemon. Nothing is started.
func New(cfg Config) (*Daemon, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Clock == nil {
		cfg.Clock = container.RealClock{}
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 0}
	}
	if cfg.FreeSpace == nil {
		cfg.FreeSpace = freeSpace
	}
	if cfg.Display == nil {
		cfg.Display = host.NoDisplay{}
	}
	if cfg.OS == nil {
		cfg.OS = host.NoOS{}
	}
	if cfg.GitHubAPI == "" {
		cfg.GitHubAPI = "https://api.github.com"
	}
	d := &Daemon{Cfg: cfg, Display: cfg.Display, OS: cfg.OS, trigger: make(chan struct{}, 1), skipped: map[string]string{}}
	var err error
	if d.Settings, err = state.OpenSettings(cfg.Paths.Data); err != nil {
		return nil, err
	}
	if d.State, err = state.OpenStore(cfg.Paths.Data); err != nil {
		return nil, err
	}
	if d.Auth, err = auth.OpenStore(cfg.Paths.Data); err != nil {
		return nil, err
	}
	if d.Clients, err = auth.OpenClients(cfg.Paths.Data); err != nil {
		return nil, err
	}
	d.M = container.New(cfg.Paths, cfg.L, cfg.R, d.State, d.Auth, cfg.Arch)
	d.M.Clock, d.M.Privileged, d.M.Chown = cfg.Clock, cfg.Privileged, cfg.Chown
	if cfg.Quota != nil || cfg.Privileged {
		d.M.Quota = cfg.Quota
	}
	if cfg.Health != nil {
		d.M.Health = cfg.Health
	}
	if cfg.HostIP != nil {
		d.M.HostIP = cfg.HostIP
	}
	if cfg.Node != nil {
		d.M.Node = cfg.Node
	}
	d.Mon = &container.Monitor{M: d.M}
	d.Syncer = &auth.Syncer{Store: d.Auth, Host: auth.HostSide(cfg.R, "/etc/shadow"), Container: d.M.ContainerSide}
	d.Verifier = &auth.Verifier{Clients: d.Clients, Nonces: auth.NewNonceCache(cfg.Now), Now: cfg.Now,
		ContainerKey: func() ([]byte, string, bool) {
			v, pub, _ := d.M.Running()
			if v == "" {
				return nil, "", false
			}
			ip := d.M.ContainerIP(context.Background())
			return pub, ip, ip != ""
		}}
	d.Enroller = &auth.Enroller{Clients: d.Clients, Store: d.Auth, Limit: auth.NewRateLimiter(cfg.Now), Now: cfg.Now,
		ShowCode:        func(code string) error { return d.Display.Show(host.Screen{Kind: "pairing-code", Text: code}) },
		ShowFingerprint: func(fp string) { d.Display.Show(host.Screen{Kind: "fingerprint", Text: fp}) }}
	d.Power = host.Power{R: cfg.R, Stop: func(ctx context.Context) error {
		d.M.Op.Lock()
		defer d.M.Op.Unlock()
		return d.M.StopRunning(ctx)
	}}
	d.Fetcher = &release.Fetcher{HTTP: cfg.HTTP, Dir: cfg.Paths.Downloads(), Arch: cfg.Arch, OSVersion: cfg.Host.OSVersion(), FreeSpace: cfg.FreeSpace,
		Trust: release.Trust{SquashDir: cfg.SquashKeys, EndorsedDir: cfg.Paths.Data + "/keys/endorsed"}}
	d.NewSource = func(s state.Source) (release.Source, error) {
		return release.NewSource(s, cfg.Version, cfg.HTTP, cfg.GitHubAPI)
	}
	return d, nil
}

func freeSpace(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

// ErrBusy is returned when another operation is running.
var ErrBusy = errors.New("another operation is running")

// Go starts a long operation in the background, one at a time.
func (d *Daemon) Go(kind string, f func(ctx context.Context) error) error {
	d.mu.Lock()
	if d.op != nil && d.op.State == "running" {
		d.mu.Unlock()
		return ErrBusy
	}
	op := &Operation{Kind: kind, State: "running", Started: d.Cfg.Now()}
	d.op = op
	d.ops.Add(1)
	d.mu.Unlock()
	go func() {
		defer d.ops.Done()
		err := f(context.Background())
		d.mu.Lock()
		defer d.mu.Unlock()
		op.State = "done"
		if err != nil {
			op.State, op.Error = "failed", err.Error()
			log.Printf("operation %s failed: %v", kind, err)
		}
	}()
	return nil
}

// Wait blocks until the running operation ends (tests).
func (d *Daemon) Wait() { d.ops.Wait() }

func (d *Daemon) setErr(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err == nil {
		d.lastErr = ""
	} else {
		d.lastErr = err.Error()
	}
}

// Run starts the boot sequence and the loops; it returns when ctx ends.
func (d *Daemon) Run(ctx context.Context) {
	go d.passwordLoop(ctx)
	d.M.Op.Lock()
	if err := d.M.Boot(ctx); err != nil {
		log.Printf("boot: %v", err)
		d.setErr(err)
	}
	d.M.Op.Unlock()
	d.runOS(ctx)
	go d.Mon.Run(ctx)
	d.checkLoop(ctx)
}

func (d *Daemon) passwordLoop(ctx context.Context) {
	// the first start has a locked host account: this applies the stored hash (a $6$ hash changed with passwd is adopted instead)
	d.Syncer.Once(ctx)
	for {
		if err := d.Cfg.Clock.Sleep(ctx, time.Minute); err != nil {
			return
		}
		rep := d.Syncer.Once(ctx)
		d.mu.Lock()
		d.pwReport = rep
		d.mu.Unlock()
	}
}

// TriggerCheck wakes the check loop (a manual check runs through Go instead; this is for tests of the loop).
func (d *Daemon) TriggerCheck() {
	select {
	case d.trigger <- struct{}{}:
	default:
	}
}

func (d *Daemon) checkLoop(ctx context.Context) {
	first, backoff := true, time.Minute
	for {
		var wait time.Duration
		if d.State.Get().Installed == "" {
			// first install: try now, then back off 1, 2, 4 ... up to 60 minutes
			if err := d.firstInstall(ctx); err == nil {
				backoff = time.Minute
			} else {
				wait = backoff
				if backoff *= 2; backoff > time.Hour {
					backoff = time.Hour
				}
			}
		} else {
			wait = release.NextCheck(first, time.Duration(d.Settings.Get().CheckIntervalHours)*time.Hour, func(n int64) int64 { return rand.Int64N(n) })
		}
		first = false
		if wait == 0 {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-d.trigger:
		case <-time.After(wait):
		}
		if d.State.Get().Installed != "" {
			if err := d.Check(ctx, d.Settings.Get().AutoUpdate.Container); err != nil {
				log.Printf("check: %v", err)
			}
		}
		if err := d.CheckOS(ctx, d.Settings.Get().AutoUpdate.OS); err != nil {
			log.Printf("os check: %v", err)
		}
	}
}

func (d *Daemon) firstInstall(ctx context.Context) error {
	err := d.Check(ctx, state.Apply)
	d.mu.Lock()
	d.noImage = d.State.Get().Installed == ""
	d.mu.Unlock()
	if d.State.Get().Installed == "" && err == nil {
		err = fmt.Errorf("no installable release yet")
	}
	return err
}

// Status is GET /api/status. It holds no secret: not the default password, not hashes, not seeds.
func (d *Daemon) Status(ctx context.Context) map[string]any {
	st := d.State.Get()
	cs := d.M.Status(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	black := map[string]state.Blacklisted{}
	for k, v := range st.Blacklist {
		black[k] = v
	}
	out := map[string]any{
		"updater_version": d.Cfg.Version,
		"os":              map[string]any{"version": d.Cfg.Host.OSVersion(), "slot": d.Cfg.Host.Slot(), "available": d.availableOS, "manager": d.OS.Status()},
		"container": map[string]any{
			"running": cs.Running, "installed": st.Installed, "previous": st.Previous, "known_good": st.KnownGood, "state": cs.State,
			"available": d.available, "blacklisted": black, "failing": d.Mon.Failing, "last_health": d.Mon.LastHealth, "last_error": d.Mon.LastError,
			"no_working_image": d.noImage,
		},
		"needs_os":             d.needsOS,
		"unverified_available": versionsOf(d.Held()),
		"last_check":           d.lastCheck,
		"error":                d.lastErr,
		"operation":            d.op,
		"settings":             d.Settings.Get(),
		"notes":                d.M.Notes(),
		"events":               st.Events,
		"password":             map[string]any{"default_in_use": d.Auth.DefaultInUse(), "rejected_sides": d.pwReport.Rejected, "errors": d.pwReport.Errors},
		"skipped_releases":     d.skipped,
	}
	return out
}

func versionsOf(h []release.Held) []string {
	var v []string
	for _, x := range h {
		v = append(v, x.Version)
	}
	return v
}
