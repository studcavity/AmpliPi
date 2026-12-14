package osupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/state"
	"github.com/studcavity/AmpliPi/os/updater/wdt"
)

// fakeFW records the order of everything the manager asks of the firmware and of the world around it.
type fakeFW struct {
	log               *[]string
	dir               string
	def               string
	armErr            error
	rebootErr         error
	commitErr         error
	committedAtCommit string
}

func (f *fakeFW) rec(s string) { *f.log = append(*f.log, s) }
func (f *fakeFW) Arm(_ context.Context, _, slot string) error {
	f.rec("arm " + slot)
	return f.armErr
}
func (f *fakeFW) Disarm(context.Context) error { f.rec("disarm"); return nil }
func (f *fakeFW) Reboot(context.Context) error { f.rec("reboot-trial"); return f.rebootErr }
func (f *fakeFW) Default(context.Context, string) (string, error) {
	return f.def, nil
}
func (f *fakeFW) Commit(_ context.Context, dir, n, o string) error {
	b, _ := os.ReadFile(filepath.Join(dir, "amplipi/committed"))
	f.committedAtCommit = strings.TrimSpace(string(b))
	f.rec("firmware-commit " + n + "," + o)
	return f.commitErr
}

type fakeWdt struct{ log *[]string }

func (w fakeWdt) SetTimeout(n int) error { *w.log = append(*w.log, "wdt-timeout"); return nil }
func (w fakeWdt) Keepalive() error       { *w.log = append(*w.log, "wdt-feed"); return nil }
func (w fakeWdt) Close() error           { return nil }
func (w fakeWdt) MagicClose() error      { *w.log = append(*w.log, "wdt-magic-close"); return nil }

var _ wdt.Device = fakeWdt{}

type mgrEnv struct {
	m     *Manager
	fw    *fakeFW
	log   *[]string
	dir   string
	run   string
	st    *state.Store
	clock *fakeClock
	gates *int
}

func newMgr(t *testing.T, boot Boot) *mgrEnv {
	t.Helper()
	var log []string
	dir := p1(t, "x86_64")
	runDir := t.TempDir()
	os.WriteFile(filepath.Join(runDir, "committed"), []byte(boot.Committed+"\n"), 0o644)
	os.WriteFile(filepath.Join(runDir, "trial"), []byte("1\n"), 0o644)
	if boot.Committed == "b" {
		os.WriteFile(filepath.Join(dir, "amplipi/committed"), []byte("b\n"), 0o644)
	}
	st := openStore(t)
	clock := &fakeClock{now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	fw := &fakeFW{log: &log, dir: dir}
	gates := new(int)
	m := &Manager{Boot: boot, Arch: "x86_64", St: st, FW: fw, Mnt: &fakeMnt{dir: dir}, Clock: clock, RunDir: runDir, Version: "1.0.0",
		HostChecks: func(context.Context) error { *gates++; return nil }, Container: func(context.Context) error { return nil },
		StopContainer: func(context.Context) error { log = append(log, "stop-container"); return nil },
		Reboot:        func(context.Context) error { log = append(log, "reboot-normal"); return nil },
		OpenWatchdog:  func() (wdt.Device, error) { return fakeWdt{&log}, nil }}
	return &mgrEnv{m: m, fw: fw, log: &log, dir: dir, run: runDir, st: st, clock: clock, gates: gates}
}

func (e *mgrEnv) logged() string { return strings.Join(*e.log, " | ") }

func TestInstallRecordsArmsStopsThenReboots(t *testing.T) {
	e := newMgr(t, Boot{Slot: "a", Committed: "a"})
	d := newEnv(t, "x86_64")
	e.m.Inst, e.m.Mnt = d.in, d.mnt
	arc := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"})
	if err := e.m.Install(context.Background(), verified(t, arc, "1.1.0")); err != nil {
		t.Fatal(err)
	}
	if got := e.logged(); got != "arm b | stop-container | reboot-trial" {
		t.Fatalf("order: %s", got)
	}
	s := e.st.Get()
	if s.OSTrial == nil || s.OSTrial.Version != "1.1.0" || s.OSTrial.Slot != "b" || s.OSTrial.FromVersion != "1.0.0" || s.OSTrial.Attempts != 0 || s.OSTrial.StartedAt != nil {
		t.Fatalf("os_trial %+v", s.OSTrial)
	}
	if !strings.Contains(s.SlotManifests["b"], "rootfs.squashfs") {
		t.Fatalf("slot_manifests %v", s.SlotManifests)
	}
	// a second install while one waits for its trial is refused
	if err := e.m.Install(context.Background(), verified(t, arc, "1.1.0")); !errors.Is(err, ErrRefused) {
		t.Fatalf("%v", err)
	}
}

func TestInstallArmFailureClearsTheTrialAndKeepsTheContainer(t *testing.T) {
	e := newMgr(t, Boot{Slot: "a", Committed: "a"})
	d := newEnv(t, "x86_64")
	e.m.Inst, e.m.Mnt = d.in, d.mnt
	e.fw.armErr = errors.New("no efi variables")
	arc := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"})
	if err := e.m.Install(context.Background(), verified(t, arc, "1.1.0")); err == nil {
		t.Fatal("arm failure ignored")
	}
	if e.logged() != "arm b" || e.st.Get().OSTrial != nil {
		t.Fatalf("%s, trial %+v", e.logged(), e.st.Get().OSTrial)
	}
	// reboot failing after arming takes the request back
	e.fw.armErr, e.fw.rebootErr = nil, errors.New("busy")
	*e.log = nil
	if err := e.m.Install(context.Background(), verified(t, arc, "1.1.0")); err == nil {
		t.Fatal("reboot failure ignored")
	}
	if !strings.HasSuffix(e.logged(), "reboot-trial | disarm") || e.st.Get().OSTrial != nil {
		t.Fatalf("%s", e.logged())
	}
}

func trialEnv(t *testing.T) *mgrEnv {
	e := newMgr(t, Boot{Slot: "b", Committed: "a"})
	e.st.Update(func(s *state.State) { s.OSTrial = &state.OSTrial{Version: "1.1.0", Slot: "b", FromVersion: "1.0.0"} })
	return e
}

func TestTrialCommitsWhenTheChecksPassAndWritesTheFirmwareRecordBeforeCommitted(t *testing.T) {
	e := trialEnv(t)
	n := 0
	e.m.HostChecks = func(context.Context) error {
		if n++; n < 3 {
			return errors.New("network not up yet")
		}
		return nil
	}
	if err := e.m.RunTrial(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.fw.committedAtCommit != "a" {
		t.Fatalf("amplipi/committed was %q when the firmware record was written: it must still be the old one", e.fw.committedAtCommit)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "amplipi/committed")); string(b) != "b\n" {
		t.Fatalf("committed file %q", b)
	}
	want := "wdt-timeout | wdt-feed | wdt-feed | wdt-feed | firmware-commit b,a | wdt-magic-close"
	if got := e.logged(); got != want {
		t.Fatalf("calls:\n got %s\nwant %s", got, want)
	}
	s := e.st.Get()
	if s.OSTrial != nil || len(s.OSKnownGood) != 1 || s.OSKnownGood[0] != "1.1.0" || s.Slots["b"] != "1.1.0" || s.Slots["a"] != "1.0.0" || s.OSFailure != nil {
		t.Fatalf("state %+v", s)
	}
	if b, _ := os.ReadFile(filepath.Join(e.run, "committed")); string(b) != "b\n" {
		t.Fatal("/run/amplipi/committed not updated")
	}
	if b, _ := os.ReadFile(filepath.Join(e.run, "trial")); string(b) != "0\n" || e.m.InTrial() {
		t.Fatal("still a trial")
	}
	if e.clock.slept != 2*TrialTick {
		t.Fatalf("slept %v", e.clock.slept)
	}
}

func TestTrialNeverCommitsWithoutBothChecks(t *testing.T) {
	for name, setup := range map[string]func(e *mgrEnv){
		"updater healthcheck": func(e *mgrEnv) {
			e.m.HostChecks = func(context.Context) error { return errors.New("data: boot-status is not OK") }
		},
		"known-good container": func(e *mgrEnv) { e.m.Container = func(context.Context) error { return errors.New("not healthy") } },
	} {
		e := trialEnv(t)
		setup(e)
		err := e.m.RunTrial(context.Background())
		if err == nil || !strings.Contains(err.Error(), "within 10m0s") || !strings.Contains(err.Error(), name) {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(e.logged(), "firmware-commit") || strings.Contains(e.logged(), "magic") {
			t.Fatalf("%s: committed: %s", name, e.logged())
		}
		if !strings.HasSuffix(e.logged(), "reboot-normal") {
			t.Fatalf("%s: no reboot to the committed slot: %s", name, e.logged())
		}
		if b, _ := os.ReadFile(filepath.Join(e.dir, "amplipi/committed")); string(b) != "a\n" {
			t.Fatalf("%s: committed file changed", name)
		}
		s := e.st.Get()
		if s.OSTrial != nil || s.OSFailure == nil || s.OSFailure.Version != "1.1.0" || !s.IsOSBlacklisted("1.1.0") || len(s.OSKnownGood) != 0 {
			t.Fatalf("%s: state %+v", name, s)
		}
		if e.clock.slept < TrialDeadline || e.clock.slept > TrialDeadline+TrialTick+5*time.Minute {
			t.Fatalf("%s: waited %v", name, e.clock.slept)
		}
		if !strings.Contains(e.logged(), "wdt-feed") {
			t.Fatal("the watchdog is fed while the trial is progressing")
		}
		// the feed stops once the trial has failed: no feed after the reboot request
		i := strings.Index(e.logged(), "reboot-normal")
		if strings.Contains(e.logged()[i:], "wdt-feed") {
			t.Fatalf("fed after the failure: %s", e.logged())
		}
	}
}

func TestSecondAttemptFailsWithoutLookingAtTheChecks(t *testing.T) {
	e := trialEnv(t)
	e.st.Update(func(s *state.State) { s.OSTrial.Attempts = 1 })
	if err := e.m.RunTrial(context.Background()); err == nil || !strings.Contains(err.Error(), "attempt 2") {
		t.Fatal(err)
	}
	if *e.gates != 0 || !strings.HasSuffix(e.logged(), "reboot-normal") || !e.st.Get().IsOSBlacklisted("1.1.0") {
		t.Fatalf("gates %d, %s", *e.gates, e.logged())
	}
}

func TestFirstAttemptIsRecordedWithATimestamp(t *testing.T) {
	e := trialEnv(t)
	e.m.HostChecks = func(context.Context) error { return errors.New("x") }
	e.m.Container = nil
	var seen *state.OSTrial
	e.m.HostChecks = func(context.Context) error { seen = e.st.Get().OSTrial; return nil }
	if err := e.m.RunTrial(context.Background()); err != nil {
		t.Fatal(err)
	}
	if seen == nil || seen.Attempts != 1 || seen.StartedAt == nil {
		t.Fatalf("during the trial: %+v", seen)
	}
}

func TestHalfFinishedCommitIsNotASecondAttempt(t *testing.T) {
	// power was lost after the firmware record changed and before amplipi/committed: the firmware boots the new slot by default
	e := trialEnv(t)
	e.fw.def = "b"
	e.st.Update(func(s *state.State) { s.OSTrial.Attempts = 1 })
	if err := e.m.RunTrial(context.Background()); err != nil {
		t.Fatalf("a half-finished commit must commit again: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "amplipi/committed")); string(b) != "b\n" {
		t.Fatal("not committed")
	}
	// and if it fails, the firmware default goes back to the committed slot, or the reboot would boot the failed slot again
	e = trialEnv(t)
	e.fw.def = "b"
	e.m.HostChecks = func(context.Context) error { return errors.New("down") }
	e.m.RunTrial(context.Background())
	if !strings.Contains(e.logged(), "firmware-commit a,b | ") && !strings.Contains(e.logged(), "firmware-commit a,b") {
		t.Fatalf("no revert: %s", e.logged())
	}
	if i, j := strings.Index(e.logged(), "firmware-commit a,b"), strings.Index(e.logged(), "reboot-normal"); i < 0 || j < i {
		t.Fatalf("the revert must come before the reboot: %s", e.logged())
	}
}

func TestCommitFailureIsAFailedTrial(t *testing.T) {
	e := trialEnv(t)
	e.fw.commitErr = errors.New("efibootmgr: read-only")
	if err := e.m.RunTrial(context.Background()); err == nil || !strings.Contains(err.Error(), "commit") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "amplipi/committed")); string(b) != "a\n" {
		t.Fatal("amplipi/committed written although the firmware record was not")
	}
	if strings.Contains(e.logged(), "magic") || !e.st.Get().IsOSBlacklisted("1.1.0") {
		t.Fatal(e.logged())
	}
	// the firmware write may have happened before the commit failed (BootOrder set, fallback loader copy failed): it is put back
	if i, j := strings.Index(e.logged(), "firmware-commit a,b"), strings.Index(e.logged(), "reboot-normal"); i < 0 || j < i {
		t.Fatalf("a failed commit must revert the firmware default before the reboot: %s", e.logged())
	}
}

func TestTrialWithoutAWatchdogStillDecides(t *testing.T) {
	e := trialEnv(t)
	e.m.OpenWatchdog = func() (wdt.Device, error) { return nil, errors.New("no /dev/watchdog") }
	if err := e.m.RunTrial(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTrialRecordForAnotherSlotFails(t *testing.T) {
	e := newMgr(t, Boot{Slot: "b", Committed: "a"})
	e.st.Update(func(s *state.State) { s.OSTrial = &state.OSTrial{Version: "1.1.0", Slot: "a"} })
	if err := e.m.RunTrial(context.Background()); err == nil || *e.gates != 0 {
		t.Fatal("a trial record for the wrong slot must fail")
	}
}

func TestReconcileRecordsATrialThatCameBackOnTheCommittedSlot(t *testing.T) {
	for _, attempts := range []int{0, 1} {
		e := newMgr(t, Boot{Slot: "a", Committed: "a"})
		e.st.Update(func(s *state.State) { s.OSTrial = &state.OSTrial{Version: "1.1.0", Slot: "b", Attempts: attempts} })
		e.m.Reconcile(context.Background())
		s := e.st.Get()
		if s.OSTrial != nil || s.OSFailure == nil || !s.IsOSBlacklisted("1.1.0") || !strings.Contains(s.OSFailure.Reason, "did not commit") {
			t.Fatalf("attempts %d: %+v", attempts, s)
		}
		if (attempts == 0) != strings.Contains(s.OSFailure.Reason, "never started") {
			t.Fatalf("reason %q", s.OSFailure.Reason)
		}
		if s.Slots["a"] != "1.0.0" {
			t.Fatalf("slots %v", s.Slots)
		}
	}
	// no record, nothing to do
	e := newMgr(t, Boot{Slot: "a", Committed: "a"})
	e.m.Reconcile(context.Background())
	if e.st.Get().OSFailure != nil {
		t.Fatal("failure without a trial")
	}
}

func TestReconcileOnPiFinishesAnInterruptedConfigRewrite(t *testing.T) {
	e := newMgr(t, Boot{Slot: "a", Committed: "a"})
	e.dir = p1(t, "arm64")
	e.m.Mnt = &fakeMnt{dir: e.dir}
	e.m.FW = Pi{}
	good, _ := os.ReadFile(filepath.Join(e.dir, "config.txt"))
	os.WriteFile(filepath.Join(e.dir, "config.bak"), good, 0o644)
	os.WriteFile(filepath.Join(e.dir, "config.txt"), []byte("trunc"), 0o644)
	e.m.Reconcile(context.Background())
	if b, _ := os.ReadFile(filepath.Join(e.dir, "config.txt")); string(b) != string(good) {
		t.Fatalf("config.txt %q", b)
	}
}
