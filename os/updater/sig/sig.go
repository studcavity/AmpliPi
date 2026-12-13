// Package sig signs and verifies AmpliPi release files with ML-DSA-87 (FIPS 204, pure mode, empty context).
// CI signs with it and the device verifies with it, so both share one implementation.
package sig

import (
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// endorsePrefix separates key endorsements from signatures over release files.
const endorsePrefix = "amplipi-key-endorsement-v1\n"

// Verify returns nil if any trusted raw public key verifies signature over message.
func Verify(trusted [][]byte, message, signature []byte) error {
	for _, raw := range trusted {
		pk, err := mldsa.NewPublicKey(mldsa.MLDSA87(), raw)
		if err != nil {
			continue
		}
		if mldsa.Verify(pk, message, signature, nil) == nil {
			return nil
		}
	}
	return fmt.Errorf("signature not valid for any of %d trusted keys", len(trusted))
}

// LoadTrustedKeys reads every *.pub file (base64 of the raw public key) in dir.
// An empty or missing directory is an error: no keys must never mean "accept anything".
func LoadTrustedKeys(dir string) ([][]byte, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.pub"))
	if err != nil {
		return nil, err
	}
	var keys [][]byte
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		keys = append(keys, raw)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("no *.pub trusted keys in %q", dir)
	}
	return keys, nil
}

func privateKey(seed []byte) (*mldsa.PrivateKey, error) {
	return mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
}

// Sign signs message with the key derived from the 32-byte seed (CI only).
func Sign(seed, message []byte) ([]byte, error) {
	sk, err := privateKey(seed)
	if err != nil {
		return nil, err
	}
	return sk.Sign(rand.Reader, message, nil)
}

// GenerateSeed returns a new random 32-byte seed and its raw public key.
func GenerateSeed() (seed, pub []byte, err error) {
	seed = make([]byte, mldsa.PrivateKeySize)
	if _, err = rand.Read(seed); err != nil {
		return nil, nil, err
	}
	pub, err = PublicKey(seed)
	return seed, pub, err
}

// PublicKey returns the raw public key for seed.
func PublicKey(seed []byte) ([]byte, error) {
	sk, err := privateKey(seed)
	if err != nil {
		return nil, err
	}
	return sk.PublicKey().Bytes(), nil
}

// KeyID is the first 8 hex digits of the SHA-256 of the raw public key.
func KeyID(pub []byte) string {
	h := sha256.Sum256(pub)
	return hex.EncodeToString(h[:4])
}

// PublicKeyPEM returns the SubjectPublicKeyInfo PEM of a raw public key, as OpenSSL reads it.
func PublicKeyPEM(raw []byte) ([]byte, error) {
	pk, err := mldsa.NewPublicKey(mldsa.MLDSA87(), raw)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKIXPublicKey(pk)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), nil
}

func endorsed(newPub []byte) []byte {
	return append([]byte(endorsePrefix), newPub...)
}

// EndorseKey signs newPub with the old key so units that trust only the old key accept the new one.
func EndorseKey(seed, newPub []byte) ([]byte, error) {
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA87(), newPub); err != nil {
		return nil, errors.New("new key is not an ML-DSA-87 public key: " + err.Error())
	}
	return Sign(seed, endorsed(newPub))
}

// VerifyEndorsement checks that one of the trusted keys endorsed newPub.
func VerifyEndorsement(trusted [][]byte, newPub, sig []byte) error {
	return Verify(trusted, endorsed(newPub), sig)
}
