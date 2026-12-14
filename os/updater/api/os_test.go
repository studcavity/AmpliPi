package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// publishOS adds an OS release os/<version> with a slot archive for x86_64 signed with seed.
func (r *relServer) publishOS(version string, seed []byte) []byte {
	slot := []byte("slot archive " + version + strings.Repeat(" x", 1000))
	asset := release.AssetNameOS(version, "x86_64")
	sums := fmt.Sprintf("%s  %s\n", sha(slot), asset)
	sg, _ := sig.Sign(seed, []byte(sums))
	pre := "/os-" + version + "/"
	r.files[pre+asset], r.files[pre+"SHA256SUMS"], r.files[pre+"SHA256SUMS.sig"] = slot, []byte(sums), sg
	assets := map[string]string{}
	for k := range r.files {
		if strings.HasPrefix(k, pre) {
			assets[strings.TrimPrefix(k, pre)] = r.srv.URL + k
		}
	}
	r.index = append(r.index, map[string]any{"tag": "os/" + version, "assets": assets})
	return slot
}

// fakeOS is a host.OSManager that records what the daemon asks of it.
type fakeOS struct {
	mu        sync.Mutex
	calls     []string
	trial     bool
	block     chan struct{}
	installed []release.VerifiedFile
}

func (f *fakeOS) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeOS) Status() map[string]any {
	return map[string]any{"supported": true, "booted": "a", "committed": "a", "trial": f.trial}
}
func (f *fakeOS) Install(_ context.Context, vf release.VerifiedFile) error {
	f.rec("install " + vf.Version())
	f.mu.Lock()
	f.installed = append(f.installed, vf)
	f.mu.Unlock()
	return nil
}
func (f *fakeOS) InTrial() bool { return f.trial }
func (f *fakeOS) RunTrial(ctx context.Context) error {
	f.rec("trial-start")
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
		}
	}
	f.rec("trial-end")
	return nil
}
func (f *fakeOS) Reconcile(context.Context) { f.rec("reconcile") }
func (f *fakeOS) got() string               { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.calls, ",") }

func TestOSEndpointsAreSigned(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"/api/os/check", "/api/os/apply", "/api/os/unblacklist"} {
		if code, _, _ := r.do("POST", path, `{"version":"1.1.0"}`, "", nil); code != 401 {
			t.Errorf("%s unsigned: %d", path, code)
		}
		if code, _, _ := r.do("POST", path, `{"version":"1.1.0"}`, r.p384ID, r.ml); code != 401 {
			t.Errorf("%s with the wrong key: %d", path, code)
		}
	}
}

func TestOSCheckDownloadsVerifiesAndApplyInstalls(t *testing.T) {
	r := newRig(t)
	f := &fakeOS{}
	r.d.SetOS(f)
	slot := r.rel.publishOS("1.1.0", r.rel.signer.seed)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed) // a container release next to it is not an OS release
	if code, body := r.signed("POST", "/api/os/check", ""); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	// the default auto_update.os is "download": the verified archive waits, nothing is installed
	if f.got() != "" {
		t.Fatalf("download mode installed: %s", f.got())
	}
	if b, err := os.ReadFile(filepath.Join(r.d.Cfg.Paths.Downloads(), release.AssetNameOS("1.1.0", "x86_64"))); err != nil || string(b) != string(slot) {
		t.Fatalf("download: %v", err)
	}
	_, body := r.signed("GET", "/api/status", "")
	if !strings.Contains(body, `"available":"1.1.0"`) || !strings.Contains(body, `"booted":"a"`) {
		t.Fatalf("status: %s", body)
	}
	if code, body := r.signed("POST", "/api/os/apply", `{"version":"1.1.0"}`); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	if f.got() != "install 1.1.0" {
		t.Fatalf("calls %s", f.got())
	}
	if f.installed[0].SHA256() != sha(slot) {
		t.Fatal("not the verified bytes")
	}
	// the running OS version (1.0.0) and older are never offered
	r.rel.publishOS("0.9.0", r.rel.signer.seed)
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil || f.got() != "install 1.1.0,install 1.1.0" {
		t.Fatalf("apply mode: %v %s", err, f.got())
	}
}

func TestOSBlacklistedVersionIsNeverAutoInstalledAndUnblacklistWorks(t *testing.T) {
	r := newRig(t)
	f := &fakeOS{}
	r.d.SetOS(f)
	r.rel.publishOS("1.1.0", r.rel.signer.seed)
	r.d.State.Update(func(s *state.State) {
		s.OSBlacklist["1.1.0"] = state.Blacklisted{Reason: "trial failed", At: time.Now()}
	})
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil || f.got() != "" {
		t.Fatalf("a blacklisted OS was installed: %v %s", err, f.got())
	}
	if code, body := r.signed("POST", "/api/os/apply", `{"version":"1.1.0"}`); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	if f.got() != "" {
		t.Fatalf("an explicit apply of a blacklisted OS installed it: %s", f.got())
	}
	if _, body := r.signed("GET", "/api/status", ""); !strings.Contains(body, "OS 1.1.0 failed its trial") {
		t.Fatalf("the refusal is not shown: %s", body)
	}
	if code, _ := r.signed("POST", "/api/os/unblacklist", `{"version":"9.9.9"}`); code != 400 {
		t.Fatalf("unblacklist of an unknown version: %d", code)
	}
	if code, _ := r.signed("POST", "/api/os/unblacklist", `{"version":"1.1.0"}`); code != 200 {
		t.Fatalf("unblacklist: %d", code)
	}
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil || f.got() != "install 1.1.0" {
		t.Fatalf("%v %s", err, f.got())
	}
}

func TestOSNothingWhileATrialIsPending(t *testing.T) {
	r := newRig(t)
	f := &fakeOS{}
	r.d.SetOS(f)
	r.rel.publishOS("1.1.0", r.rel.signer.seed)
	r.d.State.Update(func(s *state.State) { s.OSTrial = &state.OSTrial{Version: "1.0.5", Slot: "b"} })
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil || f.got() != "" {
		t.Fatalf("%v %s", err, f.got())
	}
	f.trial = true
	r.d.State.Update(func(s *state.State) { s.OSTrial = nil })
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil || f.got() != "" {
		t.Fatalf("installed during a trial: %v %s", err, f.got())
	}
}

func TestOSUnverifiedArchiveInstallsOnlyThroughTheTypedPrefix(t *testing.T) {
	r := newRig(t)
	f := &fakeOS{}
	r.d.SetOS(f)
	other, _, _ := sig.GenerateSeed()
	slot := r.rel.publishOS("1.1.0", other)
	if err := r.d.CheckOS(context.Background(), state.Apply); err == nil || f.got() != "" {
		t.Fatalf("an OS archive that no trusted key signed: %v %s", err, f.got())
	}
	for _, bad := range []string{"00000000", ""} {
		if code, _ := r.signed("POST", "/api/unverified/apply", fmt.Sprintf(`{"kind":"os","version":"1.1.0","sha256_prefix":%q}`, bad)); code != 400 {
			t.Errorf("prefix %q: %d", bad, code)
		}
	}
	if code, _ := r.signed("POST", "/api/unverified/apply", fmt.Sprintf(`{"kind":"container","version":"1.1.0","sha256_prefix":%q}`, sha(slot)[:8])); code != 400 {
		t.Errorf("an OS hold confirmed as a container: %d", code)
	}
	if f.got() != "" {
		t.Fatal("installed with a wrong prefix")
	}
	if code, body := r.signed("POST", "/api/unverified/apply", fmt.Sprintf(`{"kind":"os","version":"1.1.0","sha256_prefix":%q}`, sha(slot)[:8])); code != 202 {
		t.Fatal(code, body)
	}
	r.wait()
	if f.got() != "install 1.1.0" {
		t.Fatalf("calls %s", f.got())
	}
	st := r.d.State.Get()
	if len(st.Events) == 0 || st.Events[len(st.Events)-1].Kind != "unverified_install" || !strings.Contains(st.Events[len(st.Events)-1].Detail, "os 1.1.0") {
		t.Fatalf("event %+v", st.Events)
	}
}

func TestOSTrialRunsBeforeAnythingElseChangesTheSystem(t *testing.T) {
	r := newRig(t)
	f := &fakeOS{trial: true, block: make(chan struct{})}
	r.d.SetOS(f)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.d.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for f.got() != "reconcile,trial-start" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if f.got() != "reconcile,trial-start" {
		t.Fatalf("calls %s", f.got())
	}
	// while the trial is undecided the first container install (the check loop) must not have run
	time.Sleep(200 * time.Millisecond)
	if r.d.State.Get().Installed != "" {
		t.Fatal("a container was installed during the trial")
	}
	close(f.block)
	for r.d.State.Get().Installed == "" && time.Now().Before(deadline.Add(10*time.Second)) {
		time.Sleep(20 * time.Millisecond)
	}
	if r.d.State.Get().Installed != "1.0.0" {
		t.Fatal("the check loop never started after the trial")
	}
	cancel()
	<-done
}

func TestNoOSManagerMeansNoOSUpdates(t *testing.T) {
	r := newRig(t)
	r.rel.publishOS("1.1.0", r.rel.signer.seed)
	if err := r.d.CheckOS(context.Background(), state.Apply); err != nil {
		t.Fatal(err)
	}
	if code, _ := r.signed("POST", "/api/os/apply", `{}`); code != 202 {
		t.Fatal(code)
	}
	r.wait()
	if _, body := r.signed("GET", "/api/status", ""); !strings.Contains(body, "OS updates are not available") {
		t.Fatalf("%s", body)
	}
}
