package osupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/run"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Firmware is the one part of A/B that differs by architecture: how a one-shot trial of a slot is requested, and what the firmware
// itself records as the committed slot (arm64 config.txt, x86_64 BootOrder). p1 is partition 1, mounted.
type Firmware interface {
	// Arm makes the next boot, once, the slot's trial (x86_64: BootNext; arm64: checks that config.txt's [tryboot] names the slot).
	Arm(ctx context.Context, p1, slot string) error
	// Disarm takes the request back after a reboot that did not happen.
	Disarm(ctx context.Context) error
	// Reboot restarts into the armed trial (arm64: reboot(2) with "0 tryboot").
	Reboot(ctx context.Context) error
	// Default is the slot the firmware boots without a trial request ("" if it has no record yet).
	Default(ctx context.Context, p1 string) (string, error)
	// Commit makes newSlot the firmware's default and (x86_64) the removable-media loader a copy of its image. p1 is writable. It
	// does not write amplipi/committed: the caller does that last.
	Commit(ctx context.Context, p1, newSlot, oldSlot string) error
}

// writeCommitted rewrites amplipi/committed (write a temporary file, fsync, rename, fsync the directory).
func writeCommitted(p1, slot string) error {
	return state.WriteFileAtomic(filepath.Join(p1, "amplipi", "committed"), []byte(slot+"\n"), 0o644)
}

// ---- x86_64 / UEFI ----

// EFI uses BootNext for the trial and BootOrder for the committed slot, both written with efibootmgr.
type EFI struct {
	R    run.Runner
	Disk string // /dev/vda
	St   *state.Store
}

var bootLineRe = regexp.MustCompile(`^Boot([0-9A-Fa-f]{4})(\*?) (.*)$`)

type efiVars struct {
	order  []string
	next   string
	labels map[string]string // number to label
}

func parseEFI(out string) efiVars {
	v := efiVars{labels: map[string]string{}}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if rest, ok := strings.CutPrefix(line, "BootOrder: "); ok {
			for _, n := range strings.Split(strings.TrimSpace(rest), ",") {
				if n != "" {
					v.order = append(v.order, strings.ToUpper(n))
				}
			}
		} else if rest, ok := strings.CutPrefix(line, "BootNext: "); ok {
			v.next = strings.ToUpper(strings.TrimSpace(rest))
		} else if g := bootLineRe.FindStringSubmatch(line); g != nil {
			label, _, _ := strings.Cut(g[3], "\t")
			v.labels[strings.ToUpper(g[1])] = strings.TrimSpace(label)
		}
	}
	return v
}

func efiLabel(slot string) string  { return "AmpliPi " + strings.ToUpper(slot) }
func efiLoader(slot string) string { return `\slot_` + slot + `\amplipi.efi` }

func (e *EFI) list(ctx context.Context) (efiVars, error) {
	out, err := e.R.Run(ctx, 30*time.Second, nil, "efibootmgr")
	if err != nil {
		return efiVars{}, err
	}
	return parseEFI(string(out)), nil
}

// entries returns the Boot#### number of each slot's entry, creating a missing one (not added to BootOrder) and recording the
// numbers in the state.
func (e *EFI) entries(ctx context.Context) (map[string]string, efiVars, error) {
	v, err := e.list(ctx)
	if err != nil {
		return nil, v, err
	}
	rec := e.St.Get().EFIEntries
	found := map[string]string{}
	for _, slot := range []string{"a", "b"} {
		if n := strings.ToUpper(rec[slot]); n != "" && v.labels[n] == efiLabel(slot) {
			found[slot] = n
			continue
		}
		for n, l := range v.labels {
			if l == efiLabel(slot) {
				found[slot] = n
				break
			}
		}
		if found[slot] != "" {
			continue
		}
		if _, err := e.R.Run(ctx, 30*time.Second, nil, "efibootmgr", "--create-only", "--disk", e.Disk, "--part", "1", "--label", efiLabel(slot), "--loader", efiLoader(slot)); err != nil {
			return nil, v, fmt.Errorf("create the boot entry for slot %s: %w", slot, err)
		}
		if v, err = e.list(ctx); err != nil {
			return nil, v, err
		}
		for n, l := range v.labels {
			if l == efiLabel(slot) {
				found[slot] = n
			}
		}
		if found[slot] == "" {
			return nil, v, fmt.Errorf("the boot entry for slot %s was not created", slot)
		}
	}
	if err := e.St.Update(func(s *state.State) { s.EFIEntries = map[string]string{"a": found["a"], "b": found["b"]} }); err != nil {
		return nil, v, err
	}
	return found, v, nil
}

// Arm implements Firmware.
func (e *EFI) Arm(ctx context.Context, p1, slot string) error {
	if _, err := os.Stat(filepath.Join(p1, "slot_"+slot, "amplipi.efi")); err != nil {
		return err
	}
	ent, _, err := e.entries(ctx)
	if err != nil {
		return err
	}
	if _, err := e.R.Run(ctx, 30*time.Second, nil, "efibootmgr", "--bootnext", ent[slot]); err != nil {
		return err
	}
	v, err := e.list(ctx)
	if err != nil {
		return err
	}
	if v.next != ent[slot] {
		return fmt.Errorf("BootNext is %q after setting it to %s", v.next, ent[slot])
	}
	return nil
}

// Disarm implements Firmware.
func (e *EFI) Disarm(ctx context.Context) error {
	_, err := e.R.Run(ctx, 30*time.Second, nil, "efibootmgr", "--delete-bootnext")
	return err
}

// Reboot implements Firmware: a normal reboot; the firmware consumes BootNext.
func (e *EFI) Reboot(ctx context.Context) error {
	_, err := e.R.Run(ctx, 30*time.Second, nil, "reboot")
	return err
}

// Default implements Firmware: the slot of the first AmpliPi entry in BootOrder.
func (e *EFI) Default(ctx context.Context, _ string) (string, error) {
	v, err := e.list(ctx)
	if err != nil {
		return "", err
	}
	for _, n := range v.order {
		for _, slot := range []string{"a", "b"} {
			if v.labels[n] == efiLabel(slot) {
				return slot, nil
			}
		}
	}
	return "", nil
}

// Commit implements Firmware: BootOrder new,old,rest, then the fallback loader EFI/BOOT/BOOTX64.EFI is replaced by a copy of the
// new slot's image (temporary file, fsync, rename, fsync the directory).
func (e *EFI) Commit(ctx context.Context, p1, newSlot, oldSlot string) error {
	img, err := os.ReadFile(filepath.Join(p1, "slot_"+newSlot, "amplipi.efi"))
	if err != nil {
		return err
	}
	ent, v, err := e.entries(ctx)
	if err != nil {
		return err
	}
	order := []string{ent[newSlot], ent[oldSlot]}
	for _, n := range v.order {
		if n != ent[newSlot] && n != ent[oldSlot] {
			order = append(order, n)
		}
	}
	if _, err := e.R.Run(ctx, 30*time.Second, nil, "efibootmgr", "--bootorder", strings.Join(order, ",")); err != nil {
		return err
	}
	if v, err = e.list(ctx); err != nil {
		return err
	}
	if len(v.order) == 0 || v.order[0] != ent[newSlot] {
		return fmt.Errorf("BootOrder is %v after setting it to %v", v.order, order)
	}
	if err := state.WriteFileAtomic(filepath.Join(p1, "EFI", "BOOT", "BOOTX64.EFI"), img, 0o755); err != nil {
		return err
	}
	got, err := os.ReadFile(filepath.Join(p1, "EFI", "BOOT", "BOOTX64.EFI"))
	if err != nil || sha256.Sum256(got) != sha256.Sum256(img) {
		return errors.New("EFI/BOOT/BOOTX64.EFI does not read back as the new slot's image")
	}
	return nil
}

// ---- arm64 / Raspberry Pi firmware ----

// Pi uses os_prefix in config.txt and the firmware's one-shot tryboot flag.
type Pi struct {
	// RebootTryboot calls reboot(2) with LINUX_REBOOT_CMD_RESTART2 and "0 tryboot".
	RebootTryboot func() error
}

var prefixRe = regexp.MustCompile(`^os_prefix=(slot_[ab])/$`)

// sections maps a config.txt section name ("all", "tryboot", ...) to its os_prefix slot letter.
func prefixes(config string) map[string]string {
	out := map[string]string{}
	section := ""
	for _, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
		} else if g := prefixRe.FindStringSubmatch(line); g != nil {
			out[section] = strings.TrimPrefix(g[1], "slot_")
		}
	}
	return out
}

// Arm implements Firmware: config.txt's [tryboot] section must already name the slot (every commit writes it so).
func (Pi) Arm(_ context.Context, p1, slot string) error {
	b, err := os.ReadFile(filepath.Join(p1, "config.txt"))
	if err != nil {
		return err
	}
	if got := prefixes(string(b))["tryboot"]; got != slot {
		return fmt.Errorf("config.txt [tryboot] os_prefix is %q, want slot_%s/", got, slot)
	}
	if _, err := os.Stat(filepath.Join(p1, "slot_"+slot, "kernel8.img")); err != nil {
		return err
	}
	return nil
}

// Disarm implements Firmware: the tryboot flag only exists in the reboot request, so there is nothing to take back.
func (Pi) Disarm(context.Context) error { return nil }

// Reboot implements Firmware.
func (p Pi) Reboot(context.Context) error { return p.RebootTryboot() }

// Default implements Firmware: the [all] os_prefix.
func (Pi) Default(_ context.Context, p1 string) (string, error) {
	b, err := os.ReadFile(filepath.Join(p1, "config.txt"))
	if err != nil {
		return "", err
	}
	return prefixes(string(b))["all"], nil
}

// piConfig is config.txt as os/assemble writes it: the new slot's hardware lines, then the slot selection.
func piConfig(hw []byte, newSlot, oldSlot string) []byte {
	b := append([]byte(nil), hw...)
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	return append(b, fmt.Sprintf("[all]\nos_prefix=slot_%s/\n[tryboot]\nos_prefix=slot_%s/\n", newSlot, oldSlot)...)
}

// Commit implements Firmware: config.txt.tmp is written and synced, the previous file is kept as config.bak, the temporary file is
// renamed over config.txt, the directory is synced, the result is read back and only then is config.bak deleted. FAT has no atomic
// rename, so a power cut at the wrong instant can leave no usable config.txt; config.bak is then the recovery (Recover, and
// os/HARDWARE_TEST.md for the hand recovery).
func (Pi) Commit(_ context.Context, p1, newSlot, oldSlot string) error {
	hw, err := os.ReadFile(filepath.Join(p1, "slot_"+newSlot, "config-hw.txt"))
	if err != nil {
		return err
	}
	want := piConfig(hw, newSlot, oldSlot)
	cfg, bak := filepath.Join(p1, "config.txt"), filepath.Join(p1, "config.bak")
	if old, err := os.ReadFile(cfg); err == nil {
		if err := state.WriteFileAtomic(bak, old, 0o644); err != nil {
			return err
		}
	}
	if err := state.WriteFileAtomic(cfg, want, 0o644); err != nil { // temporary file, fsync, rename over, fsync the directory
		return err
	}
	got, err := os.ReadFile(cfg)
	if err != nil || string(got) != string(want) {
		return errors.New("config.txt does not read back as written; config.bak is kept")
	}
	if err := os.Remove(bak); err != nil && !os.IsNotExist(err) {
		return err
	}
	return state.SyncDir(p1)
}

// Recover finishes an interrupted Commit: a config.bak next to a config.txt that does not name two slots means the rename did not
// complete, so the old file goes back; next to a good one it is just leftover. p1 must be writable. Reports what it did.
func (Pi) Recover(p1 string) (string, error) {
	bak, cfg := filepath.Join(p1, "config.bak"), filepath.Join(p1, "config.txt")
	if _, err := os.Stat(bak); err != nil {
		return "", nil
	}
	if b, err := os.ReadFile(cfg); err == nil {
		p := prefixes(string(b))
		if p["all"] != "" && p["tryboot"] != "" && p["all"] != p["tryboot"] {
			return "removed a leftover config.bak", os.Remove(bak)
		}
	}
	if err := os.Rename(bak, cfg); err != nil {
		return "", err
	}
	return "restored config.txt from config.bak", state.SyncDir(p1)
}
