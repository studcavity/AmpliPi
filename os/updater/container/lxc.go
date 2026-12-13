package container

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/run"
)

// LXC drives instances. Everything that talks to lxc-* goes through it so tests use a fake.
type LXC interface {
	Start(ctx context.Context, instance string) error
	// Stop asks the container to shut down for up to grace, then kills it.
	Stop(ctx context.Context, instance string, grace time.Duration) error
	State(ctx context.Context, instance string) (string, error) // RUNNING, STOPPED, ...
	IP(ctx context.Context, instance string) (string, error)    // "" until it has an address
}

// CLI is the LXC command-line tools.
type CLI struct {
	R    run.Runner
	Path string // -P
}

// Start runs lxc-start in the background and waits until the container is RUNNING.
func (c CLI) Start(ctx context.Context, instance string) error {
	if _, err := c.R.Run(ctx, 60*time.Second, nil, "lxc-start", "-P", c.Path, "-n", instance, "-d"); err != nil {
		return err
	}
	_, err := c.R.Run(ctx, 40*time.Second, nil, "lxc-wait", "-P", c.Path, "-n", instance, "-s", "RUNNING", "-t", "30")
	return err
}

// Stop is lxc-stop -t grace, then lxc-stop -k.
func (c CLI) Stop(ctx context.Context, instance string, grace time.Duration) error {
	if st, err := c.State(ctx, instance); err == nil && st == "STOPPED" {
		return nil
	}
	secs := fmt.Sprint(int(grace.Seconds()))
	if _, err := c.R.Run(ctx, grace+30*time.Second, nil, "lxc-stop", "-P", c.Path, "-n", instance, "-t", secs); err == nil {
		return nil
	}
	_, err := c.R.Run(ctx, 30*time.Second, nil, "lxc-stop", "-P", c.Path, "-n", instance, "-k")
	return err
}

// State is `lxc-info -sH`.
func (c CLI) State(ctx context.Context, instance string) (string, error) {
	out, err := c.R.Run(ctx, 10*time.Second, nil, "lxc-info", "-P", c.Path, "-n", instance, "-sH")
	return strings.TrimSpace(string(out)), err
}

// IP is the first address of `lxc-info -iH`.
func (c CLI) IP(ctx context.Context, instance string) (string, error) {
	out, err := c.R.Run(ctx, 10*time.Second, nil, "lxc-info", "-P", c.Path, "-n", instance, "-iH")
	if err != nil {
		return "", err
	}
	for _, f := range strings.Fields(string(out)) {
		if !strings.Contains(f, ":") { // IPv4 only: the health check URL is built from it
			return f, nil
		}
	}
	return "", nil
}
