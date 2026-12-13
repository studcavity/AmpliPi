package osupdate

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
)

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// ---- a disk image file with the DONE layout (what partition.sh leaves), written byte by byte so no tool is needed ----

const diskSectors = 8388608 // 4 GiB, sparse

func mbrEntry(b []byte, typ byte, start, size uint32) {
	b[4] = typ
	binary.LittleEndian.PutUint32(b[8:], start)
	binary.LittleEndian.PutUint32(b[12:], size)
}

func uuidBytes(s string) []byte { // canonical text to the mixed-endian on-disk form
	h := strings.ReplaceAll(s, "-", "")
	b, _ := hex.DecodeString(h)
	out := make([]byte, 16)
	for i, j := range []int{3, 2, 1, 0, 5, 4, 7, 6} {
		out[i] = b[j]
	}
	copy(out[8:], b[8:])
	return out
}

// newDisk writes the table and the two filesystem signatures the layout check reads; p2 and p3 get a marker so a test can see
// which one an install wrote.
func newDisk(t *testing.T, arch string, mutate func(parts *[]PartInfo, p1Label, p4Label *string)) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "disk.img")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(diskSectors * sector)
	t1, t2 := guidESP, guidLinux
	if arch == "arm64" {
		t1, t2 = "0c", "83"
	}
	parts := []PartInfo{{1, p1Start, p1Size, t1}, {2, p2Start, p2Size, t2}, {3, p3Start, p3Size, t2}, {4, p4Start, diskSectors - p4Start, t2}}
	p1l, p4l := "AMPLIPIBOOT", "amplipi-data"
	if mutate != nil {
		mutate(&parts, &p1l, &p4l)
	}
	mbr := make([]byte, sector)
	mbr[510], mbr[511] = 0x55, 0xaa
	if arch == "arm64" {
		for i, p := range parts {
			typ := byte(0x83)
			if p.Type == "0c" {
				typ = 0x0c
			}
			mbrEntry(mbr[446+16*i:], typ, uint32(p.Start), uint32(p.Size))
		}
		f.WriteAt(mbr, 0)
	} else {
		mbrEntry(mbr[446:], 0xee, 1, diskSectors-1)
		f.WriteAt(mbr, 0)
		hdr := make([]byte, sector)
		copy(hdr, "EFI PART")
		binary.LittleEndian.PutUint64(hdr[72:], 2)
		binary.LittleEndian.PutUint32(hdr[80:], 128)
		binary.LittleEndian.PutUint32(hdr[84:], 128)
		f.WriteAt(hdr, sector)
		ents := make([]byte, 128*128)
		for i, p := range parts {
			e := ents[i*128:]
			copy(e, uuidBytes(p.Type))
			binary.LittleEndian.PutUint64(e[32:], uint64(p.Start))
			binary.LittleEndian.PutUint64(e[40:], uint64(p.Start+p.Size-1))
		}
		f.WriteAt(ents, 2*sector)
	}
	boot := make([]byte, 128)
	boot[66] = 0x29
	copy(boot[71:82], fmt.Sprintf("%-11s", p1l))
	f.WriteAt(boot, p1Start*sector)
	sb := make([]byte, 1024)
	binary.LittleEndian.PutUint16(sb[56:], 0xef53)
	copy(sb[120:], p4l)
	f.WriteAt(sb, p4Start*sector+1024)
	f.WriteAt([]byte("OLD-SLOT-A-ROOT"), p2Start*sector)
	f.WriteAt([]byte("OLD-SLOT-B-ROOT-THAT-IS-LONGER-THAN-THE-NEW-ONE"), p3Start*sector)
	return path
}

func partBytes(t *testing.T, disk string, start, size int64) []byte {
	t.Helper()
	f, _ := os.Open(disk)
	defer f.Close()
	b := make([]byte, size)
	f.ReadAt(b, start*sector)
	return b
}

// ---- slot archives ----

type archiveOpts struct {
	arch      string
	version   string
	root      []byte
	badSum    string // a path whose manifest line is wrong
	extra     func(tw *tar.Writer)
	noDiskID  bool
	builderID string // the disk id the builder had (it must never reach the disk)
}

func buildArchive(t *testing.T, o archiveOpts) string {
	t.Helper()
	if o.root == nil {
		o.root = []byte(strings.Repeat("new squashfs ", 100000)) // 1.3 MB
	}
	files := map[string][]byte{"rootfs.squashfs": o.root, "VERSION": []byte(o.version + "\n")}
	if o.arch == "x86_64" {
		files["boot/amplipi-a.efi"] = []byte("EFI-A " + o.version)
		files["boot/amplipi-b.efi"] = []byte("EFI-B " + o.version)
	} else {
		cmd := "console=tty1 amplipi.slot=%s amplipi.diskid=@DISKID@ quiet\n"
		if o.noDiskID {
			cmd = "console=tty1 amplipi.slot=%s quiet\n"
		}
		files["boot/kernel8.img"] = []byte("KERNEL " + o.version)
		files["boot/initramfs"] = []byte("INITRAMFS " + o.version)
		files["boot/config-hw.txt"] = []byte("dtparam=i2c_arm=on\n[all]\narm_64bit=1\n")
		files["boot/overlays/hifiberry-dac.dtbo"] = []byte("DTBO")
		files["boot/cmdline-a.txt"] = []byte(fmt.Sprintf(cmd, "a"))
		files["boot/cmdline-b.txt"] = []byte(fmt.Sprintf(cmd, "b"))
	}
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var manifest strings.Builder
	for _, n := range names {
		s := sha(files[n])
		if n == o.badSum {
			s = sha([]byte("something else"))
		}
		fmt.Fprintf(&manifest, "%s  %s\n", s, n)
	}
	path := filepath.Join(t.TempDir(), "slot.tar")
	f, _ := os.Create(path)
	defer f.Close()
	tw := tar.NewWriter(f)
	add := func(name string, b []byte) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), Typeflag: tar.TypeReg})
		tw.Write(b)
	}
	tw.WriteHeader(&tar.Header{Name: "boot/", Mode: 0o755, Typeflag: tar.TypeDir})
	if o.arch == "arm64" {
		tw.WriteHeader(&tar.Header{Name: "boot/overlays/", Mode: 0o755, Typeflag: tar.TypeDir})
	}
	for _, n := range names { // like os/assemble: boot/ first, then rootfs.squashfs, VERSION, and MANIFEST.sha256 last
		if strings.HasPrefix(n, "boot/") {
			add(n, files[n])
		}
	}
	add("rootfs.squashfs", o.root)
	add("VERSION", files["VERSION"])
	if o.extra != nil {
		o.extra(tw)
	}
	add("MANIFEST.sha256", []byte(manifest.String()))
	tw.Close()
	return path
}

// verified makes a release.VerifiedFile for an archive through the one door tests have: a held download confirmed by hash prefix.
func verified(t *testing.T, archive, version string) release.VerifiedFile {
	t.Helper()
	dl := t.TempDir()
	dir := filepath.Join(dl, "unverified")
	os.MkdirAll(dir, 0o755)
	b, _ := os.ReadFile(archive)
	os.WriteFile(filepath.Join(dir, "os-slot.tar"), b, 0o644)
	info, _ := json.Marshal(release.Held{Kind: "os", Version: version, SHA256: sha(b)})
	os.WriteFile(filepath.Join(dir, "os.json"), info, 0o644)
	vf, err := release.UserConfirmed(dl, "os", version, sha(b)[:8])
	if err != nil {
		t.Fatal(err)
	}
	return vf
}

// ---- a mounted partition 1 ----

// p1 makes the tree of a mounted partition 1 as os/assemble builds it, with slot_a committed.
func p1(t *testing.T, arch string) string {
	t.Helper()
	d := t.TempDir()
	put := func(name, content string) {
		os.MkdirAll(filepath.Dir(filepath.Join(d, name)), 0o755)
		os.WriteFile(filepath.Join(d, name), []byte(content), 0o644)
	}
	put("amplipi/committed", "a\n")
	if arch == "x86_64" {
		put("slot_a/amplipi.efi", "EFI-A 1.0.0")
		put("EFI/BOOT/BOOTX64.EFI", "EFI-A 1.0.0")
	} else {
		put("bootcode.bin", "BOOTCODE")
		put("slot_a/kernel8.img", "KERNEL 1.0.0")
		put("slot_a/cmdline.txt", "amplipi.slot=a amplipi.diskid=0x1234abcd\n")
		put("slot_a/config-hw.txt", "dtparam=i2c_arm=on\n[all]\narm_64bit=1\n")
		put("config.txt", "dtparam=i2c_arm=on\n[all]\narm_64bit=1\n[all]\nos_prefix=slot_a/\n[tryboot]\nos_prefix=slot_b/\n")
	}
	return d
}

// snapshot is every file under dir (path to content hash), for "this was not touched" checks.
func snapshot(t *testing.T, dir string, skip ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		rel, _ := filepath.Rel(dir, p)
		for _, s := range skip {
			if rel == s || strings.HasPrefix(rel, s+"/") {
				return nil
			}
		}
		if err == nil && !info.IsDir() {
			b, _ := os.ReadFile(p)
			out[rel] = sha(b)
		}
		return nil
	})
	return out
}

type fakeMnt struct {
	dir    string
	mounts []string // "ro" or "rw", in order
	mu     sync.Mutex
	err    error
}

func (m *fakeMnt) Mount(_ context.Context, dev string, rw bool) (string, func() error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return "", nil, m.err
	}
	mode := "ro"
	if rw {
		mode = "rw"
	}
	m.mounts = append(m.mounts, mode)
	return m.dir, func() error { return nil }, nil
}

// fakeClock advances only when slept on.
type fakeClock struct {
	now   time.Time
	slept time.Duration
}

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.now, c.slept = c.now.Add(d), c.slept+d
	return nil
}

var _ run.Runner = (*run.Fake)(nil)
