package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/studcavity/AmpliPi/os/updater/run"
)

func cfg(t *testing.T, bootStatus string, ip bool) Config {
	d := t.TempDir()
	if bootStatus != "" {
		os.WriteFile(filepath.Join(d, "boot-status"), []byte(bootStatus+"\n"), 0o644)
	}
	os.Mkdir(filepath.Join(d, "data"), 0o755)
	os.WriteFile(filepath.Join(d, "os-release"), []byte("VERSION=1.4.0\nARCH=amd64\n"), 0o644)
	os.WriteFile(filepath.Join(d, "slot"), []byte("a\n"), 0o644)
	return Config{BootStatus: filepath.Join(d, "boot-status"), DataDir: filepath.Join(d, "data"), SlotFile: filepath.Join(d, "slot"),
		OSRelease: filepath.Join(d, "os-release"), Interface: "br0", HasIPv4: func(string) bool { return ip }}
}

func TestHealthy(t *testing.T) {
	c := cfg(t, "OK", true)
	h := c.Healthy("0.1", Check{Detail: "not started"})
	if h.Status != "ok" || h.Slot != "a" || !h.Checks["data"].OK || !h.Checks["network"].OK || h.Checks["container"].OK {
		t.Fatalf("%+v", h)
	}
	if c.OSVersion() != "1.4.0" {
		t.Fatal(c.OSVersion())
	}
	for name, c := range map[string]Config{"boot-status not OK": cfg(t, "DATA_FAILED", true), "no boot-status": cfg(t, "", true), "no network": cfg(t, "OK", false)} {
		if h := c.Healthy("0.1", Check{OK: true}); h.Status != "failing" {
			t.Errorf("%s: %+v", name, h)
		}
	}
	// read-only data mount (as root access(2) says writable for a mode 0555 dir, so only check a missing directory here)
	c = cfg(t, "OK", true)
	c.DataDir = filepath.Join(t.TempDir(), "missing")
	if h := c.Healthy("0.1", Check{}); h.Status != "failing" || !strings.Contains(h.Checks["data"].Detail, "writable") {
		t.Fatalf("%+v", h)
	}
	// it writes nothing
	entries, _ := os.ReadDir(filepath.Dir(c.BootStatus))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatal("wrote a temp file")
		}
	}
}

func TestPower(t *testing.T) {
	f := &run.Fake{}
	stopped := false
	p := Power{R: f, Stop: func(context.Context) error { stopped = true; return nil }}
	if err := p.Do(context.Background(), "reboot"); err != nil || !stopped || f.Lines()[0] != "reboot" {
		t.Fatal(err, f.Lines())
	}
	if err := p.Do(context.Background(), "halt; rm -rf /"); err != ErrBadAction {
		t.Fatal("arbitrary command accepted")
	}
	p.Stop = func(context.Context) error { return errors.New("stuck") }
	f.Calls = nil
	if p.Do(context.Background(), "poweroff") != nil || len(f.Calls) != 1 {
		t.Fatal("a container that cannot be stopped must not block the power action")
	}
}
