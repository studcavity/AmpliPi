package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "f.json")
	if err := WriteFileAtomic(p, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	fi, _ := os.Stat(p)
	if string(b) != "two" || fi.Mode().Perm() != 0o600 {
		t.Fatal(string(b), fi.Mode())
	}
	if _, err := os.Stat(p + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
	// a failed write (the target is a directory) leaves the old content and no temp file
	d := filepath.Join(dir, "d")
	os.Mkdir(d, 0o755)
	if WriteFileAtomic(d, []byte("x"), 0o600) == nil {
		t.Fatal("overwrote a directory")
	}
	if _, err := os.Stat(d + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind after a failed rename")
	}
}

func TestStoreKeepsUnknownKeysAndLimitsEvents(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"schema":1,"installed":"1.2.3","future_key":{"a":1}}`), 0o644)
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get(); got.Installed != "1.2.3" || !strings.HasPrefix(got.MAC, "") || got.MAC[1] != 'a' && got.MAC[1] != '2' && got.MAC[1] != '6' && got.MAC[1] != 'e' {
		t.Fatalf("%+v", got)
	}
	for i := 0; i < 60; i++ {
		s.Update(func(st *State) { st.Events = append(st.Events, Event{Kind: "x"}) })
	}
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if !strings.Contains(string(b), "future_key") {
		t.Fatal("unknown key lost")
	}
	s2, _ := OpenStore(dir)
	if len(s2.Get().Events) != maxEvents || s2.Get().MAC != s.Get().MAC {
		t.Fatal("not persisted")
	}
}

func TestStoreUpdateFailureKeepsMemory(t *testing.T) {
	dir := t.TempDir()
	s, _ := OpenStore(dir)
	os.Mkdir(filepath.Join(dir, "state.json.tmp"), 0o755) // the temp file cannot be created
	if err := s.Update(func(st *State) { st.Installed = "9.9.9" }); err == nil {
		t.Fatal("expected an error")
	}
	if s.Get().Installed != "" {
		t.Fatal("memory changed although the write failed")
	}
}

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"check_interval_hours":12,"extra":true}`), 0o644)
	s, err := OpenSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.CheckIntervalHours != 12 || got.AutoUpdate.Container != Apply || got.AutoUpdate.OS != Download || got.Source.Repo != "studcavity/AmpliPi" {
		t.Fatalf("%+v", got)
	}
	got.AutoUpdate.Container = Off
	if err := s.Set(got); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	if !strings.Contains(string(b), `"extra"`) || !strings.Contains(string(b), `"off"`) {
		t.Fatal(string(b))
	}
	for _, bad := range []func(*Settings){
		func(s *Settings) { s.AutoUpdate.Container = "always" },
		func(s *Settings) { s.AutoUpdate.OS = "" },
		func(s *Settings) { s.CheckIntervalHours = 0 },
		func(s *Settings) { s.Source = Source{Type: "github", Repo: "../x"} },
		func(s *Settings) { s.Source = Source{Type: "index", URL: "file:///etc"} },
		func(s *Settings) { s.Source = Source{Type: "ftp"} },
	} {
		c := s.Get()
		bad(&c)
		if s.Set(c) == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if s.Get().AutoUpdate.Container != Off {
		t.Fatal("invalid settings changed the store")
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"auto_update":{"container":"bogus"}}`), 0o644)
	if _, err := OpenSettings(dir); err == nil {
		t.Fatal("invalid file accepted")
	}
}
