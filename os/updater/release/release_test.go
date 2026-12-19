package release

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type signer struct{ seed, pub []byte }

func newSigner(t *testing.T) signer {
	t.Helper()
	seed, pub, err := sig.GenerateSeed()
	if err != nil {
		t.Fatal(err)
	}
	return signer{seed, pub}
}

func (s signer) pubText() string { return base64.StdEncoding.EncodeToString(s.pub) + "\n" }

// fixture is a release server with one release signed by `signer`.
type fixture struct {
	t       *testing.T
	srv     *httptest.Server
	files   map[string][]byte
	trust   Trust
	f       *Fetcher
	image   []byte
	rel     Release
	ranges  int
	imgHits int
	mu      sync.Mutex    // guards the counters
	delay   time.Duration // slows the image down, so concurrent fetches overlap
}

func newFixture(t *testing.T, tag string, signWith signer, trusted ...signer) *fixture {
	t.Helper()
	fx := &fixture{t: t, files: map[string][]byte{}, image: []byte(strings.Repeat("image bytes ", 5000))}
	fx.srv = httptest.NewServer(http.HandlerFunc(fx.serve))
	t.Cleanup(fx.srv.Close)
	root := t.TempDir()
	keys := filepath.Join(root, "keys")
	os.MkdirAll(keys, 0o755)
	for _, k := range trusted {
		os.WriteFile(filepath.Join(keys, "release-mldsa87-"+sig.KeyID(k.pub)+".pub"), []byte(k.pubText()), 0o644)
	}
	fx.trust = Trust{SquashDir: keys, EndorsedDir: filepath.Join(root, "endorsed")}
	fx.f = &Fetcher{HTTP: fx.srv.Client(), Dir: filepath.Join(root, "downloads"), Trust: fx.trust, Arch: "amd64", OSVersion: "1.0.0",
		FreeSpace: func(string) (uint64, error) { return 100 << 30, nil }}
	fx.addRelease(tag, signWith, "0.0.0")
	return fx
}

func (fx *fixture) serve(w http.ResponseWriter, r *http.Request) {
	b, ok := fx.files[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, ".oci.tar") {
		fx.mu.Lock()
		fx.imgHits++
		if r.Header.Get("Range") != "" {
			fx.ranges++
		}
		fx.mu.Unlock()
		time.Sleep(fx.delay)
	}
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(b)))
}

func (fx *fixture) addRelease(tag string, s signer, minOS string) {
	t := fx.t
	asset := AssetName(tag, "amd64")
	manifest, _ := json.Marshal(map[string]string{"version": tag, "min_os_version": minOS})
	fx.files["/"+asset] = fx.image
	fx.files["/"+ManifestName(tag)] = manifest
	sums := fmt.Sprintf("%s  %s\n%s  %s\n", sum(fx.image), asset, sum(manifest), ManifestName(tag))
	extra := ""
	for name, b := range fx.files {
		if strings.HasPrefix(name, "/release-mldsa87-") {
			extra += fmt.Sprintf("%s  %s\n", sum(b), name[1:])
		}
	}
	sums += extra
	sg, err := sig.Sign(s.seed, []byte(sums))
	if err != nil {
		t.Fatal(err)
	}
	fx.files["/SHA256SUMS"] = []byte(sums)
	fx.files["/SHA256SUMS.sig"] = sg
	fx.rel = Release{Tag: tag, URL: "https://example.test/rel/" + tag, Assets: map[string]string{}}
	for name := range fx.files {
		fx.rel.Assets[name[1:]] = fx.srv.URL + name
	}
}

func (fx *fixture) addEndorsement(newKey, endorser signer) {
	name := "release-mldsa87-" + sig.KeyID(newKey.pub) + ".pub"
	e, err := sig.EndorseKey(endorser.seed, newKey.pub)
	if err != nil {
		fx.t.Fatal(err)
	}
	fx.files["/"+name] = []byte(newKey.pubText())
	fx.files["/"+name+".sig"] = e
}

func (fx *fixture) heldOrDownloaded() []string {
	var l []string
	filepath.Walk(fx.f.Dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			l = append(l, strings.TrimPrefix(p, fx.f.Dir+"/"))
		}
		return nil
	})
	return l
}

func TestFetchVerified(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "1.2.3", k, k)
	vf, err := fx.f.Fetch(context.Background(), fx.rel)
	if err != nil {
		t.Fatal(err)
	}
	if vf.Version() != "1.2.3" || vf.SHA256() != sum(fx.image) {
		t.Fatalf("%+v", vf)
	}
	if b, _ := os.ReadFile(vf.Path()); string(b) != string(fx.image) {
		t.Fatal("content differs")
	}
	if got := fx.heldOrDownloaded(); len(got) != 1 {
		t.Fatalf("leftovers: %v", got)
	}
	// a second fetch (apply after a "download" check) reuses the verified file without downloading again
	hits := fx.imgHits
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil || fx.imgHits != hits {
		t.Fatalf("downloaded again: %v", err)
	}
	// ...but only if it still matches the signed sums
	os.WriteFile(vf.Path(), []byte("corrupted"), 0o644)
	if vf2, err := fx.f.Fetch(context.Background(), fx.rel); err != nil || fx.imgHits == hits {
		t.Fatalf("a corrupted cached file was reused or not repaired: %v %v", err, vf2.Path())
	}
}

func TestChecksumMismatchDeletesAndNeverVerifies(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "1.2.3", k, k)
	fx.files["/"+AssetName("1.2.3", "amd64")] = []byte("tampered image") // sums still name the original
	vf, err := fx.f.Fetch(context.Background(), fx.rel)
	if err == nil || vf.Path() != "" {
		t.Fatalf("accepted a tampered image: %v %+v", err, vf)
	}
	if got := fx.heldOrDownloaded(); len(got) != 0 {
		t.Fatalf("files left: %v", got)
	}
}

func TestUntrustedSignatureIsHeldNotVerified(t *testing.T) {
	trusted, attacker := newSigner(t), newSigner(t)
	fx := newFixture(t, "1.2.3", attacker, trusted)
	vf, err := fx.f.Fetch(context.Background(), fx.rel)
	var ue *UnverifiedError
	if !errors.As(err, &ue) || vf.Path() != "" {
		t.Fatalf("expected UnverifiedError, got %v %+v", err, vf)
	}
	if ue.Held.Version != "1.2.3" || ue.Held.SHA256 != sum(fx.image) || ue.Held.ReleaseURL == "" || len(ue.Held.KeysTried) != 1 || !strings.Contains(ue.Held.Sums, AssetName("1.2.3", "amd64")) {
		t.Fatalf("%+v", ue.Held)
	}
	if got := fx.heldOrDownloaded(); len(got) != 2 || !strings.HasPrefix(got[0], "unverified/") {
		t.Fatalf("only the unverified directory may hold it: %v", got)
	}
	// a second check does not download it again
	hits := fx.imgHits
	if _, err := fx.f.Fetch(context.Background(), fx.rel); !errors.As(err, &ue) || fx.imgHits != hits {
		t.Fatalf("downloaded again: %v", err)
	}
}

func TestUserConfirmed(t *testing.T) {
	trusted, attacker := newSigner(t), newSigner(t)
	fx := newFixture(t, "1.2.3", attacker, trusted)
	fx.f.Fetch(context.Background(), fx.rel)
	right := sum(fx.image)[:8]
	for _, bad := range []string{"", "00000000", right[:7], right + "0", "zzzzzzzz"} {
		if vf, err := UserConfirmed(fx.f.Dir, "container", "1.2.3", bad); err == nil || vf.Path() != "" {
			t.Errorf("prefix %q accepted", bad)
		}
	}
	if _, err := UserConfirmed(fx.f.Dir, "container", "9.9.9", right); err == nil {
		t.Error("wrong version accepted")
	}
	if _, err := UserConfirmed(fx.f.Dir, "os", "1.2.3", right); err == nil {
		t.Error("wrong kind accepted")
	}
	vf, err := UserConfirmed(fx.f.Dir, "container", "1.2.3", strings.ToUpper(right))
	if err != nil || vf.Path() == "" || vf.SHA256() != sum(fx.image) {
		t.Fatal(err, vf)
	}
	// the file changed on disk after it was held: the prefix is checked against the file, not the info
	os.WriteFile(vf.Path(), []byte("changed"), 0o644)
	if _, err := UserConfirmed(fx.f.Dir, "container", "1.2.3", right); err == nil {
		t.Fatal("changed file accepted")
	}
}

func TestUnsignedAndMismatchedImageIsNotHeld(t *testing.T) {
	trusted, attacker := newSigner(t), newSigner(t)
	fx := newFixture(t, "1.2.3", attacker, trusted)
	fx.files["/"+AssetName("1.2.3", "amd64")] = []byte("not what the sums say")
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err == nil {
		t.Fatal("no error")
	} else if _, ok := err.(*UnverifiedError); ok {
		t.Fatal("held an image that does not even match the unsigned sums")
	}
	if got := fx.heldOrDownloaded(); len(got) != 0 {
		t.Fatalf("files left: %v", got)
	}
}

func TestNeedsOS(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "2.0.0", k, k)
	fx.addRelease("2.0.0", k, "1.5.0")
	_, err := fx.f.Fetch(context.Background(), fx.rel)
	var ne *NeedsOSError
	if !errors.As(err, &ne) || ne.MinOS != "1.5.0" {
		t.Fatalf("%v", err)
	}
	if fx.imgHits != 0 || len(fx.heldOrDownloaded()) != 0 {
		t.Fatal("the image was downloaded although the OS is too old")
	}
	fx.f.OSVersion = "1.5.0"
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil {
		t.Fatal(err)
	}
}

func TestManifestMustBeSigned(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "1.2.3", k, k)
	fx.files["/"+ManifestName("1.2.3")] = []byte(`{"version":"1.2.3","min_os_version":"0.0.0"}`) // not what the sums list
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err == nil {
		t.Fatal("tampered manifest accepted")
	}
	delete(fx.rel.Assets, ManifestName("1.2.3"))
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err == nil {
		t.Fatal("missing manifest accepted")
	}
}

func TestKeyRotation(t *testing.T) {
	old, next := newSigner(t), newSigner(t)
	fx := newFixture(t, "1.2.3", next, old)
	fx.addEndorsement(next, old)
	fx.addRelease("1.2.3", next, "0.0.0") // re-sign with the new key, listing the endorsement files
	vf, err := fx.f.Fetch(context.Background(), fx.rel)
	if err != nil || vf.Path() == "" {
		t.Fatalf("rotation not accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fx.trust.EndorsedDir, sig.KeyID(next.pub)+".pub.sig")); err != nil {
		t.Fatal("endorsed key not saved", err)
	}
	// now the endorsed key verifies by itself, without the release carrying the endorsement
	delete(fx.files, "/release-mldsa87-"+sig.KeyID(next.pub)+".pub")
	delete(fx.files, "/release-mldsa87-"+sig.KeyID(next.pub)+".pub.sig")
	fx.addRelease("1.2.4", next, "0.0.0")
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil {
		t.Fatalf("saved endorsed key not used: %v", err)
	}
}

func TestKeyRotationRefused(t *testing.T) {
	trusted, stranger, next := newSigner(t), newSigner(t), newSigner(t)
	// the new key is endorsed by a key that no unit trusts
	fx := newFixture(t, "1.2.3", next, trusted)
	fx.addEndorsement(next, stranger)
	fx.addRelease("1.2.3", next, "0.0.0")
	var ue *UnverifiedError
	if _, err := fx.f.Fetch(context.Background(), fx.rel); !errors.As(err, &ue) {
		t.Fatalf("unendorsed key accepted: %v", err)
	}
	if _, err := os.Stat(fx.trust.EndorsedDir); err == nil {
		if m, _ := filepath.Glob(filepath.Join(fx.trust.EndorsedDir, "*")); len(m) != 0 {
			t.Fatalf("saved an unendorsed key: %v", m)
		}
	}
}

func TestEndorsementChainsAreCheckedAtEveryLoad(t *testing.T) {
	a, b, c := newSigner(t), newSigner(t), newSigner(t)
	root := t.TempDir()
	keys, end := filepath.Join(root, "keys"), filepath.Join(root, "end")
	os.MkdirAll(keys, 0o755)
	os.WriteFile(filepath.Join(keys, "a.pub"), []byte(a.pubText()), 0o644)
	tr := Trust{SquashDir: keys, EndorsedDir: end}
	save := func(n, by signer) {
		e, _ := sig.EndorseKey(by.seed, n.pub)
		if err := tr.Endorse([]byte(n.pubText()), e); err != nil {
			t.Fatal(err)
		}
	}
	save(b, a)
	save(c, b) // a -> b -> c
	if k, _ := tr.Keys(); len(k) != 3 {
		t.Fatalf("chain of 3 gives %d keys", len(k))
	}
	// a broken link: b's endorsement replaced by garbage; c depends on b and drops out too
	os.WriteFile(filepath.Join(end, sig.KeyID(b.pub)+".pub.sig"), []byte("garbage"), 0o644)
	if k, _ := tr.Keys(); len(k) != 1 {
		t.Fatalf("broken link still trusted: %d keys", len(k))
	}
	// an endorsed key does not outlive its root: with a removed from the OS image, nothing is trusted
	save(b, a)
	os.Remove(filepath.Join(keys, "a.pub"))
	os.WriteFile(filepath.Join(keys, "z.pub"), []byte(newSigner(t).pubText()), 0o644)
	if k, _ := tr.Keys(); len(k) != 1 {
		t.Fatalf("orphaned endorsed key trusted: %d keys", len(k))
	}
}

func TestResumeAndFreeSpace(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "1.2.3", k, k)
	asset := AssetName("1.2.3", "amd64")
	os.MkdirAll(fx.f.Dir, 0o755)
	os.WriteFile(filepath.Join(fx.f.Dir, asset+".part"), fx.image[:1000], 0o644)
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil || fx.ranges != 1 {
		t.Fatalf("resume: %v, range requests %d", err, fx.ranges)
	}
	os.RemoveAll(fx.f.Dir)
	fx.f.FreeSpace = func(string) (uint64, error) { return 100 << 20, nil } // below 2x + 512 MiB
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err == nil || !strings.Contains(err.Error(), "free space") {
		t.Fatalf("no space check: %v", err)
	}
	// a stale partial file longer than the real one restarts cleanly
	fx.f.FreeSpace = func(string) (uint64, error) { return 100 << 30, nil }
	os.MkdirAll(fx.f.Dir, 0o755)
	os.WriteFile(filepath.Join(fx.f.Dir, asset+".part"), append(append([]byte{}, fx.image...), "extra"...), 0o644)
	if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil {
		t.Fatalf("stale part: %v", err)
	}
}

func TestCandidatesAndVersions(t *testing.T) {
	mk := func(tag string, assets ...string) Release {
		r := Release{Tag: tag, Assets: map[string]string{}}
		for _, a := range assets {
			r.Assets[a] = "u"
		}
		return r
	}
	full := func(tag string) Release {
		return mk(tag, AssetName(tag, "amd64"), "SHA256SUMS", "SHA256SUMS.sig")
	}
	got, skipped := Candidates([]Release{full("1.2.0"), full("1.10.0"), mk("1.3.0", "SHA256SUMS"), mk("os/2.0.0"), full("v1.4.0"), mk("1.5.0", AssetName("1.5.0", "amd64"))}, "amd64")
	if len(got) != 2 || got[0].Tag != "1.10.0" || got[1].Tag != "1.2.0" || len(skipped) != 2 {
		t.Fatalf("%v %v", got, skipped)
	}
	if CompareVersions("1.2.3", "1.10.0") >= 0 || CompareVersions("2.0", "2.0.0") != 0 || CompareVersions("dev", "0.0.0") != 0 || CompareVersions("0.0.1-dev", "0.0.0") <= 0 {
		t.Fatal("version comparison")
	}
}

func TestSources(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "amplipi-updater/") || r.URL.Query().Get("per_page") != "50" {
			http.Error(w, "bad", 400)
		}
		fmt.Fprint(w, `[{"tag_name":"1.0.0","html_url":"h","assets":[{"name":"a","browser_download_url":"u"}]},{"tag_name":"1.1.0","draft":true},{"tag_name":"1.2.0","prerelease":true}]`)
	})
	mux.HandleFunc("/limited/repos/o/r/releases", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "slow down", 429) })
	mux.HandleFunc("/idx/index.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"tag":"3.0.0","assets":{"x":"http://y"}}]`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	src, _ := NewSource(state.Source{Type: "github", Repo: "o/r"}, "1", srv.Client(), srv.URL)
	rels, err := src.List(context.Background())
	if err != nil || len(rels) != 1 || rels[0].Tag != "1.0.0" || rels[0].Assets["a"] != "u" {
		t.Fatalf("%v %v", rels, err)
	}
	src, _ = NewSource(state.Source{Type: "github", Repo: "o/r"}, "1", srv.Client(), srv.URL+"/limited")
	if _, err := src.List(context.Background()); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("%v", err)
	}
	src, _ = NewSource(state.Source{Type: "index", URL: srv.URL + "/idx/"}, "1", srv.Client(), "")
	if rels, err := src.List(context.Background()); err != nil || len(rels) != 1 || rels[0].Tag != "3.0.0" {
		t.Fatalf("%v %v", rels, err)
	}
}

// two fetches of one release (the check loop and an API call) must not write the same download at once
func TestConcurrentFetchesDownloadOnce(t *testing.T) {
	k := newSigner(t)
	fx := newFixture(t, "1.2.3", k, k)
	fx.delay = 300 * time.Millisecond
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := fx.f.Fetch(context.Background(), fx.rel); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.imgHits != 1 {
		t.Fatalf("the image was requested %d times", fx.imgHits)
	}
}
