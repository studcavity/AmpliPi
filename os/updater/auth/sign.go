package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"

	"github.com/yaronf/httpsign"
)

// SignRequest signs req with the profile of the ground rule: @method, @target-uri and content-digest (sha-512, also for an empty
// body), tag "amplipi", a fresh nonce and the key's own algorithm. key is a *mldsa.PrivateKey (ML-DSA-87) or *ecdsa.PrivateKey
// (P-384). It serves Go clients and the tests; the web app and the browser page have their own signers.
func SignRequest(req *http.Request, keyID string, key any) error {
	nonce := make([]byte, 18)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	cfg := httpsign.NewSignConfig().SetKeyID(keyID).SetTag(Tag).SetNonce(base64.RawURLEncoding.EncodeToString(nonce))
	fields := httpsign.Headers(requiredFields...)
	var signer *httpsign.Signer
	var err error
	switch k := key.(type) {
	case *mldsa.PrivateKey:
		signer, err = httpsign.NewMLDSA87Signer(k, cfg, fields)
	case *ecdsa.PrivateKey:
		signer, err = httpsign.NewP384Signer(*k, cfg, fields)
	default:
		return fmt.Errorf("unsupported key type %T", key)
	}
	if err != nil {
		return err
	}
	var body io.ReadCloser = http.NoBody
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		body = io.NopCloser(bytes.NewReader(b))
		req.Body = io.NopCloser(bytes.NewReader(b))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
	}
	digest, err := httpsign.GenerateContentDigestHeader(&body, []string{httpsign.DigestSha512})
	if err != nil {
		return err
	}
	req.Header.Set("Content-Digest", digest)
	input, sig, err := httpsign.SignRequest("sig1", *signer, req)
	if err != nil {
		return err
	}
	req.Header.Set("Signature-Input", input)
	req.Header.Set("Signature", sig)
	return nil
}
