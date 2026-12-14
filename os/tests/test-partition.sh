#!/usr/bin/env bash
# Test os/initramfs/partition.sh on image files (no root, no loop devices): classify, create, refuse, resume, never format a signature.
#   os/tests/test-partition.sh [--arch arm64|x86_64] [--keep]
# Each case works on a copy of a small synthetic image laid out as os/assemble lays it out (p1 FAT AMPLIPIBOOT with amplipi/committed,
# p2 squashfs) and extended to 4 GiB. The script runs under $AMPLIPI_TEST_SH (default sh; the initramfs uses busybox ash).
# Shims in front of PATH log every sfdisk and mke2fs call, so a refusal can assert that nothing was written or formatted.
# Not covered here (QEMU covers them, os/tests/qemu-boot): block device nodes, blockdev --rereadpt, mounting partition 1.
# Exit codes: 0 pass, 1 fail, 77 skipped (a tool is missing).
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/../initramfs/partition.sh"
archs=(x86_64 arm64); keep=false
while [ $# -gt 0 ]; do
  case "$1" in
    --arch) archs=("${2:?}"); shift ;; --keep) keep=true ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done
for t in sfdisk blkid mke2fs tune2fs mkfs.vfat mkfs.xfs mcopy mmd mlabel mtype mdel mksquashfs sha256sum dd cmp; do
  command -v "$t" >/dev/null || { echo "SKIP: $t is not installed (apt install fdisk e2fsprogs dosfstools xfsprogs mtools squashfs-tools)"; exit 77; }
done
sh_cmd="${AMPLIPI_TEST_SH:-sh}"
real_sfdisk="$(command -v sfdisk)"; real_mke2fs="$(command -v mke2fs)"; real_blkid="$(command -v blkid)"

W="$(mktemp -d)"
cleanup() { if [ "$keep" = true ]; then echo "kept $W"; else rm -rf "$W"; fi; }
trap cleanup EXIT
export MTOOLS_SKIP_CHECK=1
fails=0; checks=0
fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
check() { checks=$((checks + 1)); }
expect() { check; if ! "$@"; then fail "$cur: $*"; fi; }   # expect cmd args...: the command must succeed
expect_not() { check; if "$@"; then fail "$cur: not expected to succeed: $*"; fi; }
eq() { check; [ "$1" = "$2" ] || fail "$cur: got '$1', wanted '$2' ($3)"; }

# shims: log the writing calls of sfdisk and mke2fs, and optionally misbehave (SHIM_* variables)
mkdir -p "$W/shims"
cat > "$W/shims/sfdisk" <<EOF
#!/bin/sh
case "\$*" in *" -d "*|-d*|*--dump*) ;; *) echo "sfdisk \$*" >> "$W/calls.log" ;; esac
[ "\${SHIM_SFDISK_FAIL:-}" = 1 ] && case "\$*" in *--append*) exit 1 ;; esac
exec "$real_sfdisk" "\$@"
EOF
cat > "$W/shims/mke2fs" <<EOF
#!/bin/sh
echo "mke2fs \$*" >> "$W/calls.log"
[ "\${SHIM_MKE2FS_FAIL:-}" = 1 ] && exit 1
exec "$real_mke2fs" "\$@"
EOF
cat > "$W/shims/blkid" <<EOF
#!/bin/sh
[ "\${SHIM_BLKID_FAIL:-}" = 1 ] && exit 4
# SHIM_BLKID_LATE=OFFSET: the first probe of that offset finds nothing, later probes find a vfat signature (it "appeared" meanwhile)
if [ -n "\${SHIM_BLKID_LATE:-}" ]; then case "\$*" in *"-O \$SHIM_BLKID_LATE "*)
  n=\$(cat "$W/late" 2>/dev/null || echo 0); echo \$((n + 1)) > "$W/late"
  [ \$n -gt 0 ] && { echo '/dev/x: LABEL="NEW" TYPE="vfat"'; exit 0; } ;;
esac; fi
exec "$real_blkid" "\$@"
EOF
chmod +x "$W"/shims/*

p1_mib=256; p2_mib=512; s3=1574912; s4=2623488; sz3=1048576

# base image of an architecture: 770 MiB, as os/assemble builds it
base() {
  local arch=$1 b="$W/base-$1.img"
  [ ! -f "$b" ] || return 0
  mkdir -p "$W/sq"; echo hello > "$W/sq/hello"
  mksquashfs "$W/sq" "$W/rootfs.squashfs" -quiet -noappend >/dev/null
  rm -f "$W/boot.fat"; mkfs.vfat -F 32 -n AMPLIPIBOOT -C "$W/boot.fat" $((p1_mib * 1024)) >/dev/null
  mmd -i "$W/boot.fat" ::amplipi; echo a | mcopy -i "$W/boot.fat" - ::amplipi/committed
  truncate -s $((1 + p1_mib + p2_mib + 1))M "$b"
  if [ "$arch" = arm64 ]; then
    "$real_sfdisk" --quiet "$b" <<LAYOUT
label: dos
label-id: 0x1234abcd
unit: sectors
start=2048, size=524288, type=c
start=526336, size=1048576, type=83
LAYOUT
  else
    "$real_sfdisk" --quiet "$b" <<LAYOUT
label: gpt
unit: sectors
start=2048, size=524288, type=U, name=AMPLIPIBOOT
start=526336, size=1048576, type=L, name=amplipi-slot-a
LAYOUT
  fi
  dd if="$W/boot.fat" of="$b" bs=1M seek=1 conv=notrunc status=none
  dd if="$W/rootfs.squashfs" of="$b" bs=1M seek=$((1 + p1_mib)) conv=notrunc status=none
}
# fresh image of $1 extended to $2 MiB (default 4096) at $W/disk.img
newimg() { base "$1"; cp --sparse=always "$W/base-$1.img" "$W/disk.img"; truncate -s "${2:-4096}M" "$W/disk.img"; rm -rf "$W/status" "$W/calls.log" "$W/late"; mkdir "$W/status"; : > "$W/calls.log"; }
sha() { sha256sum "$1" | cut -d' ' -f1; }
# hash of $2 MiB from MiB $1 of the image
shar() { dd if="$W/disk.img" bs=1M skip="$1" count="$2" status=none | sha256sum | cut -d' ' -f1; }
# run partition.sh on the image: sets out and rc
run() {
  rc=0
  out=$(env AMPLIPI_BOOT_STATUS_DIR="$W/status" PATH="$W/shims:$PATH" "$@" "$sh_cmd" "$script" --disk "$W/disk.img" --arch "$arch" "${extra[@]}" 2>&1) || rc=$?
}
extra=()
tbl() { "$real_sfdisk" -d "$W/disk.img"; }
line() { tbl | grep -E "img$1 : start="; }
nparts() { tbl | grep -c ' : start=' || true; }
sig() { "$real_blkid" -p -O $(($1 * 512)) -S $(($2 * 512)) "$W/disk.img" 2>/dev/null || true; }
# rewrite the table: p1 and p2 as built, then the given lines (an empty argument list leaves just 1 and 2)
settable() {
  local t1=U t2=L
  [ "$arch" = x86_64 ] || { t1=c t2=83; }
  {
    if [ "$arch" = arm64 ]; then echo "label: dos"; echo "label-id: 0x1234abcd"; else echo "label: gpt"; fi
    echo "start=2048, size=524288, type=$t1"; echo "start=526336, size=1048576, type=$t2"
    for l in "$@"; do echo "$l"; done
  } | "$real_sfdisk" --quiet --no-reread "$W/disk.img"
}
t2type() { if [ "$arch" = arm64 ]; then echo 83; else echo L; fi; }
fmt_ext4() { "$real_mke2fs" -q -F -t ext4 -L "$3" -E "offset=$(($1 * 512))" "$W/disk.img" $(($2 / 2)); }
nothing_written() { ! grep -q -e '--append' -e '--relocate' -e '^mke2fs' "$W/calls.log"; }
mkfs_calls() { grep -c '^mke2fs' "$W/calls.log" || true; }
status_is() { [ "$(cat "$W/status/boot-status" 2>/dev/null || true)" = "$1" ]; }

refused() { # name: the image must be refused and byte-for-byte unchanged, also with --dry-run
  local before; before=$(sha "$W/disk.img"); : > "$W/calls.log"
  extra=(); run
  eq "$rc" 3 "$cur exit status ($out)"; expect grep -q 'state UNKNOWN' <<< "$out"; expect grep -q 'REFUSED' <<< "$out"
  eq "$(sha "$W/disk.img")" "$before" "$cur: the image changed"
  expect nothing_written; expect status_is PARTITION_REFUSED
  rm -rf "$W/status"; mkdir "$W/status"; extra=(--dry-run); run; extra=()
  eq "$rc" 3 "$cur dry-run exit status"; eq "$(sha "$W/disk.img")" "$before" "$cur: dry-run changed the image"
  echo "  ok: refused: $cur ($(grep -o 'REFUSED: [^;]*' <<< "$out" | head -1))"
}

for arch in "${archs[@]}"; do
  echo "== $arch (sh: $sh_cmd)"
  first_check=$checks

  cur="$arch FRESH"
  newimg "$arch"
  id_before=$(tbl | sed -n 's/^label-id: //p')
  keep_before=$(shar 1 768)
  extra=(); run
  eq "$rc" 0 "$cur exit status ($out)"; expect grep -q 'state FRESH' <<< "$out"
  eq "$(nparts)" 4 "four partitions"
  eq "$(shar 1 768)" "$keep_before" "partitions 1 and 2 changed"
  eq "$(line 3 | sed 's/.*start= *\([0-9]*\),.*/\1/')" $s3 "p3 start"; eq "$(line 3 | sed 's/.*size= *\([0-9]*\),.*/\1/')" $sz3 "p3 size"
  eq "$(line 4 | sed 's/.*start= *\([0-9]*\),.*/\1/')" $s4 "p4 start"
  if [ "$arch" = arm64 ]; then
    eq "$(tbl | sed -n 's/^label-id: //p')" "$id_before" "MBR disk identifier"
    check; ! tbl | grep -q 'type=5' || fail "$cur: extended partition"
    expect "$real_sfdisk" --verify "$W/disk.img" >/dev/null
    eq "$(line 3 | sed -n 's/.*type=\([0-9a-f]*\).*/\1/p')" 83 "p3 type"; eq "$(line 4 | sed -n 's/.*type=\([0-9a-f]*\).*/\1/p')" 83 "p4 type"
  else
    expect grep -qi 'type=0FC63DAF-8483-4772-8E79-3D69D8477DE4' <<< "$(line 3)"
    expect grep -qi 'type=0FC63DAF-8483-4772-8E79-3D69D8477DE4' <<< "$(line 4)"
    # the backup GPT sits at the real end of the 4 GiB disk
    eq "$(tbl | sed -n 's/^last-lba: //p')" $((4096 * 2048 - 34)) "last-lba"
    expect "$real_sfdisk" --verify "$W/disk.img" >/dev/null
  fi
  eq "$(sig $s3 $sz3)" "" "p3 has a signature"
  eq "$(mkfs_calls)" 1 "mke2fs calls"
  expect grep -q -- "offset=$((s4 * 512))" "$W/calls.log"
  feat=$(tune2fs -l "$W/disk.img?offset=$((s4 * 512))" 2>/dev/null || true)
  expect grep -q 'Filesystem volume name: *amplipi-data' <<< "$feat"
  expect grep -E -q 'Filesystem features:.*\bproject\b' <<< "$feat"
  expect grep -E -q 'Filesystem features:.*\bquota\b' <<< "$feat"
  expect grep -q 'Project quota inode' <<< "$feat"
  eq "$(sig $s4 $(($(line 4 | sed 's/.*size= *\([0-9]*\),.*/\1/'))) | grep -o 'TYPE="[a-z0-9]*"')" 'TYPE="ext4"' "p4 type"
  echo "  ok: FRESH creates p3 (512 MiB, no signature) and p4 (ext4 amplipi-data, quota+project); p1/p2 bytes unchanged"
  cp --sparse=always "$W/disk.img" "$W/done-$arch.img"

  cur="$arch idempotent"
  all=$(sha "$W/disk.img"); : > "$W/calls.log"
  run
  eq "$rc" 0 "$cur exit status"; expect grep -q 'state DONE' <<< "$out"; eq "$(sha "$W/disk.img")" "$all" "image changed on the second run"; expect nothing_written
  echo "  ok: second run reports DONE and changes nothing"

  cur="$arch dry-run"
  newimg "$arch"; before=$(sha "$W/disk.img")
  extra=(--dry-run); run; extra=()
  eq "$rc" 0 "$cur exit status ($out)"; expect grep -q 'state FRESH' <<< "$out"; expect grep -q '^+ sfdisk .*--append' <<< "$out"; expect grep -q '^+ mke2fs' <<< "$out"
  eq "$(sha "$W/disk.img")" "$before" "dry-run changed the image"; expect nothing_written
  echo "  ok: --dry-run prints the plan and writes nothing"

  cur="$arch HALF"
  cp --sparse=always "$W/done-$arch.img" "$W/disk.img"; : > "$W/calls.log"
  dd if=/dev/zero of="$W/disk.img" bs=1M seek=$((s4 / 2048)) count=4 conv=notrunc status=none   # wipe p4's signature
  dd if="$W/rootfs.squashfs" of="$W/disk.img" bs=512 seek=$s3 conv=notrunc status=none          # a squashfs in p3: it is a slot
  p3_before=$(shar $((s3 / 2048)) 512)
  eq "$(sig $s4 2097152)" "" "p4 still has a signature"
  run
  eq "$rc" 0 "$cur exit status ($out)"; expect grep -q 'state HALF' <<< "$out"
  eq "$(shar $((s3 / 2048)) 512)" "$p3_before" "p3 changed"; eq "$(mkfs_calls)" 1 "mke2fs calls"
  expect grep -q 'TYPE="ext4"' <<< "$(sig $s4 2097152)"
  expect grep -q 'squashfs' <<< "$(sig $s3 $sz3)"
  echo "  ok: HALF formats p4 only; p3 (holding a squashfs) is byte-for-byte unchanged"

  stops=(2 3 4); [ "$arch" = x86_64 ] && stops=(1 2 3 4)
  for stop in "${stops[@]}"; do
    cur="$arch power cut after step $stop"
    newimg "$arch"; keep_before=$(shar 1 768)
    extra=(); run env AMPLIPI_PARTITION_STOP_AFTER=$stop
    eq "$rc" 0 "$cur first run ($out)"; expect grep -q "after step $stop" <<< "$out"
    want=4; [ "$stop" = 1 ] && want=2
    eq "$(nparts)" "$want" "partitions after the cut"
    : > "$W/calls.log"; run
    eq "$rc" 0 "$cur rerun ($out)"
    expect grep -E -q 'state (FRESH|HALF|DONE)' <<< "$out"
    eq "$(nparts)" 4 "partitions"; eq "$(shar 1 768)" "$keep_before" "p1/p2 changed"
    expect grep -q 'TYPE="ext4"' <<< "$(sig $s4 2097152)"
    : > "$W/calls.log"; run; expect grep -q 'state DONE' <<< "$out"; expect nothing_written
  done
  echo "  ok: a power cut after each step resumes to DONE (stop after ${stops[*]})"

  # --- refusals: each leaves the image byte-for-byte unchanged and never formats
  t=$(t2type)
  cur="$arch UNKNOWN: fifth partition"
  newimg "$arch"
  if [ "$arch" = arm64 ]; then settable "start=$s3, size=$sz3, type=$t" "start=$s4, size=4194304, type=5" "start=$((s4 + 2048)), size=2097152, type=$t"
  else settable "start=$s3, size=$sz3, type=$t" "start=$s4, size=2097152, type=$t" "start=$((s4 + 2097152)), size=2097152, type=$t"; fi
  eq "$(nparts)" 5 "five (or more) partitions"; refused

  cur="$arch UNKNOWN: p4 holds XFS"
  newimg "$arch"; settable "start=$s3, size=$sz3, type=$t" "start=$s4, size=2097152, type=$t"
  truncate -s 1G "$W/xfs.img"; mkfs.xfs -q "$W/xfs.img"
  dd if="$W/xfs.img" of="$W/disk.img" bs=512 seek=$s4 conv=notrunc status=none; rm -f "$W/xfs.img"
  expect grep -q 'TYPE="xfs"' <<< "$(sig $s4 2097152)"; refused

  cur="$arch UNKNOWN: p4 holds FAT"
  newimg "$arch"; settable "start=$s3, size=$sz3, type=$t" "start=$s4, size=2097152, type=$t"
  mkfs.vfat -F 32 -n DATA --offset $s4 "$W/disk.img" $((2097152 / 2)) >/dev/null
  expect grep -q 'TYPE="vfat"' <<< "$(sig $s4 2097152)"; refused

  cur="$arch UNKNOWN: p4 is ext4 with another label"
  newimg "$arch"; settable "start=$s3, size=$sz3, type=$t" "start=$s4, size=2097152, type=$t"; fmt_ext4 $s4 2097152 other
  refused

  cur="$arch UNKNOWN: p1 label changed"
  newimg "$arch"; mlabel -i "$W/disk.img@@1M" ::OTHER; refused

  cur="$arch UNKNOWN: p1 has no amplipi/committed"
  newimg "$arch"; mdel -i "$W/disk.img@@1M" ::amplipi/committed; refused

  cur="$arch UNKNOWN: p2 is not a squashfs"
  newimg "$arch"; dd if=/dev/zero of="$W/disk.img" bs=1M seek=$((1 + p1_mib)) count=1 conv=notrunc status=none; refused

  cur="$arch DONE stays DONE while the updater rewrites p2 and amplipi/committed"
  cp --sparse=always "$W/done-$arch.img" "$W/disk.img"; : > "$W/calls.log"
  dd if=/dev/zero of="$W/disk.img" bs=1M seek=$((1 + p1_mib)) count=1 conv=notrunc status=none; mdel -i "$W/disk.img@@1M" ::amplipi/committed
  before=$(sha "$W/disk.img"); run
  eq "$rc" 0 "$cur exit status ($out)"; expect grep -q 'state DONE' <<< "$out"; eq "$(sha "$W/disk.img")" "$before" "image changed"
  echo "  ok: an interrupted update of p2 or committed does not turn a working disk UNKNOWN"

  cur="$arch UNKNOWN: disk smaller than 4 GiB"
  newimg "$arch" 3000; refused

  cur="$arch UNKNOWN: p3 missing but p4 present"
  newimg "$arch"; settable "start=$s4, size=2097152, type=$t"; fmt_ext4 $s4 2097152 amplipi-data
  eq "$(nparts)" 3 "three partitions"; refused

  cur="$arch UNKNOWN: p3 is the wrong size"
  newimg "$arch"; settable "start=$s3, size=524288, type=$t" "start=$((s3 + 524288)), size=2097152, type=$t"; refused

  cur="$arch UNKNOWN: partition table of the other architecture"
  newimg "$arch"
  other=arm64; [ "$arch" = arm64 ] && other=x86_64
  save=$arch; arch=$other; base "$arch"; cp --sparse=always "$W/base-$arch.img" "$W/disk.img"; truncate -s 4096M "$W/disk.img"; rm -rf "$W/status"; mkdir "$W/status"; : > "$W/calls.log"
  arch=$save; refused

  cur="$arch UNKNOWN: no partition table"
  newimg "$arch"; "$real_sfdisk" --quiet --delete "$W/disk.img" 2 1 2>/dev/null || true; truncate -s 0 "$W/disk.img"; truncate -s 4096M "$W/disk.img"; refused

  # --- failure injection: a tool that fails or lies must stop the run before anything is formatted
  cur="$arch blkid fails"
  newimg "$arch"; extra=(); before=$(sha "$W/disk.img")
  run env SHIM_BLKID_FAIL=1
  eq "$rc" 3 "$cur exit status"; eq "$(sha "$W/disk.img")" "$before" "image changed"; expect nothing_written
  echo "  ok: refused: probing errors are never read as 'no signature'"

  cur="$arch blkid fails for p4 of a HALF disk"
  cp --sparse=always "$W/done-$arch.img" "$W/disk.img"; dd if=/dev/zero of="$W/disk.img" bs=1M seek=$((s4 / 2048)) count=4 conv=notrunc status=none; : > "$W/calls.log"
  before=$(sha "$W/disk.img")
  run env SHIM_BLKID_FAIL=1
  eq "$rc" 3 "$cur exit status"; eq "$(sha "$W/disk.img")" "$before" "image changed"; expect nothing_written

  cur="$arch a signature appears between classification and mkfs"
  cp --sparse=always "$W/done-$arch.img" "$W/disk.img"; dd if=/dev/zero of="$W/disk.img" bs=1M seek=$((s4 / 2048)) count=4 conv=notrunc status=none; : > "$W/calls.log"; rm -f "$W/late"
  before=$(sha "$W/disk.img")
  run env SHIM_BLKID_LATE=$((s4 * 512))
  eq "$rc" 1 "$cur exit status ($out)"; expect grep -q 'REFUSED: partition 4 is not empty' <<< "$out"
  eq "$(sha "$W/disk.img")" "$before" "image changed"; eq "$(mkfs_calls)" 0 "mke2fs calls"
  echo "  ok: the re-probe right before mkfs stops a late signature"

  cur="$arch sfdisk --append fails"
  newimg "$arch"; : > "$W/calls.log"; before=$(shar 1 768)
  run env SHIM_SFDISK_FAIL=1
  eq "$rc" 1 "$cur exit status"; eq "$(nparts)" 2 "partitions"; eq "$(mkfs_calls)" 0 "mke2fs calls"; eq "$(shar 1 768)" "$before" "p1/p2 changed"
  run; eq "$rc" 0 "$cur retry ($out)"; expect grep -q 'state' <<< "$out"; eq "$(nparts)" 4 "partitions after the retry"

  cur="$arch mke2fs fails"
  newimg "$arch"; : > "$W/calls.log"
  run env SHIM_MKE2FS_FAIL=1
  eq "$rc" 1 "$cur exit status"; eq "$(nparts)" 4 "partitions"; eq "$(sig $s3 $sz3)" "" "p3 has a signature"
  run; eq "$rc" 0 "$cur retry ($out)"; expect grep -q 'state HALF' <<< "$out"; expect grep -q 'TYPE="ext4"' <<< "$(sig $s4 2097152)"
  echo "  ok: sfdisk and mke2fs failures stop the run and the next run resumes"

  echo "  $((checks - first_check)) checks"
done

if [ "$fails" -gt 0 ]; then echo "FAIL: $fails of $checks checks"; exit 1; fi
echo "PASS ($checks checks, ${archs[*]})"
