// Package run is the one place the updater starts external commands: a context timeout, captured stderr in errors,
// and a fake for tests.
package run

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Runner runs a command and returns its stdout.
type Runner interface {
	Run(ctx context.Context, timeout time.Duration, stdin []byte, name string, args ...string) ([]byte, error)
}

// Exec runs real commands.
type Exec struct{}

// Run implements Runner. Arguments are never passed through a shell.
func (Exec) Run(ctx context.Context, timeout time.Duration, stdin []byte, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if ctx.Err() != nil {
			return out.Bytes(), fmt.Errorf("%s: %w (stderr: %s)", name, ctx.Err(), msg)
		}
		return out.Bytes(), fmt.Errorf("%s %s: %w (stderr: %s)", name, strings.Join(args, " "), err, msg)
	}
	return out.Bytes(), nil
}

// Call is a recorded command of a Fake.
type Call struct {
	Name  string
	Args  []string
	Stdin string
}

// String is "name arg arg" (stdin is not shown).
func (c Call) String() string { return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " ")) }

// Fake records calls and answers them with Handle (nil Handle: empty output, no error).
type Fake struct {
	mu     sync.Mutex
	Calls  []Call
	Handle func(c Call) ([]byte, error)
}

// Run implements Runner.
func (f *Fake) Run(_ context.Context, _ time.Duration, stdin []byte, name string, args ...string) ([]byte, error) {
	c := Call{Name: name, Args: append([]string(nil), args...), Stdin: string(stdin)}
	f.mu.Lock()
	f.Calls = append(f.Calls, c)
	h := f.Handle
	f.mu.Unlock()
	if h == nil {
		return nil, nil
	}
	return h(c)
}

// Lines returns the recorded calls as strings.
func (f *Fake) Lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var l []string
	for _, c := range f.Calls {
		l = append(l, c.String())
	}
	return l
}
