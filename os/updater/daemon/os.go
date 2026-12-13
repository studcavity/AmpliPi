package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/studcavity/AmpliPi/os/updater/host"
	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// osArch is the OS build's architecture name for this updater's Go architecture.
func (d *Daemon) osArch() string {
	if d.Cfg.Arch == "amd64" {
		return "x86_64"
	}
	return d.Cfg.Arch
}

func (d *Daemon) osSupported() bool {
	s, _ := d.OS.Status()["supported"].(bool)
	return s
}

func (d *Daemon) listOS(ctx context.Context) ([]release.Release, error) {
	src, err := d.NewSource(d.Settings.Get().Source)
	if err != nil {
		return nil, err
	}
	rels, err := src.List(ctx)
	if err != nil {
		return nil, err
	}
	cands, skipped := release.CandidatesOS(rels, d.osArch())
	d.mu.Lock()
	for tag, why := range skipped {
		if d.skipped[tag] != why {
			log.Printf("release %s skipped: %s", tag, why)
			d.skipped[tag] = why
		}
	}
	d.mu.Unlock()
	return cands, nil
}

// osCandidate says whether an OS release may be installed now: newer than the running OS, not blacklisted.
func (d *Daemon) osCandidate(c release.Release, st state.State) bool {
	v := release.OSVersion(c.Tag)
	return !st.IsOSBlacklisted(v) && release.CompareVersions(v, d.Cfg.Host.OSVersion()) > 0
}

// CheckOS looks for a newer OS release. mode is auto_update.os: off only records what is available, download also downloads and
// verifies it, apply installs it and reboots into its trial. Nothing is done while a trial is running or waiting.
func (d *Daemon) CheckOS(ctx context.Context, mode string) error {
	if !d.osSupported() {
		return nil
	}
	cands, err := d.listOS(ctx)
	if err != nil {
		return err
	}
	st := d.State.Get()
	var newest *release.Release
	for i := range cands {
		if d.osCandidate(cands[i], st) {
			newest = &cands[i]
			break
		}
	}
	d.mu.Lock()
	d.availableOS = ""
	if newest != nil {
		d.availableOS = release.OSVersion(newest.Tag)
	}
	d.mu.Unlock()
	if newest == nil || mode == state.Off || d.OS.InTrial() || st.OSTrial != nil {
		return nil
	}
	vf, err := d.Fetcher.FetchOS(ctx, *newest, d.osArch())
	if err != nil {
		return err
	}
	if mode == state.Apply {
		return d.installOS(ctx, vf)
	}
	return nil // download mode: the verified file waits for POST /api/os/apply
}

// ApplyOS installs an OS version (the newest if empty), downloading and verifying it first, and reboots into its trial.
func (d *Daemon) ApplyOS(ctx context.Context, version string) error {
	if !d.osSupported() {
		return fmt.Errorf("%w: %v", ErrBadRequest, host.ErrNoOS)
	}
	cands, err := d.listOS(ctx)
	if err != nil {
		return err
	}
	st := d.State.Get()
	for _, c := range cands {
		v := release.OSVersion(c.Tag)
		if version != "" && v != version {
			continue
		}
		if version == "" && !d.osCandidate(c, st) {
			continue
		}
		if version != "" && st.IsOSBlacklisted(v) {
			return fmt.Errorf("%w: OS %s failed its trial and is blacklisted; unblacklist it first", ErrBadRequest, v)
		}
		vf, err := d.Fetcher.FetchOS(ctx, c, d.osArch())
		if err != nil {
			d.setErr(err)
			return err
		}
		return d.installOS(ctx, vf)
	}
	return fmt.Errorf("no OS release %q found", version)
}

// installOS runs the manager's install (which ends with a reboot). One OS install at a time; the container keeps running until the
// archive is written, and the manager stops it before the reboot.
func (d *Daemon) installOS(ctx context.Context, vf release.VerifiedFile) error {
	if !d.osMu.TryLock() {
		return ErrBusy
	}
	defer d.osMu.Unlock()
	if d.OS.InTrial() {
		return fmt.Errorf("%w: a trial boot is in progress", ErrBadRequest)
	}
	err := d.OS.Install(ctx, vf)
	if err == nil {
		vf.Remove() // not reached on a unit (the reboot comes first); keeps test hosts tidy
	}
	d.setErr(err)
	return err
}

// UnblacklistOS lets an OS version be installed again.
func (d *Daemon) UnblacklistOS(version string) error {
	if !d.State.Get().IsOSBlacklisted(version) {
		return fmt.Errorf("%w: OS %s is not blacklisted", ErrBadRequest, version)
	}
	return d.State.Update(func(s *state.State) { delete(s.OSBlacklist, version) })
}

// hostCheck is the trial's commit gate for the updater itself: the data partition and the network (the same checks as /healthcheck,
// where the container is only reported).
func (d *Daemon) hostCheck(context.Context) error {
	h := d.Cfg.Host.Healthy(d.Cfg.Version, host.Check{OK: true})
	if h.Status == "ok" {
		return nil
	}
	var bad []string
	for name, c := range h.Checks {
		if !c.OK && name != "container" {
			bad = append(bad, name+": "+c.Detail)
		}
	}
	return errors.New(strings.Join(bad, "; "))
}

// knownGoodContainer is the trial's other commit condition: the container version that was last installed healthy comes up
// healthy on this OS. With no container installed there is nothing to test (a unit that has never completed its first install).
func (d *Daemon) knownGoodContainer(ctx context.Context) error {
	if d.State.Get().Installed == "" {
		return nil
	}
	return d.M.Healthy(ctx)
}

// HostCheck and KnownGoodContainer are the gate's two checks, for the OS manager built in main.
func (d *Daemon) HostCheck(ctx context.Context) error          { return d.hostCheck(ctx) }
func (d *Daemon) KnownGoodContainer(ctx context.Context) error { return d.knownGoodContainer(ctx) }

// StopContainer stops the container (60 s, then force) and keeps the monitor from starting it again: before an OS reboot.
func (d *Daemon) StopContainer(ctx context.Context) error {
	d.M.Op.Lock()
	defer d.M.Op.Unlock()
	return d.M.StopRunning(ctx)
}

// SetOS installs the OS manager (built from the daemon's own stop and health functions, so after New).
func (d *Daemon) SetOS(m host.OSManager) { d.OS = m }

// runOS is the OS part of the start-up: record a trial that did not commit, then decide this boot's trial. While a trial is
// undecided nothing else changes the system: no container check or install, no monitor restart.
func (d *Daemon) runOS(ctx context.Context) {
	d.OS.Reconcile(ctx)
	if d.OS.InTrial() {
		if err := d.OS.RunTrial(ctx); err != nil {
			log.Printf("os trial: %v", err)
		}
	}
}
