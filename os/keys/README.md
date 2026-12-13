# Release signing keys

Every release asset list (`SHA256SUMS`) is signed with ML-DSA-87 (FIPS 204, pure mode, empty context) by CI. This directory holds the
trusted public keys: `release-mldsa87-<keyid>.pub` (base64 of the raw public key, one line; what `amplipi-sign verify` and the updater
read) and `.pem` (SubjectPublicKeyInfo, for OpenSSL). `<keyid>` is the first 8 hex digits of the SHA-256 of the raw public key. No key
is committed yet: the release workflow fails until the maintainer has created one (`SHA256SUMS.sig` is checked against this directory
before anything is published).

## Create the key (maintainer, once, on a trusted machine)

```sh
cd os/updater && go run ./cmd/amplipi-sign keygen --out-dir ~/amplipi-release-key
# protected environment, deployable only from main and release tags (no required reviewer for now: main is protected and
# outside contributions are off; add a reviewer later in Settings > Environments). Step 10 adds an os/* tag policy.
gh api -X PUT repos/studcavity/AmpliPi/environments/release-signing \
  -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
gh api -X POST repos/studcavity/AmpliPi/environments/release-signing/deployment-branch-policies -f name=main -f type=branch
gh api -X POST repos/studcavity/AmpliPi/environments/release-signing/deployment-branch-policies -f name='*.*.*' -f type=tag
gh secret set RELEASE_SIGNING_KEY --repo studcavity/AmpliPi --env release-signing < ~/amplipi-release-key/signing.seed
cp ~/amplipi-release-key/release-mldsa87-*.pub ~/amplipi-release-key/release-mldsa87-*.pem os/keys/   # commit these
```

Keep `signing.seed` offline as the backup; it is the only copy outside GitHub. Never commit it.

## Verify a release by hand

```sh
openssl pkeyutl -verify -pubin -inkey os/keys/release-mldsa87-<keyid>.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig   # OpenSSL 3.5+
sha256sum -c --ignore-missing SHA256SUMS
```

## Rotate the key

Units that never apply OS updates keep only the key they shipped with, so a new key must be endorsed by the old one and overlap with it.

1. Generate the new key on a trusted machine: `amplipi-sign keygen --out-dir NEW`.
2. Endorse it with the old seed: `amplipi-sign endorse --seed-file OLD/signing.seed NEW/release-mldsa87-<newid>.pub` writes `<name>.pub.sig`.
   The signed message is `amplipi-key-endorsement-v1\n` plus the raw new public key, so an endorsement never verifies as a signature over a release.
3. Commit the new `.pub` and `.pem` to this directory at once, and the `.pub` with its `.pub.sig` to `os/keys/endorsements/`: the release
   workflow attaches everything in that directory to every release, before `SHA256SUMS` is written.
4. Replace the `RELEASE_SIGNING_KEY` secret with the new seed. From that release on CI signs with the new key.
5. Keep attaching the new `release-mldsa87-<newid>.pub` and its `.pub.sig` to **every** container and OS release for at least 12 months.
6. Remove the old key from this directory only after 12 months of OS releases have shipped with both keys.
