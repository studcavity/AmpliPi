package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Algorithms of enrolled keys (CNSA only).
const (
	AlgMLDSA87 = "ml-dsa-87"
	AlgP384    = "ecdsa-p384-sha384"
)

// Client is an enrolled public key (public data, clients.json is mode 0644).
type Client struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Alg       string    `json:"alg"`
	PublicKey string    `json:"public_key"` // PEM, SubjectPublicKeyInfo
	Added     time.Time `json:"added"`
	Via       string    `json:"via"` // ssh, pairing or password
}

// ParsePublicKey checks that pemText holds one public key of the given algorithm and returns it with its id (the first 16 hex digits
// of the SHA-256 of the SubjectPublicKeyInfo DER, which clients can compute and the display shows).
func ParsePublicKey(alg, pemText string) (key any, id string, err error) {
	block, rest := pem.Decode([]byte(pemText))
	if block == nil || block.Type != "PUBLIC KEY" || len(rest) > 0 && len(trimSpace(rest)) > 0 {
		return nil, "", errors.New("public_key must be one PEM PUBLIC KEY block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, "", fmt.Errorf("public_key: %w", err)
	}
	switch alg {
	case AlgP384:
		k, ok := pub.(*ecdsa.PublicKey)
		if !ok || k.Curve != elliptic.P384() {
			return nil, "", errors.New("public_key is not an ECDSA P-384 key")
		}
	case AlgMLDSA87:
		k, ok := pub.(*mldsa.PublicKey)
		if !ok || k.Parameters() != mldsa.MLDSA87() {
			return nil, "", errors.New("public_key is not an ML-DSA-87 key")
		}
	default:
		return nil, "", fmt.Errorf("alg must be %s or %s", AlgMLDSA87, AlgP384)
	}
	h := sha256.Sum256(block.Bytes)
	return pub, hex.EncodeToString(h[:8]), nil
}

func trimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == '\n' || b[0] == '\r' || b[0] == ' ' || b[0] == '\t') {
		b = b[1:]
	}
	return b
}

// ValidName limits what a client may call itself.
func ValidName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// Clients is clients.json, reloaded when the file changes (the keys subcommands edit it from another process).
type Clients struct {
	path  string
	mu    sync.Mutex
	by    map[string]Client
	mtime time.Time
	size  int64
}

// OpenClients loads dir/clients.json (missing means no clients).
func OpenClients(dir string) (*Clients, error) {
	c := &Clients{path: filepath.Join(dir, "clients.json"), by: map[string]Client{}}
	return c, c.reload()
}

func (c *Clients) reload() error {
	fi, err := os.Stat(c.path)
	if os.IsNotExist(err) {
		c.by, c.mtime, c.size = map[string]Client{}, time.Time{}, 0
		return nil
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	var list []Client
	if err := json.Unmarshal(b, &list); err != nil {
		return fmt.Errorf("clients.json: %w", err)
	}
	by := map[string]Client{}
	for _, cl := range list {
		if _, _, err := ParsePublicKey(cl.Alg, cl.PublicKey); err == nil {
			by[cl.ID] = cl
		}
	}
	c.by, c.mtime, c.size = by, fi.ModTime(), fi.Size()
	return nil
}

func (c *Clients) fresh() {
	fi, err := os.Stat(c.path)
	switch {
	case os.IsNotExist(err):
		if len(c.by) > 0 {
			c.by = map[string]Client{}
		}
	case err == nil && (!fi.ModTime().Equal(c.mtime) || fi.Size() != c.size):
		c.reload()
	}
}

// Get returns the client with this key id.
func (c *Clients) Get(id string) (Client, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fresh()
	cl, ok := c.by[id]
	return cl, ok
}

// List returns all clients sorted by name.
func (c *Clients) List() []Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fresh()
	var out []Client
	for _, cl := range c.by {
		out = append(out, cl)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name || out[i].Name == out[j].Name && out[i].ID < out[j].ID
	})
	return out
}

func (c *Clients) save() error {
	var list []Client
	for _, cl := range c.by {
		list = append(list, cl)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := state.WriteFileAtomic(c.path, b, 0o644); err != nil {
		return err
	}
	if fi, err := os.Stat(c.path); err == nil {
		c.mtime, c.size = fi.ModTime(), fi.Size()
	}
	return nil
}

// Add enrolls a key; the same key enrolled again keeps one entry (the newest name wins).
func (c *Clients) Add(name, alg, pemText, via string) (Client, error) {
	if !ValidName(name) {
		return Client{}, errors.New("name must be 1 to 64 printable characters")
	}
	_, id, err := ParsePublicKey(alg, pemText)
	if err != nil {
		return Client{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fresh()
	cl := Client{ID: id, Name: name, Alg: alg, PublicKey: pemText, Added: time.Now().UTC().Truncate(time.Second), Via: via}
	prev, had := c.by[id]
	c.by[id] = cl
	if err := c.save(); err != nil {
		if had {
			c.by[id] = prev
		} else {
			delete(c.by, id)
		}
		return Client{}, err
	}
	return cl, nil
}

// ErrLastKey is returned when a client tries to revoke the only key left.
var ErrLastKey = errors.New("this is the key that signed the request and no other key remains")

// Remove revokes a key. A client cannot revoke the key that signed the request unless another key remains (signer is "" for the CLI).
func (c *Clients) Remove(id, signer string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fresh()
	cl, ok := c.by[id]
	if !ok {
		return os.ErrNotExist
	}
	if id == signer && len(c.by) == 1 {
		return ErrLastKey
	}
	delete(c.by, id)
	if err := c.save(); err != nil {
		c.by[id] = cl
		return err
	}
	return nil
}
