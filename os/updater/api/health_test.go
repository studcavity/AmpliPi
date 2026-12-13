package api

import (
	"context"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/state"
)

// /healthcheck answers within its budget even when lxc-info hangs
func TestHealthcheckAnswersWhenLXCHangs(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	if err := r.d.Check(context.Background(), state.Apply); err != nil {
		t.Fatal(err)
	}
	healthBudget = 200 * time.Millisecond
	t.Cleanup(func() { healthBudget = 3 * time.Second })
	r.lxc.hang.Store(true)
	start := time.Now()
	code, body, _ := r.do("GET", "/healthcheck", "", "", nil)
	if time.Since(start) > 2*time.Second || code != 200 && code != 503 {
		t.Fatalf("%d after %v: %s", code, time.Since(start), body)
	}
}
