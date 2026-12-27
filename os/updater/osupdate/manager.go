package osupdate

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/state"
	"github.com/studcavity/AmpliPi/os/updater/wdt"
)

// Clock is the time source of the trial loop (tests use a fake; container.RealClock satisfies it).
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// Trial timing from the spec: the updater's own watchdog timeout, the deadline for the commit gate, the polling interval.
const (
	WatchdogSeconds = 60
	TrialDeadline   = 10 * time.Minute
	TrialTick       = 5 * time.Second
)

// Manager is the OS side of the updater: install into the inactive slot and reboot into it, then, on the trial boot, decide.
type Manager struct {
	Boot    Boot
	Arch    string
	St      *state.Store
	Inst    *Installer
	FW      Firmware
	Mnt     Mounter
	Node1   string // device node of partition 1 ("" in image-file tests)
	Clock   Clock
	RunDir  string // /run/amplipi, where the initramfs wrote slot, committed and trial
	Version string // the running OS version

	// Checks are the trial's commit gate: the updater's own /healthcheck (data, network) and the last known-good container.
	HostChecks func(ctx context.Context) error
	Container  func(ctx context.Context) error
	// StopContainer stops the container (60 s, then force) before a reboot.
	StopContainer func(ctx context.Context) error
	// Reboot restarts normally (the committed slot boots).
	Reboot func(ctx context.Context) error
	// OpenWatchdog opens /dev/watchdog (replaced in tests).
	OpenWatchdog func() (wdt.Device, error)

	mu sync.Mutex
}

func (m *Manager) boot() Boot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Boot
}

// InTrial says this boot is a trial (booted slot is not the committed one).
func (m *Manager) InTrial() bool { return m.boot().Trial() }

// Status is the OS part of /api/status.
func (m *Manager) Status() map[string]any {
	b, st := m.boot(), m.St.Get()
	out := map[string]any{"supported": true, "firmware": fmt.Sprintf("%T", m.FW), "booted": b.Slot, "committed": b.Committed, "trial": b.Trial(),
		"slots": st.Slots, "known_good": st.OSKnownGood, "blacklisted": st.OSBlacklist, "last_failure": st.OSFailure, "pending": st.OSTrial}
	return out
}

func (m *Manager) mountP1(ctx context.Context, rw bool) (string, func() error, error) {
	return m.Mnt.Mount(ctx, m.Node1, rw)
}

// Install writes the archive into the inactive slot, records the trial, arms it and reboots into it. It returns only if something
// failed (the state is then back to no trial); a successful call ends with the machine rebooting.
func (m *Manager) Install(ctx context.Context, vf release.VerifiedFile) error {
	if st := m.St.Get(); st.OSTrial != nil {
		return refuse("OS %s is installed in slot %s and waits for its trial", st.OSTrial.Version, st.OSTrial.Slot)
	}
	m.Inst.Boot = m.boot() // a commit earlier in this boot changed the committed slot
	res, err := m.Inst.Install(ctx, vf)
	if err != nil {
		return err
	}
	if err := m.St.Update(func(s *state.State) {
		s.OSTrial = &state.OSTrial{Version: res.Version, Slot: res.Slot, FromVersion: m.Version}
		if s.SlotManifests == nil {
			s.SlotManifests = map[string]string{}
		}
		s.SlotManifests[res.Slot] = res.Manifest
	}); err != nil {
		return err
	}
	clear := func(cause error) error {
		if err := m.St.Update(func(s *state.State) { s.OSTrial = nil }); err != nil {
			log.Printf("os: clearing the trial record: %v", err)
		}
		return cause
	}
	dir, unmount, err := m.mountP1(ctx, false)
	if err != nil {
		return clear(err)
	}
	armErr := m.FW.Arm(ctx, dir, res.Slot)
	if err := unmount(); armErr == nil {
		armErr = err
	}
	if armErr != nil {
		return clear(fmt.Errorf("arm the trial: %w", armErr))
	}
	if err := m.StopContainer(ctx); err != nil {
		log.Printf("os: stopping the container before the trial reboot: %v (going on)", err)
	}
	log.Printf("os: OS %s is in slot %s; rebooting into its trial", res.Version, res.Slot)
	if err := m.FW.Reboot(ctx); err != nil {
		m.FW.Disarm(ctx)
		return clear(fmt.Errorf("reboot into the trial: %w", err))
	}
	return nil
}

// Reconcile runs at every start of the updater, before a trial is decided. A trial record that is still there on a boot of the
// committed slot means the trial did not commit: it hung, lost power, never started, or failed and rebooted. It is recorded as a
// failure (shown in the status) and the version is blacklisted. On arm64 it also finishes an interrupted config.txt rewrite.
func (m *Manager) Reconcile(ctx context.Context) {
	b := m.boot()
	if pi, ok := m.FW.(Pi); ok {
		if dir, unmount, err := m.mountP1(ctx, false); err == nil {
			_, has := os.Stat(filepath.Join(dir, "config.bak"))
			unmount()
			if has == nil {
				if dir, unmount, err := m.mountP1(ctx, true); err == nil {
					what, err := pi.Recover(dir)
					unmount()
					log.Printf("os: config.bak found: %s (%v)", what, err)
				}
			}
		}
	}
	st := m.St.Get()
	if !b.Trial() && st.OSTrial != nil {
		t := st.OSTrial
		why := fmt.Sprintf("the trial of %s in slot %s did not commit; the committed slot %s is running again", t.Version, t.Slot, b.Committed)
		if t.Attempts == 0 {
			why += " (the trial boot never started the updater)"
		}
		m.recordFailure(t.Version, why)
	}
	if !b.Trial() && st.Slots[b.Slot] != m.Version && m.Version != "" {
		m.St.Update(func(s *state.State) {
			if s.Slots == nil {
				s.Slots = map[string]string{}
			}
			s.Slots[b.Slot] = m.Version
		})
	}
}

func (m *Manager) recordFailure(version, reason string) {
	log.Printf("os: trial of %s failed: %s", version, reason)
	if err := m.St.Update(func(s *state.State) {
		now := m.Clock.Now()
		s.OSFailure = &state.OSFailure{Version: version, Reason: reason, At: now}
		s.OSBlacklist[version] = state.Blacklisted{Reason: reason, At: now}
		s.OSTrial = nil
	}); err != nil {
		log.Printf("os: cannot record the failure: %v (the committed slot's updater will)", err)
	}
}

// RunTrial decides a trial boot and returns when it committed. On failure it records the reason, blacklists the version, puts the
// firmware's default back on the committed slot if a half-finished commit had moved it, and reboots; it does not return then
// (it waits for the reboot, and the watchdog, which it stops feeding, is the backstop).
func (m *Manager) RunTrial(ctx context.Context) error {
	b := m.boot()
	st := m.St.Get()
	t := st.OSTrial
	if t == nil { // the record is lost (state replaced?): decide on what is known, which is this boot
		t = &state.OSTrial{Version: m.Version, Slot: b.Slot}
	}
	now := m.Clock.Now()
	// A commit that lost power between the firmware write and amplipi/committed leaves the firmware booting the new slot: that is a
	// trial that commits again, not a second attempt.
	half := false
	if dir, unmount, err := m.mountP1(ctx, false); err == nil {
		if def, err := m.FW.Default(ctx, dir); err == nil && def == b.Slot {
			half = true
		}
		unmount()
	}
	attempts := t.Attempts + 1
	if half {
		attempts = 1
	}
	rec := *t
	rec.Attempts = attempts
	if rec.StartedAt == nil || half {
		rec.StartedAt = &now
	}
	if err := m.St.Update(func(s *state.State) { s.OSTrial = &rec }); err != nil {
		log.Printf("os: cannot record the attempt: %v", err)
	}
	var dev wdt.Device
	if m.OpenWatchdog != nil {
		var err error
		if dev, err = m.OpenWatchdog(); err != nil {
			log.Printf("os: no watchdog (%v): the trial deadline is the only protection", err)
			dev = nil
		} else if err := dev.SetTimeout(WatchdogSeconds); err != nil {
			log.Printf("os: watchdog timeout: %v", err)
		}
	}
	feed := func() {
		if dev != nil {
			if err := dev.Keepalive(); err != nil {
				log.Printf("os: feeding the watchdog: %v", err)
			}
		}
	}
	feed()
	// A commit that failed after its firmware write (BootOrder set, then the fallback loader copy hit ENOSPC) leaves the firmware booting
	// this slot just like a power cut does, so it is reverted the same way.
	fail := func(reason string, firmwareMayHaveMoved bool) error {
		m.recordFailure(rec.Version, reason)
		if half || firmwareMayHaveMoved {
			m.revert(ctx, b)
		}
		log.Printf("os: rebooting into the committed slot")
		if err := m.Reboot(ctx); err != nil {
			log.Printf("os: reboot: %v (the watchdog will reset the machine)", err)
		}
		for i := 0; i < 5; i++ { // the reboot is on its way; the watchdog is not fed any more, so it ends this even if the reboot hangs
			if m.Clock.Sleep(ctx, time.Minute) != nil {
				break
			}
		}
		return errors.New(reason)
	}
	if rec.Slot != b.Slot {
		return fail(fmt.Sprintf("the trial record is for slot %s, but slot %s booted", rec.Slot, b.Slot), false)
	}
	if attempts > 1 {
		return fail(fmt.Sprintf("attempt %d: the trial was already tried and the machine came back here", attempts), false)
	}
	deadline := now.Add(TrialDeadline)
	last := errors.New("not checked yet")
	for {
		if err := m.gate(ctx); err == nil {
			break
		} else {
			last = err
		}
		if !m.Clock.Now().Before(deadline) {
			return fail(fmt.Sprintf("the commit checks did not pass within %v: %v", TrialDeadline, last), false)
		}
		feed()
		if err := m.Clock.Sleep(ctx, TrialTick); err != nil {
			return err
		}
	}
	if err := m.commit(ctx, rec); err != nil {
		return fail(fmt.Sprintf("commit: %v", err), true)
	}
	if dev != nil {
		if err := dev.MagicClose(); err != nil {
			log.Printf("os: stopping the watchdog: %v", err)
		}
	}
	return nil
}

// gate is the commit condition: the updater's own checks and the last known-good container, both healthy.
func (m *Manager) gate(ctx context.Context) error {
	if m.HostChecks != nil {
		if err := m.HostChecks(ctx); err != nil {
			return fmt.Errorf("updater healthcheck: %w", err)
		}
	}
	if m.Container != nil {
		if err := m.Container(ctx); err != nil {
			return fmt.Errorf("known-good container: %w", err)
		}
	}
	return nil
}

// commit writes the firmware's record first and amplipi/committed last, then the state.
func (m *Manager) commit(ctx context.Context, t state.OSTrial) error {
	b := m.boot()
	dir, unmount, err := m.mountP1(ctx, true)
	if err != nil {
		return err
	}
	err = func() error {
		if err := m.FW.Commit(ctx, dir, t.Slot, b.Committed); err != nil {
			return err
		}
		return writeCommitted(dir, t.Slot)
	}()
	if uerr := unmount(); err == nil {
		err = uerr
	}
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.Boot.Committed = t.Slot
	m.mu.Unlock()
	for name, v := range map[string]string{"committed": t.Slot, "trial": "0"} { // the initramfs's files follow the new truth
		if err := state.WriteFileAtomic(filepath.Join(m.RunDir, name), []byte(v+"\n"), 0o644); err != nil {
			log.Printf("os: updating %s: %v", name, err)
		}
	}
	if err := m.St.Update(func(s *state.State) {
		s.OSTrial = nil
		s.OSKnownGood = append(s.OSKnownGood, t.Version)
		if s.Slots == nil {
			s.Slots = map[string]string{}
		}
		s.Slots[t.Slot], s.Slots[b.Committed] = t.Version, t.FromVersion
	}); err != nil {
		log.Printf("os: committed, but the state is not written: %v", err)
	}
	log.Printf("os: OS %s committed in slot %s", t.Version, t.Slot)
	return nil
}

// revert puts the firmware's default back on the committed slot (after a failed trial that a half-finished commit had made the
// default), so the reboot that follows does not boot the failed slot again.
func (m *Manager) revert(ctx context.Context, b Boot) {
	dir, unmount, err := m.mountP1(ctx, true)
	if err != nil {
		log.Printf("os: revert: %v", err)
		return
	}
	defer unmount()
	if err := m.FW.Commit(ctx, dir, b.Committed, b.Slot); err != nil {
		log.Printf("os: revert the firmware default to slot %s: %v", b.Committed, err)
	}
}
