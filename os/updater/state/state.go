package state

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"time"
)

// Schema is the version of state.json; files only gain keys (step 12).
const Schema = 1

// Event is a security-relevant action kept in the state and shown in the status (for example an unverified install).
type Event struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail"`
}

// Blacklisted records why a container version is never installed again (until unblacklisted).
type Blacklisted struct {
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
}

// State is /var/lib/amplipi-updater/state.json.
type State struct {
	Schema       int                    `json:"schema"`
	Installed    string                 `json:"installed"`  // container version that should run
	Previous     string                 `json:"previous"`   // stopped rollback target ("" if none)
	KnownGood    []string               `json:"known_good"` // versions that were healthy
	Blacklist    map[string]Blacklisted `json:"blacklist"`
	MAC          string                 `json:"mac"` // the container NIC's MAC, made once
	LastCheck    time.Time              `json:"last_check"`
	DisplayOwner string                 `json:"display_owner"`
	OSTrial      json.RawMessage        `json:"os_trial"` // step 08
	Events       []Event                `json:"events"`
}

// Store reads and atomically writes state.json under a lock.
type Store struct {
	path  string
	mu    sync.Mutex
	st    State
	extra map[string]json.RawMessage
}

// maxEvents bounds the events kept in the file.
const maxEvents = 50

// OpenStore loads dir/state.json, or starts a new state with a fresh locally administered MAC (not written until the first Update).
func OpenStore(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "state.json")}
	extra, err := loadJSON(s.path, &s.st)
	if err != nil {
		return nil, err
	}
	s.extra = extra
	if s.st.Schema == 0 {
		s.st.Schema = Schema
	}
	if s.st.Blacklist == nil {
		s.st.Blacklist = map[string]Blacklisted{}
	}
	if s.st.MAC == "" {
		mac, err := NewMAC()
		if err != nil {
			return nil, err
		}
		s.st.MAC = mac
	}
	if s.st.DisplayOwner == "" {
		s.st.DisplayOwner = "container"
	}
	return s, nil
}

// NewMAC returns a random locally administered unicast MAC.
func NewMAC() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[0] = b[0]&^1 | 2
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", b[0], b[1], b[2], b[3], b[4], b[5]), nil
}

// Get returns a copy of the state.
func (s *Store) Get() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.copy()
}

func (s *Store) copy() State {
	c := s.st
	c.KnownGood = append([]string(nil), s.st.KnownGood...)
	c.Events = append([]Event(nil), s.st.Events...)
	c.Blacklist = map[string]Blacklisted{}
	for k, v := range s.st.Blacklist {
		c.Blacklist[k] = v
	}
	return c
}

// Update applies f and writes the file atomically; nothing changes in memory if the write fails.
func (s *Store) Update(f func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copy()
	f(&next)
	if len(next.Events) > maxEvents {
		next.Events = next.Events[len(next.Events)-maxEvents:]
	}
	data, err := encode(&next, s.extra)
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(s.path, data, 0o644); err != nil {
		return err
	}
	s.st = next
	return nil
}

// IsBlacklisted reports whether v is blacklisted.
func (st State) IsBlacklisted(v string) bool { _, ok := st.Blacklist[v]; return ok }

// IsKnownGood reports whether v was healthy once.
func (st State) IsKnownGood(v string) bool {
	for _, k := range st.KnownGood {
		if k == v {
			return true
		}
	}
	return false
}
