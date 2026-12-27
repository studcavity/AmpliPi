package release

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// VerifiedFile is an image that a trusted key vouched for (or the user confirmed by hash prefix). Only this package can make
// one, so an installer that takes this type cannot be handed an unverified file.
type VerifiedFile struct {
	path    string
	version string
	sha256  string
}

// Path of the file; empty for the zero value, which installers must refuse.
func (v VerifiedFile) Path() string { return v.path }

// Version of the image.
func (v VerifiedFile) Version() string { return v.version }

// SHA256 of the file, hex.
func (v VerifiedFile) SHA256() string { return v.sha256 }

// Release errors the caller reports in the status.
type NeedsOSError struct{ Version, MinOS string }

func (e *NeedsOSError) Error() string { return "needs_os: " + e.MinOS }

// UnverifiedError says the image was downloaded but no trusted key verified it; it is held for manual confirmation.
type UnverifiedError struct{ Held Held }

func (e *UnverifiedError) Error() string {
	return "unverified_available: " + e.Held.Version
}

// Held describes a download that no trusted key verified (GET /api/unverified).
type Held struct {
	Kind       string   `json:"kind"`
	Version    string   `json:"version"`
	SHA256     string   `json:"sha256"`
	Sums       string   `json:"sha256sums"`
	Signature  string   `json:"signature_b64"`
	SignerKey  string   `json:"signer_key_id"` // the trusted key that verified it: always empty here, kept for the page
	KeysTried  []string `json:"keys_tried"`
	ReleaseURL string   `json:"release_url"`
	Asset      string   `json:"asset"`
}

// Fetcher downloads and verifies releases.
type Fetcher struct {
	HTTP      *http.Client
	Dir       string // downloads directory
	Trust     Trust
	Arch      string
	OSVersion string
	// FreeSpace returns the free bytes of the data partition.
	FreeSpace func(dir string) (uint64, error)

	// mu makes fetches one at a time: the check loop and an API call must not write the same .part file or replace a verified
	// download that an install is about to open.
	mu sync.Mutex
}

const (
	maxSmall    = 4 << 20
	spaceMargin = 512 << 20
)

// heldNames are the file names of a held download of a kind: the image and its info.
func heldNames(kind string) (image, info string) {
	if kind == "os" {
		return "os-slot.tar", "os.json"
	}
	return "container.oci.tar", "container.json"
}

func (f *Fetcher) get(ctx context.Context, url string, start int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "amplipi-updater")
	if start > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
	}
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		resp.Body.Close()
		return nil, errStaleRange
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

var errStaleRange = errors.New("stale partial download")

func (f *Fetcher) small(ctx context.Context, url string) ([]byte, error) {
	resp, err := f.get(ctx, url, 0)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSmall+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSmall {
		return nil, fmt.Errorf("%s is larger than %d bytes", url, maxSmall)
	}
	return b, nil
}

// download writes url to <dir>/<name>.part, resuming a partial file, and returns the path of the complete .part file.
func (f *Fetcher) download(ctx context.Context, url, name string) (string, error) {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return "", err
	}
	part := filepath.Join(f.Dir, name+".part")
	var have int64
	if fi, err := os.Stat(part); err == nil {
		have = fi.Size()
	}
	resp, err := f.get(ctx, url, have)
	if errors.Is(err, errStaleRange) {
		os.Remove(part)
		have = 0
		resp, err = f.get(ctx, url, 0)
	}
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE
	if resp.StatusCode == http.StatusPartialContent {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC // the server ignored the range: start again
		have = 0
	}
	if resp.ContentLength >= 0 {
		free, err := f.FreeSpace(f.Dir)
		if err != nil {
			return "", err
		}
		total := uint64(have) + uint64(resp.ContentLength)
		if free < 2*total+spaceMargin {
			return "", fmt.Errorf("not enough free space on the data partition: %d bytes free, need %d", free, 2*total+spaceMargin)
		}
	}
	out, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		out.Close()
		return "", err // the .part file stays so the next try resumes
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return "", err
	}
	return part, out.Close()
}

var sumLineRe = regexp.MustCompile(`^([0-9a-f]{64}) [ *](\S+)$`)

// ParseSums reads sha256sum output into name to hex digest.
func ParseSums(text string) map[string]string {
	m := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		if g := sumLineRe.FindStringSubmatch(sc.Text()); g != nil {
			m[g[2]] = g[1]
		}
	}
	return m
}

func fileSHA256(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// verifySums checks sums against the signature with the trust set, trying a key rotation from the release's own assets.
func (f *Fetcher) verifySums(ctx context.Context, rel Release, sums, sigBytes []byte) (tried []string, err error) {
	keys, ids := f.Trust.Keys()
	tried = ids
	if err = sig.Verify(keys, sums, sigBytes); err == nil {
		return tried, nil
	}
	rotated := false
	for name, url := range rel.Assets {
		if !rotationPubRe.MatchString(name) || rel.Assets[name+".sig"] == "" {
			continue
		}
		pub, err1 := f.small(ctx, url)
		endorsement, err2 := f.small(ctx, rel.Assets[name+".sig"])
		if err1 != nil || err2 != nil {
			continue
		}
		if err := f.Trust.Endorse(pub, endorsement); err != nil {
			log.Printf("release: %s is not endorsed by a trusted key: %v", name, err)
			continue
		}
		rotated = true
		log.Printf("release: accepted the new release key %s, endorsed by a trusted key", name)
	}
	if rotated {
		keys, tried = f.Trust.Keys()
		if err = sig.Verify(keys, sums, sigBytes); err == nil {
			return tried, nil
		}
	}
	return tried, err
}

var rotationPubRe = regexp.MustCompile(`^release-mldsa87-[0-9a-f]{8}\.pub$`)

// Fetch downloads and verifies one container release. Possible outcomes: a VerifiedFile; *NeedsOSError (nothing downloaded);
// *UnverifiedError (the image is held apart); or another error (a failed check deletes the files).
func (f *Fetcher) Fetch(ctx context.Context, rel Release) (VerifiedFile, error) {
	return f.fetch(ctx, rel, "container", rel.Tag, AssetName(rel.Tag, f.Arch), func(lines map[string]string) error { return f.checkManifest(ctx, rel, lines) })
}

// FetchOS downloads and verifies one OS slot archive (tag os/<version>, asset amplipi-os-<version>-<osarch>-slot.tar, osarch
// x86_64 or arm64) by the same rules as a container image. The VerifiedFile's version has no "os/" prefix.
func (f *Fetcher) FetchOS(ctx context.Context, rel Release, osarch string) (VerifiedFile, error) {
	v := OSVersion(rel.Tag)
	return f.fetch(ctx, rel, "os", v, AssetNameOS(v, osarch), nil)
}

func (f *Fetcher) fetch(ctx context.Context, rel Release, kind, version, asset string, precheck func(lines map[string]string) error) (VerifiedFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sums, err := f.small(ctx, rel.Assets["SHA256SUMS"])
	if err != nil {
		return VerifiedFile{}, err
	}
	sigBytes, err := f.small(ctx, rel.Assets["SHA256SUMS.sig"])
	if err != nil {
		return VerifiedFile{}, err
	}
	tried, verr := f.verifySums(ctx, rel, sums, sigBytes)
	lines := ParseSums(string(sums))
	want := lines[asset]
	if want == "" {
		return VerifiedFile{}, fmt.Errorf("SHA256SUMS has no line for %s", asset)
	}
	if verr != nil {
		return VerifiedFile{}, f.hold(ctx, rel, kind, version, asset, want, sums, sigBytes, tried, verr)
	}
	// compatibility first: the manifest is verified through SHA256SUMS like any asset, before the large download
	if precheck != nil {
		if err := precheck(lines); err != nil {
			return VerifiedFile{}, err
		}
	}
	final := filepath.Join(f.Dir, asset)
	if got, err := fileSHA256(final); err == nil && got == want { // downloaded by an earlier check ("download" mode)
		return VerifiedFile{path: final, version: version, sha256: got}, nil
	}
	part, err := f.download(ctx, rel.Assets[asset], asset)
	if err != nil {
		return VerifiedFile{}, err
	}
	got, err := fileSHA256(part)
	if err != nil {
		return VerifiedFile{}, err
	}
	if got != want {
		os.Remove(part)
		return VerifiedFile{}, fmt.Errorf("%s does not match SHA256SUMS (got %s)", asset, got)
	}
	if err := os.Rename(part, final); err != nil {
		return VerifiedFile{}, err
	}
	return VerifiedFile{path: final, version: version, sha256: got}, nil
}

func (f *Fetcher) checkManifest(ctx context.Context, rel Release, lines map[string]string) error {
	name := ManifestName(rel.Tag)
	url := rel.Assets[name]
	if url == "" || lines[name] == "" {
		return fmt.Errorf("release %s has no signed %s", rel.Tag, name)
	}
	body, err := f.small(ctx, url)
	if err != nil {
		return err
	}
	if h := sha256.Sum256(body); hex.EncodeToString(h[:]) != lines[name] {
		return fmt.Errorf("%s does not match SHA256SUMS", name)
	}
	var m struct {
		Version string `json:"version"`
		MinOS   string `json:"min_os_version"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if m.Version != rel.Tag {
		return fmt.Errorf("%s names version %q, not %s", name, m.Version, rel.Tag)
	}
	if m.MinOS != "" && CompareVersions(f.OSVersion, m.MinOS) < 0 {
		return &NeedsOSError{Version: rel.Tag, MinOS: m.MinOS}
	}
	return nil
}

// hold downloads an image that no trusted key verified into downloads/unverified/ (replacing the older one) if it at least
// matches the unsigned SHA256SUMS, and returns an *UnverifiedError. Nothing automatic ever uses it.
func (f *Fetcher) hold(ctx context.Context, rel Release, kind, version, asset, want string, sums, sigBytes []byte, tried []string, verr error) error {
	log.Printf("release: %s: signature of SHA256SUMS not verified (%v); holding the image for manual confirmation", rel.Tag, verr)
	imageName, infoName := heldNames(kind)
	for _, h := range ListHeld(f.Dir) {
		if h.Kind == kind && h.Version == version && h.SHA256 == want {
			return &UnverifiedError{Held: h} // already held: do not download it again at every check
		}
	}
	part, err := f.download(ctx, rel.Assets[asset], asset)
	if err != nil {
		return err
	}
	got, err := fileSHA256(part)
	if err != nil {
		return err
	}
	if got != want {
		os.Remove(part)
		return fmt.Errorf("%s does not match SHA256SUMS (got %s) and the signature is not trusted either", asset, got)
	}
	dir := filepath.Join(f.Dir, "unverified")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	h := Held{Kind: kind, Version: version, SHA256: got, Sums: string(sums), Signature: base64.StdEncoding.EncodeToString(sigBytes),
		KeysTried: tried, ReleaseURL: rel.URL, Asset: asset}
	info, _ := json.MarshalIndent(h, "", "  ")
	os.Remove(filepath.Join(dir, infoName))
	if err := os.Rename(part, filepath.Join(dir, imageName)); err != nil {
		return err
	}
	if err := state.WriteFileAtomic(filepath.Join(dir, infoName), info, 0o644); err != nil {
		return err
	}
	return &UnverifiedError{Held: h}
}

// ListHeld returns the held unverified downloads (at most one per kind: container, os).
func ListHeld(downloads string) []Held {
	var out []Held
	for _, kind := range []string{"container", "os"} {
		if h, ok := heldOf(downloads, kind); ok {
			out = append(out, h)
		}
	}
	return out
}

func heldOf(downloads, kind string) (Held, bool) {
	dir := filepath.Join(downloads, "unverified")
	imageName, infoName := heldNames(kind)
	b, err := os.ReadFile(filepath.Join(dir, infoName))
	if err != nil {
		return Held{}, false
	}
	var h Held
	if json.Unmarshal(b, &h) != nil || h.Kind != kind {
		return Held{}, false
	}
	if _, err := os.Stat(filepath.Join(dir, imageName)); err != nil {
		return Held{}, false
	}
	return h, true
}

// ErrPrefix is returned when the typed hash prefix does not match.
var ErrPrefix = errors.New("the hash prefix does not match the first 8 hex digits of the held file's SHA-256")

// UserConfirmed is the only other way to make a VerifiedFile: the user typed the first 8 hex digits of the file's SHA-256 after
// checking it out of band. It is called from the POST /api/unverified/apply handler alone (a test checks that).
func UserConfirmed(downloads, kind, version, sha256Prefix string) (VerifiedFile, error) {
	held, ok := heldOf(downloads, kind)
	if (kind != "container" && kind != "os") || !ok || held.Version != version {
		return VerifiedFile{}, fmt.Errorf("no held %s download of version %q", kind, version)
	}
	imageName, _ := heldNames(kind)
	path := filepath.Join(downloads, "unverified", imageName)
	got, err := fileSHA256(path) // hashed again, not trusted from the info file
	if err != nil {
		return VerifiedFile{}, err
	}
	if len(sha256Prefix) != 8 || !strings.EqualFold(sha256Prefix, got[:8]) {
		return VerifiedFile{}, ErrPrefix
	}
	return VerifiedFile{path: path, version: version, sha256: got}, nil
}

// Remove deletes a downloaded file once it is imported.
func (v VerifiedFile) Remove() { os.Remove(v.path) }
