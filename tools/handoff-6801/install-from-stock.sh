#!/bin/sh
# Run on the STOCK firmware (as root) from the unpacked package directory.
# Replaces the handoff OpenWrt install in "ubi2". Resets its settings: back them up first.
# Never touches the stock "ubi" partition or the signed boot chain.
set -e

cd "$(dirname "$0")"

echo "=== verifying package checksums ==="
sha256sum -c SHA256SUMS || { echo "SHA256 check failed"; exit 1; }

echo "=== checking existing handoff hook on stock overlay ==="
for f in /overlay/jidu6801/handoff.sh /overlay/jidu6801/jidu6801_handoff.ko; do
	[ -e "$f" ] || { echo "missing $f - is this the stock handoff install?"; exit 1; }
done
[ -e /overlay/upper/etc/init.d/handoff ] || { echo "missing boot hook /overlay/upper/etc/init.d/handoff"; exit 1; }
[ -e /overlay/upper/etc/rc.d/S99zhandoff ] || { echo "missing boot hook link /overlay/upper/etc/rc.d/S99zhandoff"; exit 1; }

# Stay disarmed while rewriting the volumes
mkdir -p /overlay/jidu6801
touch /overlay/jidu6801/handoff-off
sync

MTD=$(sed -n 's/^mtd\([0-9]*\):.*"ubi2".*/\1/p' /proc/mtd)
[ -n "$MTD" ] || { echo 'no "ubi2" in /proc/mtd'; exit 1; }
echo "ubi2 is mtd$MTD"
ubiattach -m "$MTD" -d 1 2>/dev/null || true
[ "$(cat /sys/class/ubi/ubi1/mtd_num 2>/dev/null)" = "$MTD" ] || { echo "ubi1 is not ubi2/mtd$MTD"; exit 1; }
[ "$(cat /sys/class/ubi/ubi1_0/name 2>/dev/null)" = handoff ] || { echo "ubi1_0 is not handoff"; exit 1; }
grep -q ' /tmp/jhfmt ' /proc/mounts && umount /tmp/jhfmt

PAY_SZ=$(wc -c < payload.bin | tr -d ' ')
[ "$PAY_SZ" -le 18874368 ] || { echo "payload.bin ($PAY_SZ bytes) does not fit in the 18 MiB handoff volume"; exit 1; }

LEB=$(cat /sys/class/ubi/ubi1/eraseblock_size 2>/dev/null || echo 126976)
[ "$LEB" -gt 0 ] 2>/dev/null || LEB=126976
ROOT_SZ=$(wc -c < root.squashfs | tr -d ' ')
NEED=$(( (ROOT_SZ + LEB - 1) / LEB ))
ROOT_LEBS=$(( NEED + 16 ))
echo "root.squashfs: $ROOT_SZ bytes; LEB $LEB; need $NEED LEBs; allocating $ROOT_LEBS LEBs"

echo "=== recreating owrt-root and rootfs_data (config overlay reset) ==="
ubirmvol /dev/ubi1 -N rootfs_data 2>/dev/null || true
ubirmvol /dev/ubi1 -N owrt-root 2>/dev/null || true
ubimkvol /dev/ubi1 -n 1 -N owrt-root -S "$ROOT_LEBS" -t static
AV=$(ubinfo -d 1 | sed -n 's/.*available logical eraseblocks: *\([0-9]*\).*/\1/p')
[ -n "$AV" ] && [ "$AV" -gt 8 ] || { echo "not enough UBI space left: AV=$AV"; exit 1; }
ubimkvol /dev/ubi1 -n 2 -N rootfs_data -S $((AV - 4))
ubinfo /dev/ubi1 -a | grep -E "Volume ID|Name|Size|Data bytes"

echo "=== writing root.squashfs and handoff payload ==="
ubiupdatevol /dev/ubi1_1 root.squashfs
ubiupdatevol /dev/ubi1_0 payload.bin

echo "=== verifying readback ==="
[ "$(head -c "$ROOT_SZ" /dev/ubi1_1 | sha256sum | cut -d' ' -f1)" = "$(sha256sum root.squashfs | cut -d' ' -f1)" ] || { echo "root readback MISMATCH"; exit 1; }
[ "$(head -c "$PAY_SZ" /dev/ubi1_0 | sha256sum | cut -d' ' -f1)" = "$(sha256sum payload.bin | cut -d' ' -f1)" ] || { echo "handoff readback MISMATCH"; exit 1; }

# rootfs_data must be formatted by STOCK: our 6.18 kernel's UBIFS picks zstd,
# which the stock 5.4 kernel cannot mount when the boot hook reads it.
echo "=== formatting rootfs_data with stock UBIFS ==="
mkdir -p /tmp/jhfmt
mount -t ubifs ubi1:rootfs_data /tmp/jhfmt
umount /tmp/jhfmt

echo "=== installing matching stager ==="
cp jidu6801_stage /overlay/jidu6801/jidu6801_stage.new
chmod 0755 /overlay/jidu6801/jidu6801_stage.new
mv /overlay/jidu6801/jidu6801_stage.new /overlay/jidu6801/jidu6801_stage

/overlay/jidu6801/jidu6801_stage --verify || { echo "stager --verify FAILED"; exit 1; }

echo "=== re-arming handoff ==="
rm -f /overlay/jidu6801/streak /overlay/jidu6801/ack /overlay/jidu6801/attempts
rm -f /overlay/jidu6801/handoff-off
sync
ubidetach -d 1
echo "INSTALLED $(cat VERSION) - reboot to boot it"
echo "After reboot wait ~1-3 min, renew DHCP, then open http://192.168.100.1"
