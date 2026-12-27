package auth

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDefaultPassword(t *testing.T) {
	if len(words) < 4000 {
		t.Fatalf("only %d words", len(words))
	}
	re := regexp.MustCompile(`^([A-Z][a-z]{2,6}){4}$`)
	for i := 0; i < 50; i++ {
		pw, err := DefaultPassword()
		if err != nil || !re.MatchString(pw) {
			t.Fatalf("%q %v", pw, err)
		}
	}
}

func TestStoreFirstStartAndSetHash(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.DefaultInUse() || !s.Check(s.DefaultPassword()) {
		t.Fatal("default password not in use")
	}
	for _, f := range []string{"auth.json", "pi.hash"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, fi, err)
		}
	}
	pi, _ := os.ReadFile(filepath.Join(dir, "pi.hash"))
	if strings.TrimSpace(string(pi)) != s.Hash() {
		t.Fatal("pi.hash differs")
	}
	h, _ := Hash("a new password")
	if err := s.SetHash(h); err != nil {
		t.Fatal(err)
	}
	if s.DefaultInUse() || !s.Check("a new password") {
		t.Fatal("hash not changed")
	}
	if s.SetHash("$y$j9T$x$y") == nil || s.SetHash("!") == nil {
		t.Fatal("non-$6$ hash accepted")
	}
	// reopen: same hash, no new default
	s2, _ := OpenStore(dir)
	if s2.Hash() != h || s2.DefaultInUse() {
		t.Fatal("not persisted")
	}
	// back to the default password: default_in_use is recomputed
	dh, _ := Hash(s.DefaultPassword())
	s.SetHash(dh)
	if !s.DefaultInUse() {
		t.Fatal("default_in_use not recomputed")
	}
}

type fakeSide struct {
	name    string
	hash    string
	applied []string
}

func (f *fakeSide) Name() string          { return f.name }
func (f *fakeSide) Hash() (string, error) { return f.hash, nil }
func (f *fakeSide) Apply(_ context.Context, h string) error {
	f.applied = append(f.applied, h)
	f.hash = h
	return nil
}

func syncCase(t *testing.T, host, cont string) (*Syncer, *fakeSide, *fakeSide, string, Report) {
	t.Helper()
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stored := st.Hash()
	h := &fakeSide{name: "host", hash: stored}
	c := &fakeSide{name: "container", hash: stored}
	if host != "" {
		h.hash = host
	}
	if cont != "" {
		c.hash = cont
	}
	sy := &Syncer{Store: st, Host: h, Container: func() Side { return c }}
	return sy, h, c, stored, sy.Once(context.Background())
}

func TestSyncCases(t *testing.T) {
	newHash, _ := Hash("changed with passwd")
	other, _ := Hash("the other one")
	t.Run("nothing changed writes nothing", func(t *testing.T) {
		_, h, c, _, rep := syncCase(t, "", "")
		if rep.Changed != "" || len(h.applied)+len(c.applied) != 0 {
			t.Fatal("wrote")
		}
	})
	t.Run("host changed", func(t *testing.T) {
		sy, h, c, _, rep := syncCase(t, newHash, "")
		if rep.Changed != "host" || sy.Store.Hash() != newHash || c.hash != newHash || len(h.applied) != 0 {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("container changed", func(t *testing.T) {
		sy, h, c, _, rep := syncCase(t, "", newHash)
		if rep.Changed != "container" || sy.Store.Hash() != newHash || h.hash != newHash || len(c.applied) != 0 {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("both changed: the container wins", func(t *testing.T) {
		sy, h, _, _, rep := syncCase(t, other, newHash)
		if rep.Changed != "container" || sy.Store.Hash() != newHash || h.hash != newHash {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("non-$6$ hash is not adopted and the stored one is re-applied", func(t *testing.T) {
		sy, h, _, stored, rep := syncCase(t, "$y$j9T$salt$hash", "")
		if rep.Changed != "" || len(rep.Rejected) != 1 || sy.Store.Hash() != stored || h.hash != stored {
			t.Fatalf("%+v", rep)
		}
	})
	t.Run("locked account is not adopted", func(t *testing.T) {
		sy, h, _, stored, _ := syncCase(t, "!", "")
		if sy.Store.Hash() != stored || h.hash != stored {
			t.Fatal("locked hash adopted")
		}
	})
	t.Run("no container: only the host is considered", func(t *testing.T) {
		st, _ := OpenStore(t.TempDir())
		h := &fakeSide{name: "host", hash: newHash}
		sy := &Syncer{Store: st, Host: h, Container: func() Side { return nil }}
		if rep := sy.Once(context.Background()); rep.Changed != "host" || st.Hash() != newHash {
			t.Fatalf("%+v", rep)
		}
	})
}

func TestShadowHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "shadow")
	os.WriteFile(p, []byte("root:*::0:::::\npi:$6$a$b:19000:0:99999:7:::\n"), 0o600)
	if h, err := ShadowHash(p, "pi"); err != nil || h != "$6$a$b" {
		t.Fatal(h, err)
	}
	if _, err := ShadowHash(p, "nobody"); err == nil {
		t.Fatal("missing user not an error")
	}
}

type failingSide struct {
	fakeSide
	fail bool
}

func (f *failingSide) Apply(ctx context.Context, h string) error {
	if f.fail {
		return os.ErrPermission
	}
	return f.fakeSide.Apply(ctx, h)
}

func TestFailedApplyIsRetriedNotReverted(t *testing.T) {
	st, _ := OpenStore(t.TempDir())
	old := st.Hash()
	host := &fakeSide{name: "host", hash: old}
	cont := &failingSide{fakeSide: fakeSide{name: "container", hash: old}, fail: true}
	sy := &Syncer{Store: st, Host: host, Container: func() Side { return cont }}
	next, _ := Hash("brand new password")
	st.SetHash(next)
	if sy.ApplyAll(context.Background()) == nil {
		t.Fatal("no error from the failing side")
	}
	// the container still holds the old hash: it must not be adopted as a passwd change
	sy.Once(context.Background())
	if st.Hash() != next {
		t.Fatal("the old hash on the side that failed to apply replaced the new password")
	}
	cont.fail = false
	sy.Once(context.Background())
	if cont.hash != next || st.Hash() != next {
		t.Fatal("not retried")
	}
	// after that a passwd change is adopted again
	other, _ := Hash("changed in the container")
	cont.hash = other
	if rep := sy.Once(context.Background()); rep.Changed != "container" || st.Hash() != other {
		t.Fatalf("%+v", rep)
	}
}
