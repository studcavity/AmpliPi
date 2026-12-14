package container

import (
	"context"
	"errors"
	"testing"
)

// a restart whose start fails before lxc-start (br0 has no address for a moment) must be retried, not forgotten
func TestMonitorRetriesAStartThatFailedBeforeLXC(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	mo := &Monitor{M: r.m}
	r.lxc.states["amplipi-1-0-0"] = "STOPPED"
	r.m.HostIP = func() (string, error) { return "", errors.New("br0 has no IPv4 address") }
	tickN(r, mo, 3) // restart: stop, then the start fails before it reaches lxc-start
	if v, _, _ := r.m.Running(); v != "" {
		t.Fatalf("setup: %q is running", v)
	}
	r.m.HostIP = func() (string, error) { return "10.0.0.2", nil }
	tickN(r, mo, 3)
	if v, _, _ := r.m.Running(); v != "1.0.0" || r.lxc.states["amplipi-1-0-0"] != "RUNNING" {
		t.Fatalf("the container was never started again:\n%s", r.lxc.log())
	}
}

// a container stopped for a host reboot stays stopped
func TestMonitorLeavesAHaltedContainerAlone(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	mo := &Monitor{M: r.m}
	must(t, r.m.StopRunning(context.Background()))
	n := count(r.lxc.log(), "start ")
	tickN(r, mo, 10)
	if count(r.lxc.log(), "start ") != n {
		t.Fatal("the monitor started a container that was stopped on purpose")
	}
}
