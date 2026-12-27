package osupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// ErrRefused marks an install that was refused before anything was written (the API answers 409).
var ErrRefused = errors.New("refused")

func refuse(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, a...))
}

// Mounter mounts partition 1 (the only filesystem the installer touches) and returns where; unmount flushes and unmounts.
type Mounter interface {
	Mount(ctx context.Context, dev string, rw bool) (dir string, unmount func() error, err error)
}

// ExecMounter mounts with busybox mount.
type ExecMounter struct {
	R   run.Runner
	Dir string // mount point, /run/amplipi-boot
}

// Mount implements Mounter.
func (m ExecMounter) Mount(ctx context.Context, dev string, rw bool) (string, func() error, error) {
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return "", nil, err
	}
	mode := "ro"
	if rw {
		mode = "rw,flush"
	}
	if _, err := m.R.Run(ctx, 60*time.Second, nil, "mount", "-t", "vfat", "-o", mode+",noatime", dev, m.Dir); err != nil {
		return "", nil, err
	}
	return m.Dir, func() error {
		_, err := m.R.Run(context.Background(), 60*time.Second, nil, "umount", m.Dir)
		return err
	}, nil
}

// Target is the disk the installer writes: *Disk on a unit and in image-file tests.
type Target interface {
	CheckLayout() ([]PartInfo, error)
	Open(parts []PartInfo, n int) (*Part, error)
	Node(n int) string
}

// Installer writes a verified slot archive into the inactive slot. It writes that slot's partition and its directory on
// partition 1 and nothing else: not the committed slot, not config.txt, not BootOrder, not amplipi/committed.
type Installer struct {
	Boot       Boot
	Arch       string // x86_64 or arm64
	Cmdline    string // contents of /proc/cmdline
	BootStatus string // /run/amplipi/boot-status
	OSVersion  string // the running OS version
	Disk       Target
	Mnt        Mounter
	R          run.Runner
}

// Result is what an install wrote.
type Result struct {
	Slot, Version, Manifest string
}

// Install checks, then writes. The order is the spec's: refuse, layout, root filesystem (read back against MANIFEST.sha256), boot
// files (every file checked against MANIFEST.sha256), swap the slot directory in. Nothing is armed here.
func (in *Installer) Install(ctx context.Context, vf release.VerifiedFile) (*Result, error) {
	if vf.Path() == "" {
		return nil, errors.New("no verified slot archive") // the zero VerifiedFile
	}
	if in.Boot.Trial() {
		return nil, refuse("a trial of slot %s is in progress (committed slot is %s)", in.Boot.Slot, in.Boot.Committed)
	}
	if b, _ := os.ReadFile(in.BootStatus); strings.TrimSpace(string(b)) != "OK" {
		return nil, refuse("boot-status is %q, not OK", strings.TrimSpace(string(b)))
	}
	a, err := Scan(vf.Path())
	if err != nil {
		return nil, err
	}
	if a.Version != vf.Version() {
		return nil, refuse("the archive's VERSION %q is not the release %q", a.Version, vf.Version())
	}
	if a.Version == in.OSVersion {
		return nil, refuse("the archive's version %s is the one running", a.Version)
	}
	slot := Other(in.Boot.Slot)
	if slot == in.Boot.Committed {
		return nil, errors.New("internal error: the inactive slot is the committed one")
	}
	diskid := ""
	if in.Arch == "arm64" {
		if diskid, err = DiskID(in.Cmdline); err != nil {
			return nil, refuse("%v", err)
		}
	}
	parts, err := in.Disk.CheckLayout()
	if err != nil {
		return nil, refuse("the disk is not the expected layout: %v", err)
	}
	if node := in.Disk.Node(1); node != "" { // a disk image file in tests has no node to check
		if _, err := in.R.Run(ctx, 5*time.Minute, nil, "fsck.vfat", "-n", node); err != nil {
			return nil, refuse("partition 1 does not pass fsck.vfat -n: %v", err)
		}
	}
	rootPart := 2
	if slot == "b" {
		rootPart = 3
	}
	if a.Size[rootName] > in.partSize(parts, rootPart) {
		return nil, refuse("%s (%d bytes) does not fit partition %d", rootName, a.Size[rootName], rootPart)
	}
	if err := in.writeRoot(vf.Path(), a, parts, rootPart); err != nil {
		return nil, fmt.Errorf("write the root filesystem: %w", err)
	}
	if err := in.writeBoot(ctx, vf.Path(), a, slot, diskid); err != nil {
		return nil, fmt.Errorf("write the boot files: %w", err)
	}
	return &Result{Slot: slot, Version: a.Version, Manifest: a.Manifest}, nil
}

func (in *Installer) partSize(parts []PartInfo, n int) int64 {
	for _, p := range parts {
		if p.N == n {
			return p.Size * sector
		}
	}
	return 0
}

// writeRoot copies rootfs.squashfs into the partition, syncs, and reads back exactly what was written to compare its SHA-256 with
// MANIFEST.sha256.
func (in *Installer) writeRoot(archive string, a *Archive, parts []PartInfo, n int) error {
	part, err := in.Disk.Open(parts, n)
	if err != nil {
		return err
	}
	defer part.Close()
	var written int64
	err = Walk(archive, func(name string, size int64, r io.Reader) error {
		if name != rootName {
			return nil
		}
		w, err := io.Copy(io.NewOffsetWriter(part, 0), r)
		written = w
		return err
	})
	if err != nil {
		return err
	}
	if written != a.Size[rootName] {
		return fmt.Errorf("wrote %d bytes, the archive's member has %d", written, a.Size[rootName])
	}
	if err := part.Sync(); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(part, 0, written)); err != nil {
		return fmt.Errorf("read back: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != a.Sums[rootName] {
		return fmt.Errorf("the written %s has SHA-256 %s, MANIFEST.sha256 says %s", rootName, got, a.Sums[rootName])
	}
	return nil
}

// placed is a file the installer writes into the slot directory and the content hash it must have afterwards.
type placed struct{ rel, sha string }

// writeBoot extracts boot/ into slot_<x>.new/, places the per-slot files as step 05 does, checks every file, then replaces slot_<x>/.
func (in *Installer) writeBoot(ctx context.Context, archive string, a *Archive, slot, diskid string) (err error) {
	node := in.Disk.Node(1)
	dir, unmount, err := in.Mnt.Mount(ctx, node, true)
	if err != nil {
		return err
	}
	defer func() {
		if uerr := unmount(); err == nil {
			err = uerr
		}
	}()
	if b, _ := os.ReadFile(filepath.Join(dir, "amplipi", "committed")); strings.TrimSpace(string(b)) != in.Boot.Committed {
		return fmt.Errorf("amplipi/committed says %q, the boot says %q", strings.TrimSpace(string(b)), in.Boot.Committed)
	}
	if slot == in.Boot.Committed { // belt and braces: Install already chose the other slot
		return errors.New("refusing to write the committed slot's directory")
	}
	final, tmp := filepath.Join(dir, "slot_"+slot), filepath.Join(dir, "slot_"+slot+".new")
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return err
	}
	var want []placed
	dirs := map[string]bool{tmp: true}
	put := func(rel string, data io.Reader) (string, error) {
		p := filepath.Join(tmp, rel)
		if d := filepath.Dir(p); !dirs[d] {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return "", err
			}
			for x := d; x != tmp; x = filepath.Dir(x) {
				dirs[x] = true
			}
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		if _, err := io.Copy(io.MultiWriter(f, h), data); err != nil {
			f.Close()
			return "", err
		}
		if err := f.Sync(); err != nil {
			f.Close()
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), f.Close()
	}
	efi, cmd := "boot/amplipi-"+slot+".efi", "boot/cmdline-"+slot+".txt"
	err = Walk(archive, func(name string, size int64, r io.Reader) error {
		rel, ok := strings.CutPrefix(name, "boot/")
		if !ok {
			return nil
		}
		switch {
		case in.Arch == "x86_64" && name == efi:
			sum, err := put("amplipi.efi", r)
			if err == nil && sum != a.Sums[name] {
				err = fmt.Errorf("%s in the archive has SHA-256 %s, MANIFEST.sha256 says %s", name, sum, a.Sums[name])
			}
			want = append(want, placed{"amplipi.efi", a.Sums[name]})
			return err
		case in.Arch == "x86_64" && strings.HasPrefix(rel, "amplipi-"):
			return nil // the other slot's image
		case in.Arch == "arm64" && strings.HasPrefix(rel, "cmdline-"):
			if name != cmd {
				return nil
			}
			b, err := io.ReadAll(io.LimitReader(r, maxSmallFile))
			if err != nil {
				return err
			}
			if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != a.Sums[name] {
				return fmt.Errorf("%s in the archive does not match MANIFEST.sha256", name)
			}
			if !bytes.Contains(b, []byte("@DISKID@")) {
				return fmt.Errorf("%s has no @DISKID@ to replace", name)
			}
			// the identifier of THIS disk, from /proc/cmdline (review B1), not whatever the archive's builder had
			b = bytes.ReplaceAll(b, []byte("@DISKID@"), []byte(diskid))
			sum, err := put("cmdline.txt", bytes.NewReader(b))
			want = append(want, placed{"cmdline.txt", sum})
			return err
		}
		sum, err := put(rel, r)
		if err == nil && sum != a.Sums[name] {
			err = fmt.Errorf("%s in the archive has SHA-256 %s, MANIFEST.sha256 says %s", name, sum, a.Sums[name])
		}
		want = append(want, placed{rel, a.Sums[name]})
		return err
	})
	if err != nil {
		return err
	}
	if in.Arch == "x86_64" && !hasRel(want, "amplipi.efi") {
		return fmt.Errorf("the archive has no %s", efi)
	}
	if in.Arch == "arm64" && !hasRel(want, "cmdline.txt") {
		return fmt.Errorf("the archive has no %s", cmd)
	}
	for d := range dirs {
		if err := state.SyncDir(d); err != nil {
			return err
		}
	}
	// shortcut: the files are read back through the mounted filesystem's cache, so this catches a bad copy and not a bad medium; the
	// root filesystem partition, the large write, is read back from the medium (Part.Sync). Upgrade by remounting before this loop.
	for _, p := range want {
		got, err := fileSum(filepath.Join(tmp, p.rel))
		if err != nil {
			return err
		}
		if got != p.sha {
			return fmt.Errorf("%s was written with SHA-256 %s, expected %s", p.rel, got, p.sha)
		}
	}
	if err := os.RemoveAll(final); err != nil {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	return state.SyncDir(dir)
}

func hasRel(l []placed, rel string) bool {
	for _, p := range l {
		if p.rel == rel {
			return true
		}
	}
	return false
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
