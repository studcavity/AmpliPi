package auth

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/studcavity/AmpliPi/os/updater/state"
)

// authFile is auth.json (mode 0600).
type authFile struct {
	Hash            string `json:"hash"`
	DefaultInUse    bool   `json:"default_in_use"`
	DefaultPassword string `json:"default_password"`
}

// Store keeps the system password hash: auth.json, and pi.hash (the same hash alone, read at boot by amplipi-users).
type Store struct {
	dir string
	mu  sync.Mutex
	f   authFile
}

// OpenStore loads dir/auth.json, or on the first start makes a default password and its hash and writes both files.
func OpenStore(dir string) (*Store, error) {
	s := &Store{dir: dir}
	data, err := readIfExists(filepath.Join(dir, "auth.json"))
	if err != nil {
		return nil, err
	}
	if data != nil {
		if err := json.Unmarshal(data, &s.f); err != nil {
			return nil, fmt.Errorf("auth.json: %w", err)
		}
		if !IsSHA512Crypt(s.f.Hash) {
			return nil, fmt.Errorf("auth.json holds no $6$ hash")
		}
		return s, nil
	}
	pw, err := DefaultPassword()
	if err != nil {
		return nil, err
	}
	h, err := Hash(pw)
	if err != nil {
		return nil, err
	}
	s.f = authFile{Hash: h, DefaultInUse: true, DefaultPassword: pw}
	return s, s.write()
}

func (s *Store) write() error {
	data, err := json.MarshalIndent(&s.f, "", "  ")
	if err != nil {
		return err
	}
	if err := state.WriteFileAtomic(filepath.Join(s.dir, "pi.hash"), []byte(s.f.Hash+"\n"), 0o600); err != nil {
		return err
	}
	return state.WriteFileAtomic(filepath.Join(s.dir, "auth.json"), data, 0o600)
}

// Hash is the stored system password hash.
func (s *Store) Hash() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Hash
}

// DefaultInUse says whether the stored hash is still the default password's.
func (s *Store) DefaultInUse() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.DefaultInUse
}

// DefaultPassword is the default password, for the display while DefaultInUse (never for the API).
func (s *Store) DefaultPassword() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.DefaultPassword
}

// SetHash stores a new hash and recomputes default_in_use. Only $6$ hashes are accepted.
func (s *Store) SetHash(h string) error {
	if !IsSHA512Crypt(h) {
		return fmt.Errorf("not a $6$ hash")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.f
	next.Hash = strings.TrimSpace(h)
	next.DefaultInUse = Verify(s.f.DefaultPassword, h)
	prev := s.f
	s.f = next
	if err := s.write(); err != nil {
		s.f = prev
		return err
	}
	return nil
}

// Check reports whether password matches the stored hash.
func (s *Store) Check(password string) bool { return Verify(password, s.Hash()) }
