package state

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"sync"
)

// AutoUpdate modes.
const (
	Off      = "off"
	Download = "download"
	Apply    = "apply"
)

// Source says where releases come from.
type Source struct {
	Type string `json:"type"` // github or index
	Repo string `json:"repo"`
	URL  string `json:"url"`
}

// AutoUpdateSettings are the per-kind modes.
type AutoUpdateSettings struct {
	Container string `json:"container"`
	OS        string `json:"os"`
}

// Settings is /var/lib/amplipi-updater/settings.json.
type Settings struct {
	AutoUpdate         AutoUpdateSettings `json:"auto_update"`
	Source             Source             `json:"source"`
	CheckIntervalHours int                `json:"check_interval_hours"`
}

// DefaultSettings are the defaults of the spec.
func DefaultSettings() Settings {
	return Settings{
		AutoUpdate:         AutoUpdateSettings{Container: Apply, OS: Download},
		Source:             Source{Type: "github", Repo: "studcavity/AmpliPi"},
		CheckIntervalHours: 24,
	}
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*/[A-Za-z0-9_-][A-Za-z0-9_.-]*$`)

// Validate rejects anything the updater would not act on safely.
func (s Settings) Validate() error {
	for name, m := range map[string]string{"auto_update.container": s.AutoUpdate.Container, "auto_update.os": s.AutoUpdate.OS} {
		if m != Off && m != Download && m != Apply {
			return fmt.Errorf("%s must be off, download or apply", name)
		}
	}
	if s.CheckIntervalHours < 1 || s.CheckIntervalHours > 24*30 {
		return fmt.Errorf("check_interval_hours must be between 1 and 720")
	}
	switch s.Source.Type {
	case "github":
		if !repoRe.MatchString(s.Source.Repo) {
			return fmt.Errorf("source.repo must look like owner/name")
		}
	case "index":
		u, err := url.Parse(s.Source.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("source.url must be an http or https URL")
		}
	default:
		return fmt.Errorf("source.type must be github or index")
	}
	return nil
}

// SettingsStore reads and atomically writes settings.json.
type SettingsStore struct {
	path  string
	mu    sync.Mutex
	s     Settings
	extra map[string]json.RawMessage
}

// OpenSettings loads dir/settings.json over the defaults; an invalid file is an error (nothing is guessed).
func OpenSettings(dir string) (*SettingsStore, error) {
	st := &SettingsStore{path: filepath.Join(dir, "settings.json"), s: DefaultSettings()}
	extra, err := loadJSON(st.path, &st.s)
	if err != nil {
		return nil, err
	}
	st.extra = extra
	if err := st.s.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", st.path, err)
	}
	return st, nil
}

// Get returns the settings.
func (st *SettingsStore) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

// Set validates and saves new settings; unknown keys of the file are kept.
func (st *SettingsStore) Set(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	data, err := encode(&s, st.extra)
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(st.path, data, 0o644); err != nil {
		return err
	}
	st.s = s
	return nil
}
