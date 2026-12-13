package auth

import (
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SHA-512 crypt ($6$), written from Ulrich Drepper's "Unix crypt using SHA-256 and SHA-512" (2016-04-03),
// so the same string works in Alpine's (musl) and Debian's (glibc) /etc/shadow.

const (
	cryptAlphabet = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	defaultRounds = 5000
	minRounds     = 1000
	maxRounds     = 999999999
	maxSalt       = 16
	// HashRounds is the cost of newly made hashes; Drepper's default is 5000. Chosen so one hash takes about 250 ms on a
	// Compute Module 3+ (inference from a measurement on a faster machine, see okf/operations/host-updater.md; not timed on a CM3+).
	HashRounds = 120000
)

// b64 is the crypt base-64 encoding of the three bytes (b2, b1, b0), n characters, low bits first.
func b64(dst []byte, b2, b1, b0 byte, n int) []byte {
	w := uint(b2)<<16 | uint(b1)<<8 | uint(b0)
	for i := 0; i < n; i++ {
		dst = append(dst, cryptAlphabet[w&0x3f])
		w >>= 6
	}
	return dst
}

// Crypt computes the SHA-512 crypt of password for a setting "$6$[rounds=N$]salt[$...]".
func Crypt(password, setting string) (string, error) {
	if !strings.HasPrefix(setting, "$6$") {
		return "", errors.New("not a $6$ setting")
	}
	rest := setting[3:]
	rounds, custom := defaultRounds, false
	if strings.HasPrefix(rest, "rounds=") {
		end := strings.IndexByte(rest, '$')
		if end < 0 {
			return "", errors.New("malformed rounds")
		}
		n, err := strconv.ParseUint(rest[7:end], 10, 64)
		if err != nil {
			return "", errors.New("malformed rounds")
		}
		if n < minRounds {
			n = minRounds
		}
		if n > maxRounds {
			n = maxRounds
		}
		rounds, custom = int(n), true
		rest = rest[end+1:]
	}
	salt := rest
	if i := strings.IndexByte(salt, '$'); i >= 0 {
		salt = salt[:i]
	}
	if len(salt) > maxSalt {
		salt = salt[:maxSalt]
	}
	pw, sl := []byte(password), []byte(salt)

	// digest B: password, salt, password
	b := sha512.New()
	b.Write(pw)
	b.Write(sl)
	b.Write(pw)
	sumB := b.Sum(nil)

	// digest A
	a := sha512.New()
	a.Write(pw)
	a.Write(sl)
	for n := len(pw); n > 0; n -= 64 {
		if n > 64 {
			a.Write(sumB)
		} else {
			a.Write(sumB[:n])
		}
	}
	for n := len(pw); n > 0; n >>= 1 {
		if n&1 != 0 {
			a.Write(sumB)
		} else {
			a.Write(pw)
		}
	}
	sumA := a.Sum(nil)

	// sequence P: digest DP of the password repeated len(password) times
	dp := sha512.New()
	for range pw {
		dp.Write(pw)
	}
	sumDP := dp.Sum(nil)
	p := make([]byte, 0, len(pw))
	for n := len(pw); n > 0; n -= 64 {
		if n > 64 {
			p = append(p, sumDP...)
		} else {
			p = append(p, sumDP[:n]...)
		}
	}

	// sequence S: digest DS of the salt repeated 16+A[0] times
	ds := sha512.New()
	for i := 0; i < 16+int(sumA[0]); i++ {
		ds.Write(sl)
	}
	sumDS := ds.Sum(nil)
	s := make([]byte, 0, len(sl))
	for n := len(sl); n > 0; n -= 64 {
		if n > 64 {
			s = append(s, sumDS...)
		} else {
			s = append(s, sumDS[:n]...)
		}
	}

	// the rounds
	c := sumA
	for i := 0; i < rounds; i++ {
		h := sha512.New()
		if i&1 != 0 {
			h.Write(p)
		} else {
			h.Write(c)
		}
		if i%3 != 0 {
			h.Write(s)
		}
		if i%7 != 0 {
			h.Write(p)
		}
		if i&1 != 0 {
			h.Write(c)
		} else {
			h.Write(p)
		}
		c = h.Sum(nil)
	}

	out := make([]byte, 0, 86)
	for _, t := range [][3]int{{0, 21, 42}, {22, 43, 1}, {44, 2, 23}, {3, 24, 45}, {25, 46, 4}, {47, 5, 26}, {6, 27, 48}, {28, 49, 7},
		{50, 8, 29}, {9, 30, 51}, {31, 52, 10}, {53, 11, 32}, {12, 33, 54}, {34, 55, 13}, {56, 14, 35}, {15, 36, 57}, {37, 58, 16},
		{59, 17, 38}, {18, 39, 60}, {40, 61, 19}, {62, 20, 41}} {
		out = b64(out, c[t[0]], c[t[1]], c[t[2]], 4)
	}
	out = b64(out, 0, 0, c[63], 2)

	prefix := "$6$"
	if custom {
		prefix += fmt.Sprintf("rounds=%d$", rounds)
	}
	return prefix + salt + "$" + string(out), nil
}

// Hash makes a new hash of password with a random 16-character salt and HashRounds.
func Hash(password string) (string, error) {
	raw := make([]byte, maxSalt)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	salt := make([]byte, maxSalt)
	for i, r := range raw {
		salt[i] = cryptAlphabet[int(r)&0x3f]
	}
	return Crypt(password, fmt.Sprintf("$6$rounds=%d$%s", HashRounds, salt))
}

// IsSHA512Crypt reports whether h looks like a complete $6$ hash (what the shadow files of both sides understand).
func IsSHA512Crypt(h string) bool {
	if !strings.HasPrefix(h, "$6$") || strings.ContainsAny(h, ": \t\n") {
		return false
	}
	parts := strings.Split(h[3:], "$")
	if strings.HasPrefix(parts[0], "rounds=") {
		if len(parts) != 3 {
			return false
		}
		parts = parts[1:]
	}
	return len(parts) == 2 && parts[0] != "" && len(parts[1]) == 86
}

// Verify compares the crypt of password with hash in constant time.
func Verify(password, hash string) bool {
	if !IsSHA512Crypt(hash) {
		return false
	}
	end := strings.LastIndexByte(hash, '$')
	got, err := Crypt(password, hash[:end])
	return err == nil && subtle.ConstantTimeCompare([]byte(got), []byte(hash)) == 1
}
