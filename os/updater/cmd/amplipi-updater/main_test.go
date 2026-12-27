package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeysSubcommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AMPLIPI_UPDATER_DATA", dir)
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	pemFile := filepath.Join(dir, "k.pem")
	os.WriteFile(pemFile, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), 0o644)
	var out bytes.Buffer
	if err := keys([]string{"add", "laptop", "ecdsa-p384-sha384", pemFile}, &out); err != nil || !strings.Contains(out.String(), "enrolled laptop") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	keys([]string{"list"}, &out)
	f := strings.Split(strings.TrimSpace(out.String()), "\t")
	if len(f) != 5 || f[1] != "laptop" || f[3] != "ssh" {
		t.Fatalf("%q", out.String())
	}
	fi, _ := os.Stat(filepath.Join(dir, "clients.json"))
	if fi.Mode().Perm() != 0o644 {
		t.Fatal(fi.Mode())
	}
	if keys([]string{"add", "x", "ed25519", pemFile}, &out) == nil || keys([]string{"add", "x", "ecdsa-p384-sha384", "/nonexistent"}, &out) == nil {
		t.Fatal("bad add accepted")
	}
	if err := keys([]string{"remove", f[0]}, &out); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	keys([]string{"list"}, &out)
	if out.Len() != 0 {
		t.Fatal("not removed")
	}
	if keys([]string{"remove", "nope"}, &out) == nil || keys([]string{"bogus"}, &out) == nil {
		t.Fatal("bad subcommand accepted")
	}
}
