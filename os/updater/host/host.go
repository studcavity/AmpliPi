// Package host is what the updater knows about the machine it runs on: the health of the host, power control, the OS manager's
// interface (implemented by package osupdate) and the seam for the display (step 09).
package host

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/run"
)

// Config says where the host's facts are; tests point it at a temporary directory.
type Config struct {
	BootStatus string // /run/amplipi/boot-status
	DataDir    string // /data
	SlotFile   string // /run/amplipi/slot
	OSRelease  string // /etc/amplipi-os-release
	Interface  string // br0
	// HasIPv4 reports whether the interface has an IPv4 address (replaced in tests).
	HasIPv4 func(iface string) bool
}

// DefaultConfig is the real host.
func DefaultConfig() Config {
	return Config{BootStatus: "/run/amplipi/boot-status", DataDir: "/data", SlotFile: "/run/amplipi/slot", OSRelease: "/etc/amplipi-os-release",
		Interface: "br0", HasIPv4: ifaceHasIPv4}
}

func ifaceHasIPv4(name string) bool {
	ifc, err := net.InterfaceByName(name)
	if err != nil {
		return false
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			return true
		}
	}
	return false
}

// OSVersion is VERSION from /etc/amplipi-os-release ("" if unreadable).
func (c Config) OSVersion() string {
	b, err := os.ReadFile(c.OSRelease)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "VERSION="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Slot is the booted slot letter ("" if unknown).
func (c Config) Slot() string {
	b, _ := os.ReadFile(c.SlotFile)
	return strings.TrimSpace(string(b))
}

// Check is one check of the host's /healthcheck.
type Check struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Health is the body of GET /healthcheck.
type Health struct {
	Status  string           `json:"status"` // ok or failing
	Version string           `json:"version"`
	Slot    string           `json:"slot"`
	Checks  map[string]Check `json:"checks"`
}

// Healthy runs the critical checks without writing anything: the data partition (boot-status is OK and the mount is writable
// according to access(2), no write) and the network (the bridge has an IPv4 address). container is reported but not critical here.
func (c Config) Healthy(version string, container Check) Health {
	h := Health{Status: "ok", Version: version, Slot: c.Slot(), Checks: map[string]Check{}}
	data := Check{OK: true}
	if b, err := os.ReadFile(c.BootStatus); err != nil || strings.TrimSpace(string(b)) != "OK" {
		data = Check{Detail: "boot-status is not OK"}
	} else if err := unix.Access(c.DataDir, unix.W_OK); err != nil {
		data = Check{Detail: "the data mount is not writable: " + err.Error()}
	}
	net := Check{OK: c.HasIPv4(c.Interface)}
	if !net.OK {
		net.Detail = c.Interface + " has no IPv4 address"
	}
	h.Checks["data"], h.Checks["network"], h.Checks["container"] = data, net, container
	if !data.OK || !net.OK {
		h.Status = "failing"
	}
	return h
}

// Power reboots or powers off the host after stopping the container.
type Power struct {
	R    run.Runner
	Stop func(ctx context.Context) error // stops the container (60 s, then force)
}

// ErrBadAction is returned for an action other than reboot or poweroff.
var ErrBadAction = errors.New("unknown power action")

// Do stops the container and then runs `reboot` or `poweroff` (busybox). Callers answer the HTTP request first.
func (p Power) Do(ctx context.Context, action string) error {
	if action != "reboot" && action != "poweroff" {
		return ErrBadAction
	}
	if p.Stop != nil {
		if err := p.Stop(ctx); err != nil {
			log.Printf("host: stopping the container before %s: %v (going on)", action, err) // the user asked for it: do not strand the unit
		}
	}
	_, err := p.R.Run(ctx, 30*time.Second, nil, action)
	return err
}

// OSManager is the OS side of the updater (step 08, package osupdate): installing a slot archive and rebooting into its trial,
// and deciding a trial boot.
type OSManager interface {
	Status() map[string]any
	// Install writes the verified archive into the inactive slot and reboots into its trial; it returns only on failure.
	Install(ctx context.Context, vf release.VerifiedFile) error
	// InTrial says this boot is a trial of an OS that is not committed yet.
	InTrial() bool
	// RunTrial decides a trial boot: it returns once the OS committed, and on failure reboots into the committed slot.
	RunTrial(ctx context.Context) error
	// Reconcile records a trial that did not commit, at the start of the committed slot's updater.
	Reconcile(ctx context.Context)
}

// ErrNoOS is returned by NoOS.Install.
var ErrNoOS = errors.New("OS updates are not available on this machine")

// NoOS is the OSManager of a machine that does not boot from the A/B layout (a development machine, a test): nothing is installable.
type NoOS struct{}

// Status implements OSManager.
func (NoOS) Status() map[string]any { return map[string]any{"supported": false} }

// Install implements OSManager.
func (NoOS) Install(context.Context, release.VerifiedFile) error { return ErrNoOS }

// InTrial implements OSManager.
func (NoOS) InTrial() bool { return false }

// RunTrial implements OSManager.
func (NoOS) RunTrial(context.Context) error { return nil }

// Reconcile implements OSManager.
func (NoOS) Reconcile(context.Context) {}

// Screen is what the display should show (step 09).
type Screen struct {
	Kind string // "pairing-code", "fingerprint", ...
	Text string
}

// Display is the seam for step 09.
type Display interface {
	Show(s Screen) error
	Release()
	Acquire()
}

// ErrNoDisplay is returned by NoDisplay.Show.
var ErrNoDisplay = errors.New("no display")

// NoDisplay is the Display of this step: it shows nothing, so pairing is unavailable and SSH enrollment is the path.
type NoDisplay struct{}

// Show implements Display.
func (NoDisplay) Show(Screen) error { return ErrNoDisplay }

// Release implements Display.
func (NoDisplay) Release() {}

// Acquire implements Display.
func (NoDisplay) Acquire() {}
