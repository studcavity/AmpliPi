package container

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func tickN(r *rig, mo *Monitor, n int) {
	for i := 0; i < n; i++ {
		r.clock.Sleep(context.Background(), 30*time.Second)
		mo.Tick(context.Background())
	}
}

func count(log, s string) int { return strings.Count(log, s) }

func TestMonitorThreeFailuresRestart(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	mo := &Monitor{M: r.m}
	var fail bool
	r.m.Health = func(context.Context, string) error {
		if fail {
			return errors.New("503")
		}
		return nil
	}
	tickN(r, mo, 2)
	fail = true
	tickN(r, mo, 2)
	if count(r.lxc.log(), "start amplipi-1-0-0") != 1 {
		t.Fatal("restarted after only two failures")
	}
	fail = false
	tickN(r, mo, 1) // a success resets the count
	fail = true
	tickN(r, mo, 3)
	if count(r.lxc.log(), "start amplipi-1-0-0") != 2 {
		t.Fatalf("no restart after three failures in a row:\n%s", r.lxc.log())
	}
}

func TestMonitorStoppedInstanceCountsAsFailure(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	mo := &Monitor{M: r.m}
	r.lxc.states["amplipi-1-0-0"] = "STOPPED"
	tickN(r, mo, 3)
	if count(r.lxc.log(), "start amplipi-1-0-0") != 2 {
		t.Fatal("a container that stopped by itself was not restarted")
	}
}

func TestMonitorThreeRestartsRollBackAndBlacklist(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	must(t, r.install("1.1.0"))
	mo := &Monitor{M: r.m}
	var cfgs []string
	r.lxc.onStart = func(i string) { c, _ := readMaybe(r.m.P.RunDir(i) + "/config"); cfgs = append(cfgs, i+"\n"+c) }
	r.bad["1.1.0"] = true // it became healthy at install, then went bad
	tickN(r, mo, 3*3)     // 3 restarts of 3 failures each
	if st := r.m.St.Get(); st.Installed != "1.1.0" {
		t.Fatalf("rolled back after only three restarts: %+v", st)
	}
	tickN(r, mo, 3)
	st := r.m.St.Get()
	if st.Installed != "1.0.0" || !st.IsBlacklisted("1.1.0") || !strings.Contains(st.Blacklist["1.1.0"].Reason, "restarts") {
		t.Fatalf("%+v", st)
	}
	last := cfgs[len(cfgs)-1]
	if !strings.HasPrefix(last, "amplipi-1-0-0\n") || !strings.Contains(last, "AMPLIPI_RESTORE_BACKUP=1.0.0-to-1.1.0") {
		t.Fatalf("the rollback did not restore the config backup:\n%s", last)
	}
	// 15 minutes passed? 3 restarts * 3 polls * 30 s plus 3 polls is about 7 minutes: inside the window
}

func TestMonitorRestartsOutsideTheWindowDoNotRollBack(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	must(t, r.install("1.1.0"))
	mo := &Monitor{M: r.m}
	fail := true
	r.m.Health = func(context.Context, string) error {
		if fail {
			return errors.New("503")
		}
		return nil
	}
	for i := 0; i < 5; i++ {
		tickN(r, mo, 3) // restart
		fail = false
		tickN(r, mo, 1)
		r.clock.Sleep(context.Background(), 20*time.Minute)
		fail = true
	}
	if st := r.m.St.Get(); st.Installed != "1.1.0" || st.IsBlacklisted("1.1.0") {
		t.Fatalf("rolled back although restarts were far apart: %+v", st)
	}
}

func TestMonitorOnlyKnownGoodKeepsRestartingWithBackoff(t *testing.T) {
	r := newRig(t)
	must(t, r.install("1.0.0"))
	mo := &Monitor{M: r.m}
	r.m.Health = func(context.Context, string) error { return errors.New("503") }
	tickN(r, mo, 3)
	if mo.Failing {
		t.Fatal("failing reported after a single restart")
	}
	tickN(r, mo, 3*3)
	if !mo.Failing {
		t.Fatal("not reported as failing")
	}
	starts := count(r.lxc.log(), "start amplipi-1-0-0")
	tickN(r, mo, 2*60) // an hour of failures: restarts continue but with backoff, never a rollback or a blacklist
	more := count(r.lxc.log(), "start amplipi-1-0-0") - starts
	if more == 0 || more > 10 {
		t.Fatalf("restarts in an hour: %d", more)
	}
	if st := r.m.St.Get(); st.IsBlacklisted("1.0.0") || st.Installed != "1.0.0" {
		t.Fatalf("%+v", st)
	}
}

func TestMonitorWithNothingRunningDoesNothing(t *testing.T) {
	r := newRig(t)
	mo := &Monitor{M: r.m}
	tickN(r, mo, 10)
	if len(r.lxc.calls) != 0 {
		t.Fatal("lxc called with nothing installed")
	}
}
