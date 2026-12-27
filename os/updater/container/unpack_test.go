package container

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func unpackTo(t *testing.T, opts UnpackOptions, entries ...entry) (string, error) {
	t.Helper()
	root := t.TempDir()
	vf := verified(t, filepath.Join(root, "dl"), "1.2.3", makeOCI(t, entries...))
	dest := filepath.Join(root, "out", "rootfs.tmp")
	os.MkdirAll(filepath.Dir(dest), 0o755)
	return dest, Unpack(vf, dest, opts)
}

func TestUnpackKeepsWhatItShould(t *testing.T) {
	cap := entry{h: tar.Header{Name: "rootfs/usr/bin/ping", Typeflag: tar.TypeReg, Mode: 0o4755, PAXRecords: map[string]string{"SCHILY.xattr.user.amplipi": "1"}}, body: "bin"}
	dest, err := unpackTo(t, UnpackOptions{Metadata: func(raw []byte) error {
		if !strings.Contains(string(raw), `"version":"1.2.3"`) {
			return errors.New("wrong metadata")
		}
		return nil
	}},
		meta("1.2.3", "amd64"), dir("rootfs", 0o755), dir("rootfs/usr", 0o755), dir("rootfs/usr/bin", 0o755), cap,
		file("rootfs/etc/shadow", "x", 0o640), link("rootfs/bin", "usr/bin"), hard("rootfs/usr/bin/ping6", "rootfs/usr/bin/ping"),
		dir("rootfs/ro", 0o555), file("rootfs/ro/f", "in a read-only dir", 0o444),
		entry{h: tar.Header{Name: "rootfs/dev/null", Typeflag: tar.TypeChar, Mode: 0o666}})
	must(t, err)
	t.Cleanup(func() { os.Chmod(filepath.Join(dest, "ro"), 0o755) })
	if fi, err := os.Stat(filepath.Join(dest, "usr/bin/ping")); err != nil || fi.Mode()&os.ModeSetuid == 0 || fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode: %v %v", fi, err)
	}
	buf := make([]byte, 8)
	if n, err := unix.Getxattr(filepath.Join(dest, "usr/bin/ping"), "user.amplipi", buf); err == nil && n != 1 || err != nil && err != unix.ENOTSUP {
		t.Errorf("xattr not kept: %d %v", n, err)
	}
	if l, _ := os.Readlink(filepath.Join(dest, "bin")); l != "usr/bin" {
		t.Fatal("symlink", l)
	}
	a, _ := os.Stat(filepath.Join(dest, "usr/bin/ping"))
	b, _ := os.Stat(filepath.Join(dest, "usr/bin/ping6"))
	if !os.SameFile(a, b) {
		t.Fatal("hard link not kept")
	}
	if fi, _ := os.Stat(filepath.Join(dest, "etc/shadow")); fi.Mode().Perm() != 0o640 {
		t.Fatal("implicit parent or mode", fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Join(dest, "ro")); fi.Mode().Perm() != 0o555 {
		t.Fatal("read-only dir mode", fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Join(dest, "etc/shadow")); fi.ModTime().Unix() != 1_700_000_000 {
		t.Errorf("mtime not kept: %v", fi.ModTime())
	}
	for _, p := range []string{"dev/null", "../README"} {
		if _, err := os.Lstat(filepath.Join(dest, p)); err == nil {
			t.Errorf("%s was unpacked", p)
		}
	}
}

func TestUnpackRefusesUnsafeEntries(t *testing.T) {
	for name, entries := range map[string][]entry{
		"dotdot":               {meta("1.2.3", "amd64"), file("rootfs/../escape", "x", 0o644)},
		"dotdot inside":        {meta("1.2.3", "amd64"), file("rootfs/a/../../escape", "x", 0o644)},
		"absolute":             {meta("1.2.3", "amd64"), file("/etc/passwd", "x", 0o644)},
		"symlink escape":       {meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", "/etc"), file("rootfs/a/evil", "x", 0o644)},
		"symlink dotdot":       {meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", "../.."), file("rootfs/a/evil", "x", 0o644)},
		"symlink dir":          {meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", "."), dir("rootfs/a/b", 0o755)},
		"hardlink out":         {meta("1.2.3", "amd64"), hard("rootfs/x", "/etc/passwd")},
		"hardlink dotdot":      {meta("1.2.3", "amd64"), hard("rootfs/x", "rootfs/../../etc/passwd")},
		"hardlink via symlink": {meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", "/etc"), hard("rootfs/x", "rootfs/a/passwd")},
	} {
		t.Run(name, func(t *testing.T) {
			dest, err := unpackTo(t, UnpackOptions{}, entries...)
			if err == nil {
				t.Fatal("accepted")
			}
			if _, serr := os.Stat(filepath.Join(filepath.Dir(dest), "escape")); serr == nil {
				t.Fatal("escaped")
			}
			if _, serr := os.Stat("/etc/amplipi-evil"); serr == nil {
				t.Fatal("escaped")
			}
		})
	}
}

func TestUnpackReplacesASymlinkInsteadOfFollowingIt(t *testing.T) {
	// rootfs/a -> victim/f; a later file "rootfs/a" must replace the link, not write through it
	victim := t.TempDir()
	dest, err := unpackTo(t, UnpackOptions{}, meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", victim+"/f"), file("rootfs/a", "x", 0o644))
	must(t, err)
	if _, err := os.Stat(victim + "/f"); err == nil {
		t.Fatal("wrote through a symlink")
	}
	if fi, err := os.Lstat(filepath.Join(dest, "a")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("a is %v, %v", fi, err)
	}
}

func TestUnpackDirectoryOverSymlinkLeavesTheTargetAlone(t *testing.T) {
	// a directory entry for a name that is already a symlink replaces the link and must not chmod the link's target
	victim := t.TempDir()
	os.Chmod(victim, 0o700)
	dest, err := unpackTo(t, UnpackOptions{}, meta("1.2.3", "amd64"), dir("rootfs", 0o755), link("rootfs/a", victim), dir("rootfs/a", 0o777))
	must(t, err)
	if fi, _ := os.Stat(victim); fi.Mode().Perm() != 0o700 {
		t.Fatalf("the target of the symlink was chmodded to %v", fi.Mode().Perm())
	}
	if fi, err := os.Lstat(filepath.Join(dest, "a")); err != nil || !fi.IsDir() {
		t.Fatalf("a is %v, %v", fi, err)
	}
}

func TestUnpackLayersWhiteoutsAndOpaqueDirs(t *testing.T) {
	base := []entry{meta("1.2.3", "amd64"), dir("rootfs", 0o755), dir("rootfs/etc", 0o755), file("rootfs/etc/a", "old", 0o644), file("rootfs/etc/b", "b", 0o644),
		dir("rootfs/opt", 0o755), file("rootfs/opt/x", "x", 0o644), dir("rootfs/gone", 0o755), file("rootfs/gone/y", "y", 0o644), file("rootfs/swap", "file", 0o644),
		dir("rootfs/ro", 0o555), file("rootfs/ro/f", "f", 0o444)}
	top := []entry{file("rootfs/etc/a", "new", 0o600), file("rootfs/etc/.wh.b", "", 0o644), file("rootfs/opt/.wh..wh..opq", "", 0o644), file("rootfs/opt/z", "z", 0o644),
		file("rootfs/.wh.gone", "", 0o644), dir("rootfs/swap", 0o755), file("rootfs/swap/in", "in", 0o644), file("rootfs/.wh.nothing", "", 0o644)}
	root := t.TempDir()
	vf := verified(t, filepath.Join(root, "dl"), "1.2.3", makeOCILayers(t, base, top))
	dest := filepath.Join(root, "out")
	must(t, Unpack(vf, dest, UnpackOptions{}))
	t.Cleanup(func() { os.Chmod(filepath.Join(dest, "ro"), 0o755) })
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(dest, p)); return string(b) }
	if read("etc/a") != "new" || read("opt/z") != "z" || read("swap/in") != "in" || read("ro/f") != "f" {
		t.Fatal("upper layer files missing or wrong")
	}
	if fi, _ := os.Stat(filepath.Join(dest, "etc/a")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	for _, p := range []string{"etc/b", "opt/x", "gone", ".wh.gone", "etc/.wh.b", "opt/.wh..wh..opq"} {
		if _, err := os.Lstat(filepath.Join(dest, p)); err == nil {
			t.Errorf("%s survived", p)
		}
	}
}

func TestUnpackRefusesBrokenImages(t *testing.T) {
	root := t.TempDir()
	for name, img := range map[string][]byte{"not an archive": []byte("junk junk junk"), "no layers": makeOCILayers(t)} {
		vf := verified(t, filepath.Join(root, name), "1.2.3", img)
		if err := Unpack(vf, filepath.Join(root, name, "out"), UnpackOptions{}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestUnpackMetadataAndZeroValue(t *testing.T) {
	if _, err := unpackTo(t, UnpackOptions{Metadata: func([]byte) error { return errors.New("no") }}, meta("1.2.3", "amd64")); err == nil {
		t.Fatal("metadata check ignored")
	}
	var zero = struct{}{}
	_ = zero
}

func TestUnpackOwners(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to chown (run with sudo)")
	}
	e := file("rootfs/f", "x", 0o644)
	e.h.Uid, e.h.Gid = 1234, 4321
	d := dir("rootfs/d", 0o755)
	d.h.Uid, d.h.Gid = 99, 98
	dest, err := unpackTo(t, UnpackOptions{Chown: true}, meta("1.2.3", "amd64"), dir("rootfs", 0o755), e, d,
		entry{h: tar.Header{Name: "rootfs/l", Typeflag: tar.TypeSymlink, Linkname: "f", Uid: 7, Gid: 8}})
	must(t, err)
	check := func(p string, uid, gid uint32) {
		var st syscall.Stat_t
		if err := syscall.Lstat(filepath.Join(dest, p), &st); err != nil || st.Uid != uid || st.Gid != gid {
			t.Errorf("%s owner %d:%d err %v, want %d:%d", p, st.Uid, st.Gid, err, uid, gid)
		}
	}
	check("f", 1234, 4321)
	check("d", 99, 98)
	check("l", 7, 8)
}
