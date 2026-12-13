package container

import (
	"context"
	"fmt"
	"log"
	"time"
)

const (
	pollInterval       = 30 * time.Second
	failuresToRestart  = 3
	restartsToRollback = 3
	restartWindow      = 15 * time.Minute
	maxBackoff         = 15 * time.Minute
)

// Monitor polls the running container and restarts or rolls it back. Tick is one poll, so tests drive it with a fake clock.
type Monitor struct {
	M        *Manager
	failures int
	restarts []time.Time
	backoff  time.Duration
	notUntil time.Time // no restart before this (backoff while the only known-good version keeps failing)
	// Failing is set while the container is unhealthy and no rollback target exists.
	Failing    bool
	LastHealth time.Time
	LastError  string
}

// Run polls every 30 s until ctx ends.
func (mo *Monitor) Run(ctx context.Context) {
	for {
		if err := mo.M.Clock.Sleep(ctx, pollInterval); err != nil {
			return
		}
		mo.Tick(ctx)
	}
}

// Tick is one health poll. A stopped instance counts as a failure. Three failures in a row restart it; three restarts within 15
// minutes roll back to the previous instance (when it exists and the current one is not the only known-good version), restoring
// the config backup and blacklisting the current version.
func (mo *Monitor) Tick(ctx context.Context) {
	m := mo.M
	m.Op.Lock()
	defer m.Op.Unlock()
	version, _, _ := m.Running()
	if version == "" && (m.St.Get().Installed == "" || m.Halted()) {
		return // nothing installed yet (first install pending) or stopped on purpose
	}
	// otherwise a start that failed before lxc-start (no host address, a write error) counts as failures, so it is retried
	err := m.Healthy(ctx)
	if err == nil {
		mo.failures, mo.Failing, mo.LastError = 0, false, ""
		mo.LastHealth = m.Clock.Now()
		return
	}
	mo.LastError = err.Error()
	mo.failures++
	log.Printf("container: health check failed (%d in a row): %v", mo.failures, err)
	if mo.failures < failuresToRestart {
		return
	}
	now := m.Clock.Now()
	keep := mo.restarts[:0]
	for _, t := range mo.restarts {
		if now.Sub(t) < restartWindow {
			keep = append(keep, t)
		}
	}
	mo.restarts = keep
	st := m.St.Get()
	canRollback := st.Previous != "" && st.IsKnownGood(st.Previous)
	if len(mo.restarts) >= restartsToRollback && canRollback {
		mo.restarts, mo.failures = nil, 0
		reason := fmt.Sprintf("%d restarts within %v did not make it healthy", restartsToRollback, restartWindow)
		if err := m.Rollback(ctx, true, reason); err != nil {
			log.Printf("container: automatic rollback: %v", err)
		}
		return
	}
	if now.Before(mo.notUntil) {
		return
	}
	mo.failures = 0
	mo.restarts = append(mo.restarts, now)
	if !canRollback && len(mo.restarts) >= restartsToRollback {
		// the current version is the only known-good one: keep restarting with backoff and report failing
		mo.Failing = true
		if mo.backoff == 0 {
			mo.backoff = time.Minute
		} else if mo.backoff *= 2; mo.backoff > maxBackoff {
			mo.backoff = maxBackoff
		}
		mo.notUntil = now.Add(mo.backoff)
	}
	if err := m.Restart(ctx); err != nil {
		log.Printf("container: restart: %v", err)
	}
}
