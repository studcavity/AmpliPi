package release

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/studcavity/AmpliPi/os/updater/sig"
)

// addOSRelease publishes tag (os/<v>) with its slot archive for x86_64, signed by s.
func (fx *fixture) addOSRelease(tag string, s signer, slot []byte) Release {
	v := OSVersion(tag)
	asset := AssetNameOS(v, "x86_64")
	fx.files["/"+asset] = slot
	sums := fmt.Sprintf("%s  %s\n", sum(slot), asset)
	sg, err := signWith(s, sums)
	if err != nil {
		fx.t.Fatal(err)
	}
	fx.files["/SHA256SUMS"], fx.files["/SHA256SUMS.sig"] = []byte(sums), sg
	rel := Release{Tag: tag, URL: "https://example.test/rel/" + tag, Assets: map[string]string{}}
	for name := range fx.files {
		rel.Assets[name[1:]] = fx.srv.URL + name
	}
	return rel
}

func TestOSCandidates(t *testing.T) {
	assets := func(v string) map[string]string {
		return map[string]string{AssetNameOS(v, "x86_64"): "u", "SHA256SUMS": "u", "SHA256SUMS.sig": "u"}
	}
	rels := []Release{
		{Tag: "os/1.2.0", Assets: assets("1.2.0")}, {Tag: "os/1.10.0", Assets: assets("1.10.0")}, {Tag: "1.11.0", Assets: assets("1.11.0")},
		{Tag: "os/1.3.0", Assets: map[string]string{"SHA256SUMS": "u", "SHA256SUMS.sig": "u"}}, {Tag: "fw/1.0.0"}, {Tag: "os/2.0.0-rc1", Assets: assets("2.0.0")},
		{Tag: "os/1.4.0", Assets: map[string]string{AssetNameOS("1.4.0", "x86_64"): "u"}},
	}
	got, skipped := CandidatesOS(rels, "x86_64")
	if len(got) != 2 || got[0].Tag != "os/1.10.0" || got[1].Tag != "os/1.2.0" {
		t.Fatalf("candidates %v, want os/1.10.0 then os/1.2.0 (semver order, only os/ tags)", got)
	}
	if skipped["os/1.3.0"] == "" || skipped["os/1.4.0"] == "" || len(skipped) != 2 {
		t.Fatalf("skipped %v", skipped)
	}
	if c, _ := Candidates(rels, "amd64"); len(c) != 0 {
		t.Fatal("container candidates must ignore os/ tags")
	}
}

func TestFetchOSVerifiesBeforeUse(t *testing.T) {
	trusted := newSigner(t)
	fx := newFixture(t, "1.2.3", trusted, trusted)
	slot := []byte(strings.Repeat("slot archive ", 3000))
	rel := fx.addOSRelease("os/3.4.5", trusted, slot)
	vf, err := fx.f.FetchOS(context.Background(), rel, "x86_64")
	if err != nil || vf.Version() != "3.4.5" || vf.SHA256() != sum(slot) || !strings.HasSuffix(vf.Path(), "amplipi-os-3.4.5-x86_64-slot.tar") {
		t.Fatal(err, vf)
	}
	// served bytes that do not match the signed sums: refused, deleted
	fx.files["/"+AssetNameOS("3.4.5", "x86_64")] = []byte("other bytes")
	fx.f.Dir = t.TempDir()
	if _, err := fx.f.FetchOS(context.Background(), rel, "x86_64"); err == nil || !strings.Contains(err.Error(), "does not match SHA256SUMS") {
		t.Fatalf("tampered archive: %v", err)
	}
	if len(fx.heldOrDownloaded()) != 0 {
		t.Fatalf("left files: %v", fx.heldOrDownloaded())
	}
}

func TestFetchOSUntrustedKeyIsHeldAsOSAndNeverVerified(t *testing.T) {
	trusted, attacker := newSigner(t), newSigner(t)
	fx := newFixture(t, "1.2.3", trusted, trusted)
	slot := []byte(strings.Repeat("slot archive ", 3000))
	rel := fx.addOSRelease("os/3.4.5", attacker, slot)
	_, err := fx.f.FetchOS(context.Background(), rel, "x86_64")
	var unv *UnverifiedError
	if !errors.As(err, &unv) || unv.Held.Kind != "os" || unv.Held.Version != "3.4.5" {
		t.Fatalf("want an unverified os hold, got %v", err)
	}
	held := ListHeld(fx.f.Dir)
	if len(held) != 1 || held[0].Kind != "os" {
		t.Fatalf("held %v", held)
	}
	right := sum(slot)[:8]
	if _, err := UserConfirmed(fx.f.Dir, "container", "3.4.5", right); err == nil {
		t.Fatal("an os hold must not confirm as a container")
	}
	if _, err := UserConfirmed(fx.f.Dir, "os", "3.4.5", "00000000"); err == nil {
		t.Fatal("wrong prefix accepted")
	}
	vf, err := UserConfirmed(fx.f.Dir, "os", "3.4.5", right)
	if err != nil || vf.Version() != "3.4.5" {
		t.Fatal(err)
	}
	// holding the OS archive leaves a held container alone and the reverse
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil {
		var u2 *UnverifiedError
		if errors.As(err, &u2) {
			t.Fatalf("the container image was signed by the trusted key: %v", err)
		}
	}
	if len(ListHeld(fx.f.Dir)) != 1 {
		t.Fatal("the held OS archive was replaced by a container fetch")
	}
}

func signWith(s signer, text string) ([]byte, error) { return sig.Sign(s.seed, []byte(text)) }
