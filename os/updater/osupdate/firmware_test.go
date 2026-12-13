package osupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// fakeEFI behaves like efibootmgr for the commands the updater uses and prints what the real one prints.
type fakeEFI struct {
	run.Fake
	entries map[string]string // number to label
	order   []string
	next    string
	nextNum int
	failOn  string
}

func newFakeEFI() *fakeEFI {
	f := &fakeEFI{entries: map[string]string{"0000": "UiApp", "0001": "UEFI QEMU HARDDISK"}, order: []string{"0001", "0000"}, nextNum: 2}
	f.Handle = f.handle
	return f
}

func (f *fakeEFI) handle(c run.Call) ([]byte, error) {
	if c.Name != "efibootmgr" {
		return nil, nil
	}
	args := strings.Join(c.Args, " ")
	if f.failOn != "" && strings.Contains(args, f.failOn) {
		return nil, fmt.Errorf("efibootmgr failed")
	}
	for i := 0; i < len(c.Args); i++ {
		switch c.Args[i] {
		case "--create-only":
			var label string
			for j := range c.Args {
				if c.Args[j] == "--label" {
					label = c.Args[j+1]
				}
			}
			f.entries[fmt.Sprintf("%04X", f.nextNum)] = label
			f.nextNum++
		case "--bootnext":
			f.next = c.Args[i+1]
		case "--delete-bootnext":
			f.next = ""
		case "--bootorder":
			f.order = strings.Split(c.Args[i+1], ",")
		}
	}
	var b strings.Builder
	b.WriteString("BootCurrent: 0001\nTimeout: 0 seconds\n")
	if f.next != "" {
		b.WriteString("BootNext: " + f.next + "\n")
	}
	b.WriteString("BootOrder: " + strings.Join(f.order, ",") + "\n")
	for n := 0; n < 20; n++ {
		if l, ok := f.entries[fmt.Sprintf("%04X", n)]; ok {
			fmt.Fprintf(&b, "Boot%04X* %s\tHD(1,GPT,x,0x800,0x80000)/File(\\EFI\\BOOT\\BOOTX64.EFI)\n", n, l)
		}
	}
	return []byte(b.String()), nil
}

func openStore(t *testing.T) *state.Store {
	st, err := state.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func cmds(f *fakeEFI) []string {
	var out []string
	for _, l := range f.Lines() {
		if strings.HasPrefix(l, "efibootmgr ") {
			out = append(out, strings.TrimPrefix(l, "efibootmgr "))
		}
	}
	return out
}

func TestEFIArmCreatesEntriesOnceAndSetsBootNext(t *testing.T) {
	f, st, dir := newFakeEFI(), openStore(t), p1(t, "x86_64")
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/amplipi.efi"), []byte("x"), 0o644)
	e := &EFI{R: f, Disk: "/dev/vda", St: st}
	if err := e.Arm(context.Background(), dir, "b"); err != nil {
		t.Fatal(err)
	}
	var creates []string
	for _, c := range cmds(f) {
		if strings.HasPrefix(c, "--create-only") {
			creates = append(creates, c)
		}
	}
	want := []string{`--create-only --disk /dev/vda --part 1 --label AmpliPi A --loader \slot_a\amplipi.efi`, `--create-only --disk /dev/vda --part 1 --label AmpliPi B --loader \slot_b\amplipi.efi`}
	if strings.Join(creates, "|") != strings.Join(want, "|") {
		t.Fatalf("creates %q, want %q", creates, want)
	}
	if rec := st.Get().EFIEntries; rec["a"] != "0002" || rec["b"] != "0003" || f.next != "0003" {
		t.Fatalf("entries %v, BootNext %q", rec, f.next)
	}
	if strings.Join(f.order, ",") != "0001,0000" {
		t.Fatalf("--create-only must not change BootOrder: %v", f.order)
	}
	// a second arm reuses the recorded entries
	f.Calls = nil
	if err := e.Arm(context.Background(), dir, "b"); err != nil {
		t.Fatal(err)
	}
	for _, c := range cmds(f) {
		if strings.HasPrefix(c, "--create-only") {
			t.Fatalf("created again: %s", c)
		}
	}
	// an entry that firmware lost is created again and the new number recorded
	delete(f.entries, "0003")
	if err := e.Arm(context.Background(), dir, "b"); err != nil || st.Get().EFIEntries["b"] != "0004" || f.next != "0004" {
		t.Fatalf("%v %v %q", err, st.Get().EFIEntries, f.next)
	}
	if err := e.Arm(context.Background(), filepath.Join(dir, "nowhere"), "b"); err == nil {
		t.Fatal("arming a slot without an image")
	}
	if err := e.Disarm(context.Background()); err != nil || f.next != "" {
		t.Fatal(err, f.next)
	}
}

func TestEFIArmFailsWhenBootNextDoesNotStick(t *testing.T) {
	f, dir := newFakeEFI(), p1(t, "x86_64")
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/amplipi.efi"), []byte("x"), 0o644)
	f.failOn = "--bootnext"
	if err := (&EFI{R: f, Disk: "/dev/vda", St: openStore(t)}).Arm(context.Background(), dir, "b"); err == nil {
		t.Fatal("a failing efibootmgr --bootnext was ignored")
	}
}

func TestEFICommitOrdersBootOrderThenFallbackLoader(t *testing.T) {
	f, st, dir := newFakeEFI(), openStore(t), p1(t, "x86_64")
	f.entries["0002"], f.entries["0003"] = "AmpliPi A", "AmpliPi B"
	f.order = []string{"0002", "0001", "0000"}
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/amplipi.efi"), []byte("EFI-B NEW"), 0o644)
	e := &EFI{R: f, Disk: "/dev/vda", St: st}
	if def, _ := e.Default(context.Background(), dir); def != "a" {
		t.Fatalf("default %q", def)
	}
	if err := e.Commit(context.Background(), dir, "b", "a"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.order, ",") != "0003,0002,0001,0000" {
		t.Fatalf("BootOrder %v: want new, old, then the rest in order", f.order)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "EFI/BOOT/BOOTX64.EFI")); string(b) != "EFI-B NEW" {
		t.Fatalf("fallback loader %q", b)
	}
	if def, _ := e.Default(context.Background(), dir); def != "b" {
		t.Fatalf("default %q after the commit", def)
	}
	if _, err := os.Stat(filepath.Join(dir, "EFI/BOOT/BOOTX64.EFI.tmp")); err == nil {
		t.Fatal("temporary loader left behind")
	}
	// the firmware record was written before the fallback loader, and the committed file is the caller's last step
	var bootorderAt int
	for i, c := range cmds(f) {
		if strings.HasPrefix(c, "--bootorder") {
			bootorderAt = i + 1
		}
	}
	if bootorderAt == 0 {
		t.Fatal("no --bootorder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "amplipi/committed")); string(b) != "a\n" {
		t.Fatal("EFI.Commit must not write amplipi/committed")
	}
	// no AmpliPi entries in BootOrder yet (a fresh disk booted by the removable-media loader): default is unknown
	f2 := newFakeEFI()
	if def, err := (&EFI{R: f2, Disk: "/dev/vda", St: openStore(t)}).Default(context.Background(), dir); def != "" || err != nil {
		t.Fatal(def, err)
	}
}

func TestEFICommitStopsIfBootOrderIsNotWritten(t *testing.T) {
	f, dir := newFakeEFI(), p1(t, "x86_64")
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/amplipi.efi"), []byte("EFI-B NEW"), 0o644)
	f.failOn = "--bootorder"
	if err := (&EFI{R: f, Disk: "/dev/vda", St: openStore(t)}).Commit(context.Background(), dir, "b", "a"); err == nil {
		t.Fatal("commit passed without BootOrder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "EFI/BOOT/BOOTX64.EFI")); string(b) != "EFI-A 1.0.0" {
		t.Fatal("the fallback loader changed before BootOrder was written")
	}
}

func TestParseEFI(t *testing.T) {
	v := parseEFI("BootCurrent: 0001\nBootNext: 000a\nBootOrder: 0003,0001\nBoot0001* UEFI Shell\tFvVol(x)\nBoot0003  AmpliPi B\tHD(1)\n")
	if v.next != "000A" || strings.Join(v.order, ",") != "0003,0001" || v.labels["0003"] != "AmpliPi B" || v.labels["0001"] != "UEFI Shell" {
		t.Fatalf("%+v", v)
	}
}

func TestPiArmNeedsTrybootToNameTheSlot(t *testing.T) {
	dir := p1(t, "arm64")
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/kernel8.img"), []byte("k"), 0o644)
	pi := Pi{}
	if err := pi.Arm(context.Background(), dir, "b"); err != nil {
		t.Fatal(err)
	}
	if err := pi.Arm(context.Background(), dir, "a"); err == nil {
		t.Fatal("[tryboot] names slot_b, arming slot a must fail")
	}
	os.WriteFile(filepath.Join(dir, "config.txt"), []byte("[all]\nos_prefix=slot_a/\n"), 0o644)
	if err := pi.Arm(context.Background(), dir, "b"); err == nil {
		t.Fatal("no [tryboot] section")
	}
	if def, _ := pi.Default(context.Background(), dir); def != "a" {
		t.Fatalf("default %q", def)
	}
}

func TestPiCommitRewritesConfigTxtOnlyAndKeepsNoBackup(t *testing.T) {
	dir := p1(t, "arm64")
	os.MkdirAll(filepath.Join(dir, "slot_b"), 0o755)
	os.WriteFile(filepath.Join(dir, "slot_b/config-hw.txt"), []byte("dtparam=i2c_arm=on\n[all]\narm_64bit=1\nkernel=kernel8.img"), 0o644) // no trailing newline
	before := snapshot(t, dir, "config.txt")
	if err := (Pi{}).Commit(context.Background(), dir, "b", "a"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "config.txt"))
	want := "dtparam=i2c_arm=on\n[all]\narm_64bit=1\nkernel=kernel8.img\n[all]\nos_prefix=slot_b/\n[tryboot]\nos_prefix=slot_a/\n"
	if string(b) != want {
		t.Fatalf("config.txt:\n%s", b)
	}
	if !equal(snapshot(t, dir, "config.txt"), before) {
		t.Fatalf("Commit wrote something besides config.txt: %v", snapshot(t, dir, "config.txt"))
	}
	for _, n := range []string{"config.bak", "config.txt.tmp", "config.bak.tmp"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			t.Fatalf("%s left", n)
		}
	}
	// and the other direction: a rollback writes slot a's hardware lines
	os.WriteFile(filepath.Join(dir, "slot_a/config-hw.txt"), []byte("A-HW\n"), 0o644)
	if err := (Pi{}).Commit(context.Background(), dir, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.txt")); string(b) != "A-HW\n[all]\nos_prefix=slot_a/\n[tryboot]\nos_prefix=slot_b/\n" {
		t.Fatalf("%s", b)
	}
}

func TestPiRecoverFinishesAnInterruptedRewrite(t *testing.T) {
	good := "hw\n[all]\nos_prefix=slot_a/\n[tryboot]\nos_prefix=slot_b/\n"
	for name, c := range map[string]struct{ cfg, bak, want, said string }{
		"leftover":  {"hw\n[all]\nos_prefix=slot_b/\n[tryboot]\nos_prefix=slot_a/\n", good, "hw\n[all]\nos_prefix=slot_b/\n[tryboot]\nos_prefix=slot_a/\n", "leftover"},
		"truncated": {"hw\n[all]\nos_pre", good, good, "restored"},
		"empty":     {"", good, good, "restored"},
		"no bak":    {"x", "", "x", ""},
	} {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "config.txt"), []byte(c.cfg), 0o644)
		if c.bak != "" {
			os.WriteFile(filepath.Join(dir, "config.bak"), []byte(c.bak), 0o644)
		}
		said, err := (Pi{}).Recover(dir)
		if err != nil || !strings.Contains(said, c.said) {
			t.Fatalf("%s: %q %v", name, said, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "config.txt")); string(b) != c.want {
			t.Fatalf("%s: config.txt %q", name, b)
		}
		if _, err := os.Stat(filepath.Join(dir, "config.bak")); err == nil {
			t.Fatalf("%s: config.bak left", name)
		}
	}
	// config.txt missing altogether: config.bak comes back
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.bak"), []byte(good), 0o644)
	if _, err := (Pi{}).Recover(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config.txt")); string(b) != good {
		t.Fatal("not restored")
	}
}
