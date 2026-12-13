package daemon

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/studcavity/AmpliPi/os/updater/container"
	"github.com/studcavity/AmpliPi/os/updater/release"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// list returns the container releases for this architecture.
func (d *Daemon) list(ctx context.Context) ([]release.Release, error) {
	src, err := d.NewSource(d.Settings.Get().Source)
	if err != nil {
		return nil, err
	}
	rels, err := src.List(ctx)
	if err != nil {
		return nil, err
	}
	cands, skipped := release.Candidates(rels, d.Cfg.Arch)
	d.mu.Lock()
	for tag, why := range skipped {
		if d.skipped[tag] != why {
			log.Printf("release %s skipped: %s", tag, why) // logged once
			d.skipped[tag] = why
		}
	}
	d.mu.Unlock()
	return cands, nil
}

// Check looks for new releases and acts on mode: off only records what is available, download also downloads and verifies the
// newest one, apply installs it. A release that needs a newer OS, or that no trusted key verifies, is never installed here.
func (d *Daemon) Check(ctx context.Context, mode string) error {
	cands, err := d.list(ctx)
	d.mu.Lock()
	d.lastCheck = d.Cfg.Now()
	d.mu.Unlock()
	if err != nil {
		d.setErr(err)
		return err
	}
	st := d.State.Get()
	if err := d.State.Update(func(s *state.State) { s.LastCheck = d.Cfg.Now() }); err != nil {
		log.Printf("state: %v", err)
	}
	var newest *release.Release
	for i := range cands {
		if !st.IsBlacklisted(cands[i].Tag) && release.CompareVersions(cands[i].Tag, st.Installed) > 0 {
			newest = &cands[i]
			break
		}
	}
	d.mu.Lock()
	d.available = ""
	d.needsOS = ""
	if newest != nil {
		d.available = newest.Tag
	}
	d.mu.Unlock()
	if newest == nil {
		d.setErr(nil)
		return nil
	}
	if mode == state.Off {
		return nil
	}
	// the newest release may need a newer OS or be unverifiable: report it and fall back to the next candidate
	for i := range cands {
		c := cands[i]
		if st.IsBlacklisted(c.Tag) || release.CompareVersions(c.Tag, st.Installed) <= 0 {
			continue
		}
		vf, err := d.Fetcher.Fetch(ctx, c)
		var needs *release.NeedsOSError
		var unv *release.UnverifiedError
		switch {
		case errors.As(err, &needs):
			d.mu.Lock()
			d.needsOS = needs.MinOS
			d.mu.Unlock()
			log.Printf("release %s needs OS %s (running %s): skipped", c.Tag, needs.MinOS, d.Cfg.Host.OSVersion())
			continue
		case errors.As(err, &unv):
			d.mu.Lock()
			d.held = release.ListHeld(d.Fetcher.Dir)
			d.mu.Unlock()
			d.setErr(err)
			return err // never applied automatically; the user decides
		case err != nil:
			d.setErr(err)
			return err
		}
		d.mu.Lock()
		d.held = release.ListHeld(d.Fetcher.Dir)
		d.mu.Unlock()
		d.setErr(nil)
		if mode == state.Apply {
			return d.install(ctx, vf)
		}
		return nil // download mode: the verified file waits for POST /api/container/apply
	}
	return nil
}

func (d *Daemon) install(ctx context.Context, vf release.VerifiedFile) error {
	d.M.Op.Lock()
	defer d.M.Op.Unlock()
	err := d.M.Install(ctx, vf)
	d.setErr(err)
	return err
}

// Apply installs a version (newest if empty), downloading and verifying it first. An image that needs a newer OS is refused.
func (d *Daemon) Apply(ctx context.Context, version string) error {
	cands, err := d.list(ctx)
	if err != nil {
		return err
	}
	st := d.State.Get()
	for _, c := range cands {
		if version != "" && c.Tag != version {
			continue
		}
		if version == "" && (st.IsBlacklisted(c.Tag) || release.CompareVersions(c.Tag, st.Installed) <= 0) {
			continue
		}
		vf, err := d.Fetcher.Fetch(ctx, c)
		var needs *release.NeedsOSError
		if errors.As(err, &needs) {
			d.mu.Lock()
			d.needsOS = needs.MinOS
			d.mu.Unlock()
		}
		if err != nil {
			d.setErr(err)
			return err
		}
		return d.install(ctx, vf)
	}
	return fmt.Errorf("no release %q found", version)
}

// ErrBadRequest marks errors the API answers with 400 or 409.
var ErrBadRequest = errors.New("bad request")

// ApplyUnverified installs the held download after the user typed the first 8 hex digits of its SHA-256. This is the only caller
// of release.UserConfirmed.
func (d *Daemon) ApplyUnverified(ctx context.Context, kind, version, prefix string) error {
	vf, err := release.UserConfirmed(d.Fetcher.Dir, kind, version, prefix)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	log.Printf("WARNING: installing container %s that no trusted key verified; the user confirmed SHA-256 %s", version, vf.SHA256())
	d.State.Update(func(s *state.State) {
		s.Events = append(s.Events, state.Event{At: d.Cfg.Now(), Kind: "unverified_install",
			Detail: fmt.Sprintf("container %s, sha256 %s, installed after the user typed its first 8 hex digits", version, vf.SHA256())})
	})
	err = d.install(ctx, vf)
	d.mu.Lock()
	d.held = release.ListHeld(d.Fetcher.Dir)
	d.mu.Unlock()
	return err
}

// Restart restarts the container.
func (d *Daemon) Restart(ctx context.Context) error {
	d.M.Op.Lock()
	defer d.M.Op.Unlock()
	return d.M.Restart(ctx)
}

// Rollback switches to the previous instance.
func (d *Daemon) Rollback(ctx context.Context, restoreConfig bool) error {
	d.M.Op.Lock()
	defer d.M.Op.Unlock()
	return d.M.Rollback(ctx, restoreConfig, "manual rollback")
}

// Unblacklist lets a version be installed again.
func (d *Daemon) Unblacklist(version string) error {
	if !d.State.Get().IsBlacklisted(version) {
		return fmt.Errorf("%w: %s is not blacklisted", ErrBadRequest, version)
	}
	return d.State.Update(func(s *state.State) { delete(s.Blacklist, version) })
}

// SetSettings validates and saves the settings.
func (d *Daemon) SetSettings(s state.Settings) error {
	if err := d.Settings.Set(s); err != nil {
		return fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	return nil
}

var _ = container.Instance

// Held lists the downloads that no trusted key verified, for GET /api/unverified.
func (d *Daemon) Held() []release.Held {
	h := release.ListHeld(d.Fetcher.Dir)
	if h == nil {
		return []release.Held{}
	}
	return h
}

// CheckUnverified validates the typed prefix without installing (a wrong prefix is answered at once).
func (d *Daemon) CheckUnverified(kind, version, prefix string) (string, error) {
	vf, err := release.UserConfirmed(d.Fetcher.Dir, kind, version, prefix)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	return vf.SHA256(), nil
}
