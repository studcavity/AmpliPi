package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type testKeys struct {
	p384    *ecdsa.PrivateKey
	p384PEM string
	ml      *mldsa.PrivateKey
	mlPEM   string
}

func pemOf(t *testing.T, pub any) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func newTestKeys(t *testing.T) testKeys {
	t.Helper()
	p, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	return testKeys{p, pemOf(t, &p.PublicKey), m, pemOf(t, m.PublicKey())}
}

type vrig struct {
	t      *testing.T
	v      *Verifier
	keys   testKeys
	now    time.Time
	p384ID string
	mlID   string
	cont   *mldsa.PrivateKey
	contIP string
}

func newVRig(t *testing.T) *vrig {
	t.Helper()
	r := &vrig{t: t, keys: newTestKeys(t), now: time.Now(), contIP: "10.0.0.50"}
	cl, err := OpenClients(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := cl.Add("laptop", AlgP384, r.keys.p384PEM, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	b, err := cl.Add("ha", AlgMLDSA87, r.keys.mlPEM, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	r.p384ID, r.mlID = a.ID, b.ID
	r.cont, _ = mldsa.GenerateKey(mldsa.MLDSA87())
	r.v = &Verifier{Clients: cl, Nonces: NewNonceCache(func() time.Time { return r.now }), Now: func() time.Time { return r.now },
		ContainerKey: func() ([]byte, string, bool) { return r.cont.PublicKey().Bytes(), r.contIP, true }}
	return r
}

func (r *vrig) req(method, path, body string, id string, key any) *http.Request {
	req := httptest.NewRequest(method, "http://amplipi.local:5001"+path, strings.NewReader(body))
	if key != nil {
		if err := SignRequest(req, id, key); err != nil {
			r.t.Fatal(err)
		}
	}
	return req
}

func (r *vrig) verify(req *http.Request, ip string, allowContainer bool) error {
	_, err := r.v.Verify(req, ip, allowContainer)
	return err
}

func TestSignaturesAccepted(t *testing.T) {
	r := newVRig(t)
	for name, c := range map[string]struct {
		id  string
		key any
	}{"p384": {r.p384ID, r.keys.p384}, "ml-dsa-87": {r.mlID, r.keys.ml}} {
		req := r.req("POST", "/api/container/apply", `{"version":"1.2.3"}`, c.id, c.key)
		id, err := r.v.Verify(req, "192.168.1.5", false)
		if err != nil || id.KeyID != c.id {
			t.Errorf("%s: %v", name, err)
		}
		if b := make([]byte, 100); func() int { n, _ := req.Body.Read(b); return n }() != len(`{"version":"1.2.3"}`) {
			t.Errorf("%s: body not restored for the handler", name)
		}
		// an empty body is signed too (Content-Digest of nothing)
		if _, err := r.v.Verify(r.req("GET", "/api/status", "", c.id, c.key), "192.168.1.5", false); err != nil {
			t.Errorf("%s GET: %v", name, err)
		}
	}
}

func TestSignaturesRejected(t *testing.T) {
	r := newVRig(t)
	good := func() *http.Request { return r.req("POST", "/api/x", `{"a":1}`, r.mlID, r.keys.ml) }
	cases := map[string]func() *http.Request{
		"unsigned":                    func() *http.Request { return r.req("POST", "/api/x", `{}`, "", nil) },
		"unknown key id":              func() *http.Request { return r.req("POST", "/api/x", `{}`, "0123456789abcdef", r.keys.ml) },
		"wrong algorithm for the key": func() *http.Request { return r.req("POST", "/api/x", `{}`, r.mlID, r.keys.p384) },
		"body changed after signing": func() *http.Request {
			q := good()
			q.Body = httptest.NewRequest("POST", "/", strings.NewReader(`{"a":2}`)).Body
			return q
		},
		"missing Content-Digest": func() *http.Request {
			q := good()
			q.Header.Del("Content-Digest")
			return q
		},
		"wrong Content-Digest": func() *http.Request {
			q := good()
			q.Header.Set("Content-Digest", "sha-512=:"+strings.Repeat("A", 86)+"==:")
			return q
		},
		"sha-256 digest only": func() *http.Request {
			q := good()
			h := sha256.Sum256([]byte(`{"a":1}`))
			q.Header.Set("Content-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(h[:])+":")
			return q
		},
		"method changed": func() *http.Request { q := good(); q.Method = "DELETE"; return q },
		"target changed": func() *http.Request { q := good(); q.URL.Path = "/api/y"; q.RequestURI = "/api/y"; return q },
		"wrong tag": func() *http.Request {
			q := good()
			q.Header.Set("Signature-Input", strings.Replace(q.Header.Get("Signature-Input"), `tag="amplipi"`, `tag="other"`, 1))
			return q
		},
		"no tag": func() *http.Request {
			q := good()
			q.Header.Set("Signature-Input", strings.Replace(q.Header.Get("Signature-Input"), `;tag="amplipi"`, ``, 1))
			return q
		},
		"container key from an enrolled endpoint": func() *http.Request { return r.req("POST", "/api/x", `{}`, ContainerKeyID, r.cont) },
	}
	for name, mk := range cases {
		if err := r.verify(mk(), "192.168.1.5", false); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOtherAlgorithmsRefused(t *testing.T) {
	r := newVRig(t)
	// a request signed as ed25519 or hmac-sha256 with a known keyid never verifies: the verifier only builds the key's own algorithm
	req := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
	for _, alg := range []string{"ed25519", "hmac-sha256", "ecdsa-p256-sha256", "rsa-v1_5-sha256", "ml-dsa-65"} {
		q := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
		q.Header.Set("Signature-Input", strings.Replace(q.Header.Get("Signature-Input"), `alg="ecdsa-p384-sha384"`, `alg="`+alg+`"`, 1))
		if r.verify(q, "1.2.3.4", false) == nil {
			t.Errorf("alg %s accepted", alg)
		}
	}
	if r.verify(req, "1.2.3.4", false) != nil {
		t.Fatal("control request failed")
	}
}

func TestTimeWindowAndReplay(t *testing.T) {
	r := newVRig(t)
	req := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
	if err := r.verify(req, "1.2.3.4", false); err != nil {
		t.Fatal(err)
	}
	// replay of the same request
	req2 := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
	h := req2.Header.Clone()
	if err := r.verify(req2, "1.2.3.4", false); err != nil {
		t.Fatal(err)
	}
	replay := r.req("POST", "/api/x", `{}`, "", nil)
	replay.Header = h
	if err := r.verify(replay, "1.2.3.4", false); err == nil {
		t.Fatal("replayed nonce accepted")
	}
	// clock window: the verifier's clock is moved relative to the signature's created time
	for name, shift := range map[string]time.Duration{"too old": 5*time.Minute + 5*time.Second, "too far ahead": -31 * time.Second} {
		q := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
		r.v.Now = func() time.Time { return time.Now().Add(shift) }
		if err := r.verify(q, "1.2.3.4", false); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for name, shift := range map[string]time.Duration{"4 min old": 4 * time.Minute, "20 s ahead": -20 * time.Second} {
		q := r.req("POST", "/api/x", `{}`, r.p384ID, r.keys.p384)
		r.v.Now = func() time.Time { return time.Now().Add(shift) }
		if err := r.verify(q, "1.2.3.4", false); err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
}

func TestNonceCacheBoundedFailClosed(t *testing.T) {
	now := time.Now()
	c := NewNonceCache(func() time.Time { return now })
	c.cap = 3
	for _, n := range []string{"a", "b", "c"} {
		if !c.Add(n) {
			t.Fatal(n)
		}
	}
	if c.Add("d") {
		t.Fatal("a full cache accepted a new nonce")
	}
	if c.Add("a") {
		t.Fatal("reuse accepted")
	}
	now = now.Add(MaxAge + MaxAhead + time.Second) // entries expire, room again
	if !c.Add("d") {
		t.Fatal("expired entries were not released")
	}
	// a bad signature does not use up a slot (nonces are recorded after verification)
	r := newVRig(t)
	r.v.Nonces.cap = 1
	bad := r.req("POST", "/api/x", `{"a":1}`, r.mlID, r.keys.ml)
	bad.Body = httptest.NewRequest("POST", "/", strings.NewReader(`{"a":2}`)).Body
	r.verify(bad, "1.2.3.4", false)
	if err := r.verify(r.req("POST", "/api/x", `{}`, r.mlID, r.keys.ml), "1.2.3.4", false); err != nil {
		t.Fatalf("an unsigned request filled the nonce cache: %v", err)
	}
	if err := r.verify(r.req("POST", "/api/x", `{}`, r.mlID, r.keys.ml), "1.2.3.4", false); err == nil {
		t.Fatal("full cache accepted a request")
	}
}

func TestContainerKey(t *testing.T) {
	r := newVRig(t)
	req := r.req("POST", "/api/host/reboot", ``, ContainerKeyID, r.cont)
	if err := r.verify(req, "10.0.0.50", true); err != nil {
		t.Fatal(err)
	}
	if err := r.verify(r.req("POST", "/api/host/reboot", ``, ContainerKeyID, r.cont), "10.0.0.51", true); err == nil {
		t.Fatal("container key accepted from another IP")
	}
	if err := r.verify(r.req("POST", "/api/container/apply", ``, ContainerKeyID, r.cont), "10.0.0.50", false); err == nil {
		t.Fatal("container key accepted on another endpoint")
	}
	other, _ := mldsa.GenerateKey(mldsa.MLDSA87())
	if err := r.verify(r.req("POST", "/api/host/reboot", ``, ContainerKeyID, other), "10.0.0.50", true); err == nil {
		t.Fatal("a key that is not the per-start key was accepted")
	}
	r.v.ContainerKey = func() ([]byte, string, bool) { return nil, "", false }
	if err := r.verify(r.req("POST", "/api/host/reboot", ``, ContainerKeyID, r.cont), "10.0.0.50", true); err == nil {
		t.Fatal("container key accepted with no running container")
	}
}

func TestEnrollmentPasswordPairingAndRateLimit(t *testing.T) {
	st, _ := OpenStore(t.TempDir())
	cl, _ := OpenClients(t.TempDir())
	now := time.Now()
	nowf := func() time.Time { return now }
	var shown string
	e := &Enroller{Clients: cl, Store: st, Limit: NewRateLimiter(nowf), Now: nowf,
		ShowCode: func(c string) error { shown = c; return nil }}
	k := newTestKeys(t)
	pw := st.DefaultPassword()
	if _, err := e.Login("1.1.1.1", "wrong", "b", k.p384PEM); err != ErrBadLogin {
		t.Fatal(err)
	}
	c, err := e.Login("1.1.1.1", pw, "browser", k.p384PEM)
	if err != nil || c.Via != "password" || c.Alg != AlgP384 {
		t.Fatal(c, err)
	}
	if _, err := e.Login("1.1.1.1", pw, "browser", k.mlPEM); err == nil {
		t.Fatal("password login enrolled a non-P-384 key")
	}
	// rate limit: 5 failures per minute per IP, then 429 even with the right password
	for i := 0; i < 5; i++ {
		e.Login("2.2.2.2", "wrong", "b", k.p384PEM)
	}
	if _, err := e.Login("2.2.2.2", pw, "b", k.p384PEM); err != ErrRateLimited {
		t.Fatalf("not rate limited: %v", err)
	}
	if _, err := e.Login("3.3.3.3", pw, "b", k.p384PEM); err != nil {
		t.Fatal("another IP was limited")
	}
	now = now.Add(61 * time.Second)
	if _, err := e.Login("2.2.2.2", pw, "b", k.p384PEM); err != nil {
		t.Fatalf("still limited after a minute: %v", err)
	}
	// pairing
	if _, err := e.Pair("4.4.4.4", "x", AlgMLDSA87, k.mlPEM, "00000000"); err != ErrNoPairing {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.StartPairing())
	if len(shown) != 8 {
		t.Fatal("code", shown)
	}
	if e.StartPairing() != ErrTooSoon {
		t.Fatal("pair/start more than once a minute")
	}
	var fp string
	e.ShowFingerprint = func(f string) { fp = f }
	got, err := e.Pair("4.4.4.4", "ha", AlgMLDSA87, k.mlPEM, shown)
	if err != nil || got.Via != "pairing" || fp != got.ID || len(fp) != 16 {
		t.Fatal(got, err, fp)
	}
	if _, err := e.Pair("4.4.4.4", "ha", AlgMLDSA87, k.mlPEM, shown); err != ErrNoPairing {
		t.Fatal("code reused", err)
	}
	// 5 attempts per code
	now = now.Add(2 * time.Minute)
	must(e.StartPairing())
	code := shown
	for i := 0; i < 5; i++ {
		e.Limit = NewRateLimiter(nowf) // isolate the per-code limit from the per-IP one
		if _, err := e.Pair("5.5.5.5", "ha", AlgMLDSA87, k.mlPEM, "11111111"); err != ErrBadCode {
			t.Fatal(err)
		}
	}
	if _, err := e.Pair("5.5.5.5", "ha", AlgMLDSA87, k.mlPEM, code); err != ErrNoPairing {
		t.Fatal("the code survived 5 wrong attempts", err)
	}
	// expiry
	now = now.Add(2 * time.Minute)
	must(e.StartPairing())
	code = shown
	now = now.Add(CodeTTL + time.Second)
	if _, err := e.Pair("6.6.6.6", "ha", AlgMLDSA87, k.mlPEM, code); err != ErrNoPairing {
		t.Fatal("expired code accepted", err)
	}
	// no display: 409 path
	e2 := &Enroller{Clients: cl, Store: st, Limit: NewRateLimiter(nowf), Now: nowf, ShowCode: func(string) error { return ErrNoDisplay }}
	if e2.StartPairing() != ErrNoDisplay {
		t.Fatal("pairing without a display")
	}
}

func TestClientsStore(t *testing.T) {
	dir := t.TempDir()
	c, _ := OpenClients(dir)
	k := newTestKeys(t)
	a, err := c.Add("one", AlgP384, k.p384PEM, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][3]string{{"", AlgP384, k.p384PEM}, {"x", "ed25519", k.p384PEM}, {"x", AlgP384, k.mlPEM}, {"x", AlgMLDSA87, k.p384PEM}, {"x", AlgP384, "junk"}} {
		if _, err := c.Add(bad[0], bad[1], bad[2], "ssh"); err == nil {
			t.Errorf("accepted %v", bad[:2])
		}
	}
	// another process edits the file (the keys subcommand): picked up without a restart
	c2, _ := OpenClients(dir)
	b, _ := c2.Add("two", AlgMLDSA87, k.mlPEM, "ssh")
	if _, ok := c.Get(b.ID); !ok {
		t.Fatal("reload")
	}
	if err := c.Remove(a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := c.Remove(b.ID, b.ID); err != ErrLastKey {
		t.Fatalf("revoked the last key: %v", err)
	}
	if err := c.Remove("nope", ""); err == nil {
		t.Fatal("missing key")
	}
}

// Requests signed by the Python libraries the web app uses (http-message-signatures and cryptography), made by
// testdata/gen_python_fixtures.py, verify with the same Verifier.
func TestPythonFixtures(t *testing.T) { testFixtures(t, "../testdata/python-fixtures.json", 3) }

// Requests signed by the page's JavaScript signer (testdata/gen_js_fixtures.mjs) verify too.
func TestJSSignerFixtures(t *testing.T) { testFixtures(t, "../testdata/js-fixtures.json", 2) }

func testFixtures(t *testing.T, file string, min int) {
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name      string            `json:"name"`
		Alg       string            `json:"alg"`
		KeyID     string            `json:"key_id"`
		PublicKey string            `json:"public_key"`
		Method    string            `json:"method"`
		URL       string            `json:"url"`
		Body      string            `json:"body"`
		Created   int64             `json:"created"`
		Headers   map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil || len(fixtures) < min {
		t.Fatal(err, len(fixtures))
	}
	for _, f := range fixtures {
		t.Run(f.Name, func(t *testing.T) {
			cl, _ := OpenClients(t.TempDir())
			c, err := cl.Add("python", f.Alg, f.PublicKey, "ssh")
			if err != nil || c.ID != f.KeyID {
				t.Fatalf("the key id is the fingerprint of the key: %v %q vs %q", err, c.ID, f.KeyID)
			}
			now := time.Unix(f.Created, 0).Add(10 * time.Second)
			mk := func(body string) *http.Request {
				req := httptest.NewRequest(f.Method, f.URL, strings.NewReader(body))
				for k, v := range f.Headers {
					req.Header.Set(k, v)
				}
				return req
			}
			v := &Verifier{Clients: cl, Nonces: NewNonceCache(func() time.Time { return now }), Now: func() time.Time { return now }}
			if _, err := v.Verify(mk(f.Body), "1.2.3.4", false); err != nil {
				t.Fatalf("a request signed by Python does not verify: %v", err)
			}
			if _, err := v.Verify(mk(f.Body), "1.2.3.4", false); err == nil {
				t.Fatal("replay accepted")
			}
			v.Nonces = NewNonceCache(func() time.Time { return now })
			if _, err := v.Verify(mk(f.Body+" "), "1.2.3.4", false); err == nil {
				t.Fatal("changed body accepted")
			}
			v.Now = func() time.Time { return now.Add(10 * time.Minute) }
			if _, err := v.Verify(mk(f.Body), "1.2.3.4", false); err == nil {
				t.Fatal("old request accepted")
			}
		})
	}
}
