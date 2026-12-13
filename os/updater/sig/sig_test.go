package sig

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

func newKey(t *testing.T) (seed, pub []byte) {
	t.Helper()
	seed, pub, err := GenerateSeed()
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestRoundTrip(t *testing.T) {
	seed, pub := newKey(t)
	msg := []byte("SHA256SUMS contents")
	s, err := Sign(seed, msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify([][]byte{pub}, msg, s); err != nil {
		t.Fatal(err)
	}
}

func TestWrongKeyFails(t *testing.T) {
	seed, _ := newKey(t)
	_, other := newKey(t)
	s, _ := Sign(seed, []byte("m"))
	if err := Verify([][]byte{other}, []byte("m"), s); err == nil {
		t.Fatal("wrong key verified")
	}
	if err := Verify(nil, []byte("m"), s); err == nil {
		t.Fatal("no keys verified")
	}
	if err := Verify([][]byte{[]byte("garbage")}, []byte("m"), s); err == nil {
		t.Fatal("garbage key verified")
	}
}

func TestSecondTrustedKeyVerifies(t *testing.T) {
	seed, pub := newKey(t)
	_, other := newKey(t)
	s, _ := Sign(seed, []byte("m"))
	if err := Verify([][]byte{other, pub}, []byte("m"), s); err != nil {
		t.Fatal(err)
	}
}

func TestFlippedBitFails(t *testing.T) {
	seed, pub := newKey(t)
	msg := []byte("message")
	s, _ := Sign(seed, msg)
	m2 := bytes.Clone(msg)
	m2[0] ^= 1
	if Verify([][]byte{pub}, m2, s) == nil {
		t.Fatal("flipped message bit verified")
	}
	s2 := bytes.Clone(s)
	s2[len(s2)/2] ^= 1
	if Verify([][]byte{pub}, msg, s2) == nil {
		t.Fatal("flipped signature bit verified")
	}
}

func TestLoadTrustedKeys(t *testing.T) {
	if _, err := LoadTrustedKeys(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing dir accepted")
	}
	dir := t.TempDir()
	if _, err := LoadTrustedKeys(dir); err == nil {
		t.Fatal("empty dir accepted")
	}
	_, pub := newKey(t)
	os.WriteFile(filepath.Join(dir, "a.pub"), []byte(base64.StdEncoding.EncodeToString(pub)+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.pem"), []byte("ignored"), 0o644)
	keys, err := LoadTrustedKeys(dir)
	if err != nil || len(keys) != 1 || !bytes.Equal(keys[0], pub) {
		t.Fatalf("keys=%v err=%v", keys, err)
	}
	os.WriteFile(filepath.Join(dir, "b.pub"), []byte("!!notbase64"), 0o644)
	if _, err := LoadTrustedKeys(dir); err == nil {
		t.Fatal("bad base64 accepted")
	}
}

func TestPEMParsesBack(t *testing.T) {
	_, pub := newKey(t)
	p, err := PublicKeyPEM(pub)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(p)
	if blk == nil || blk.Type != "PUBLIC KEY" {
		t.Fatal("not a PUBLIC KEY pem")
	}
	if _, err := x509.ParsePKIXPublicKey(blk.Bytes); err != nil {
		t.Fatal(err)
	}
}

func TestEndorsement(t *testing.T) {
	oldSeed, oldPub := newKey(t)
	_, other := newKey(t)
	_, newPub := newKey(t)
	e, err := EndorseKey(oldSeed, newPub)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyEndorsement([][]byte{oldPub}, newPub, e); err != nil {
		t.Fatal(err)
	}
	if VerifyEndorsement([][]byte{other}, newPub, e) == nil {
		t.Fatal("endorsement verified with another key")
	}
	if VerifyEndorsement([][]byte{oldPub}, other, e) == nil {
		t.Fatal("endorsement verified for another new key")
	}
	// domain separation: an endorsement is not a signature over the bare key bytes
	if Verify([][]byte{oldPub}, newPub, e) == nil {
		t.Fatal("endorsement accepted as a plain signature")
	}
	// and a plain signature over prefix-less key bytes is not an endorsement
	plain, _ := Sign(oldSeed, newPub)
	if VerifyEndorsement([][]byte{oldPub}, newPub, plain) == nil {
		t.Fatal("plain signature accepted as endorsement")
	}
	if _, err := EndorseKey(oldSeed, []byte("short")); err == nil {
		t.Fatal("bad new key endorsed")
	}
}

func opensslAtLeast35(t *testing.T) {
	t.Helper()
	out, err := exec.Command("openssl", "version").Output()
	if err != nil {
		t.Skip("no openssl")
	}
	m := regexp.MustCompile(`OpenSSL (\d+)\.(\d+)`).FindSubmatch(out)
	if m == nil {
		t.Skip("unknown openssl version")
	}
	maj, _ := strconv.Atoi(string(m[1]))
	min, _ := strconv.Atoi(string(m[2]))
	if maj < 3 || (maj == 3 && min < 5) {
		t.Skipf("openssl %d.%d lacks ML-DSA", maj, min)
	}
}

func TestOpenSSLInterop(t *testing.T) {
	opensslAtLeast35(t)
	dir := t.TempDir()
	msg := filepath.Join(dir, "msg")
	os.WriteFile(msg, []byte("interop message\n"), 0o644)
	data, _ := os.ReadFile(msg)

	// Go signs, OpenSSL verifies
	seed, pub := newKey(t)
	pemBytes, _ := PublicKeyPEM(pub)
	pemFile := filepath.Join(dir, "go.pem")
	os.WriteFile(pemFile, pemBytes, 0o644)
	s, _ := Sign(seed, data)
	os.WriteFile(msg+".sig", s, 0o644)
	if out, err := exec.Command("openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pemFile, "-rawin", "-in", msg, "-sigfile", msg+".sig").CombinedOutput(); err != nil {
		t.Fatalf("openssl rejected Go signature: %v %s", err, out)
	}

	// OpenSSL signs, Go verifies using the PEM public key
	key := filepath.Join(dir, "ossl.key")
	ossl := filepath.Join(dir, "ossl.pem")
	sigf := filepath.Join(dir, "ossl.sig")
	for _, args := range [][]string{
		{"genpkey", "-algorithm", "ML-DSA-87", "-out", key},
		{"pkey", "-in", key, "-pubout", "-out", ossl},
		{"pkeyutl", "-sign", "-inkey", key, "-rawin", "-in", msg, "-out", sigf},
	} {
		if out, err := exec.Command("openssl", args...).CombinedOutput(); err != nil {
			t.Fatalf("openssl %v: %v %s", args, err, out)
		}
	}
	pemData, _ := os.ReadFile(ossl)
	blk, _ := pem.Decode(pemData)
	parsed, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	raw := parsed.(interface{ Bytes() []byte }).Bytes()
	osig, _ := os.ReadFile(sigf)
	if err := Verify([][]byte{raw}, data, osig); err != nil {
		t.Fatalf("Go rejected OpenSSL signature: %v", err)
	}
}
