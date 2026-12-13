#!/bin/sh
# shellcheck shell=dash
# Sourced by init on a trial boot (booted slot != committed slot), after /run/amplipi/{slot,committed,trial} are written and before
# anything that could hang (partitioning, mounts). Arms the hardware watchdog with a long timeout and leaves it running: if the
# trial hangs anywhere, in the initramfs, in OpenRC, or in a broken updater, the machine resets and the firmware boots the committed
# slot (review B2). The updater takes the watchdog over with a shorter timeout once it runs (os/updater/osupdate).
# Nothing here may stop init: every failure is logged and ignored (the updater's own trial timeout is the second line of defence).

tr_log() { log "trial: $*"; }

# x86_64: the first of these modules that gives a /dev/watchdog (iTCO_wdt on real Intel boards, softdog otherwise; softdog does not
# catch kernel hangs, accepted). arm64 has bcm2835_wdt built in, so there are no modules to load. The list is made by build-initramfs:
# one line per module, "name path path ...", dependencies first.
if [ ! -e /dev/watchdog ] && [ -f /lib/modules.wdt ]; then
  while read -r tr_name tr_kos; do
    [ ! -e /dev/watchdog ] || break
    for tr_ko in $tr_kos; do insmod "$tr_ko" 2>/dev/null || true; done
    tr_i=0
    while [ ! -e /dev/watchdog ] && [ $tr_i -lt 4 ]; do sleep 0.25; tr_i=$((tr_i + 1)); done
    if [ -e /dev/watchdog ]; then tr_log "watchdog driver $tr_name"; else tr_log "$tr_name gave no /dev/watchdog"; fi
  done < /lib/modules.wdt
fi
if [ -x /bin/amplipi-wdarm ] && [ -e /dev/watchdog ]; then
  if /bin/amplipi-wdarm 300; then tr_log "watchdog armed for 300 s"; else tr_log "ERROR: cannot arm the watchdog"; fi
else
  tr_log "no watchdog device: only the updater's trial timeout protects this trial"
fi
