package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/mldsa"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/yaronf/httpsign"
)

// Signature profile of the ground rule (okf/architecture/network-security.md).
const (
	// ContainerKeyID is the key id of the per-start key of the running container.
	ContainerKeyID = "container"
	Tag            = "amplipi"
	MaxAge         = 5 * time.Minute
	MaxAhead       = 30 * time.Second
	NonceCapacity  = 10000
	minNonceLen    = 22 // 128 random bits in base64 or longer encodings
	maxBody        = 1 << 20
)

// NonceCache remembers nonces for MaxAge in a bounded cache that refuses new ones when full (fail closed).
type NonceCache struct {
	mu   sync.Mutex
	seen map[string]time.Time
	cap  int
	ttl  time.Duration
	now  func() time.Time
}

// NewNonceCache makes the cache of the profile (10 000 entries, 5 minutes).
func NewNonceCache(now func() time.Time) *NonceCache {
	return &NonceCache{seen: map[string]time.Time{}, cap: NonceCapacity, ttl: MaxAge + MaxAhead, now: now}
}

func (c *NonceCache) prune() {
	t := c.now()
	for n, at := range c.seen {
		if t.Sub(at) > c.ttl {
			delete(c.seen, n)
		}
	}
}

// Seen reports whether a nonce is already used (read only).
func (c *NonceCache) Seen(n string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.seen[n]
	return ok
}

// Add remembers a nonce; false means it was used before or the cache is full.
func (c *NonceCache) Add(n string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.seen[n]; ok {
		return false
	}
	if len(c.seen) >= c.cap {
		c.prune()
		if len(c.seen) >= c.cap {
			return false
		}
	}
	c.seen[n] = c.now()
	return true
}

// Identity is who signed a request.
type Identity struct {
	KeyID string
	Name  string
	Via   string
	// Container is true for the per-start key of the running container.
	Container bool
}

// Verifier checks RFC 9421 signatures against enrolled keys and the container's per-start key.
type Verifier struct {
	Clients *Clients
	Nonces  *NonceCache
	Now     func() time.Time
	// ContainerKey returns the running instance's per-start public key and IP, if one is running.
	ContainerKey func() (pub []byte, ip string, ok bool)
}

// Errors the API maps to 401.
var (
	ErrUnauthorized = errors.New("unauthorized")
)

func unauthorized(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrUnauthorized, fmt.Sprintf(format, a...))
}

var requiredFields = []string{"@method", "@target-uri", "content-digest"}

// Verify authenticates r. allowContainer says whether the key id "container" is acceptable for this endpoint; remoteIP is the
// peer address. The body is read (up to 1 MiB), checked against Content-Digest (sha-512), and put back for the handler.
func (v *Verifier) Verify(r *http.Request, remoteIP string, allowContainer bool) (*Identity, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, unauthorized("unreadable or too large body")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	// a valid signature only proves the Content-Digest header was signed: the body is checked against it here
	digestBody := io.NopCloser(bytes.NewReader(body))
	if err := httpsign.ValidateContentDigestHeader(r.Header.Values("Content-Digest"), &digestBody, []string{httpsign.DigestSha512}); err != nil {
		return nil, unauthorized("Content-Digest: %v", err)
	}
	details, err := httpsign.RequestDetailsByTag(r, Tag)
	if err != nil {
		return nil, unauthorized("no single signature with tag %q: %v", Tag, err)
	}
	if details.KeyID == nil || details.Created == nil || details.Nonce == nil || details.Tag == nil || *details.Tag != Tag || details.Alg == "" {
		return nil, unauthorized("keyid, created, nonce, alg and tag are required")
	}
	if len(*details.Nonce) < minNonceLen {
		return nil, unauthorized("nonce too short")
	}
	now := v.Now()
	if now.Sub(*details.Created) > MaxAge || details.Created.Sub(now) > MaxAhead {
		return nil, unauthorized("created is outside the accepted window")
	}
	keyID := *details.KeyID
	var verifier *httpsign.Verifier
	var id *Identity
	// the created window is checked above with the verifier's own clock (httpsign's check uses the wall clock and cannot be tested)
	cfg := httpsign.NewVerifyConfig().SetKeyID(keyID).SetAllowedTags([]string{Tag}).SetAllowedAlgs([]string{details.Alg}).
		SetVerifyCreated(false).
		SetNonceValidator(func(n string) error {
			if v.Nonces.Seen(n) {
				return errors.New("nonce reused")
			}
			return nil
		})
	fields := httpsign.Headers(requiredFields...)
	if keyID == ContainerKeyID {
		pub, ip, ok := v.ContainerKey()
		if !allowContainer || !ok || ip == "" || remoteIP != ip {
			return nil, unauthorized("the container key is not accepted here")
		}
		if details.Alg != AlgMLDSA87 {
			return nil, unauthorized("alg must be %s", AlgMLDSA87)
		}
		k, err := mldsa.NewPublicKey(mldsa.MLDSA87(), pub)
		if err != nil {
			return nil, unauthorized("bad container key")
		}
		verifier, err = httpsign.NewMLDSA87Verifier(k, cfg, fields)
		if err != nil {
			return nil, unauthorized("%v", err)
		}
		id = &Identity{KeyID: keyID, Name: "container", Via: "start", Container: true}
	} else {
		cl, ok := v.Clients.Get(keyID)
		if !ok {
			return nil, unauthorized("unknown key id")
		}
		if details.Alg != cl.Alg { // each enrolled key has exactly one algorithm
			return nil, unauthorized("alg does not match the key")
		}
		pub, _, err := ParsePublicKey(cl.Alg, cl.PublicKey)
		if err != nil {
			return nil, unauthorized("bad enrolled key")
		}
		switch k := pub.(type) {
		case *mldsa.PublicKey:
			verifier, err = httpsign.NewMLDSA87Verifier(k, cfg, fields)
		case *ecdsa.PublicKey:
			verifier, err = httpsign.NewP384Verifier(*k, cfg, fields)
		}
		if err != nil || verifier == nil {
			return nil, unauthorized("bad enrolled key")
		}
		id = &Identity{KeyID: cl.ID, Name: cl.Name, Via: cl.Via}
	}
	if err := httpsign.VerifyRequest(details.Label, *verifier, r); err != nil {
		return nil, unauthorized("%v", err)
	}
	// the nonce is recorded only after the signature verified, so unsigned requests cannot fill the cache
	if !v.Nonces.Add(*details.Nonce) {
		return nil, unauthorized("nonce reused or the nonce cache is full")
	}
	return id, nil
}
