package container

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/studcavity/AmpliPi/os/updater/release"
)

type entry struct {
	h    tar.Header
	body string
}

func meta(version, arch string) entry {
	b, _ := json.Marshal(map[string]string{"os": "amplipi", "version": version, "architecture": arch, "variant": "production"})
	return entry{h: tar.Header{Name: "metadata.json", Typeflag: tar.TypeReg, Mode: 0o644}, body: string(b)}
}

func file(name, body string, mode int64) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, ModTime: time.Unix(1_700_000_000, 0)}, body: body}
}
func dir(name string, mode int64) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: mode, ModTime: time.Unix(1_700_000_000, 0)}}
}
func link(name, target string) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target, Mode: 0o777}}
}
func hard(name, target string) entry {
	return entry{h: tar.Header{Name: name, Typeflag: tar.TypeLink, Linkname: target, Mode: 0o644}}
}

func makeTarXZ(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	xw, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(xw)
	for _, e := range entries {
		h := e.h
		h.Size = int64(len(e.body))
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	xw.Close()
	return buf.Bytes()
}

// verified makes a release.VerifiedFile the only way the package allows from outside: the user-confirmed path with a held file.
func verified(t *testing.T, downloads, version string, image []byte) release.VerifiedFile {
	t.Helper()
	d := filepath.Join(downloads, "unverified")
	os.MkdirAll(d, 0o755)
	h := sha256.Sum256(image)
	sum := hex.EncodeToString(h[:])
	info, _ := json.Marshal(release.Held{Kind: "container", Version: version, SHA256: sum})
	os.WriteFile(filepath.Join(d, "container.json"), info, 0o644)
	os.WriteFile(filepath.Join(d, "container.tar.xz"), image, 0o644)
	vf, err := release.UserConfirmed(downloads, "container", version, sum[:8])
	if err != nil {
		t.Fatal(err)
	}
	return vf
}

func goodImage(t *testing.T, version, arch string) []byte {
	return makeTarXZ(t, meta(version, arch), dir("rootfs", 0o755), dir("rootfs/etc", 0o755), file("rootfs/etc/hostname", "amplipi\n", 0o644),
		dir("rootfs/etc/amplipi", 0o755), file("rootfs/etc/shadow", "root:*:19000:0:99999:7:::\npi:!:19000:0:99999:7:::\n", 0o640),
		file("rootfs/etc/version", version, 0o644))
}

// fakeLXC is an LXC that records calls and holds instance states.
type fakeLXC struct {
	mu       sync.Mutex
	calls    []string
	states   map[string]string
	ips      map[string]string
	startErr map[string]error
	onStart  func(instance string)
}

func newFakeLXC() *fakeLXC {
	return &fakeLXC{states: map[string]string{}, ips: map[string]string{}, startErr: map[string]error{}}
}

func (f *fakeLXC) rec(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeLXC) Start(_ context.Context, i string) error {
	f.rec("start " + i)
	f.mu.Lock()
	err := f.startErr[i]
	if err == nil {
		f.states[i] = "RUNNING"
		f.ips[i] = "10.0.0.50"
	}
	cb := f.onStart
	f.mu.Unlock()
	if cb != nil {
		cb(i)
	}
	return err
}
func (f *fakeLXC) Stop(_ context.Context, i string, _ time.Duration) error {
	f.rec("stop " + i)
	f.mu.Lock()
	f.states[i] = "STOPPED"
	f.mu.Unlock()
	return nil
}
func (f *fakeLXC) State(_ context.Context, i string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.states[i]; ok {
		return s, nil
	}
	return "STOPPED", nil
}
func (f *fakeLXC) IP(_ context.Context, i string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.states[i] != "RUNNING" {
		return "", nil
	}
	return f.ips[i], nil
}
func (f *fakeLXC) log() string { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.calls, "\n") }

// fakeClock advances only through Sleep.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.now = c.now.Add(d)
	return nil
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var _ = fmt.Sprint
