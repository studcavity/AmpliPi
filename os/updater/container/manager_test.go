package container

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/auth"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

type rig struct {
	t      *testing.T
	m      *Manager
	lxc    *fakeLXC
	runner *run.Fake
	clock  *fakeClock
	health map[string]error // by instance IP is shared, so keyed by started version below
	bad    map[string]bool  // versions that never become healthy
	root   string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	p := Paths{Data: filepath.Join(root, "data"), Run: filepath.Join(root, "run"), Dev: filepath.Join(root, "dev"), HostShadow: filepath.Join(root, "shadow")}
	os.MkdirAll(p.Dev, 0o755)
	st, err := state.OpenStore(p.Data)
	must(t, err)
	a, err := auth.OpenStore(p.Data)
	must(t, err)
	r := &rig{t: t, lxc: newFakeLXC(), runner: &run.Fake{}, clock: &fakeClock{now: time.Unix(1_800_000_000, 0)}, bad: map[string]bool{}, root: root}
	m := New(p, r.lxc, r.runner, st, a, "amd64")
	m.Clock, m.Privileged, m.Chown = r.clock, true, false
	m.Node = fakeNode
	m.HostIP = func() (string, error) { return "10.0.0.2", nil }
	m.Quota = nil
	m.Health = func(_ context.Context, ip string) error {
		v, _, _ := m.Running()
		if r.bad[v] {
			return errors.New("503")
		}
		return nil
	}
	r.m = m
	return r
}

func (r *rig) install(version string) error {
	r.t.Helper()
	vf := verified(r.t, r.m.P.Downloads(), version, goodImage(r.t, version, "amd64"))
	return r.m.Install(context.Background(), vf)
}

func TestInstallFlowAndTwoVersionsKept(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	st := r.m.St.Get()
	if st.Installed != "1.0.0" || st.Previous != "" || !st.IsKnownGood("1.0.0") {
		t.Fatalf("%+v", st)
	}
	must(t, r.install("1.1.0"))
	must(t, r.install("1.2.0"))
	st = r.m.St.Get()
	if st.Installed != "1.2.0" || st.Previous != "1.1.0" {
		t.Fatalf("%+v", st)
	}
	if got := r.m.Instances(); strings.Join(got, ",") != "1.1.0,1.2.0" {
		t.Fatalf("instances kept: %v", got)
	}
	if _, err := os.Stat(r.m.P.RunDir(Instance("1.2.0")) + "/config"); err != nil {
		t.Fatal("no generated config")
	}
	// the order of commands of the last install: stop old, start new
	log := r.lxc.log()
	if !(strings.LastIndex(log, "stop amplipi-1-1-0") < strings.LastIndex(log, "start amplipi-1-2-0")) {
		t.Fatalf("order:\n%s", log)
	}
	// the tarball was deleted after import
	if m, _ := filepath.Glob(filepath.Join(r.m.P.Downloads(), "unverified", "*")); len(m) != 1 {
		t.Logf("downloads: %v", m) // the info file of the test helper may remain; the image must not
	}
	if _, err := os.Stat(filepath.Join(r.m.P.Downloads(), "unverified", "container.tar.xz")); err == nil {
		t.Fatal("tarball not deleted")
	}
	// default password file written once, because the default password is in use
	b := readFile(t, filepath.Join(r.m.P.VolumeConfig(), "default_password.txt"))
	if strings.TrimSpace(b) != r.m.Auth.DefaultPassword() {
		t.Fatal("default_password.txt")
	}
}

func TestPasswordAppliedBeforeSyncedAndNeverReadBefore(t *testing.T) {
	r := newRig(t)
	var duringStart auth.Side
	r.lxc.onStart = func(string) { duringStart = r.m.ContainerSide() }
	must(t, r.install("1.0.0"))
	if duringStart != nil {
		t.Fatal("the container side was readable before the hash was applied")
	}
	if r.m.ContainerSide() == nil {
		t.Fatal("not synced after start")
	}
	var applied bool
	for _, c := range r.runner.Calls {
		if c.Name == "lxc-attach" {
			args := strings.Join(c.Args, " ")
			if !strings.Contains(args, "usermod -p "+r.m.Auth.Hash()+" pi") || !strings.Contains(args, "--clear-env -n amplipi-1-0-0") {
				t.Fatalf("lxc-attach: %v", c.Args)
			}
			applied = true
		}
	}
	if !applied {
		t.Fatal("no usermod")
	}
}

func TestStartFreshKeyEachTimeSeedOnlyInTmpfsConfig(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	_, pub1, _ := r.m.Running()
	cfg1 := readFile(t, r.m.P.RunDir("amplipi-1-0-0")+"/config")
	fi, _ := os.Stat(r.m.P.RunDir("amplipi-1-0-0") + "/config")
	if fi.Mode().Perm() != 0o600 {
		t.Fatal("config mode", fi.Mode())
	}
	must(t, r.m.Restart(context.Background()))
	_, pub2, _ := r.m.Running()
	cfg2 := readFile(t, r.m.P.RunDir("amplipi-1-0-0")+"/config")
	if string(pub1) == string(pub2) || cfg1 == cfg2 {
		t.Fatal("the per-start key was reused")
	}
	// the key derived back from the tmpfs config is the running one (updater restart)
	if got := derivePub(r.m.P.RunDir("amplipi-1-0-0") + "/config"); string(got) != string(pub2) {
		t.Fatal("derivePub")
	}
	// the seed appears nowhere under the data directory (flash)
	seed := strings.TrimSpace(strings.Split(strings.Split(cfg2, "AMPLIPI_HOST_KEY=")[1], "\n")[0])
	filepath.Walk(r.m.P.Data, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), seed) {
				t.Errorf("the seed is in %s", p)
			}
		}
		return nil
	})
	for _, c := range r.runner.Calls {
		if strings.Contains(c.String()+c.Stdin, seed) {
			t.Error("the seed is in a command line")
		}
	}
}

func TestEnvironmentWrittenOnlyWhenChanged(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	env := filepath.Join(r.m.P.Rootfs("amplipi-1-0-0"), "etc/amplipi/amplipi.env")
	if readFile(t, env) != "MOCK_CTRL=true\nAMPLIPI_EXPECT_HW=false\nMOCK_STREAMS=true\n" {
		t.Fatal(readFile(t, env))
	}
	if readFile(t, filepath.Join(r.m.P.Rootfs("amplipi-1-0-0"), "etc/amplipi/host.json")) != "{\"updater_url\": \"http://10.0.0.2:5001\"}\n" {
		t.Fatal("host.json")
	}
	before, _ := os.Stat(env)
	must(t, r.m.Restart(context.Background()))
	after, _ := os.Stat(env)
	if !os.SameFile(before, after) {
		t.Fatal("amplipi.env was rewritten although its content did not change")
	}
	// hardware present: explicit non-mock values
	os.WriteFile(filepath.Join(r.m.P.Dev, "i2c-1"), nil, 0o644)
	os.MkdirAll(filepath.Join(r.m.P.Dev, "snd"), 0o755)
	os.WriteFile(filepath.Join(r.m.P.Dev, "snd", "controlC0"), nil, 0o644)
	must(t, r.m.Restart(context.Background()))
	if readFile(t, env) != "MOCK_CTRL=false\nAMPLIPI_EXPECT_HW=true\nMOCK_STREAMS=false\n" {
		t.Fatal(readFile(t, env))
	}
}

func TestFailedInstallRollsBackWithRestoreAndBlacklists(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	r.bad["1.1.0"] = true
	err := r.install("1.1.0")
	if err == nil || !strings.Contains(err.Error(), "rolled back to 1.0.0") {
		t.Fatalf("%v", err)
	}
	st := r.m.St.Get()
	if st.Installed != "1.0.0" || st.Previous != "" || !st.IsBlacklisted("1.1.0") || st.IsKnownGood("1.1.0") {
		t.Fatalf("%+v", st)
	}
	if got := r.m.Instances(); strings.Join(got, ",") != "1.0.0" {
		t.Fatalf("the failed instance was not deleted: %v", got)
	}
	// the previous instance was started with the restore marker, and a later start clears it
	log := r.lxc.log()
	if strings.Index(log, "stop amplipi-1-1-0") < 0 || strings.LastIndex(log, "start amplipi-1-0-0") < strings.Index(log, "start amplipi-1-1-0") {
		t.Fatalf("order:\n%s", log)
	}
	if !strings.Contains(strings.Join(r.m.Notes(), "\n"), "1.0.0-to-1.1.0") {
		t.Fatal("the restore is not shown in the status notes")
	}
	must(t, r.m.Restart(context.Background()))
	if strings.Contains(readFile(t, r.m.P.RunDir("amplipi-1-0-0")+"/config"), "AMPLIPI_RESTORE_BACKUP") {
		t.Fatal("the restore marker was not cleared")
	}
	// a blacklisted version is refused
	if err := r.install("1.1.0"); err == nil {
		t.Fatal("blacklisted version installed")
	}
}

func TestRollbackStartConfigCarriesRestoreMarker(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	var cfg string
	r.lxc.onStart = func(i string) { cfg, _ = readMaybe(r.m.P.RunDir(i) + "/config") }
	r.bad["1.1.0"] = true
	r.install("1.1.0")
	if !strings.Contains(cfg, "lxc.environment = AMPLIPI_RESTORE_BACKUP=1.0.0-to-1.1.0") {
		t.Fatalf("the rollback start had no restore marker:\n%s", cfg)
	}
}

func readMaybe(p string) (string, error) { b, err := os.ReadFile(p); return string(b), err }

func TestFirstInstallFailureHasNothingToRollBackTo(t *testing.T) {
	r := newRig(t)
	r.bad["1.0.0"] = true
	if err := r.install("1.0.0"); err == nil || !strings.Contains(err.Error(), "no previous instance") {
		t.Fatalf("%v", err)
	}
	st := r.m.St.Get()
	if st.Installed != "" || !st.IsBlacklisted("1.0.0") || len(r.m.Instances()) != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestManualRollback(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	must(t, r.install("1.1.0"))
	var cfg string
	r.lxc.onStart = func(i string) { cfg, _ = readMaybe(r.m.P.RunDir(i) + "/config") }
	must(t, r.m.Rollback(context.Background(), false, "manual"))
	if strings.Contains(cfg, "RESTORE") {
		t.Fatal("restore requested although the user said no")
	}
	st := r.m.St.Get()
	if st.Installed != "1.0.0" || !st.IsBlacklisted("1.1.0") || st.Blacklist["1.1.0"].Reason != "manual" {
		t.Fatalf("%+v", st)
	}
	if err := r.m.Rollback(context.Background(), true, "again"); err == nil {
		t.Fatal("no previous instance but no error")
	}
	must(t, r.install("1.2.0"))
	must(t, r.m.Rollback(context.Background(), true, "manual"))
	if !strings.Contains(cfg, "AMPLIPI_RESTORE_BACKUP=1.0.0-to-1.2.0") {
		t.Fatalf("restore marker:\n%s", cfg)
	}
}

func TestBootStartsInstalledAndAdoptsRunning(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	_, pub, _ := r.m.Running()
	// the updater restarts while the container keeps running: adopt it with the key derived from the tmpfs config
	m2 := New(r.m.P, r.lxc, r.runner, r.m.St, r.m.Auth, "amd64")
	m2.HostIP, m2.Node, m2.Privileged, m2.Chown, m2.Clock = r.m.HostIP, fakeNode, true, false, r.clock
	before := len(r.lxc.calls)
	must(t, m2.Boot(context.Background()))
	if v, p, synced := m2.Running(); v != "1.0.0" || string(p) != string(pub) || !synced || len(r.lxc.calls) != before {
		t.Fatal("not adopted")
	}
	// after a reboot nothing runs: Boot starts the installed instance
	r.lxc.states = map[string]string{}
	m3 := New(r.m.P, r.lxc, r.runner, r.m.St, r.m.Auth, "amd64")
	m3.HostIP, m3.Node, m3.Privileged, m3.Chown, m3.Clock = r.m.HostIP, fakeNode, true, false, r.clock
	must(t, m3.Boot(context.Background()))
	if v, _, synced := m3.Running(); v != "1.0.0" || !synced {
		t.Fatal("boot did not start")
	}
}

func TestInstallRefusesZeroVerifiedFile(t *testing.T) {
	r := newRig(t)
	var vf = struct{}{}
	_ = vf
	if err := r.m.Install(context.Background(), zeroVF()); err == nil {
		t.Fatal("installed a zero VerifiedFile")
	}
	if len(r.lxc.calls) != 0 {
		t.Fatal("lxc was called")
	}
}

func TestInstallRefusesWrongMetadata(t *testing.T) {
	r := newRig(t)
	for name, img := range map[string][]byte{
		"arch":    makeTarXZ(t, meta("1.0.0", "arm64"), dir("rootfs", 0o755)),
		"version": makeTarXZ(t, meta("9.9.9", "amd64"), dir("rootfs", 0o755)),
	} {
		vf := verified(t, r.m.P.Downloads(), "1.0.0", img)
		if err := r.m.Install(context.Background(), vf); err == nil {
			t.Errorf("%s: installed", name)
		}
		if len(r.lxc.calls) != 0 || len(r.m.Instances()) != 0 {
			t.Errorf("%s: something started or stayed", name)
		}
	}
}
