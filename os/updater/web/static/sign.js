// RFC 9421 signer for the updater: ECDSA P-384 / SHA-384 over @method, @target-uri and a SHA-512 Content-Digest, tag "amplipi".
// Pure JavaScript (vendor/noble-p384.js) because crypto.subtle does not exist on plain HTTP. Works in browsers and in node.
import { p384, sha256, sha384, sha512 } from './vendor/noble-p384.js';

const b64 = (u8) => btoa(String.fromCharCode(...u8));
const hex = (u8) => Array.from(u8, (x) => x.toString(16).padStart(2, '0')).join('');
const SPKI_PREFIX = Uint8Array.from([0x30, 0x76, 0x30, 0x10, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06, 0x05, 0x2b, 0x81, 0x04, 0x00, 0x22, 0x03, 0x62, 0x00]);

export function newKey() {
  const { secretKey } = p384.keygen();
  return { secret: hex(secretKey), ...publicOf(hex(secretKey)) };
}

export function publicOf(secretHex) {
  const secret = Uint8Array.from(secretHex.match(/../g), (h) => parseInt(h, 16));
  return describe(p384.getPublicKey(secret, false));
}

// the enrolled key id is the first 16 hex digits of the SHA-256 of the SubjectPublicKeyInfo DER
function describe(uncompressed) {
  const der = new Uint8Array(SPKI_PREFIX.length + uncompressed.length);
  der.set(SPKI_PREFIX);
  der.set(uncompressed, SPKI_PREFIX.length);
  const lines = b64(der).match(/.{1,64}/g).join('\n');
  return { keyId: hex(sha256(der)).slice(0, 16), pem: `-----BEGIN PUBLIC KEY-----\n${lines}\n-----END PUBLIC KEY-----\n` };
}

// Returns the headers to send: Content-Digest, Signature-Input, Signature. `created` and `nonce` are only set by tests.
export function signRequest({ method, url, body = '', secret, created = Math.floor(Date.now() / 1000), nonce }) {
  const { keyId } = publicOf(secret);
  nonce ??= b64(crypto.getRandomValues(new Uint8Array(18))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  const digest = `sha-512=:${b64(sha512(new TextEncoder().encode(body)))}:`;
  const params = `("@method" "@target-uri" "content-digest");created=${created};keyid="${keyId}";alg="ecdsa-p384-sha384";nonce="${nonce}";tag="amplipi"`;
  const base = `"@method": ${method}\n"@target-uri": ${url}\n"content-digest": ${digest}\n"@signature-params": ${params}`;
  const key = Uint8Array.from(secret.match(/../g), (h) => parseInt(h, 16));
  const sig = p384.sign(new TextEncoder().encode(base), key, { prehash: true }); // r||s, 96 bytes
  return { 'Content-Digest': digest, 'Signature-Input': `sig1=${params}`, Signature: `sig1=:${b64(sig)}:` };
}
