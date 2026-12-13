---
type: Reference
title: "Ground rule: securing control endpoints on a LAN without TLS"
description: The rule every new network-facing endpoint or feature follows. Assess whether it has serious security impact; if it does, require RFC 9421 HTTP Message Signatures with CNSA algorithms and send nothing private. Covers key enrollment, the libraries to use and the existing endpoints that break the rule.
tags: [security, api, auth, rfc9421, cnsa, ground-rule]
status: draft
sources:
  - id: decision
    resource: "maintainer decision in a planning session with claude-code, 2026-12-13: RFC 9421 for updater control endpoints, CNSA-only algorithms, this ground rule, and the answers on browser login, password changes, enrollment and scope"
    title: Maintainer decision on LAN endpoint security
  - id: rfc9421
    resource: https://www.rfc-editor.org/rfc/rfc9421
    title: "RFC 9421: HTTP Message Signatures"
  - id: rfc9530
    resource: https://www.rfc-editor.org/rfc/rfc9530
    title: "RFC 9530: Digest Fields (Content-Digest)"
  - id: httpsig-pq
    resource: https://c2sp.org/httpsig-pq
    title: "C2SP httpsig-pq: ML-DSA algorithms for HTTP Message Signatures"
  - id: cnsa2
    resource: https://media.defense.gov/2022/Sep/07/2003071834/-1/-1/0/CSA_CNSA_2.0_ALGORITHMS_.PDF
    title: "NSA: Commercial National Security Algorithm Suite 2.0"
  - id: mdn-secure
    resource: https://developer.mozilla.org/en-US/docs/Web/Security/Secure_Contexts/features_restricted_to_secure_contexts
    title: "MDN: features restricted to secure contexts (SubtleCrypto)"
  - id: httpsign
    resource: https://github.com/yaronf/httpsign
    title: "yaronf/httpsign (Go, Apache-2.0), v0.7.0"
  - id: pyhms
    resource: https://pypi.org/project/http-message-signatures/
    title: "http-message-signatures (Python, Apache-2.0), 3.1.0"
  - id: noble-curves
    resource: https://github.com/paulmillr/noble-curves
    title: "@noble/curves (JavaScript, MIT), independently audited"
  - id: noble-pq
    resource: https://github.com/paulmillr/noble-post-quantum
    title: "@noble/post-quantum (JavaScript, MIT), not independently audited"
  - id: auth
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/auth.py
    title: amplipi/auth.py
  - id: app
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/app.py
    title: amplipi/app.py
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

AmpliPi is a local appliance. It is reached by IP address or by a name like `amplipi.local` or `amplipi.lan` that no public CA will certify, so **TLS is not available** without a side channel that delivers trusted certificates or CAs to every client. Other services, such as Home Assistant, are supported clients that control the unit over this plain-HTTP connection. Assume anyone on the LAN can **read and modify** traffic. The rule below was set by the maintainer on 2026-12-13 and applies to every addition to the codebase.[^decision] The first user is the host updater ([step 07](../plans/step-07-updater.md)).

# The rule

For every new endpoint or network-facing feature, and for every change to an existing one:

1. **Assess** whether it has serious security implications. It does if it:
   * reboots, powers off or restarts anything;
   * installs, updates or rolls back software;
   * changes passwords, keys, users, network settings or the update source;
   * enables remote access (SSH keys, the support tunnel);
   * replaces or exports configuration;
   * returns anything secret.

   Reading status, or changing volume, sources and zones, is not serious. Record the assessment in the PR description.
2. If it is serious, the request **must be authenticated** with an RFC 9421 HTTP Message Signature as specified below. Cookies, bearer tokens, API keys and passwords are secrets sent in clear and do not count.[^rfc9421]
3. **Transmit nothing private** in either direction: no passwords, private keys, shared secrets, session tokens or API keys in bodies, URLs, headers or cookies. A feature that cannot work without sending a secret is not added, or is added as an exception listed below with a removal plan.
4. **Use off-the-shelf cryptography** from the libraries named below. Never design a scheme: no custom MACs over hand-picked fields, and no home-grown encodings.

Low-impact endpoints keep whatever authentication they have, and still follow item 3.

A signature guarantees that a request came from an enrolled key and was not altered or replayed. It does not hide the request or authenticate the response: an attacker can still read requests and forge responses. Do not put decisions on the client side that depend on a response being genuine.

# Signature profile

| Item | Value |
|---|---|
| Algorithms (CNSA only)[^cnsa2] | `ml-dsa-87` (ML-DSA-87, CNSA 2.0) preferred;[^httpsig-pq] `ecdsa-p384-sha384` (CNSA 1.0) for clients that cannot do ML-DSA yet. Never `ed25519`, `ecdsa-p256-sha256`, `hmac-sha256`, `rsa-v1_5-sha256`, or other RSA. Each enrolled key has exactly one algorithm, and `alg` must match it. |
| Covered components | `@method`, `@target-uri`, `content-digest`. Every request carries `Content-Digest: sha-512=:...:`, including empty bodies (RFC 9530; SHA-512 because CNSA excludes SHA-256).[^rfc9530] |
| Parameters | `created`, `keyid`, `nonce` (at least 128 random bits), `alg`, `tag="amplipi"`. |
| Verifier | Accept only `created` within the last 5 min and at most 30 s ahead. Accept each nonce once, remembered for 5 min in a bounded cache that refuses new requests when full (fail closed). Check the tag and the per-key algorithm. **Check the body against `Content-Digest` separately**: a valid signature only proves the header was signed, not that the body matches it. |
| Clock | Devices sync time with NTP. Clients correct their own skew from the `Date` header of any response from the device, so a device whose clock is wrong before NTP still works. |
| Libraries | Go: `github.com/yaronf/httpsign` v0.7.0+ (pure Go, builds with `CGO_ENABLED=0`; native `crypto/mldsa`; nonce validator, algorithm and tag allow-lists).[^httpsign] Python: `http-message-signatures` 3.1.0+ with `cryptography` (ML-DSA-87 and P-384; Python 3.10+).[^pyhms] Browser: see below. |

Verified on 2026-12-13 in a sandbox: Python `http-message-signatures` 3.1.0 signed ML-DSA-87 and ECDSA P-384 requests (with a `Content-Digest` subclass set to `sha-512`), and a static (`CGO_ENABLED=0`) Go server using `yaronf/httpsign` v0.7.0 verified both. The server rejected a replayed nonce, an unknown `keyid` and a body changed after signing; the last was caught only by the separate digest check. An ML-DSA-87 `Signature` header is about 6.2 KB, and a P-384 one 135 bytes. `remitly-oss/httpsig-go` was rejected because it has no ML-DSA.

# Enrolling client keys

A client generates its own key pair and registers only the **public** key, which is not secret. The device stores each key with a name, an algorithm and how it was enrolled. Three ways, as the maintainer decided:[^decision]

* **SSH** (trusted path): `amplipi-updater keys add <name> <alg> <public key PEM file>` on the host over SSH (port 2222). Use this for Home Assistant and scripts.
* **Pairing code on the front-panel display** (convenience). A request asks the display to show a one-time code, valid for 5 minutes with 5 attempts. The client sends its public key with the code, and the display then shows the new key's fingerprint so the user can compare it with the client's. *Known gap:* an attacker watching the LAN sees the code and can race to enroll its own key, or swap in its own key, during those minutes. Comparing the fingerprint catches the swap.
* **Password login, browser only** (exception, below): the updater page enrolls the browser's key with the system password.

Signed requests from an enrolled key can list and revoke keys.

# Browsers

Over plain HTTP the browser's WebCrypto signing API (`crypto.subtle`) does not exist: it is restricted to secure contexts (HTTPS or `localhost`).[^mdn-secure] `crypto.getRandomValues` does work. Pages served by the device therefore sign with a vendored, pinned JavaScript library:

* `@noble/curves` P-384 (independently audited), so `ecdsa-p384-sha384` (CNSA 1.0, allowed for interop).[^noble-curves]
* Switch to `ml-dsa-87` from `@noble/post-quantum` once that library is independently audited. As of 2026-12-13 it is self-audited only.[^noble-pq]

The private key lives in the page's `localStorage` (the updater page) and can be read by any script running in that origin.

*Known gap:* over plain HTTP an active attacker can rewrite the page and its scripts, and so steal the key or sign what it likes. Browser signing protects against passive sniffing and replay, not against an active attacker who tampers with the page. Use enrolled non-browser clients where that matters.

# Exceptions (break the rule today, slated for removal)

| Where | What | Why it breaks the rule | Removal |
|---|---|---|---|
| Host updater (step 07) | `POST /login` with the system password, which enrolls a browser key | Sends the password in clear | When pairing-code enrollment has worked in the field for one release |
| Host updater (step 07) | `POST /api/password` (`current`, `new`) | Sends passwords in clear | Replace with SSH `passwd` (already synced) or an encrypted submission (HPKE, RFC 9180, CNSA suite) |
| AmpliPi app, port 80[^auth][^app] | Session cookie `amplipi-session` and `api-key` query parameter; admin password login and changes | Bearer secrets and passwords in clear | Follow-up: move the app's serious endpoints to signatures |
| AmpliPi app | `/api/reboot`, `/api/shutdown` and `/api/restart` (the app's own authentication; the call on to the host updater is signed, see [host-updater](../operations/host-updater.md)), `/api/factory_reset`, `/api/reset`, `/api/load` (config upload) and config download | Serious actions authenticated only by the above; the config holds stream credentials | Same follow-up |
| AmpliPi app | Stream create and update with service passwords or tokens (`/api/stream`, `/api/streams/{sid}`) | Third-party credentials in clear | Same follow-up |
| AmpliPi app (step 03) | Support tunnel request and `support_api_endpoint` setting | Opens remote access; authenticated by the app's session only | **First** in the same follow-up |

New code adds nothing to this table without the maintainer's agreement.

[^decision]: Maintainer decision on LAN endpoint security
[^rfc9421]: RFC 9421: HTTP Message Signatures
[^rfc9530]: RFC 9530: Digest Fields (Content-Digest)
[^httpsig-pq]: C2SP httpsig-pq: ML-DSA algorithms for HTTP Message Signatures
[^cnsa2]: NSA: Commercial National Security Algorithm Suite 2.0
[^mdn-secure]: MDN: features restricted to secure contexts (SubtleCrypto)
[^httpsign]: yaronf/httpsign (Go, Apache-2.0), v0.7.0
[^pyhms]: http-message-signatures (Python, Apache-2.0), 3.1.0
[^noble-curves]: @noble/curves (JavaScript, MIT), independently audited
[^noble-pq]: @noble/post-quantum (JavaScript, MIT), not independently audited
[^auth]: amplipi/auth.py
[^app]: amplipi/app.py
