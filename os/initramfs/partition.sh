#!/bin/sh
# shellcheck shell=dash
# AmpliPi first-boot partitioning (step 06). Sourced by the initramfs init (which then calls amplipi_partition DISK ARCH) and runnable
# standalone for tests: partition.sh --disk DEV|FILE --arch arm64|x86_64 [--dry-run]
#
# The image ships partitions 1 (boot) and 2 (slot A) only. On the first boot this creates partition 3 (slot B: created, never
# formatted, the updater writes a squashfs into it raw) and partition 4 (ext4 "amplipi-data"), in the space after partition 2.
# The disk is classified read-only first; nothing is written unless the state is known:
#   FRESH    exactly partitions 1 and 2 as the image builds them, room for 3 and 4   -> create 3 and 4, format 4
#   HALF     partitions 1-4 as expected, partition 4 has no signature at all        -> format 4 (power cut after partitioning)
#   DONE     partitions 1-4 as expected, partition 4 is ext4 "amplipi-data"         -> nothing
#   UNKNOWN  anything else                                                          -> touch nothing, status PARTITION_REFUSED
# Never: format a partition with any signature (or when probing fails), format partition 3, move, shrink or delete a partition.
# Exit status of amplipi_partition: 0 done, 3 UNKNOWN (refused), 1 failed (the next boot classifies again and resumes).
# A regular file as DISK (tests, no loop devices needed) is probed and formatted at the partition's offset instead of its device node.

pt_log() {
  echo "amplipi-partition: $*"
  [ "$pt_standalone" = 1 ] || echo "amplipi-partition: $*" > /dev/kmsg 2>/dev/null || true
}

# print the command in --dry-run, run it otherwise
pt_run() {
  if [ "$pt_dry" = 1 ]; then echo "+ $*"; else "$@"; fi
}

# the sfdisk line of partition $1, empty if there is none ("<name> : start=..., size=..., type=...")
pt_line() { echo "$pt_table" | grep -E "^[^ ]*[^0-9]$1 : start=" || true; }
pt_field() { pt_line "$1" | sed -n "s/.*[ ,]$2= *\\([^, ]*\\).*/\\1/p"; }

# the blkid tags of sectors $1 (start) $2 (size): "none" for no signature, "error" if probing failed, else the tags
pt_probe() {
  local out rc=0
  out=$(blkid -p -O $(($1 * 512)) -S $(($2 * 512)) "$pt_disk" 2>/dev/null) || rc=$?
  if [ $rc = 0 ] && [ -n "$out" ]; then echo "$out"; elif [ $rc = 2 ]; then echo none; else echo error; fi
}
pt_tag() { echo "$2" | sed -n "s/.* $1=\"\\([^\"]*\\)\".*/\\1/p"; }

pt_sectors() {
  if [ -b "$pt_disk" ]; then blockdev --getsz "$pt_disk"; else echo $(($(stat -c %s "$pt_disk") / 512)); fi
}

# does partition 1 hold amplipi/committed? (a block device is mounted read-only for the moment; a file needs mtools, tests only)
pt_has_committed() {
  local start=$1 ok=1
  if [ -b "$pt_disk" ]; then
    local dev m=/run/amplipi-partition-boot
    dev=$(pt_node 1)
    mkdir -p "$m"
    if mount -t vfat -o ro "$dev" "$m" 2>/dev/null; then
      [ -f "$m/amplipi/committed" ] && ok=0
      umount "$m" || true
    fi
  else
    MTOOLS_SKIP_CHECK=1 mtype -i "$pt_disk@@$((start * 512))" ::amplipi/committed >/dev/null 2>&1 && ok=0
  fi
  return $ok
}

# device node of partition $1 (disk names ending in a digit take a "p")
pt_node() {
  case "$pt_disk" in *[0-9]) echo "${pt_disk}p$1" ;; *) echo "${pt_disk}$1" ;; esac
}

# stop_after N (tests only, honoured only with --disk): simulate a power cut after step N
pt_stop() {
  [ "$pt_standalone" = 1 ] && [ "${AMPLIPI_PARTITION_STOP_AFTER:-}" = "$1" ] || return 1
  pt_log "simulated power cut after step $1"
  return 0
}

# set pt_state (and pt_why for UNKNOWN); sets pt_free to the sectors after partition 2
pt_classify() {
  pt_state=UNKNOWN pt_why=""
  local label n want_label t1 t2 p p1 p2 sig size
  local disksize sector
  disksize=$(pt_sectors) || { pt_why="cannot read the disk size"; return; }
  [ "$disksize" -ge 8388608 ] 2>/dev/null || { pt_why="the disk is smaller than 4 GiB"; return; }
  pt_table=$(sfdisk -d "$pt_disk" 2>/dev/null) || { pt_why="no readable partition table"; return; }
  label=$(echo "$pt_table" | sed -n 's/^label: *//p')
  sector=$(echo "$pt_table" | sed -n 's/^sector-size: *//p')
  [ -z "$sector" ] || [ "$sector" = 512 ] || { pt_why="sector size $sector"; return; }
  case "$pt_arch" in
    x86_64) want_label=gpt t1=c12a7328-f81f-11d2-ba4b-00a0c93ec93b t2=0fc63daf-8483-4772-8e79-3d69d8477de4 ;;
    arm64) want_label=dos t1=c t2=83 ;;
  esac
  [ "$label" = "$want_label" ] || { pt_why="partition table is '$label', want $want_label"; return; }
  n=$(echo "$pt_table" | grep -c ' : start=' || true)

  # partitions 1 and 2 exactly as os/assemble lays them out
  for p in 1 2; do [ -n "$(pt_line $p)" ] || { pt_why="no partition $p"; return; }; done
  [ "$(pt_field 1 start)" = 2048 ] && [ "$(pt_field 1 size)" = 524288 ] || { pt_why="partition 1 is not 256 MiB at 1 MiB"; return; }
  [ "$(pt_field 2 start)" = 526336 ] && [ "$(pt_field 2 size)" = 1048576 ] || { pt_why="partition 2 is not 512 MiB after partition 1"; return; }
  [ "$(pt_field 1 type | tr 'A-F' 'a-f')" = "$t1" ] || { pt_why="partition 1 has the wrong type"; return; }
  [ "$(pt_field 2 type | tr 'A-F' 'a-f')" = "$t2" ] || { pt_why="partition 2 has the wrong type"; return; }
  p1=$(pt_probe 2048 524288)
  [ "$(pt_tag TYPE "$p1")" = vfat ] && [ "$(pt_tag LABEL "$p1")" = AMPLIPIBOOT ] || { pt_why="partition 1 is not FAT labelled AMPLIPIBOOT ($p1)"; return; }
  pt_free=$((disksize - 1574912))

  case $n in
    2)
      # only a fresh image has to look like the build: later the updater rewrites p2 (slot A) and amplipi/committed, so a power
      # cut during an update must not make a working disk UNKNOWN and drop its data partition
      pt_has_committed 2048 || { pt_why="partition 1 has no amplipi/committed"; return; }
      p2=$(pt_probe 526336 1048576)
      [ "$(pt_tag TYPE "$p2")" = squashfs ] || { pt_why="partition 2 is not a squashfs ($p2)"; return; }
      [ "$pt_free" -ge $((3 * 1024 * 1024)) ] || { pt_why="less than 1.5 GiB after partition 2"; return; }
      pt_state=FRESH
      ;;
    4)
      for p in 3 4; do [ -n "$(pt_line $p)" ] || { pt_why="no partition $p"; return; }; done
      [ "$(pt_field 3 start)" = 1574912 ] && [ "$(pt_field 3 size)" = 1048576 ] || { pt_why="partition 3 is not 512 MiB after partition 2"; return; }
      [ "$(pt_field 4 start)" = 2623488 ] && [ "$(pt_field 4 size)" -ge 2097152 ] || { pt_why="partition 4 is not 1 GiB or more after partition 3"; return; }
      [ "$(pt_field 3 type | tr 'A-F' 'a-f')" = "$t2" ] && [ "$(pt_field 4 type | tr 'A-F' 'a-f')" = "$t2" ] || { pt_why="partition 3 or 4 has the wrong type"; return; }
      size=$(pt_field 4 size)
      sig=$(pt_probe 2623488 "$size")
      case "$sig" in
        none) pt_state=HALF ;;
        error) pt_why="cannot probe partition 4" ;;
        *) if [ "$(pt_tag TYPE "$sig")" = ext4 ] && [ "$(pt_tag LABEL "$sig")" = amplipi-data ]; then pt_state=DONE
           else pt_why="partition 4 holds something else ($sig)"; fi ;;
      esac
      ;;
    *) pt_why="$n partitions" ;;
  esac
  # p3 is a slot and may hold anything: it is only ever looked at in the table, never probed
}

# format partition 4 (the only mkfs in the initramfs). Probes again right before, so a signature that appeared since the
# classification, or a probe that fails, stops it.
pt_format_data() {
  local size=$1 sig target
  [ "$pt_dry" = 1 ] || sig=$(pt_probe 2623488 "$size")
  if [ "$pt_dry" != 1 ] && [ "$sig" != none ]; then pt_log "REFUSED: partition 4 is not empty ($sig)"; return 1; fi
  if [ -b "$pt_disk" ]; then target=$(pt_node 4); [ -b "$target" ] || { pt_log "no $target"; return 1; }
    pt_run mke2fs -q -t ext4 -L amplipi-data -O quota,project -E quotatype=prjquota,lazy_itable_init=0,lazy_journal_init=0 "$target" || return 1
  else
    pt_run mke2fs -q -F -t ext4 -L amplipi-data -O quota,project -E "quotatype=prjquota,lazy_itable_init=0,lazy_journal_init=0,offset=$((2623488 * 512))" \
      "$pt_disk" $((size / 2)) || return 1
  fi
}

pt_refuse() {
  pt_log "REFUSED: $pt_why; the disk is not touched"
  if [ -d "${AMPLIPI_BOOT_STATUS_DIR:-/run/amplipi}" ]; then  # the same write-then-rename the rest of init relies on
    echo PARTITION_REFUSED > "${AMPLIPI_BOOT_STATUS_DIR:-/run/amplipi}/boot-status.new" &&
      mv "${AMPLIPI_BOOT_STATUS_DIR:-/run/amplipi}/boot-status.new" "${AMPLIPI_BOOT_STATUS_DIR:-/run/amplipi}/boot-status" || true
  fi
}

amplipi_partition() {
  pt_disk=$1 pt_arch=$2
  pt_table="" pt_free=0
  case "$pt_arch" in arm64|x86_64) ;; *) pt_log "bad architecture '$pt_arch'"; return 1 ;; esac
  [ -e "$pt_disk" ] || { pt_log "no disk $pt_disk"; return 1; }
  pt_classify
  pt_log "state $pt_state"
  if [ "$pt_state" = UNKNOWN ]; then pt_refuse; return 3; fi
  [ "$pt_state" != DONE ] || return 0

  local ptype pname3 pname4 size
  if [ "$pt_state" = FRESH ]; then
    # 1: the image was smaller than the disk, so the GPT backup header sits mid-disk
    if [ "$pt_arch" = x86_64 ]; then
      pt_log "step 1: move the backup GPT header to the end of the disk"
      pt_run sfdisk --quiet --relocate gpt-bak-std "$pt_disk" || return 1
      ! pt_stop 1 || return 0
    fi
    # 2: partition 3 (512 MiB) and 4 (the rest), same type as partition 2, 1 MiB aligned; one atomic table write
    pt_log "step 2: add partitions 3 and 4"
    if [ "$pt_arch" = x86_64 ]; then pname3=", name=amplipi-slot-b" pname4=", name=amplipi-data"; else pname3="" pname4=""; fi
    ptype=L
    if [ "$pt_dry" = 1 ]; then
      printf '+ sfdisk --append --no-reread --quiet %s <<< "start=1574912, size=1048576, type=%s%s; start=2623488, type=%s%s"\n' \
        "$pt_disk" "$ptype" "$pname3" "$ptype" "$pname4"
    else
      printf 'start=1574912, size=1048576, type=%s%s\nstart=2623488, type=%s%s\n' "$ptype" "$pname3" "$ptype" "$pname4" |
        sfdisk --quiet --append --no-reread "$pt_disk" || return 1
    fi
    ! pt_stop 2 || return 0
    # 3: make the kernel see them
    if [ "$pt_dry" != 1 ] && [ -b "$pt_disk" ]; then
      pt_log "step 3: re-read the partition table"
      blockdev --rereadpt "$pt_disk" || pt_log "blockdev --rereadpt failed"
      local i=0
      while [ ! -b "$(pt_node 3)" ] || [ ! -b "$(pt_node 4)" ]; do
        i=$((i + 1)); [ $i -le 20 ] || { pt_log "partitions 3 and 4 did not appear; the next boot resumes"; return 1; }
        sleep 0.5
      done
    fi
    ! pt_stop 3 || return 0
    # the table is now the HALF layout
    if [ "$pt_dry" != 1 ]; then pt_table=$(sfdisk -d "$pt_disk") || return 1; fi
  fi
  if [ "$pt_dry" = 1 ] && [ "$pt_state" = FRESH ]; then size=$((pt_free - 1048576)); else size=$(pt_field 4 size); fi
  # 4: format partition 4
  pt_log "step 4: format partition 4 (ext4 amplipi-data)"
  pt_format_data "$size" || return 1
  ! pt_stop 4 || return 0
  # 5
  pt_run sync
  pt_log "done"
  return 0
}

case "${0##*/}" in
  partition.sh)
    set -eu
    pt_standalone=1 pt_dry=0
    disk="" arch=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --disk) disk="${2:?}"; shift ;; --arch) arch="${2:?}"; shift ;; --dry-run) pt_dry=1 ;;
        *) echo "usage: partition.sh --disk DEV|FILE --arch arm64|x86_64 [--dry-run]" >&2; exit 2 ;;
      esac
      shift
    done
    [ -n "$disk" ] && [ -n "$arch" ] || { echo "usage: partition.sh --disk DEV|FILE --arch arm64|x86_64 [--dry-run]" >&2; exit 2; }
    rc=0; amplipi_partition "$disk" "$arch" || rc=$?
    exit $rc
    ;;
  *) pt_standalone=0 pt_dry=0 ;;
esac
