package api

import (
	"context"
	"strings"
	"testing"

	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// a download held by a manual apply (not only by a check) shows in the status
func TestStatusShowsADownloadHeldByManualApply(t *testing.T) {
	r := newRig(t)
	r.rel.publish("1.0.0", "0.0.0", r.rel.signer.seed)
	r.d.Check(context.Background(), state.Apply)
	otherSeed, _, _ := sig.GenerateSeed()
	r.rel.publish("1.1.0", "0.0.0", otherSeed)
	if err := r.d.Apply(context.Background(), "1.1.0"); err == nil {
		t.Fatal("applied an image no trusted key signed")
	}
	if code, body := r.signed("GET", "/api/status", ""); code != 200 || !strings.Contains(body, `"unverified_available":["1.1.0"]`) {
		t.Fatal(code, body)
	}
}
