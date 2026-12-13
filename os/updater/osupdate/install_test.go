package osupdate

import (
	"archive/tar"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
)

type env struct {
	in    *Installer
	disk  string
	p1    string
	mnt   *fakeMnt
	fake  *run.Fake
	boot  string
	state string
}

func newEnv(t *testing.T, arch string) *env {
	t.Helper()
	disk := newDisk(t, arch, nil)
	d, err := OpenDisk(disk, arch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	e := &env{disk: disk, p1: p1(t, arch), fake: &run.Fake{}}
	e.mnt = &fakeMnt{dir: e.p1}
	e.state = filepath.Join(t.TempDir(), "boot-status")
	os.WriteFile(e.state, []byte("OK\n"), 0o644)
	e.in = &Installer{Boot: Boot{Slot: "a", Committed: "a", Disk: "vda"}, Arch: arch, Cmdline: "console=tty1 amplipi.slot=a amplipi.diskid=0x1234abcd quiet",
		BootStatus: e.state, OSVersion: "1.0.0", Disk: d, Mnt: e.mnt, R: e.fake}
	return e
}

func TestInstallX86WritesOnlyTheInactiveSlot(t *testing.T) {
	e := newEnv(t, "x86_64")
	arc := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"})
	beforeP1 := snapshot(t, e.p1, "slot_b")
	p2 := partBytes(t, e.disk, p2Start, 4096)
	p4 := partBytes(t, e.disk, p4Start, 4096)
	// a stale slot_b.new from an earlier power cut is cleaned up; the old slot_b is replaced
	os.MkdirAll(filepath.Join(e.p1, "slot_b.new"), 0o755)
	os.WriteFile(filepath.Join(e.p1, "slot_b.new", "junk"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(e.p1, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(e.p1, "slot_b", "amplipi.efi"), []byte("OLD"), 0o644)

	res, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Slot != "b" || res.Version != "1.1.0" || !strings.Contains(res.Manifest, "rootfs.squashfs") {
		t.Fatalf("%+v", res)
	}
	root := []byte(strings.Repeat("new squashfs ", 100000))
	if got := partBytes(t, e.disk, p3Start, int64(len(root))); string(got) != string(root) {
		t.Fatal("slot B's partition does not hold the new rootfs.squashfs")
	}
	if string(partBytes(t, e.disk, p2Start, 4096)) != string(p2) || string(partBytes(t, e.disk, p4Start, 4096)) != string(p4) {
		t.Fatal("partition 2 (the committed slot's root) or 4 (data) was written")
	}
	if b, _ := os.ReadFile(filepath.Join(e.p1, "slot_b", "amplipi.efi")); string(b) != "EFI-B 1.1.0" {
		t.Fatalf("slot_b/amplipi.efi is %q: it must be the archive's amplipi-b.efi", b)
	}
	if _, err := os.Stat(filepath.Join(e.p1, "slot_b.new")); !os.IsNotExist(err) {
		t.Fatal("slot_b.new is left")
	}
	entries, _ := os.ReadDir(filepath.Join(e.p1, "slot_b"))
	if len(entries) != 1 {
		t.Fatalf("slot_b has %d entries, want only amplipi.efi", len(entries))
	}
	if after := snapshot(t, e.p1, "slot_b"); !equal(after, beforeP1) {
		t.Fatalf("the committed slot's directory or a shared file changed:\nbefore %v\nafter  %v", beforeP1, after)
	}
	if got := strings.Join(e.mnt.mounts, ","); got != "rw" {
		t.Fatalf("mounts %q", got)
	}
}

func equal(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestInstallToSlotAWhenBBoots(t *testing.T) {
	e := newEnv(t, "x86_64")
	e.in.Boot = Boot{Slot: "b", Committed: "b", Disk: "vda"}
	os.WriteFile(filepath.Join(e.p1, "amplipi/committed"), []byte("b\n"), 0o644)
	os.MkdirAll(filepath.Join(e.p1, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(e.p1, "slot_b/amplipi.efi"), []byte("EFI-B 1.0.0"), 0o644)
	before := snapshot(t, e.p1, "slot_a")
	arc := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"})
	res, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0"))
	if err != nil || res.Slot != "a" {
		t.Fatal(err, res)
	}
	if got := partBytes(t, e.disk, p2Start, 13); string(got) != "new squashfs " {
		t.Fatal("slot A is partition 2")
	}
	if b, _ := os.ReadFile(filepath.Join(e.p1, "slot_a/amplipi.efi")); string(b) != "EFI-A 1.1.0" {
		t.Fatalf("%q", b)
	}
	if !equal(snapshot(t, e.p1, "slot_a"), before) {
		t.Fatal("slot_b's directory changed")
	}
}

func TestInstallArm64TakesTheDiskIDFromTheKernelCommandLine(t *testing.T) {
	e := newEnv(t, "arm64")
	arc := buildArchive(t, archiveOpts{arch: "arm64", version: "1.1.0", builderID: "0xdeadbeef"})
	before := snapshot(t, e.p1, "slot_b")
	if _, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0")); err != nil {
		t.Fatal(err)
	}
	cmd, _ := os.ReadFile(filepath.Join(e.p1, "slot_b/cmdline.txt"))
	if string(cmd) != "console=tty1 amplipi.slot=b amplipi.diskid=0x1234abcd quiet\n" {
		t.Fatalf("cmdline.txt %q: the disk id must come from /proc/cmdline", cmd)
	}
	for _, n := range []string{"cmdline-a.txt", "cmdline-b.txt"} {
		if _, err := os.Stat(filepath.Join(e.p1, "slot_b", n)); err == nil {
			t.Fatalf("%s was copied", n)
		}
	}
	for n, want := range map[string]string{"kernel8.img": "KERNEL 1.1.0", "initramfs": "INITRAMFS 1.1.0", "config-hw.txt": "dtparam=i2c_arm=on\n[all]\narm_64bit=1\n", "overlays/hifiberry-dac.dtbo": "DTBO"} {
		if b, _ := os.ReadFile(filepath.Join(e.p1, "slot_b", n)); string(b) != want {
			t.Errorf("slot_b/%s = %q", n, b)
		}
	}
	if !equal(snapshot(t, e.p1, "slot_b"), before) {
		t.Fatal("config.txt, the firmware files or slot_a changed")
	}
	// the tryboot section still names slot_b: an install never writes config.txt
	if b, _ := os.ReadFile(filepath.Join(e.p1, "config.txt")); !strings.Contains(string(b), "[tryboot]\nos_prefix=slot_b/") {
		t.Fatal("config.txt changed")
	}
}

func TestInstallArm64RefusesWithoutAUsableDiskID(t *testing.T) {
	for _, cmdline := range []string{"console=tty1 amplipi.slot=a", "amplipi.diskid=0x00000000", "amplipi.diskid=0xzzzzzzzz", "amplipi.diskid=1234", "amplipi.diskid=@DISKID@"} {
		e := newEnv(t, "arm64")
		e.in.Cmdline = cmdline
		arc := buildArchive(t, archiveOpts{arch: "arm64", version: "1.1.0"})
		_, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0"))
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%q: %v", cmdline, err)
		}
		if string(partBytes(t, e.disk, p3Start, 5)) != "OLD-S" {
			t.Errorf("%q: slot B was written before the refusal", cmdline)
		}
	}
	e := newEnv(t, "arm64")
	arc := buildArchive(t, archiveOpts{arch: "arm64", version: "1.1.0", noDiskID: true})
	if _, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0")); err == nil || !strings.Contains(err.Error(), "@DISKID@") {
		t.Fatalf("a cmdline template without @DISKID@: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.p1, "slot_b")); err == nil {
		t.Fatal("slot_b exists after a failed install")
	}
}

func TestInstallRefusals(t *testing.T) {
	arc := func() string { return buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"}) }
	cases := map[string]func(e *env){
		"a trial is in progress": func(e *env) { e.in.Boot = Boot{Slot: "b", Committed: "a"} },
		"boot-status":            func(e *env) { os.WriteFile(e.in.BootStatus, []byte("DATA_FAILED\n"), 0o644) },
		"the one running":        func(e *env) { e.in.OSVersion = "1.1.0" },
	}
	for name, setup := range cases {
		e := newEnv(t, "x86_64")
		setup(e)
		before := snapshot(t, e.p1)
		_, err := e.in.Install(context.Background(), verified(t, arc(), "1.1.0"))
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), strings.Fields(name)[len(strings.Fields(name))-1]) {
			t.Errorf("%s: %v", name, err)
		}
		if len(e.mnt.mounts) != 0 || !equal(snapshot(t, e.p1), before) || string(partBytes(t, e.disk, p3Start, 5)) != "OLD-S" {
			t.Errorf("%s: something was touched", name)
		}
	}
	// the archive's VERSION is not the release's
	e := newEnv(t, "x86_64")
	if _, err := e.in.Install(context.Background(), verified(t, arc(), "9.9.9")); !errors.Is(err, ErrRefused) {
		t.Errorf("version mismatch: %v", err)
	}
	// the zero VerifiedFile
	if _, err := e.in.Install(context.Background(), verifiedZero()); err == nil {
		t.Error("zero VerifiedFile accepted")
	}
}

func TestInstallRefusesUnknownLayouts(t *testing.T) {
	bad := map[string]func(parts *[]PartInfo, p1l, p4l *string){
		"p1 label":        func(_ *[]PartInfo, p1l, _ *string) { *p1l = "OTHER" },
		"p4 label":        func(_ *[]PartInfo, _, p4l *string) { *p4l = "something" },
		"three partition": func(p *[]PartInfo, _, _ *string) { *p = (*p)[:3] },
		"p2 size":         func(p *[]PartInfo, _, _ *string) { (*p)[1].Size = 1000 },
		"p3 start":        func(p *[]PartInfo, _, _ *string) { (*p)[2].Start += 2048 },
		"p4 too small":    func(p *[]PartInfo, _, _ *string) { (*p)[3].Size = 4096 },
		"p1 type":         func(p *[]PartInfo, _, _ *string) { (*p)[0].Type = guidLinux },
	}
	for name, mutate := range bad {
		disk := newDisk(t, "x86_64", mutate)
		d, _ := OpenDisk(disk, "x86_64")
		if _, err := d.CheckLayout(); err == nil {
			t.Errorf("%s: accepted", name)
		}
		// the other architecture's table is refused too
		d2, _ := OpenDisk(disk, "arm64")
		if _, err := d2.CheckLayout(); err == nil {
			t.Errorf("%s: accepted as MBR", name)
		}
		d.Close()
		d2.Close()
	}
	e := newEnv(t, "x86_64")
	d, _ := OpenDisk(newDisk(t, "x86_64", bad["p4 label"]), "x86_64")
	e.in.Disk = d
	_, err := e.in.Install(context.Background(), verified(t, buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"}), "1.1.0"))
	if !errors.Is(err, ErrRefused) || len(e.mnt.mounts) != 0 {
		t.Fatalf("%v, mounts %v", err, e.mnt.mounts)
	}
	if string(partBytes(t, e.disk, p3Start, 5)) != "OLD-S" {
		t.Fatal("written")
	}
	if good := newDisk(t, "arm64", nil); good != "" {
		d, _ := OpenDisk(good, "arm64")
		if _, err := d.CheckLayout(); err != nil {
			t.Fatalf("a good MBR layout: %v", err)
		}
		d.Close()
	}
}

// fsckTarget is a Target with a device node, so the install runs fsck.vfat -n.
type fsckTarget struct{ Target }

func (fsckTarget) Node(n int) string { return "/dev/vda1" }

func TestInstallRefusesWhenFsckFindsErrors(t *testing.T) {
	e := newEnv(t, "x86_64")
	e.in.Disk = fsckTarget{e.in.Disk}
	e.fake.Handle = func(c run.Call) ([]byte, error) {
		if c.Name == "fsck.vfat" {
			return nil, errors.New("exit status 1")
		}
		return nil, nil
	}
	_, err := e.in.Install(context.Background(), verified(t, buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"}), "1.1.0"))
	if !errors.Is(err, ErrRefused) || len(e.fake.Lines()) != 1 || e.fake.Lines()[0] != "fsck.vfat -n /dev/vda1" {
		t.Fatalf("%v %v", err, e.fake.Lines())
	}
	if string(partBytes(t, e.disk, p3Start, 5)) != "OLD-S" || len(e.mnt.mounts) != 0 {
		t.Fatal("touched")
	}
}

func TestInstallDetectsWhatWasWrittenWrong(t *testing.T) {
	// a manifest line that does not match the archive's own member: the install fails and the old slot directory stays
	for _, bad := range []string{"rootfs.squashfs", "boot/amplipi-b.efi"} {
		e := newEnv(t, "x86_64")
		os.MkdirAll(filepath.Join(e.p1, "slot_b"), 0o755)
		os.WriteFile(filepath.Join(e.p1, "slot_b/amplipi.efi"), []byte("OLD"), 0o644)
		arc := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0", badSum: bad})
		if _, err := e.in.Install(context.Background(), verified(t, arc, "1.1.0")); err == nil {
			t.Errorf("%s: a wrong MANIFEST.sha256 line was accepted", bad)
		}
		if b, _ := os.ReadFile(filepath.Join(e.p1, "slot_b/amplipi.efi")); string(b) != "OLD" {
			t.Errorf("%s: the old slot directory was replaced by a bad one (%q)", bad, b)
		}
	}
}

func TestInstallRefusesARootThatDoesNotFit(t *testing.T) {
	e := newEnv(t, "x86_64")
	disk := newDisk(t, "x86_64", func(p *[]PartInfo, _, _ *string) {})
	d, _ := OpenDisk(disk, "x86_64")
	e.in.Disk = d
	big := make([]byte, 0)
	_ = big
	// 512 MiB + 1 byte, sparse in the tar is not possible, so shrink the target instead: use a Target that reports a small p3
	e.in.Disk = smallTarget{d}
	_, err := e.in.Install(context.Background(), verified(t, buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"}), "1.1.0"))
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "does not fit") {
		t.Fatal(err)
	}
}

type smallTarget struct{ *Disk }

func (s smallTarget) CheckLayout() ([]PartInfo, error) {
	p, err := s.Disk.CheckLayout()
	for i := range p {
		if p[i].N == 3 {
			p[i].Size = 2048 // 1 MiB: smaller than the 1.3 MB test root
		}
	}
	return p, err
}

func TestScanRejectsUnsafeArchives(t *testing.T) {
	good := buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0"})
	a, err := Scan(good)
	if err != nil || a.Version != "1.1.0" || len(a.Sums) != 4 {
		t.Fatal(err, a)
	}
	for name, extra := range map[string]func(tw *tar.Writer){
		"traversal": func(tw *tar.Writer) {
			tw.WriteHeader(&tar.Header{Name: "boot/../../etc/x", Size: 0, Typeflag: tar.TypeReg})
		},
		"symlink": func(tw *tar.Writer) {
			tw.WriteHeader(&tar.Header{Name: "boot/l", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
		},
		"unlisted":   func(tw *tar.Writer) { tw.WriteHeader(&tar.Header{Name: "boot/extra", Size: 0, Typeflag: tar.TypeReg}) },
		"other path": func(tw *tar.Writer) { tw.WriteHeader(&tar.Header{Name: "etc/passwd", Size: 0, Typeflag: tar.TypeReg}) },
	} {
		if _, err := Scan(buildArchive(t, archiveOpts{arch: "x86_64", version: "1.1.0", extra: extra})); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Scan(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing file accepted")
	}
}

func TestReadTableAgreesWithSfdisk(t *testing.T) {
	if _, err := exec.LookPath("sfdisk"); err != nil {
		t.Skip("sfdisk is not installed")
	}
	for _, c := range []struct{ arch, label, t1, t2 string }{{"x86_64", "gpt", "U", "L"}, {"arm64", "dos", "c", "83"}} {
		img := filepath.Join(t.TempDir(), "d.img")
		f, _ := os.Create(img)
		f.Truncate(diskSectors * sector)
		f.Close()
		script := "label: " + c.label + "\nunit: sectors\nstart=2048, size=524288, type=" + c.t1 + "\nstart=526336, size=1048576, type=" + c.t2 +
			"\nstart=1574912, size=1048576, type=" + c.t2 + "\nstart=2623488, type=" + c.t2 + "\n"
		cmd := exec.Command("sfdisk", "--quiet", img)
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sfdisk: %v %s", err, out)
		}
		fh, _ := os.Open(img)
		table, parts, err := ReadTable(fh)
		fh.Close()
		if err != nil || len(parts) != 4 || parts[0].Start != 2048 || parts[1].Size != 1048576 || parts[3].Start != 2623488 || parts[3].Size < 2097152 || parts[3].Start+parts[3].Size > diskSectors {
			t.Fatalf("%s: %s %+v %v", c.arch, table, parts, err)
		}
		want := map[string]string{"x86_64": guidESP, "arm64": "0c"}[c.arch]
		if table != c.label || parts[0].Type != want {
			t.Fatalf("%s: table %s, p1 type %s", c.arch, table, parts[0].Type)
		}
	}
}

func TestBootFacts(t *testing.T) {
	d := t.TempDir()
	for n, v := range map[string]string{"slot": "b\n", "committed": "a\n", "disk": "vda\n"} {
		os.WriteFile(filepath.Join(d, n), []byte(v), 0o644)
	}
	b, err := ReadBoot(d)
	if err != nil || !b.Trial() || b.Disk != "vda" || Other("b") != "a" {
		t.Fatal(b, err)
	}
	os.WriteFile(filepath.Join(d, "committed"), []byte("b\n"), 0o644)
	if b, _ = ReadBoot(d); b.Trial() {
		t.Fatal("slot == committed is not a trial")
	}
	os.WriteFile(filepath.Join(d, "slot"), []byte("c\n"), 0o644)
	if _, err := ReadBoot(d); err == nil {
		t.Fatal("slot c accepted")
	}
	if id, err := DiskID("a amplipi.diskid=0xDEADBEEF b"); err != nil || id != "0xdeadbeef" {
		t.Fatal(id, err)
	}
}

func verifiedZero() (v release.VerifiedFile) { return }
