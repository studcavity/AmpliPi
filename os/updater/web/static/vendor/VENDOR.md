# Vendored: noble-p384.js

The page signs its requests (RFC 9421, ECDSA P-384 with SHA-384) in the browser. The updater is served over plain HTTP, where
`crypto.subtle` is unavailable, so a pure JavaScript implementation is needed. No off-the-shelf RFC 9421 library fits: the
npm ones (`http-message-sig` 0.4.0, `http-message-signatures` 1.1.2) sign through WebCrypto, which does not exist on an insecure
origin. `app.js` builds the signature base itself and uses only P-384 and SHA-2 from noble.

* `@noble/curves` 2.5.0 (MIT, https://github.com/paulmillr/noble-curves) and its dependency `@noble/hashes` 2.5.0 (MIT).
* Bundled with `esbuild` 0.28.2 (`--bundle --format=esm --minify`) from this entry file, with no changes to noble itself:

      export { p384 } from '@noble/curves/nist.js';
      export { sha256, sha384, sha512 } from '@noble/hashes/sha2.js';

* SHA-256 of `noble-p384.js`: `51d612b6b7460db3468b39f43594ff84eecd1841f9b34b758a77e35682158cc1`
* Licence text: `LICENSE-noble` (the same MIT licence covers `@noble/hashes`).

To update: `npm install @noble/curves @noble/hashes esbuild`, bundle as above, record the new versions and hash here, and run the Go
test `TestJSSignerFixtures` (fixtures from `os/updater/testdata/gen_js_fixtures.mjs`).
