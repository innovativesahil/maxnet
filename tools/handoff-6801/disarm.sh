#!/bin/sh
# Run on the handoff OpenWrt/MaxNet system: makes the next reboot stay on the stock firmware.
# Only creates a flag file on the stock overlay. Undo from stock: rm /overlay/jidu6801/handoff-off
set -e
MTD=$(sed -n 's/^mtd\([0-9]*\):.*"ubi"[[:space:]]*$/\1/p' /proc/mtd)
[ -n "$MTD" ] || { echo 'no "ubi" partition in /proc/mtd'; exit 1; }
ubiattach -m "$MTD" -d 1
trap 'umount /tmp/stock 2>/dev/null; ubidetach -d 1' EXIT
mkdir -p /tmp/stock
mount -t ubifs ubi1:rootfs_data /tmp/stock
[ -f /tmp/stock/jidu6801/handoff.sh ] || { echo "no handoff hook found on stock"; exit 1; }
touch /tmp/stock/jidu6801/handoff-off
sync
echo "DISARMED - reboot to land on stock (192.168.31.1)"
