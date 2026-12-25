#!/usr/bin/env bash
# Build a JIDU6801 handoff package: upstream release image + this branch's files/.
# Usage (Linux or WSL, as root):  build-package.sh <upstream-tag> [version] [output-dir]
# Example:                        build-package.sh v2.2.70-b70 v2.3.2-full
# BASE_DIR=<dir>: take any of these from there instead of downloading (checksums still apply):
#   maxnet-jidu6801-sysupgrade.bin  sha256sums  jidu6801_stage.c  build.sh
set -euo pipefail

HERE=$(cd "$(dirname "$0")" && pwd); REPO=$(cd "$HERE/../.." && pwd)
TAG=${1:?usage: build-package.sh <upstream-tag> [version] [output-dir]}
VERSION=${2:-${TAG%-b*}-full}
OUT=$(realpath -m "${3:-$REPO/out/handoff-6801-$VERSION}")
[ -z "${BASE_DIR:-}" ] || BASE_DIR=$(realpath "$BASE_DIR")
UPSTREAM=https://github.com/ohhmax/maxnet
# Stager source and payload packer, pinned to the revision tested on hardware
AB=https://raw.githubusercontent.com/AKoo7/jidu_autoboot/126bad8e87ad0866c290b591d80c2542b32bdcf7/autostart
STAGE_SHA=e7ca4f507c8546af6f50b5d51a7b20f479d85dd300d279ddd44cc61a9fb9d098
PACK_SHA=b8f41c575957cadf350386c3b13daae68f0425cf2e16decd95542aa01ae8d7d1
BOOTARGS="dm-mod.create='' loglevel=7 earlycon=uart8250,mmio32,0x11002000 ubi.mtd=5 ubi.block=0,1 root=/dev/ubiblock0_1 rootfstype=squashfs rootwait"

die() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] || die "run as root (file ownership in the image must be root)"
for t in git curl dumpimage fdtput fdtget unsquashfs mksquashfs python3 aarch64-linux-gnu-gcc; do
	command -v "$t" >/dev/null || die "missing $t: apt install git curl u-boot-tools device-tree-compiler squashfs-tools python3 gcc-aarch64-linux-gnu"
done
case "$VERSION" in *[!A-Za-z0-9.-]*) die "bad version $VERSION" ;; esac
[ ! -e "$OUT" ] || die "$OUT already exists"
g() { git -c safe.directory="$REPO" -C "$REPO" "$@"; }
g rev-parse -q --verify "refs/tags/$TAG" >/dev/null || die "tag $TAG not found: git fetch upstream --tags"
g merge-base --is-ancestor "$TAG" HEAD || die "$TAG is not merged into this branch"
[ -z "$(g status --porcelain -- files tools/handoff-6801)" ] || die "commit your changes first (only committed files are packaged)"

W=$(mktemp -d); trap 'rm -rf "$W"' EXIT; cd "$W"; mkdir p out img over
echo "== download $TAG"
fetch() {	# <name> <url>
	if [ -n "${BASE_DIR:-}" ] && [ -f "$BASE_DIR/$1" ]; then cp "$BASE_DIR/$1" "$1"
	else curl -fsSL --retry 3 --connect-timeout 10 -o "$1" "$2/$1" || die "download failed: $2/$1 (see BASE_DIR at the top of this script)"; fi
}
fetch maxnet-jidu6801-sysupgrade.bin "$UPSTREAM/releases/download/$TAG"
fetch sha256sums "$UPSTREAM/releases/download/$TAG"
WANT=$(awk '$2 ~ /maxnet-jidu6801-sysupgrade\.bin$/ {print $1; exit}' sha256sums)
[ -n "$WANT" ] || die "no checksum for the 6801 image in the release"
echo "$WANT  maxnet-jidu6801-sysupgrade.bin" | sha256sum -c -
fetch jidu6801_stage.c "$AB"; fetch build.sh "$AB"
printf '%s  jidu6801_stage.c\n%s  build.sh\n' "$STAGE_SHA" "$PACK_SHA" | sha256sum -c -

echo "== kernel and device tree"
tar -C img -xf maxnet-jidu6801-sysupgrade.bin
K=$(ls img/*/kernel); R=$(ls img/*/root)
part() { dumpimage -l "$K" | awk -v t="$1" '/^ Image [0-9]+/{n=$2} /^  Type:/ && index($0,t){print n; exit}'; }
KN=$(part Kernel); DN=$(part "Flat Device Tree"); [ -n "$KN" ] && [ -n "$DN" ] || die "unexpected kernel image layout"
dumpimage -T flat_dt -p "$KN" -o p/kernel "$K" >/dev/null; dumpimage -T flat_dt -p "$DN" -o p/handoff.dtb "$K" >/dev/null
python3 -I - p/kernel p/Image <<'PY'
import sys, lzma, gzip
d = open(sys.argv[1], 'rb').read()
if d[:2] == b'\x1f\x8b': d = gzip.decompress(d)
elif d[56:60] != b'ARM\x64': d = lzma.decompress(d)
assert d[56:60] == b'ARM\x64', 'not an arm64 kernel Image'
open(sys.argv[2], 'wb').write(d)
PY
fdtget -t s p/handoff.dtb / compatible | grep -qi jidu6801 || die "device tree is not for the JIDU6801"
fdtput -t s p/handoff.dtb /chosen bootargs "$BOOTARGS"

echo "== root filesystem"
unsquashfs -d root "$R" >/dev/null
KV=$(strings -n 12 p/Image | awk '/^Linux version /&&!v{v=$3} END{print v}')
[ -d "root/lib/modules/$KV" ] || die "kernel $KV does not match the modules in the image"
# files the branch removed or renamed since the upstream tag
g diff --no-renames --diff-filter=D --name-only "$TAG" HEAD -- files | while read -r f; do rm -f "root/${f#files/}"; done
g -c core.autocrlf=false -c tar.umask=0022 archive HEAD files | tar -C over -xf -
chown -R root:root over
( cd over/files; find . -type f | while read -r f; do if [ -f "$W/root/$f" ]; then chmod --reference="$W/root/$f" "$f"; fi; done )
for d in www/cgi-bin etc/init.d etc/uci-defaults etc/hotplug.d usr/bin usr/sbin; do
	if [ -d "over/files/$d" ]; then find "over/files/$d" -type f -exec chmod 755 {} +; fi
done
chmod 755 over/files/usr/lib/maxnet/*.sh
cp -a over/files/. root/
NOW=$(date -u '+%Y-%m-%d %H:%M UTC')
printf 'VERSION=%s\nBUILD=1\nTAG=%s\nCHANNEL=stable\nBUILD_TIMESTAMP=%s\n' "$VERSION" "$VERSION" "$NOW" > root/etc/maxnet_version
sed -i "s/VERSION_PLACEHOLDER/$VERSION/g;s/#BUILD_NUM_PLACEHOLDER/#1/g;s/BUILD_TIMESTAMP_PLACEHOLDER/$NOW/g" root/etc/banner

echo "== handoff safety files"
mv root/sbin/sysupgrade root/sbin/sysupgrade.maxnet
rm -f root/usr/sbin/fw_setenv		# a symlink to fw_printenv in the base image
for f in sbin/sysupgrade usr/sbin/fw_setenv etc/init.d/handoff-ack; do
	tr -d '\r' < "$HERE/overlay/$f" > "root/$f"; chown root:root "root/$f"; chmod 755 "root/$f"
done
ln -sf ../init.d/handoff-ack root/etc/rc.d/S99handoff-ack

echo "== pack"
sh ./build.sh "$W/p" "$W/out"
# keep the default 4 KiB padding: ubiblock drops an unaligned tail and the kernel then panics
mksquashfs root root.squashfs -comp xz -b 262144 -noappend >/dev/null
[ $(( $(stat -c %s root.squashfs) % 4096 )) = 0 ] || die "root.squashfs is not 4 KiB aligned"
[ "$(stat -c %s out/payload.bin)" -le 18874368 ] || die "payload.bin is larger than the 18 MiB handoff volume"
mkdir -p "$OUT"
cp out/payload.bin out/jidu6801_stage root.squashfs "$OUT/"
tr -d '\r' < "$HERE/install-from-stock.sh" > "$OUT/install-from-stock.sh"
echo "$VERSION (base $TAG, commit $(g rev-parse --short HEAD), kernel $KV)" > "$OUT/VERSION"
( cd "$OUT" && sha256sum payload.bin jidu6801_stage root.squashfs install-from-stock.sh VERSION > SHA256SUMS )
ls -l "$OUT"; echo "OK: $OUT"
