package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"
)

// Enrollment limits.
const (
	CodeTTL        = 5 * time.Minute
	CodeAttempts   = 5
	PairStartEvery = time.Minute
	FailLimit      = 5 // failed password or code attempts per client IP per minute
)

// Errors the API maps to status codes.
var (
	ErrRateLimited = errors.New("too many failed attempts, try again in a minute")
	ErrBadLogin    = errors.New("wrong password")
	ErrNoPairing   = errors.New("no pairing code is active")
	ErrBadCode     = errors.New("wrong pairing code")
	ErrTooSoon     = errors.New("a pairing code was requested less than a minute ago")
	// ErrNoDisplay is returned by the display seam while step 09 is not built: there is nowhere to show the code.
	ErrNoDisplay = errors.New("no display to show the pairing code on")
)

// RateLimiter counts failed attempts per client IP in a sliding minute.
type RateLimiter struct {
	mu   sync.Mutex
	fail map[string][]time.Time
	now  func() time.Time
}

// NewRateLimiter makes one.
func NewRateLimiter(now func() time.Time) *RateLimiter {
	return &RateLimiter{fail: map[string][]time.Time{}, now: now}
}

func (r *RateLimiter) recent(ip string) []time.Time {
	t := r.now()
	keep := r.fail[ip][:0]
	for _, at := range r.fail[ip] {
		if t.Sub(at) < time.Minute {
			keep = append(keep, at)
		}
	}
	if len(keep) == 0 {
		delete(r.fail, ip)
	} else {
		r.fail[ip] = keep
	}
	return keep
}

// Blocked reports whether ip has used up its failed attempts.
func (r *RateLimiter) Blocked(ip string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.recent(ip)) >= FailLimit
}

// Fail records a failed attempt.
func (r *RateLimiter) Fail(ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recent(ip)
	r.fail[ip] = append(r.fail[ip], r.now())
}

// Enroller adds client keys by password login and by pairing code.
type Enroller struct {
	Clients *Clients
	Store   *Store
	Limit   *RateLimiter
	Now     func() time.Time
	// ShowCode puts the code on the display (ErrNoDisplay until step 09); ShowFingerprint shows the enrolled key's fingerprint.
	ShowCode        func(code string) error
	ShowFingerprint func(fp string)

	mu       sync.Mutex
	code     string
	expires  time.Time
	attempts int
	lastCode time.Time
}

// Login is the password exception: it checks the system password and enrolls a browser's P-384 key.
func (e *Enroller) Login(ip, password, name, publicKey string) (Client, error) {
	if e.Limit.Blocked(ip) {
		return Client{}, ErrRateLimited
	}
	if !e.Store.Check(password) {
		e.Limit.Fail(ip)
		return Client{}, ErrBadLogin
	}
	return e.Clients.Add(name, AlgP384, publicKey, "password")
}

// StartPairing makes a one-time 8-digit code and shows it on the display, at most once a minute.
func (e *Enroller) StartPairing() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.lastCode.IsZero() && e.Now().Sub(e.lastCode) < PairStartEvery {
		return ErrTooSoon
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%08d", n.Int64())
	if err := e.ShowCode(code); err != nil {
		return err
	}
	e.code, e.expires, e.attempts, e.lastCode = code, e.Now().Add(CodeTTL), 0, e.Now()
	return nil
}

// Pair enrolls a key given the code: 5 attempts per code, single use, 5 minutes.
func (e *Enroller) Pair(ip, name, alg, publicKey, code string) (Client, error) {
	if e.Limit.Blocked(ip) {
		return Client{}, ErrRateLimited
	}
	if _, _, err := ParsePublicKey(alg, publicKey); err != nil || !ValidName(name) {
		return Client{}, errors.New("invalid name, alg or public_key") // refused before the code is spent
	}
	e.mu.Lock()
	if e.code == "" || e.Now().After(e.expires) {
		e.code = ""
		e.mu.Unlock()
		return Client{}, ErrNoPairing
	}
	e.attempts++
	ok := subtle.ConstantTimeCompare([]byte(code), []byte(e.code)) == 1
	if !ok {
		if e.attempts >= CodeAttempts {
			e.code = ""
		}
		e.mu.Unlock()
		e.Limit.Fail(ip)
		return Client{}, ErrBadCode
	}
	e.code = "" // single use
	e.mu.Unlock()
	cl, err := e.Clients.Add(name, alg, publicKey, "pairing")
	if err != nil {
		return Client{}, err
	}
	if e.ShowFingerprint != nil {
		e.ShowFingerprint(cl.ID)
	}
	return cl, nil
}
