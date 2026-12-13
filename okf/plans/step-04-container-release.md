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

Every AmpliPi release gains two assets, `amplipi-<version>-amd64.tar.xz` and `amplipi-<version>-arm64.tar.xz` (production container images from [step 03](step-03-container-build.md)), covered by a signed `SHA256SUMS`. This step also creates the Go module the updater will grow from, starting with the signing tool, so CI and the device share one signature implementation. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 03. Branch slug: `04-container-release`. Commit types: `feat:` for the signing tool, `ci:` for workflows.
* **Touches `.github/`**: the sandbox launcher holds the PR until the maintainer confirms. Say so in the PR.
* **Maintainer action required** before the first signed release: create the key and the `RELEASE_SIGNING_KEY` repo secret (commands below). The executor cannot do this; without the secret the release must fail, never publish unsigned.

# Read first

* `.github/workflows/release.yml`: jobs `plan`, `bins`, `firmware`, `prepare` (builds the tarball, uploads artifacts `release-tarball`, `release-assets`, `release-bundle`), `publish` (attests and creates the release from `/tmp/release/assets/*`). **Verify** where `SHA256SUMS` is created today.[^release-yml]
* `.github/workflows/bins.yml`: the matrix pattern (`x64` on `ubuntu-latest`, `arm64` on `ubuntu-24.04-arm`) and `workflow_call` reuse.[^bins-yml]
* `container/build` and `container/README.md` from step 03.
* `go doc crypto/mldsa` for the Go version you install.[^go-mldsa]

# Part A: the signing tool (`os/updater`)

Create the Go module `os/updater` (module path `github.com/studcavity/AmpliPi/os/updater`, `go 1.27`; **verify** `crypto/mldsa` exists in that Go release with `go doc crypto/mldsa.MLDSA87`). No third-party dependencies.

* Package `os/updater/sig`:
  * `func Verify(trusted [][]byte, message, signature []byte) error`: parses each trusted raw public key with `mldsa.NewPublicKey(mldsa.MLDSA87(), key)` and returns nil if any verifies the signature (pure ML-DSA, empty context: `opts` nil). Error otherwise, naming how many keys were tried.
  * `func LoadTrustedKeys(dir string) ([][]byte, error)`: reads every `*.pub` file (base64 of the raw public key, one line) in `dir`; an empty or missing directory is an error (never "trust nothing means accept everything").
  * `func Sign(seed, message []byte) ([]byte, error)` (CI only).
  * `func PublicKeyPEM(raw []byte) ([]byte, error)`: SubjectPublicKeyInfo DER with algorithm OID `2.16.840.1.101.3.4.3.19` (id-ml-dsa-87, no parameters) wrapped in `-----BEGIN PUBLIC KEY-----`, for OpenSSL. Use `crypto/x509.MarshalPKIXPublicKey` if it supports ML-DSA keys in this Go release (**verify**); otherwise build it with `encoding/asn1`.
* Command `os/updater/cmd/amplipi-sign`:
  * `keygen --out-dir DIR`: writes `signing.seed` (base64 of the 32-byte seed, mode 0600), `release-mldsa87-<keyid>.pub` and `.pem`, where `<keyid>` is the first 8 hex digits of SHA-256 of the raw public key.
  * `sign --seed-file F FILE`: writes `FILE.sig` (raw signature bytes). Reads the seed from the file or, if `F` is `-`, from stdin; never from an argument (it would appear in process listings).
  * `verify --keys DIR FILE`: verifies `FILE.sig`; exit 0 or 1.
* Unit tests (`go test ./...`): round trip; wrong key fails; one flipped bit in message or signature fails; empty key dir fails; PEM parses back. Interop test, skipped unless `openssl version` reports 3.5 or newer: `openssl pkeyutl -verify -pubin -inkey <pem> -rawin -in <file> -sigfile <file>.sig` accepts a Go signature, and Go accepts an OpenSSL signature made with `openssl genpkey -algorithm ML-DSA-87` (read the seed with `openssl pkey -text`, or skip this direction if the seed cannot be extracted, and say so).
* `os/keys/`: commit the maintainer's `.pub` and `.pem` once they exist. Until then commit `os/keys/README.md` explaining how keys are made and rotated (add the new `.pub` next to the old one, release with the new key, remove the old one after every supported OS image trusts the new one).

# Part B: workflows

1. **New reusable workflow `.github/workflows/container.yml`** (`workflow_call` input `source-artifact` optional; plus `pull_request` on paths `amplipi/**`, `container/**`, `scripts/configure.py`, `requirements*.txt`, `web/**`, `bin/**`, `.github/workflows/container.yml`). Matrix `{arch: amd64, runner: ubuntu-latest}`, `{arch: arm64, runner: ubuntu-24.04-arm}`; on `pull_request` run amd64 only. Steps: install Incus (from the Ubuntu archive if its version is 6.0 or newer, else the Zabbly repo; **verify** on the runner image), `sudo incus admin init --minimal`, add the runner user to `incus-admin`; Docker on GitHub runners sets the iptables `FORWARD` policy to `DROP`, which blocks container networking, so allow forwarding for `incusbr0` (**verify** the fix: container must reach the internet). Get the source: the release tarball artifact when called by the release, else build `web/dist` (pnpm, as `release.yml` does) and the binaries (download `bins-x64` from a `bins.yml` call). Run `container/build --arch <arch>`; upload `amplipi-*.tar.xz` as artifact `container-<arch>`.
2. **`.github/workflows/go.yml`**: on `pull_request` for `os/updater/**`: `go vet ./...`, `go test ./...`, `gofmt -l` must be empty.
3. **`release.yml`**: add job `containers` (`needs: [plan, prepare]`, calls `container.yml` with the release tarball). `publish` gains `needs: containers`, downloads both `container-*` artifacts into `/tmp/release/assets`, then (re)creates `SHA256SUMS` over every asset, signs it (`go run ./os/updater/cmd/amplipi-sign sign --seed-file - SHA256SUMS` with the secret on stdin) and verifies it against `os/keys` before attesting and creating the release. If `RELEASE_SIGNING_KEY` is empty the job fails with a clear message. The release keeps `--latest` (container images belong to app releases; OS releases in step 10 must not take `latest`).

# Maintainer commands (put them in the PR description)

```sh
go run ./os/updater/cmd/amplipi-sign keygen --out-dir ~/amplipi-release-key   # on a trusted machine
gh secret set RELEASE_SIGNING_KEY --repo studcavity/AmpliPi < ~/amplipi-release-key/signing.seed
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
- [ ] A release run produces both arch images, a `SHA256SUMS` covering all assets, and `SHA256SUMS.sig` that verifies against `os/keys`; it fails without the secret.

# Out of scope

The updater itself (step 07); OS images (step 10).

[^release-yml]: .github/workflows/release.yml
[^bins-yml]: .github/workflows/bins.yml
[^go-mldsa]: Go crypto/mldsa package documentation
