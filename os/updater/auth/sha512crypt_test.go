package auth

import (
	"os/exec"
	"strings"
	"testing"
)

// every test vector of Drepper's specification (section 5 of "Unix crypt using SHA-256 and SHA-512")
var vectors = []struct{ setting, password, want string }{
	{"$6$saltstring", "Hello world!", "$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1"},
	{"$6$rounds=10000$saltstringsaltstring", "Hello world!", "$6$rounds=10000$saltstringsaltst$OW1/O6BYHV6BcXZu8QVeXbDWra3Oeqh0sbHbbMCVNSnCM/UrjmM0Dp8vOuZeHBy/YTBmSK6H9qs/y3RnOaw5v."},
	{"$6$rounds=5000$toolongsaltstring", "This is just a test", "$6$rounds=5000$toolongsaltstrin$lQ8jolhgVRVhY4b5pZKaysCLi0QBxGoNeKQzQ3glMhwllF7oGDZxUhx1yxdYcz/e1JSbq3y6JMxxl8audkUEm0"},
	{"$6$rounds=1400$anotherlongsaltstring", "a very much longer text to encrypt.  This one even stretches over morethan one line.", "$6$rounds=1400$anotherlongsalts$POfYwTEok97VWcjxIiSOjiykti.o/pQs.wPvMxQ6Fm7I6IoYN3CmLs66x9t0oSwbtEW7o7UmJEiDwGqd8p4ur1"},
	{"$6$rounds=77777$short", "we have a short salt string but not a short password", "$6$rounds=77777$short$WuQyW2YR.hBNpjjRhpYD/ifIw05xdfeEyQoMxIXbkvr0gge1a1x3yRULJ5CCaUeOxFmtlcGZelFl5CxtgfiAc0"},
	{"$6$rounds=123456$asaltof16chars..", "a short string", "$6$rounds=123456$asaltof16chars..$BtCwjqMJGx5hrJhZywWvt0RLE8uZ4oPwcelCjmw2kSYu.Ec6ycULevoBK25fs2xXgMNrCzIMVcgEJAstJeonj1"},
	{"$6$rounds=10$roundstoolow", "the minimum number is still observed", "$6$rounds=1000$roundstoolow$kUMsbe306n21p9R.FRkW3IGn.S9NPN0x50YhH1xhLsPuWGsUSklZt58jaTfF4ZEQpyUNGc0dqbpBYYBaHHrsX."},
}

func TestDrepperVectors(t *testing.T) {
	for _, v := range vectors {
		got, err := Crypt(v.password, v.setting)
		if err != nil || got != v.want {
			t.Errorf("Crypt(%q, %q) = %q, %v; want %q", v.password, v.setting, got, err, v.want)
		}
	}
}

func TestHashVerify(t *testing.T) {
	h, err := Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !IsSHA512Crypt(h) || !strings.HasPrefix(h, "$6$rounds=") {
		t.Fatalf("bad hash %q", h)
	}
	if !Verify("correct horse", h) || Verify("wrong", h) || Verify("correct horse", "$y$j9T$abc$def") {
		t.Fatal("verify misbehaves")
	}
	h2, _ := Hash("correct horse")
	if h == h2 {
		t.Fatal("salt is not random")
	}
}

func TestIsSHA512Crypt(t *testing.T) {
	good := vectors[0].want
	for _, bad := range []string{"", "!", "*", "$y$j9T$salt$hash", "$6$saltstring", "$6$saltstring$short", good + ":x"} {
		if IsSHA512Crypt(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	if !IsSHA512Crypt(good) || !IsSHA512Crypt(vectors[1].want) {
		t.Error("good hashes refused")
	}
}

// the system's crypt(3) (glibc via openssl passwd) must agree with our implementation
func TestAgainstOpenSSL(t *testing.T) {
	out, err := exec.Command("openssl", "passwd", "-6", "-salt", "saltstring", "Hello world!").Output()
	if err != nil {
		t.Skip("no openssl")
	}
	if strings.TrimSpace(string(out)) != vectors[0].want {
		t.Fatalf("openssl: %s", out)
	}
}

func BenchmarkHash(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Hash("password")
	}
}
