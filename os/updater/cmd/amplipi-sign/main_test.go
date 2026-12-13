package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"keygen", "--out-dir", dir}, nil, &out); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, "signing.seed"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("seed mode: %v %v", st, err)
	}
	if run([]string{"keygen", "--out-dir", dir}, nil, &out) == nil {
		t.Fatal("keygen overwrote an existing seed")
	}
	pubs, _ := filepath.Glob(filepath.Join(dir, "release-mldsa87-*.pub"))
	pems, _ := filepath.Glob(filepath.Join(dir, "release-mldsa87-*.pem"))
	if len(pubs) != 1 || len(pems) != 1 {
		t.Fatal(pubs, pems)
	}
	file := filepath.Join(t.TempDir(), "SHA256SUMS")
	os.WriteFile(file, []byte("abc  file\n"), 0o644)
	seed, _ := os.ReadFile(filepath.Join(dir, "signing.seed"))
	// sign with the seed on stdin
	if err := run([]string{"sign", "--seed-file", "-", file}, bytes.NewReader(seed), &out); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"verify", "--keys", dir, file}, nil, &out); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, []byte("abd  file\n"), 0o644)
	if run([]string{"verify", "--keys", dir, file}, nil, &out) == nil {
		t.Fatal("modified file verified")
	}
	// an empty seed (missing secret) must fail
	if err := run([]string{"sign", "--seed-file", "-", file}, strings.NewReader("\n"), &out); err == nil {
		t.Fatal("empty seed signed")
	}
	// endorse a new key with the first
	dir2 := t.TempDir()
	run([]string{"keygen", "--out-dir", dir2}, nil, &out)
	newPubs, _ := filepath.Glob(filepath.Join(dir2, "*.pub"))
	if err := run([]string{"endorse", "--seed-file", filepath.Join(dir, "signing.seed"), newPubs[0]}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newPubs[0] + ".sig"); err != nil {
		t.Fatal(err)
	}
}
