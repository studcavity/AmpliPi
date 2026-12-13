---
type: Playbook
title: "Step 11: manual static IP for the host and the container"
description: Specification for optional static IPv4 settings for the host and the AmpliPi container, set through the host updater, with an automatic revert if the new host address is not confirmed.
tags: [plan, network, updater]
status: draft
sources:
  - id: review
    resource: review-2026-12-13.md
    title: Review of the OS and container plan (decision G1)
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

After flashing, the host keeps the unit's physical MAC and DHCP reservation while the AmpliPi container gets a new MAC and address; names (`amplipi.local`, the `amplipi` DHCP name) cover most users. This step lets a user pin both addresses instead (maintainer decision G1 in [the review](review-2026-12-13.md)).[^review] Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: steps 05 (host networking, `amplipi-bridge`), 07 (settings, profile, environment push), 10 (docs). Branch slug: `11-static-ip`. Commit type: `feat:`.
* Testable: x86_64 in QEMU; a CM3+ for the hardware check.

# Read first

* Step 05's `/etc/network/interfaces` and `/etc/init.d/amplipi-bridge`; step 07's settings, `Starting an instance` and the profile; step 03's networking note (which DHCP client the container uses).

# Design

**Settings** (in the updater's `settings.json`; unknown keys kept as before): `network.host` and `network.container`, each `{"mode": "dhcp"}` (default) or `{"mode": "static", "address": "192.168.1.20/24", "gateway": "192.168.1.1", "dns": ["192.168.1.1"]}`. IPv4 only. Validation: address with prefix length, gateway inside that subnet, 1-3 DNS servers, host and container addresses different.

**Host.** `amplipi-bridge` (step 05) writes a static `br0` stanza (`iface br0 inet static`, `address`, `gateway`) and `/etc/resolv.conf` (tmpfs layer) from the settings when `mode` is `static`. Applying a host change: `PUT /api/network` saves it, restarts networking and starts a **5-minute confirmation timer**; the page, still loaded from the old address (its signing key belongs to that origin), sends the signed `POST /api/network/confirm` to the new address (the updater answers the CORS preflight for this one path from any origin; no credentials are involved), then offers a link to the new address, where the browser enrolls again. Without the confirmation the updater restores the previous settings and restarts networking, so a typo cannot lock the user out (the alternative is reflashing). The pending state is kept in memory and in `state.json`, so a reboot during the timer also reverts.

**Container.** The updater writes `/etc/amplipi/network.json` with the container settings into the instance's rootfs before each start (step 07's environment files); `container/firstboot` (step 03) applies it to the container's network configuration before networking comes up (**verify** where for the DHCP client step 03 found: for example a systemd-networkd `.network` file in `/run/systemd/network`, so nothing persists in the image). A container change takes effect by restarting the container; no confirmation timer (the host page stays reachable).

**API.** `GET`/`PUT /api/network` and `POST /api/network/confirm`, all signed (step 07; network settings have serious impact under [the ground rule](../architecture/network-security.md)). The host page gains a Network section. The display's Starting screen already shows the host address (step 09).

# Tests

* Go unit: validation cases; the confirmation timer with a fake clock (confirmed, timed out, reboot during the timer); the generated interfaces stanza.
* Python unit (`tests/test_container_setup.py`): `firstboot` writes the expected network file for static and DHCP.
* QEMU (x86_64, `os/tests/network-qemu`): set a static host address in QEMU's user network, confirm, reboot, still reachable; set a wrong gateway and do not confirm: reverts within 5 min; static container address reachable from the host.
* Hardware (in `os/HARDWARE_TEST.md`; state whether run): static host and container addresses on a real LAN, with mDNS still advertising the container.

# Deliverables

Settings, host and container changes, API and page section, tests above, `docs/os_imaging.md` ("Addresses after flashing" gains the static option), `CHANGELOG.md` (`System`: static IP settings for host and AmpliPi). OKF: host updater and host OS pages, the plan's step table.

# Acceptance criteria

- [ ] Host and container can each be set to a static IPv4 address or DHCP from the host page.
- [ ] An unconfirmed host change reverts within 5 minutes, including across a reboot.
- [ ] Nothing about the network is written to the container image or the squashfs; settings live in `settings.json` only.

# Out of scope

Wi-Fi, IPv6 static addresses, VLANs, more than one wired port.

[^review]: Review of the OS and container plan (decision G1)
