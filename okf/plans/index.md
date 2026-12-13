# Step specifications: Alpine A/B host OS with AmpliPi in an Incus container

Detailed, self-contained specifications for each step of [the OS and container plan](../operations/os-and-container-plan.md), written so that an implementer with no other context can execute one step at a time. Read the plan's decisions and its "Rules for executing the steps" first. Step 01 (the plan itself) is done.

* [Step 02: AmpliPi /healthcheck endpoint](step-02-healthcheck.md) - Specification for an unauthenticated /healthcheck route in the AmpliPi app that reports critical and informational checks and returns 200 or 503, with tests.
* [Step 03: container image build and removal of the old updater](step-03-container-build.md) - Specification for container/build, which uses Incus to produce production and debug AmpliPi images for arm64 and x86_64, and for removing the tarball updater while keeping its non-update settings.
* [Step 04: publish signed container images on release](step-04-container-release.md) - Specification for the release workflow changes that build, sign with ML-DSA-87 and publish the container images, the signing tool, and a PR smoke test.
* [Step 05: Alpine OS build and flashable images](step-05-os-build.md) - Specification for os/build, which produces the read-only Alpine host (squashfs, initramfs, slot files) and flashable images for arm64 and x86_64, plus the QEMU boot test and the CM3+ go/no-go.
* [Step 06: first-boot partitioning](step-06-first-boot-partitioning.md) - Specification for the initramfs code that creates partitions 3 and 4 when missing, safely and idempotently, with loop-image and QEMU tests.
* [Step 07: amplipi-updater (container lifecycle and API)](step-07-updater.md) - Specification for the static Go host service: release discovery, signature checks, container install, health polling, failback, settings, login and HTTP API.
* [Step 08: A/B OS updates and liveness](step-08-ab-updates.md) - Specification for installing OS images into the inactive slot, trial boots via tryboot or UEFI BootNext, commit and rollback rules, and the watchdog.
* [Step 09: front-panel display in the updater](step-09-display.md) - Specification for driving the e-ink and TFT panels from Go, the screens and refresh budget, and the display handoff to the container.
* [Step 10: OS image release and end-to-end CI](step-10-os-release.md) - Specification for publishing signed OS images on os/* tags and a CI job that boots the x86_64 image in QEMU to test A/B commit and rollback.
