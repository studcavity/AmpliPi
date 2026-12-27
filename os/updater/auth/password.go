// Package auth holds the system password (hash, sync with the host and the container), request-signature verification and
// key enrollment.
package auth

import (
	"bufio"
	"crypto/rand"
	_ "embed"
	"fmt"
	"math/big"
	"os"
	"strings"
)

//go:embed words.txt
var wordsTxt string

var words = func() []string {
	var w []string
	sc := bufio.NewScanner(strings.NewReader(wordsTxt))
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
			w = append(w, l)
		}
	}
	return w
}()

// DefaultPassword is four random words with a capital first letter and no separator, like `xkcdpass -n 4 --min 3 --max 7 -d ” -C first`.
func DefaultPassword() (string, error) {
	var sb strings.Builder
	for i := 0; i < 4; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
		if err != nil {
			return "", err
		}
		w := words[n.Int64()]
		sb.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return sb.String(), nil
}

// ShadowHash returns the password field of user in a shadow file.
func ShadowHash(path, user string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, ":")
		if len(f) >= 2 && f[0] == user {
			return f[1], nil
		}
	}
	return "", fmt.Errorf("no user %s in %s", user, path)
}
