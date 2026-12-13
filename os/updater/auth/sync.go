package auth

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/run"
)

// Side is one place that holds a `pi` password hash: the host or a running container.
type Side interface {
	Name() string
	Hash() (string, error)
	Apply(ctx context.Context, hash string) error
}

// ShadowSide reads a shadow file directly (no exec) and applies hashes through a command.
type ShadowSide struct {
	SideName string
	Shadow   string
	ApplyFn  func(ctx context.Context, hash string) error
}

// Name implements Side.
func (s ShadowSide) Name() string { return s.SideName }

// Hash implements Side.
func (s ShadowSide) Hash() (string, error) { return ShadowHash(s.Shadow, "pi") }

// Apply implements Side.
func (s ShadowSide) Apply(ctx context.Context, h string) error { return s.ApplyFn(ctx, h) }

// HostSide applies with `chpasswd -e` with pi:<hash> on stdin, never through a shell.
func HostSide(r run.Runner, shadow string) Side {
	return ShadowSide{"host", shadow, func(ctx context.Context, h string) error {
		_, err := r.Run(ctx, 20*time.Second, []byte("pi:"+h+"\n"), "chpasswd", "-e")
		return err
	}}
}

// ContainerSide applies with usermod -p inside the instance (the hash is one argument) and reads its rootfs shadow from the host.
func ContainerSide(r run.Runner, lxcPath, instance, rootfs string) Side {
	return ShadowSide{"container", filepath.Join(rootfs, "etc/shadow"), func(ctx context.Context, h string) error {
		_, err := r.Run(ctx, 30*time.Second, nil, "lxc-attach", "-P", lxcPath, "--clear-env", "-n", instance, "--", "usermod", "-p", h, "pi")
		return err
	}}
}

// Report is what one sync pass did, for the status.
type Report struct {
	Changed  string   // "host", "container" or ""
	Rejected []string // sides whose hash was not $6$ and was replaced by the stored one
	Errors   []string
}

// Syncer copies a password changed with passwd on one side to the other and to the store.
type Syncer struct {
	Store *Store
	Host  Side
	// Container returns the running, already synced instance's side, or nil. A rolled-back older instance is never read
	// before the stored hash was applied to it (review B4).
	Container func() Side

	mu      sync.Mutex
	pending bool // the stored hash was changed through the API but not applied everywhere yet
}

// Once is one pass: reads only, unless a hash differs from the stored one.
func (s *Syncer) Once(ctx context.Context) Report {
	var rep Report
	s.mu.Lock()
	retry := s.pending
	s.mu.Unlock()
	if retry { // a side still has the old hash: finish applying the new one instead of adopting the old one as a passwd change
		if err := s.ApplyAll(ctx); err != nil {
			rep.Errors = append(rep.Errors, err.Error())
		}
		return rep
	}
	stored := s.Store.Hash()
	type seen struct {
		side    Side
		hash    string
		changed bool
	}
	var sides []*seen
	for _, side := range []Side{s.Host, s.Container()} {
		if side == nil {
			continue
		}
		h, err := side.Hash()
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", side.Name(), err))
			continue
		}
		x := &seen{side: side, hash: h, changed: h != stored}
		if x.changed && !IsSHA512Crypt(h) {
			// shadow files also hold "!" or "*" (locked) and yescrypt: do not adopt them, restore the stored hash
			log.Printf("auth: the %s password hash is not $6$ (%.4s...), re-applying the stored one", side.Name(), h)
			rep.Rejected = append(rep.Rejected, side.Name())
			if err := side.Apply(ctx, stored); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", side.Name(), err))
			}
			continue
		}
		sides = append(sides, x)
	}
	var winner *seen
	for _, x := range sides {
		if x.changed && (winner == nil || x.side.Name() == "container") {
			if winner != nil && winner.hash != x.hash {
				log.Printf("auth: both the host and the container password changed, the container's wins")
			}
			winner = x
		}
	}
	if winner == nil {
		return rep
	}
	if err := s.Store.SetHash(winner.hash); err != nil {
		rep.Errors = append(rep.Errors, err.Error())
		return rep
	}
	rep.Changed = winner.side.Name()
	log.Printf("auth: the %s password was changed with passwd; copying it to the other side", rep.Changed)
	for _, x := range sides {
		if x != winner && x.hash != winner.hash {
			if err := x.side.Apply(ctx, winner.hash); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", x.side.Name(), err))
			}
		}
	}
	return rep
}

// ApplyAll sets the stored hash on every given side (after a change through the API).
func (s *Syncer) ApplyAll(ctx context.Context) error {
	h := s.Store.Hash()
	var first error
	defer func() {
		s.mu.Lock()
		s.pending = first != nil
		s.mu.Unlock()
	}()
	for _, side := range []Side{s.Host, s.Container()} {
		if side == nil {
			continue
		}
		if err := side.Apply(ctx, h); err != nil && first == nil {
			first = fmt.Errorf("%s: %w", side.Name(), err)
		}
	}
	return first
}

func readIfExists(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}
