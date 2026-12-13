// Package osupdate installs OS slot archives into the inactive A/B slot, arms and decides the trial boot, and commits.
// See okf/operations/host-updater.md and okf/plans/step-08-ab-updates.md.
package osupdate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Boot is what the initramfs recorded in /run/amplipi about this boot.
type Boot struct {
	Slot      string // the slot this system runs from (a or b)
	Committed string // the committed slot (amplipi/committed on partition 1)
	Disk      string // kernel name of the boot disk (vda, mmcblk0)
}

// Trial is true when the booted slot is not the committed one. It is derived from the two letters, not from a firmware flag, so it
// is the same on both architectures (and a power cut between the two commit writes just means a trial that commits again).
func (b Boot) Trial() bool { return b.Slot != b.Committed }

// Other is the slot that is not s.
func Other(s string) string {
	if s == "a" {
		return "b"
	}
	return "a"
}

// ReadBoot reads dir/{slot,committed,disk}.
func ReadBoot(dir string) (Boot, error) {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return strings.TrimSpace(string(b))
	}
	b := Boot{Slot: read("slot"), Committed: read("committed"), Disk: read("disk")}
	for _, s := range []string{b.Slot, b.Committed} {
		if s != "a" && s != "b" {
			return b, fmt.Errorf("%s: slot %q, committed %q: not a or b", dir, b.Slot, b.Committed)
		}
	}
	return b, nil
}

// CmdlineValue returns the value of key=value on a kernel command line ("" if absent).
func CmdlineValue(cmdline, key string) string {
	for _, w := range strings.Fields(cmdline) {
		if v, ok := strings.CutPrefix(w, key+"="); ok {
			return v
		}
	}
	return ""
}

// DiskID is amplipi.diskid from the kernel command line the system booted with (arm64: the MBR identifier of this disk). It is
// never taken from the slot archive (review B1): the archive is built once for many disks.
func DiskID(cmdline string) (string, error) {
	id := strings.ToLower(CmdlineValue(cmdline, "amplipi.diskid"))
	hex := strings.TrimPrefix(id, "0x")
	if len(hex) != 8 || strings.Trim(hex, "0123456789abcdef") != "" || hex == "00000000" {
		return "", fmt.Errorf("amplipi.diskid=%q on the kernel command line is not a usable MBR disk identifier", id)
	}
	return "0x" + hex, nil
}
