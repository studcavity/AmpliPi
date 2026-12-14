// Makes js-fixtures.json: requests signed by the page's own signer (web/static/sign.js), verified by auth/verify_test.go.
// Run: node os/updater/testdata/gen_js_fixtures.mjs
import { writeFileSync } from 'node:fs';
import { newKey, signRequest } from '../web/static/sign.js';

const k = newKey();
const mk = (name, method, url, body) => ({
  name, alg: 'ecdsa-p384-sha384', key_id: k.keyId, public_key: k.pem, method, url, body,
  headers: (() => { const h = signRequest({ method, url, body, secret: k.secret }); return h; })(),
});
const out = [
  mk('js post with body', 'POST', 'http://amplipi.local:5001/api/container/apply', '{"version":"1.2.3"}'),
  mk('js get', 'GET', 'http://10.0.0.2:5001/api/status', ''),
];
for (const f of out) f.created = Number(/created=(\d+)/.exec(f.headers['Signature-Input'])[1]);
writeFileSync(new URL('./js-fixtures.json', import.meta.url), JSON.stringify(out, null, 1) + '\n');
