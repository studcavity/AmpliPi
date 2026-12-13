# Alpine trust anchors

Everything the OS build trusts from Alpine is in this directory, so trust comes from the repository and not from the builder image.

* `alpine-devel@lists.alpinelinux.org-*.rsa.pub`: the apk repository signing keys, copied on 2026-12-13 from the `alpine-keys` 2.6-r0
  package in Alpine 3.25.0's minirootfs (`/usr/share/apk/keys/x86_64/` for `4a6a0840`, `5261cecb`, `6165ee59` and
  `/usr/share/apk/keys/aarch64/` for `58199dcc`, `616ae350`). `apk --keys-dir` reads this directory when it builds the host root.
* `alpine-release-ncopa.asc`: the GPG key (fingerprint `0482 D840 22F5 2DF1 C4E7 CD43 293A CD09 07D9 495A`, Natanael Copa) that signs
  the release files, downloaded from <https://alpinelinux.org/keys/ncopa.asc>. `os/build` checks `alpine-minirootfs-*.tar.gz.asc` against
  it before unpacking the builder.

To bump Alpine, install the new release's `alpine-keys` package in a scratch root, replace the `.rsa.pub` files, and compare the GPG
fingerprint with the one on <https://alpinelinux.org/downloads/>.
