---
type: Playbook
title: "Step 04: publish signed container images on release"
description: Specification for the release workflow changes that build, sign with ML-DSA-87 and publish the container images, the signing tool, and a PR smoke test.
tags: [plan, release, ci, signing]
status: draft
sources:
  - id: release-yml
    resource: https://github.com/studcavity/AmpliPi/blob/main/.github/workflows/release.yml
    title: .github/workflows/release.yml
  - id: bins-yml
    resource: https://github.com/studcavity/AmpliPi/blob/main/.github/workflows/bins.yml
    title: .github/workflows/bins.yml
  - id: go-mldsa
    resource: https://pkg.go.dev/crypto/mldsa@go1.27.0
    title: Go crypto/mldsa package documentation
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Every AmpliPi release gains two assets, `amplipi-<version>-amd64.oci.tar` and `amplipi-<version>-arm64.oci.tar` (production OCI image archives from [step 03](step-03-container-build.md), built with buildah), covered by a signed `SHA256SUMS`. This step also creates the Go module the updater will grow from, starting with the signing tool, so CI and the device share one signature implementation. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 03. Branch slug: `04-container-release`. Commit types: `feat:` for the signing tool, `ci:` for workflows.
* **Touches `.github/`**: the sandbox launcher holds the PR until the maintainer confirms. Say so in the PR.
* **Maintainer action required** before the first signed release: create the key, the protected environment `release-signing` and its `RELEASE_SIGNING_KEY` secret (commands below). The executor cannot do this; without the secret the release must fail, never publish unsigned.

# Read first

* `.github/workflows/release.yml`: jobs `plan`, `bins`, `firmware`, `prepare` (builds the tarball, uploads artifacts `release-tarball`, `release-assets`, `release-bundle`), `publish` (attests and creates the release from `/tmp/release/assets/*`). **Verify** where `SHA256SUMS` is created today.[^release-yml]
* `.github/workflows/bins.yml`: the matrix pattern (`x64` on `ubuntu-latest`, `arm64` on `ubuntu-24.04-arm`) and `workflow_call` reuse.[^bins-yml]
* `container/build` and `container/README.md` from step 03.
* `go doc crypto/mldsa` for the Go version you install.[^go-mldsa]

# Part A: the signing tool (`os/updater`)

Create the Go module `os/updater` (module path `github.com/studcavity/AmpliPi/os/updater`, `go 1.27`; `crypto/mldsa` is new in Go 1.27, checked with Go 1.27.5 on 2026-12-13). No third-party dependencies.

* Package `os/updater/sig`:
  * `func Verify(trusted [][]byte, message, signature []byte) error`: parses each trusted raw public key with `mldsa.NewPublicKey(mldsa.MLDSA87(), key)` and returns nil if any verifies the signature (pure ML-DSA, empty context: `opts` nil). Error otherwise, naming how many keys were tried.
  * `func LoadTrustedKeys(dir string) ([][]byte, error)`: reads every `*.pub` file (base64 of the raw public key, one line) in `dir`; an empty or missing directory is an error (never "trust nothing means accept everything").
  * `func Sign(seed, message []byte) ([]byte, error)` (CI only).
  * `func PublicKeyPEM(raw []byte) ([]byte, error)`: SubjectPublicKeyInfo PEM (`-----BEGIN PUBLIC KEY-----`) for OpenSSL, from `crypto/x509.MarshalPKIXPublicKey` (checked on 2026-12-13: Go 1.27 marshals and parses ML-DSA-87 keys, and OpenSSL 3.5 accepts the result).
  * Key rotation (maintainer decision, [plan review](review-2026-12-13.md) G5): `func EndorseKey(seed, newPub []byte) ([]byte, error)` and `func VerifyEndorsement(trusted [][]byte, newPub, sig []byte) error`. The signed message is the fixed prefix `amplipi-key-endorsement-v1\n` followed by the raw new public key, so an endorsement can never be mistaken for a signature over `SHA256SUMS` or the other way round.
* Command `os/updater/cmd/amplipi-sign`:
  * `keygen --out-dir DIR`: writes `signing.seed` (base64 of the 32-byte seed, mode 0600), `release-mldsa87-<keyid>.pub` and `.pem`, where `<keyid>` is the first 8 hex digits of SHA-256 of the raw public key.
  * `sign --seed-file F FILE`: writes `FILE.sig` (raw signature bytes). Reads the seed from the file or, if `F` is `-`, from stdin; never from an argument (it would appear in process listings).
  * `verify --keys DIR FILE`: verifies `FILE.sig`; exit 0 or 1.
  * `endorse --seed-file F NEW.pub`: writes `NEW.pub.sig`, the old key's endorsement of the new key (seed handling as `sign`).
* Unit tests (`go test ./...`): round trip; wrong key fails; one flipped bit in message or signature fails; empty key dir fails; PEM parses back; an endorsement verifies with the old key, fails with any other key, and is rejected by `Verify` as a signature over the same bytes without the prefix (domain separation). Interop test, skipped unless `openssl version` reports 3.5 or newer: `openssl pkeyutl -verify -pubin -inkey <pem> -rawin -in <file> -sigfile <file>.sig` accepts a Go signature, and Go verifies a signature made with `openssl genpkey -algorithm ML-DSA-87` / `openssl pkeyutl -sign -rawin` using the PEM public key (both directions passed by hand on 2026-12-13).
* `os/keys/`: commit the maintainer's `.pub` and `.pem` once they exist. Until then commit `os/keys/README.md` explaining how keys are made and rotated: generate the new key on a trusted machine; `endorse` it with the old one; from the rotation release on, sign with the new key and attach `release-mldsa87-<newid>.pub` and its `.pub.sig` to **every** container and OS release for at least 12 months; add the new `.pub` to `os/keys/` at once and remove the old one only after 12 months of OS releases have shipped with both. Units that never apply OS updates (the default is `download`) keep trusting new releases through the endorsement (step 07).

# Part B: workflows

1. **New reusable workflow `.github/workflows/container.yml`** (`workflow_call` input `source-artifact` optional; plus `pull_request` on paths `amplipi/**`, `container/**`, `requirements*.txt`, `web/**`, `bin/**`, `.github/workflows/container.yml`). Matrix `{arch: amd64, runner: ubuntu-latest}`, `{arch: arm64, runner: ubuntu-24.04-arm}`; on `pull_request` run amd64 only. Steps: `sudo apt-get install -y lxc buildah` (**verify** the runner image's LXC is 5.0 or newer: Ubuntu 24.04 ships 5.0.3 and 26.04 6.0.6), add `root:100000:65536` to `/etc/subuid` and `/etc/subgid`, and check that root can start an unprivileged container there (Ubuntu's AppArmor user-namespace restriction applies to unprivileged users, not root: **verify**). No bridge or firewall change is needed: the build container shares the runner's network and the smoke test uses loopback only (step 03). Get the source: the release tarball artifact when called by the release, else build `web/dist` (pnpm, as `release.yml` does) and the binaries (download `bins-x64` from a `bins.yml` call). Run `sudo container/build --arch <arch>`, then start the archive under LXC with `tests/test_container_image.py` (step 03's follow-up, formerly a separate `container-image.yml`; a PR tolerates the test skipping when the runner cannot start LXC, the release does not); on the release path only, upload `amplipi-*-<arch>.oci.tar` as artifact `container-<arch>`.
2. **`.github/workflows/go.yml`**: on `pull_request` for `os/updater/**`: `go vet ./...`, `go test ./...`, `gofmt -l` must be empty.
3. **`release.yml`**: add job `containers` (`needs: [plan, prepare]`, calls `container.yml` with the release tarball). `publish` gains `needs: containers`, downloads both `container-*` artifacts into `/tmp/release/assets`, then (re)creates `SHA256SUMS` over every asset, signs it (`go run ./os/updater/cmd/amplipi-sign sign --seed-file - SHA256SUMS` with the secret on stdin; the signing job declares `environment: release-signing`, the only place the secret exists) and verifies it against `os/keys` before attesting and creating the release. If `RELEASE_SIGNING_KEY` is empty the job fails with a clear message. During a key rotation it also copies the endorsed key files listed in `os/keys/endorsements/` (if any) into the assets before `SHA256SUMS` is written. The release keeps `--latest` (container images belong to app releases; OS releases in step 10 must not take `latest`).
4. **Container manifest.** `publish` writes `amplipi-<version>-container.json` (`{"version", "min_os_version", "base_image"}`, read from the image's config labels in the OCI archive: `index.json` names the manifest blob, which names the config blob, step 03) into the assets before `SHA256SUMS` is written, so it is covered by the signature. The updater reads this small file before downloading an image (step 07).

# Maintainer commands (put them in the PR description)

```sh
go run ./os/updater/cmd/amplipi-sign keygen --out-dir ~/amplipi-release-key   # on a trusted machine
# protected environment, deployable only from main and release tags (no required reviewer for now:
# main is protected and outside contributions are off; add a reviewer later in Settings > Environments).
# The executor checks these REST calls against GitHub's environments API docs before putting them in the PR;
# step 10 adds an os/* tag policy.
gh api -X PUT repos/studcavity/AmpliPi/environments/release-signing \
  -F 'deployment_branch_policy[protected_branches]=false' -F 'deployment_branch_policy[custom_branch_policies]=true'
gh api -X POST repos/studcavity/AmpliPi/environments/release-signing/deployment-branch-policies -f name=main -f type=branch
gh api -X POST repos/studcavity/AmpliPi/environments/release-signing/deployment-branch-policies -f name='*.*.*' -f type=tag
gh secret set RELEASE_SIGNING_KEY --repo studcavity/AmpliPi --env release-signing < ~/amplipi-release-key/signing.seed
cp ~/amplipi-release-key/release-mldsa87-*.pub ~/amplipi-release-key/release-mldsa87-*.pem os/keys/
# keep signing.seed offline as the backup; it is the only copy outside GitHub
```

Manual verification of a release by an operator:

```sh
openssl pkeyutl -verify -pubin -inkey os/keys/release-mldsa87-<keyid>.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig
sha256sum -c --ignore-missing SHA256SUMS
```

# Deliverables

`os/updater/{go.mod,sig/,cmd/amplipi-sign/}`, `os/keys/README.md`, the three workflow changes, `CHANGELOG.md` (`Updates`: signed container images on each release; `Developing`: signing tool), OKF: the release section of `okf/operations/updates-and-releases.md` (new assets, signing, key rotation), step ticked in the plan.

# Tests

`go test ./...` in `os/updater` (with the OpenSSL interop test if OpenSSL 3.5+ is available; say whether it ran). `actionlint` on the changed workflows if available. The workflows themselves can only run in CI: run `release.yml` with `workflow_dispatch` `dry_run: true` after merge and report.

# Acceptance criteria

- [ ] `amplipi-sign` keygen/sign/verify work, with unit tests; OpenSSL interop tested or the reason it was not is stated.
- [ ] A PR touching `amplipi/` builds and smoke-tests the amd64 image.
- [ ] A release run produces both arch images, the container manifest, a `SHA256SUMS` covering all assets, and `SHA256SUMS.sig` that verifies against `os/keys`; it fails without the secret.
- [ ] The signing key exists only as a `release-signing` environment secret, used only by the publish job.
- [ ] `endorse` and `VerifyEndorsement` work, with domain-separation tests; `os/keys/README.md` describes the 12-month rotation overlap.

# Out of scope

The updater itself (step 07); OS images (step 10).

[^release-yml]: .github/workflows/release.yml
[^bins-yml]: .github/workflows/bins.yml
[^go-mldsa]: Go crypto/mldsa package documentation
