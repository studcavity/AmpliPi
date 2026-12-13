package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/container"
	"github.com/studcavity/AmpliPi/os/updater/daemon"
	"github.com/studcavity/AmpliPi/os/updater/host"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
	"github.com/studcavity/AmpliPi/os/updater/web"
)

// ---- fakes ----

type fakeLXC struct {
	mu     sync.Mutex
	states map[string]string
	ip     string
	calls  []string
	hang   atomic.Bool
}

func (f *fakeLXC) Start(_ context.Context, i string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[i] = "RUNNING"
	f.calls = append(f.calls, "start "+i)
	return nil
}
func (f *fakeLXC) Stop(_ context.Context, i string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[i] = "STOPPED"
	f.calls = append(f.calls, "stop "+i)
	return nil
}
func (f *fakeLXC) State(ctx context.Context, i string) (string, error) {
	if f.hang.Load() { // like an lxc-info that never returns: only the context ends it
		<-ctx.Done()
		return "", ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.states[i]; ok {
		return s, nil
	}
	return "STOPPED", nil
}
func (f *fakeLXC) IP(_ context.Context, i string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.states[i] == "RUNNING" {
		return f.ip, nil
	}
	return "", nil
}

type instantClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *instantClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *instantClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
	return nil
}

// ---- release server ----

type relServer struct {
	t      *testing.T
	srv    *httptest.Server
	files  map[string][]byte
	index  []map[string]any
	signer struct{ seed, pub []byte }
}

// ociImage is a one-layer OCI image archive (what container/build makes) for amd64 at a version.
func ociImage(t *testing.T, version string) []byte {
	var out bytes.Buffer
	outer := tar.NewWriter(&out)
	put := func(name string, b []byte) string {
		d := sha(b)
		outer.WriteHeader(&tar.Header{Name: "blobs/sha256/" + d, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(b))})
		outer.Write(b)
		return "sha256:" + d
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	tw := tar.NewWriter(zw)
	tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "etc/", Typeflag: tar.TypeDir, Mode: 0o755})
	tw.WriteHeader(&tar.Header{Name: "etc/version", Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(version))})
	tw.Write([]byte(version))
	tw.Close()
	zw.Close()
	cfg, _ := json.Marshal(map[string]any{"architecture": "amd64", "config": map[string]any{"Labels": map[string]string{"os": "amplipi", "version": version}}})
	man, _ := json.Marshal(map[string]any{"config": map[string]string{"digest": put("c", cfg)},
		"layers": []map[string]string{{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": put("l", gz.Bytes())}}})
	idx, _ := json.Marshal(map[string]any{"manifests": []map[string]string{{"digest": put("m", man)}}})
	outer.WriteHeader(&tar.Header{Name: "index.json", Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(idx))})
	outer.Write(idx)
	outer.Close()
	return out.Bytes()
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func newRelServer(t *testing.T) *relServer {
	r := &relServer{t: t, files: map[string][]byte{}}
	r.signer.seed, r.signer.pub, _ = sig.GenerateSeed()
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/index.json" {
			json.NewEncoder(w).Encode(r.index)
			return
		}
		if b, ok := r.files[q.URL.Path]; ok {
			http.ServeContent(w, q, "", time.Time{}, bytes.NewReader(b))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// publish adds a release signed with the given seed.
func (r *relServer) publish(tag, minOS string, seed []byte) {
	img := ociImage(r.t, tag)
	asset := "amplipi-" + tag + "-amd64.oci.tar"
	manifest, _ := json.Marshal(map[string]string{"version": tag, "min_os_version": minOS})
	sums := fmt.Sprintf("%s  %s\n%s  amplipi-%s-container.json\n", sha(img), asset, sha(manifest), tag)
	sg, _ := sig.Sign(seed, []byte(sums))
	pre := "/" + tag + "/"
	r.files[pre+asset], r.files[pre+"amplipi-"+tag+"-container.json"] = img, manifest
	r.files[pre+"SHA256SUMS"], r.files[pre+"SHA256SUMS.sig"] = []byte(sums), sg
	assets := map[string]string{}
	for k := range r.files {
		if strings.HasPrefix(k, pre) {
			assets[strings.TrimPrefix(k, pre)] = r.srv.URL + k
		}
	}
	r.index = append(r.index, map[string]any{"tag": tag, "assets": assets})
}

// ---- the rig ----

type rig struct {
	t       *testing.T
	d       *daemon.Daemon
	ts      *httptest.Server
	rel     *relServer
	lxc     *fakeLXC
	runner  *run.Fake
	root    string
	bad     map[string]bool
	p384    *ecdsa.PrivateKey
	ml      *mldsa.PrivateKey
	p384ID  string
	mlID    string
	mu      sync.Mutex
	version string
}

func pubPEM(t *testing.T, pub any) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	r := &rig{t: t, root: root, rel: newRelServer(t), lxc: &fakeLXC{states: map[string]string{}, ip: "127.0.0.1"}, runner: &run.Fake{}, bad: map[string]bool{}}
	keys := filepath.Join(root, "keys")
	os.MkdirAll(keys, 0o755)
	os.WriteFile(filepath.Join(keys, "release.pub"), []byte(base64.StdEncoding.EncodeToString(r.rel.signer.pub)+"\n"), 0o644)
	hostDir := filepath.Join(root, "host")
	os.MkdirAll(filepath.Join(hostDir, "data"), 0o755)
	os.WriteFile(filepath.Join(hostDir, "boot-status"), []byte("OK\n"), 0o644)
	os.WriteFile(filepath.Join(hostDir, "os-release"), []byte("VERSION=1.0.0\n"), 0o644)
	os.WriteFile(filepath.Join(hostDir, "slot"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(root, "dev"), 0o755)
	p := container.Paths{Data: filepath.Join(root, "data"), Run: filepath.Join(root, "run"), Dev: filepath.Join(root, "dev")}
	// the settings point at the local index
	os.MkdirAll(p.Data, 0o755)
	st := state.DefaultSettings()
	st.Source = state.Source{Type: "index", URL: r.rel.srv.URL}
	b, _ := json.Marshal(st)
	os.WriteFile(filepath.Join(p.Data, "settings.json"), b, 0o644)
	d, err := daemon.New(daemon.Config{
		Version: "test", Paths: p, Arch: "amd64", HTTP: r.rel.srv.Client(), SquashKeys: keys, SSHKeysFile: filepath.Join(root, "authorized_keys"),
		Host: host.Config{BootStatus: filepath.Join(hostDir, "boot-status"), DataDir: filepath.Join(hostDir, "data"), SlotFile: filepath.Join(hostDir, "slot"),
			OSRelease: filepath.Join(hostDir, "os-release"), Interface: "br0", HasIPv4: func(string) bool { return true }},
		L: r.lxc, R: r.runner, Clock: &instantClock{now: time.Now()}, Privileged: true,
		FreeSpace: func(string) (uint64, error) { return 1 << 40, nil },
		Health: func(_ context.Context, _ string) error {
			v, _, _ := r.d.M.Running()
			if r.bad[v] {
				return fmt.Errorf("503")
			}
			return nil
		},
		HostIP: func() (string, error) { return "10.0.0.2", nil },
		Node:   func(string) (uint32, uint32, bool) { return 0, 0, false },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.d = d
	r.ts = httptest.NewServer((&Server{D: d, Static: web.FS}).Handler())
	t.Cleanup(r.ts.Close)
	r.p384, _ = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	r.ml, _ = mldsa.GenerateKey(mldsa.MLDSA87())
	a, err := d.Clients.Add("laptop", auth.AlgP384, pubPEM(t, &r.p384.PublicKey), "ssh")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := d.Clients.Add("ha", auth.AlgMLDSA87, pubPEM(t, r.ml.PublicKey()), "ssh")
	r.p384ID, r.mlID = a.ID, m.ID
	return r
}

// do sends a request, signed with key (nil: unsigned) under id.
func (r *rig) do(method, path, body string, id string, key any) (int, string, http.Header) {
	r.t.Helper()
	req, _ := http.NewRequest(method, r.ts.URL+path, strings.NewReader(body))
	if key != nil {
		if err := auth.SignRequest(req, id, key); err != nil {
			r.t.Fatal(err)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (r *rig) signed(method, path, body string) (int, string) {
	code, b, _ := r.do(method, path, body, r.mlID, r.ml)
	return code, b
}

func (r *rig) wait() { r.d.Wait() }

// ---- tests ----

func TestUnsignedAndWronglySignedRequestsAreRejectedEverywhere(t *testing.T) {
	r := newRig(t)
	stranger, _ := mldsa.GenerateKey(mldsa.MLDSA87())
	for _, e := range []struct{ method, path, body string }{
		{"GET", "/api/status", ""}, {"PUT", "/api/settings", `{}`}, {"POST", "/api/container/check", ""}, {"POST", "/api/container/apply", ""},
		{"POST", "/api/container/restart", ""}, {"POST", "/api/container/rollback", `{"restore_config":true}`}, {"POST", "/api/container/unblacklist", `{"version":"1.0.0"}`},
		{"GET", "/api/unverified", ""}, {"POST", "/api/unverified/apply", `{}`}, {"POST", "/api/host/reboot", ""}, {"POST", "/api/host/poweroff", ""},
		{"POST", "/api/password", `{"current":"a","new":"bbbbbbbbb"}`}, {"GET", "/api/keys", ""}, {"POST", "/api/keys", `{}`}, {"DELETE", "/api/keys/" + r.mlID, ""},
		{"GET", "/api/ssh-keys", ""}, {"PUT", "/api/ssh-keys", `{"authorized_keys":""}`},
	} {
		if code, _, _ := r.do(e.method, e.path, e.body, "", nil); code != 401 {
			t.Errorf("unsigned %s %s: %d", e.method, e.path, code)
		}
		if code, _, _ := r.do(e.method, e.path, e.body, r.mlID, stranger); code != 401 {
			t.Errorf("wrongly signed %s %s: %d", e.method, e.path, code)
		}
		// the per-start container key is only for reboot, poweroff and restart (and only from the container's address)
		if code, _, _ := r.do(e.method, e.path, e.body, auth.ContainerKeyID, stranger); code != 401 {
			t.Errorf("container key %s %s: %d", e.method, e.path, code)
		}
	}
	if len(r.runner.Calls) != 0 {
		t.Fatalf("something ran: %v", r.runner.Lines())
	}
}

func TestOpenEndpointsNoCookiesNoSecrets(t *testing.T) {
	r := newRig(t)
	before := dirListing(t, r.root)
	code, body, h := r.do("GET", "/healthcheck", "", "", nil)
	if code != 200 || !strings.Contains(body, `"status":"ok"`) || h.Get("Date") == "" {
		t.Fatalf("%d %s", code, body)
	}
	if after := dirListing(t, r.root); after != before {
		t.Fatalf("/healthcheck wrote something:\n%s\n--\n%s", before, after)
	}
	if code, body, _ := r.do("GET", "/api/display", "", "", nil); code != 200 || !strings.Contains(body, `"owner":"container"`) {
		t.Fatal(code, body)
	}
	if code, body, _ := r.do("GET", "/", "", "", nil); code != 200 || !strings.Contains(body, "html") {
		t.Fatal(code, body)
	}
	// healthcheck fails when the data partition is not OK
	os.WriteFile(filepath.Join(r.root, "host", "boot-status"), []byte("DATA_FAILED\n"), 0o644)
	if code, _, _ := r.do("GET", "/healthcheck", "", "", nil); code != 503 {
		t.Fatal("healthcheck did not fail", code)
	}
	// no response sets a cookie, and no response holds the default password or a hash
	secrets := []string{r.d.Auth.DefaultPassword(), r.d.Auth.Hash()}
	for _, e := range [][2]string{{"GET", "/api/status"}, {"GET", "/api/keys"}, {"GET", "/api/unverified"}, {"GET", "/api/ssh-keys"}} {
		code, body, h := r.do(e[0], e[1], "", r.mlID, r.ml)
		if code != 200 || h.Get("Set-Cookie") != "" {
			t.Errorf("%v: %d %v", e, code, h)
		}
		for _, s := range secrets {
			if strings.Contains(body, s) {
				t.Errorf("%v returned a secret", e)
			}
		}
	}
	code, body, h = r.do("POST", "/login", `{"password":"nope","name":"x","public_key":""}`, "", nil)
	if code != 401 || h.Get("Set-Cookie") != "" || strings.Contains(body, "token") {
		t.Fatal(code, body, h)
	}
}

func dirListing(t *testing.T, root string) string {
	var sb strings.Builder
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil {
			fmt.Fprintf(&sb, "%s %d %d\n", p, fi.Size(), fi.ModTime().UnixNano())
		}
		return nil
	})
	return sb.String()
}

func TestFirstInstallAndAutoUpdateModes(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	// first install: apply regardless of the mode
	if err := r.d.Check(context.Background(), state.Apply); err != nil {
		t.Fatal(err)
	}
	if st := r.d.State.Get(); st.Installed != "1.0.0" {
		t.Fatalf("%+v", st)
	}
	r.rel.publish("1.1.0", "0.0.0", r.rel.signer.seed)
	// off: records, downloads nothing
	if err := r.d.Check(context.Background(), state.Off); err != nil || r.d.State.Get().Installed != "1.0.0" {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(r.d.Cfg.Paths.Downloads(), "*")); len(m) != 0 {
		t.Fatalf("off downloaded: %v", m)
	}
	code, body := r.signed("GET", "/api/status", "")
	if code != 200 || !strings.Contains(body, `"available":"1.1.0"`) {
		t.Fatal(code, body)
	}
	// download: verified file present, not installed
	if err := r.d.Check(context.Background(), state.Download); err != nil || r.d.State.Get().Installed != "1.0.0" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.d.Cfg.Paths.Downloads(), "amplipi-1.1.0-amd64.oci.tar")); err != nil {
		t.Fatal("download mode did not download")
	}
	// the user applies it
	if code, body := r.signed("POST", "/api/container/apply", `{"version":"1.1.0"}`); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	if st := r.d.State.Get(); st.Installed != "1.1.0" || st.Previous != "1.0.0" {
		t.Fatalf("%+v", st)
	}
	r.rel.publish("1.2.0", "0.0.0", r.rel.signer.seed)
	if err := r.d.Check(context.Background(), state.Apply); err != nil || r.d.State.Get().Installed != "1.2.0" {
		t.Fatalf("apply mode: %v %+v", err, r.d.State.Get())
	}
}

func TestBrokenReleaseIsRolledBackAndBlacklisted(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	r.rel.publish("1.1.0", "0.0.0", r.rel.signer.seed)
	r.bad["1.1.0"] = true
	if err := r.d.Check(context.Background(), state.Apply); err == nil {
		t.Fatal("expected the failed install to be reported")
	}
	st := r.d.State.Get()
	if st.Installed != "1.0.0" || !st.IsBlacklisted("1.1.0") {
		t.Fatalf("%+v", st)
	}
	// the blacklisted version is not tried again at the next check, until unblacklisted through the API
	if err := r.d.Check(context.Background(), state.Apply); err != nil || r.d.State.Get().Installed != "1.0.0" {
		t.Fatal("tried a blacklisted version again", err)
	}
	r.bad["1.1.0"] = false
	if code, body := r.signed("POST", "/api/container/unblacklist", `{"version":"1.1.0"}`); code != 200 {
		t.Fatal(code, body)
	}
	if err := r.d.Check(context.Background(), state.Apply); err != nil || r.d.State.Get().Installed != "1.1.0" {
		t.Fatal(err)
	}
}

func TestNeedsOSIsSkippedAndRefused(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	r.rel.publish("2.0.0", "5.0.0", r.rel.signer.seed) // the OS here is 1.0.0
	if err := r.d.Check(context.Background(), state.Apply); err != nil || r.d.State.Get().Installed != "1.0.0" {
		t.Fatal(err)
	}
	if _, body := r.signed("GET", "/api/status", ""); !strings.Contains(body, `"needs_os":"5.0.0"`) {
		t.Fatal(body)
	}
	if code, _ := r.signed("POST", "/api/container/apply", `{"version":"2.0.0"}`); code != 202 {
		t.Fatal(code)
	}
	r.wait()
	if r.d.State.Get().Installed != "1.0.0" {
		t.Fatal("installed an image that needs a newer OS")
	}
	if _, body := r.signed("GET", "/api/status", ""); !strings.Contains(body, "needs_os") {
		t.Fatal(body)
	}
}

func TestUnverifiedImageInstallsOnlyThroughTheTypedPrefix(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	otherSeed, _, _ := sig.GenerateSeed()
	r.rel.publish("1.1.0", "0.0.0", otherSeed) // signed by a key no unit trusts
	if err := r.d.Check(context.Background(), state.Apply); err == nil {
		t.Fatal("no error for an unverified release")
	}
	if r.d.State.Get().Installed != "1.0.0" {
		t.Fatal("auto-update installed an unverified image")
	}
	code, body := r.signed("GET", "/api/unverified", "")
	if code != 200 || !strings.Contains(body, `"version": "1.1.0"`) && !strings.Contains(body, `"version":"1.1.0"`) {
		t.Fatal(code, body)
	}
	var held []struct {
		SHA256, Sums string `json:"-"`
	}
	_ = held
	var list []map[string]any
	json.Unmarshal([]byte(body), &list)
	sum := list[0]["sha256"].(string)
	if !strings.Contains(list[0]["sha256sums"].(string), sum) || list[0]["release_url"] == "" {
		t.Fatalf("%v", list[0])
	}
	for _, bad := range []string{"00000000", sum[:7], ""} {
		if code, _ := r.signed("POST", "/api/unverified/apply", fmt.Sprintf(`{"kind":"container","version":"1.1.0","sha256_prefix":%q}`, bad)); code != 400 {
			t.Errorf("prefix %q: %d", bad, code)
		}
	}
	if r.d.State.Get().Installed != "1.0.0" {
		t.Fatal("installed with a wrong prefix")
	}
	if code, body := r.signed("POST", "/api/unverified/apply", fmt.Sprintf(`{"kind":"container","version":"1.1.0","sha256_prefix":%q}`, sum[:8])); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	st := r.d.State.Get()
	if st.Installed != "1.1.0" {
		t.Fatalf("%+v", st)
	}
	if len(st.Events) == 0 || st.Events[len(st.Events)-1].Kind != "unverified_install" {
		t.Fatalf("event not recorded: %+v", st.Events)
	}
	if _, body := r.signed("GET", "/api/status", ""); !strings.Contains(body, "unverified_install") {
		t.Fatal("the event is not shown in the status")
	}
}

func TestContainerKeyOnlyForRebootPoweroffRestart(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	// the app inside the container derives its key from the seed in the instance's config
	cfg, _ := os.ReadFile(filepath.Join(r.d.Cfg.Paths.RunDir("amplipi-1-0-0"), "config"))
	var seedB64 string
	for _, l := range strings.Split(string(cfg), "\n") {
		if v, ok := strings.CutPrefix(l, "lxc.environment = AMPLIPI_HOST_KEY="); ok {
			seedB64 = v
		}
	}
	seed, err := base64.StdEncoding.DecodeString(seedB64)
	if err != nil || len(seed) != 32 {
		t.Fatal("no seed in the config", err)
	}
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
	if err != nil {
		t.Fatal(err)
	}
	newKey := func() *mldsa.PrivateKey {
		cfg, _ := os.ReadFile(filepath.Join(r.d.Cfg.Paths.RunDir("amplipi-1-0-0"), "config"))
		for _, l := range strings.Split(string(cfg), "\n") {
			if v, ok := strings.CutPrefix(l, "lxc.environment = AMPLIPI_HOST_KEY="); ok {
				seed, _ = base64.StdEncoding.DecodeString(v)
			}
		}
		k, _ := mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
		return k
	}
	do := func(path string) int {
		method := "POST"
		if path == "/api/status" || path == "/api/keys" {
			method = "GET"
		}
		c, _, _ := r.do(method, path, "", auth.ContainerKeyID, key)
		return c
	}
	if c := do("/api/container/restart"); c != 202 {
		t.Fatalf("restart: %d", c)
	}
	r.wait()
	// restarting made a fresh key: the old seed is dead
	if c := do("/api/container/restart"); c != 401 {
		t.Fatalf("a key from before the restart still works: %d", c)
	}
	key = newKey()
	if c := do("/api/host/reboot"); c != 202 {
		t.Fatalf("reboot: %d", c)
	}
	time.Sleep(100 * time.Millisecond) // the host stopped the container before rebooting
	if v, _, _ := r.d.M.Running(); v != "" {
		t.Fatal("the container was not stopped before the reboot")
	}
	if err := r.d.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	key = newKey()
	if c := do("/api/host/poweroff"); c != 202 {
		t.Fatalf("poweroff: %d", c)
	}
	time.Sleep(100 * time.Millisecond)
	if err := r.d.Restart(context.Background()); err != nil {
		t.Fatal(err)
	}
	key = newKey()
	for _, p := range []string{"/api/container/apply", "/api/status", "/api/password", "/api/keys", "/api/container/rollback"} {
		if c := do(p); c != 401 {
			t.Errorf("container key on %s: %d", p, c)
		}
	}
	// from another address the container key is refused
	r.lxc.ip = "10.9.9.9"
	if c := do("/api/host/reboot"); c != 401 {
		t.Fatalf("container key from another address: %d", c)
	}
	var got []string
	for _, l := range r.runner.Lines() {
		if l == "reboot" || l == "poweroff" {
			got = append(got, l)
		}
	}
	if len(got) != 2 {
		t.Fatalf("power commands: %v", r.runner.Lines())
	}
}

func TestRollbackNeedsTheRestoreAnswer(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	r.rel.publish("1.1.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	for _, body := range []string{"", `{}`, `{"restore_config":"yes"}`} {
		if code, _ := r.signed("POST", "/api/container/rollback", body); code != 400 {
			t.Errorf("%q: %d", body, code)
		}
	}
	if code, body := r.signed("POST", "/api/container/rollback", `{"restore_config":false}`); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	if st := r.d.State.Get(); st.Installed != "1.0.0" || !st.IsBlacklisted("1.1.0") {
		t.Fatalf("%+v", st)
	}
}

func TestPasswordChangeAndKeyManagement(t *testing.T) {
	r := newRig(t)
	if code, _ := r.signed("POST", "/api/password", `{"current":"wrong","new":"long enough password"}`); code != 401 {
		t.Fatal(code)
	}
	if code, _ := r.signed("POST", "/api/password", fmt.Sprintf(`{"current":%q,"new":"short"}`, r.d.Auth.DefaultPassword())); code != 400 {
		t.Fatal(code)
	}
	old := r.d.Auth.Hash()
	if code, body := r.signed("POST", "/api/password", fmt.Sprintf(`{"current":%q,"new":"a better password"}`, r.d.Auth.DefaultPassword())); code != 200 {
		t.Fatal(code, body)
	}
	if r.d.Auth.Hash() == old || !r.d.Auth.Check("a better password") || r.d.Auth.DefaultInUse() {
		t.Fatal("not changed")
	}
	var chpasswd bool
	for _, c := range r.runner.Calls {
		if c.Name == "chpasswd" && strings.HasPrefix(c.Stdin, "pi:$6$") && c.Stdin == "pi:"+r.d.Auth.Hash()+"\n" {
			chpasswd = true
		}
	}
	if !chpasswd {
		t.Fatal("the host was not told", r.runner.Lines())
	}
	// enrolled keys: list shows public data only
	code, body := r.signed("GET", "/api/keys", "")
	if code != 200 || strings.Contains(body, "PRIVATE") || !strings.Contains(body, r.p384ID) {
		t.Fatal(code, body)
	}
	k3, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	add := fmt.Sprintf(`{"name":"phone","alg":"ecdsa-p384-sha384","public_key":%q}`, pubPEM(t, &k3.PublicKey))
	if code, body := r.signed("POST", "/api/keys", add); code != 200 {
		t.Fatal(code, body)
	}
	if code, _ := r.signed("POST", "/api/keys", `{"name":"x","alg":"ed25519","public_key":"x"}`); code != 400 {
		t.Fatal("ed25519 key accepted", code)
	}
	// the new key works, and a key can revoke itself while another remains
	if code, _, _ := r.do("GET", "/api/status", "", r.p384ID, r.p384); code != 200 {
		t.Fatal("p384 key", code)
	}
	if code, _ := r.signed("DELETE", "/api/keys/"+r.p384ID, ""); code != 200 {
		t.Fatal(code)
	}
	if code, _, _ := r.do("GET", "/api/status", "", r.p384ID, r.p384); code != 401 {
		t.Fatal("revoked key still works", code)
	}
	if code, _ := r.signed("DELETE", "/api/keys/nope", ""); code != 404 {
		t.Fatal(code)
	}
}

func TestSettingsAndSSHKeys(t *testing.T) {
	r := newRig(t)
	if code, body := r.signed("PUT", "/api/settings", `{"auto_update":{"container":"download","os":"off"},"check_interval_hours":6}`); code != 200 || !strings.Contains(body, `"download"`) {
		t.Fatal(code, body)
	}
	for _, bad := range []string{`{"auto_update":{"container":"yolo","os":"off"}}`, `{"source":{"type":"index","url":"file:///"}}`, `{"check_interval_hours":0}`, `{"unknown":1}`} {
		if code, _ := r.signed("PUT", "/api/settings", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if got := r.d.Settings.Get(); got.AutoUpdate.Container != "download" || got.CheckIntervalHours != 6 {
		t.Fatalf("%+v", got)
	}
	good := `{"authorized_keys":"# mine\nssh-ed25519 AAAAC3Nza me@laptop\n"}`
	if code, body := r.signed("PUT", "/api/ssh-keys", good); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := r.signed("GET", "/api/ssh-keys", ""); !strings.Contains(body, "ssh-ed25519") {
		t.Fatal(body)
	}
	for _, bad := range []string{`{"authorized_keys":"command=\"rm -rf /\" ssh-ed25519 AAAA x"}`, `{"authorized_keys":"hello"}`} {
		if code, _ := r.signed("PUT", "/api/ssh-keys", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
}

func TestLoginPairingAndRateLimit(t *testing.T) {
	r := newRig(t)
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	pw := r.d.Auth.DefaultPassword()
	login := func(password string) (int, string) {
		code, body, _ := r.do("POST", "/login", fmt.Sprintf(`{"password":%q,"name":"browser","public_key":%q}`, password, pubPEM(t, &k.PublicKey)), "", nil)
		return code, body
	}
	for i := 0; i < 5; i++ {
		if code, _ := login("wrong"); code != 401 {
			t.Fatal(code)
		}
	}
	if code, _ := login(pw); code != 429 {
		t.Fatal("not rate limited", code)
	}
	// pairing has no display yet
	if code, _, _ := r.do("POST", "/api/pair/start", "", "", nil); code != 409 {
		t.Fatalf("pair/start without a display: %d", code)
	}
	// a fresh unit: the right password enrolls a P-384 key, which then signs requests
	r2 := newRig(t)
	code, body, _ := r2.do("POST", "/login", fmt.Sprintf(`{"password":%q,"name":"browser","public_key":%q}`, r2.d.Auth.DefaultPassword(), pubPEM(t, &k.PublicKey)), "", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	var c map[string]any
	json.Unmarshal([]byte(body), &c)
	if code, _, _ := r2.do("GET", "/api/status", "", c["id"].(string), k); code != 200 {
		t.Fatal("enrolled key does not sign", code)
	}
}

func TestUserConfirmedHasOneCaller(t *testing.T) {
	// release.UserConfirmed makes a VerifiedFile from a typed hash prefix; it must be called from daemon.ApplyUnverified and
	// daemon.CheckUnverified (which the POST /api/unverified/apply handler uses) alone
	var found []string
	root := filepath.Join("..")
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "UserConfirmed(") && !strings.Contains(p, "release/") {
			found = append(found, filepath.ToSlash(strings.TrimPrefix(p, "../")))
		}
		return nil
	})
	if strings.Join(found, ",") != "daemon/check.go" {
		t.Fatalf("UserConfirmed is used in: %v", found)
	}
	b, _ := os.ReadFile("../daemon/check.go")
	if n := strings.Count(string(b), "release.UserConfirmed("); n != 2 {
		t.Fatalf("%d calls in daemon/check.go", n)
	}
}
