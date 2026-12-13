package release

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/studcavity/AmpliPi/os/updater/sig"
	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Trust is the set of release keys: the ones in the read-only OS image, plus keys endorsed by a trusted key during a rotation.
type Trust struct {
	SquashDir   string // /etc/amplipi-updater/keys
	EndorsedDir string // /var/lib/amplipi-updater/keys/endorsed
}

// Keys returns the raw public keys that may sign releases, and their ids. Endorsed keys are re-verified link by link on every
// call, so a key whose chain does not reach a key in the OS image is not trusted, whatever is on disk.
func (t Trust) Keys() ([][]byte, []string) {
	keys, err := sig.LoadTrustedKeys(t.SquashDir)
	if err != nil {
		log.Printf("release: %v: no release can be verified", err)
		keys = nil
	}
	type pending struct {
		pub, sig []byte
		name     string
	}
	var todo []pending
	files, _ := filepath.Glob(filepath.Join(t.EndorsedDir, "*.pub"))
	for _, f := range files {
		pub, err1 := readPub(f)
		s, err2 := os.ReadFile(f + ".sig")
		if err1 != nil || err2 != nil {
			log.Printf("release: ignoring endorsed key %s: unreadable", f)
			continue
		}
		todo = append(todo, pending{pub, s, filepath.Base(f)})
	}
	for changed := true; changed; {
		changed = false
		rest := todo[:0]
		for _, p := range todo {
			if sig.VerifyEndorsement(keys, p.pub, p.sig) == nil {
				keys = append(keys, p.pub)
				changed = true
			} else {
				rest = append(rest, p)
			}
		}
		todo = rest
	}
	for _, p := range todo {
		log.Printf("release: endorsed key %s does not chain to a trusted key, ignored", p.name)
	}
	ids := make([]string, len(keys))
	for i, k := range keys {
		ids[i] = sig.KeyID(k)
	}
	return keys, ids
}

func readPub(path string) ([]byte, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
}

// Endorse saves newPub (base64 text, as released) with its endorsement if a currently trusted key signed it.
func (t Trust) Endorse(newPubText, endorsement []byte) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(newPubText)))
	if err != nil {
		return fmt.Errorf("endorsed key: %w", err)
	}
	keys, _ := t.Keys()
	if err := sig.VerifyEndorsement(keys, raw, endorsement); err != nil {
		return err
	}
	id := sig.KeyID(raw)
	if _, err := hex.DecodeString(id); err != nil {
		return err
	}
	base := filepath.Join(t.EndorsedDir, id+".pub")
	if err := state.WriteFileAtomic(base, []byte(base64.StdEncoding.EncodeToString(raw)+"\n"), 0o644); err != nil {
		return err
	}
	return state.WriteFileAtomic(base+".sig", endorsement, 0o644)
}
