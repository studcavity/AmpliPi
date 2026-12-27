package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/studcavity/AmpliPi/os/updater/auth"
)

// maxKeysFile bounds the authorized_keys the API accepts.
const maxKeysFile = 64 << 10

var keyTypes = []string{"ssh-ed25519 ", "ssh-rsa ", "ecdsa-sha2-nistp256 ", "ecdsa-sha2-nistp384 ", "ecdsa-sha2-nistp521 ",
	"sk-ssh-ed25519@openssh.com ", "sk-ecdsa-sha2-nistp256@openssh.com "}

// ValidateAuthorizedKeys accepts only blank lines, comments and lines that start with a known key type: no options such as
// command= or from=, which could turn a key into something else.
func ValidateAuthorizedKeys(text string) error {
	if len(text) > maxKeysFile {
		return fmt.Errorf("%w: more than %d bytes", ErrBadRequest, maxKeysFile)
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ok := false
		for _, t := range keyTypes {
			if strings.HasPrefix(line, t) {
				ok = true
			}
		}
		if !ok || strings.ContainsAny(line, "\x00") {
			return fmt.Errorf("%w: line %d does not start with a known key type", ErrBadRequest, i+1)
		}
	}
	return nil
}

// SSHKeys returns the host pi user's authorized_keys.
func (d *Daemon) SSHKeys() (string, error) {
	b, err := os.ReadFile(d.Cfg.SSHKeysFile)
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(b), err
}

// SetSSHKeys replaces them. The file is bind-mounted over /home/pi/.ssh/authorized_keys, and a rename would leave the mount showing
// the old inode, so it is rewritten in place and synced (shortcut: not atomic; a power cut mid-write can leave a truncated key
// file, repaired by writing it again over the console or SSH with a password).
func (d *Daemon) SetSSHKeys(text string) error {
	if err := ValidateAuthorizedKeys(text); err != nil {
		return err
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	f, err := os.OpenFile(d.Cfg.SSHKeysFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ChangePassword sets a new system password after checking the current one: it stores the hash and applies it to both sides.
// (Exception to the ground rule: the passwords travel in clear. Changing it with passwd over SSH is the path that follows the rule.)
func (d *Daemon) ChangePassword(ctx context.Context, current, next string) error {
	if !d.Auth.Check(current) {
		return fmt.Errorf("%w: the current password is wrong", auth.ErrUnauthorized)
	}
	if len(next) < 8 {
		return fmt.Errorf("%w: the new password needs at least 8 characters", ErrBadRequest)
	}
	if strings.ContainsAny(next, "\n\r\x00") {
		return fmt.Errorf("%w: the new password has control characters", ErrBadRequest)
	}
	h, err := auth.Hash(next)
	if err != nil {
		return err
	}
	if err := d.Auth.SetHash(h); err != nil {
		return err
	}
	if err := d.Syncer.ApplyAll(ctx); err != nil {
		return errors.New("saved, but applying it failed: " + err.Error())
	}
	return nil
}
