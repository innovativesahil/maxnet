# Build, install and update MaxNet on a JIDU6801 (handoff install)

For JIDU6801 units (MediaTek MT7986A) whose secure boot is locked, where the normal
`sysupgrade` route in the README does not apply.

> [!CAUTION]
> **Never flash a `sysupgrade.bin` on a handoff install**, from the web UI or the command line.
> It writes to the stock `ubi` partition, which this router needs to boot. Packages built here
> block it, but do not work around the block.

- [How it works](#how-it-works)
- [1. Get upstream updates into the fork](#1-get-upstream-updates-into-the-fork)
- [2. Build the package](#2-build-the-package)
- [3. Install or update](#3-install-or-update)
- [4. Set up after installing](#4-set-up-after-installing)
- [Recovery](#recovery)
- [First-time setup on a stock router](#first-time-setup-on-a-stock-router)

## How it works

The signed stock firmware always boots first. A hook on it then loads our kernel into RAM and jumps
to it. Our system lives in a separate partition, so the stock firmware is never modified by an update.

| Partition | Volume | Contents |
| :--- | :--- | :--- |
| `ubi` | (all) | Signed stock firmware, plus the hook in `/overlay/jidu6801/`. **Do not flash.** |
| `ubi2` | `handoff` | `payload.bin`: our kernel and device tree |
| `ubi2` | `owrt-root` | `root.squashfs`: our read-only system |
| `ubi2` | `rootfs_data` | Our settings (erased by an install) |

| System | Address | Login |
| :--- | :--- | :--- |
| MaxNet | `192.168.100.1` | your root password (empty after a fresh install) |
| Stock | `192.168.31.1` | the SSH key set up when stock was unlocked |

## 1. Get upstream updates into the fork

The branch for this router is **`full-6801`**: every upstream feature plus this fork's fixes.
GitHub's **Sync fork** button only updates the branch you are viewing and cannot resolve conflicts,
so merge a release tag by hand instead:

```bash
git clone -b full-6801 https://github.com/innovativesahil/maxnet.git && cd maxnet
git remote add upstream https://github.com/ohhmax/maxnet.git
git fetch upstream --tags
git tag --list 'v*-b*' --sort=-creatordate | head      # pick the newest upstream release
git merge v2.2.71-b71                                  # example tag
```

Merge a release **tag**, not `upstream/main`: the build needs the release image with the same tag.

**Conflicts.** Resolve source files (`frontend/src`, `files/`, `tools/`) by hand. Do not hand-merge
generated files (`files/www/assets`, `files/www/dist`, `files/www/index.html`, `*.gz`): take either
side, then rebuild them as below.

**Rebuild the web UI** after any merge or change under `frontend/` (Node.js 20 or newer):

```bash
cd frontend && npm ci && npm run build && cd ..
rm -rf files/www/assets && cp -a files/www/dist/. files/www/
```

**Rebuild the Go helper** if `tools/maxnet_wsd` changed or `files/usr/bin/maxnet_wsd` conflicted:

```bash
cd tools/maxnet_wsd && go test ./... && GOOS=linux GOARCH=arm64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" -o ../../files/usr/bin/maxnet_wsd . && cd ../..
```

Then commit everything and push. The package only contains **committed** files.

## 2. Build the package

This takes about a minute and does not compile a kernel. It takes the kernel, modules and packages
from the upstream release image and puts this branch's `files/` on top. A full firmware build is only
needed if you change the kernel or the package list yourself.

You need Linux, or WSL with Ubuntu. Clone the repo **inside** Linux, not under `/mnt/c`:

```bash
sudo apt install git curl u-boot-tools device-tree-compiler squashfs-tools python3 binutils gcc-aarch64-linux-gnu
sudo tools/handoff-6801/build-package.sh v2.2.70-b70 v2.3.2-full
#                                        upstream tag  your version name
```

Result: `out/handoff-6801-v2.3.2-full/`, containing `payload.bin`, `root.squashfs`, `jidu6801_stage`,
`install-from-stock.sh`, `VERSION` and `SHA256SUMS`. These files belong together: never mix them
between builds.

If Linux cannot reach GitHub, download the four files listed at the top of the script yourself and run
it with `BASE_DIR=/path/to/them`. Checksums are still verified.

## 3. Install or update

> [!WARNING]
> Installing **erases the router's settings**. Use a cable, not Wi-Fi, and do not cut power while the
> installer is writing. Keep the previous package so that you can go back.

**1. Back up** (run on your computer):

```bash
ssh root@192.168.100.1 'sysupgrade -b -' > maxnet-backup.tgz
ssh root@192.168.100.1 'uci export' > maxnet-settings.txt
tar -tzf maxnet-backup.tgz | head        # must list files
```

These contain passwords and keys. Keep them private and never commit them.

**2. Reboot to stock.** `disarm.sh` only creates a flag file that stops the hook:

```bash
ssh root@192.168.100.1 'cat > /tmp/disarm.sh && sh /tmp/disarm.sh' < tools/handoff-6801/disarm.sh
ssh root@192.168.100.1 reboot            # only if it printed DISARMED
```

Wait 1-2 minutes. Your computer should get a `192.168.31.x` address; reconnect the cable if it does not.

**3. Copy the package to stock.** Stock has an old SSH server, hence the extra options:

```bash
stock() { ssh -o HostKeyAlgorithms=+ssh-rsa -o PubkeyAcceptedAlgorithms=+ssh-rsa root@192.168.31.1 "$@"; }
cd out/handoff-6801-v2.3.2-full
tar -cf - . | stock 'mkdir -p /tmp/pkg && tar -xf - -C /tmp/pkg && cd /tmp/pkg && sha256sum -c SHA256SUMS'
```

Every line must say `OK`.

**4. Install:**

```bash
stock 'cd /tmp/pkg && sh ./install-from-stock.sh'
```

It checks the package, writes only to `ubi2`, reads everything back and re-arms the hook. Continue only
if it ends with **`INSTALLED ... reboot to boot it`**. If it stops earlier the hook stays off and the
router keeps booting stock, so you can fix the problem and run it again.

**5. Reboot:** `stock reboot`. Stock boots first, waits 30 seconds, then starts MaxNet. Allow 1-3
minutes, then open `https://192.168.100.1`. SSH will warn about a changed host key, which is expected
after an install: `ssh-keygen -R 192.168.100.1`.

## 4. Set up after installing

> [!IMPORTANT]
> A fresh install has an **empty root password and open Wi-Fi**. Fix both before connecting the WAN.

1. Sign in as `root` with an empty password and set a new one.
2. Set the Wi-Fi names, passwords and country. 5 GHz can take about a minute to appear (radar check).
3. Re-enter your other settings, using `maxnet-settings.txt` as the reference. Do not restore the whole
   backup over a newer version: old config files can undo changes the new version needs.
4. Check that it recorded a good boot: `cat /overlay/handoff-ack` prints an ID and a number that goes up
   by one on every boot.

## Recovery

| Problem | What to do |
| :--- | :--- |
| MaxNet does not start | Wait. After 5 failed attempts in a row the hook turns itself off and the router stays on stock. |
| Stop the handoff yourself | During the 30 seconds on stock: `stock 'touch /overlay/jidu6801/handoff-off'` |
| Turn the handoff back on | `stock 'rm -f /overlay/jidu6801/handoff-off /overlay/jidu6801/streak; reboot'` |
| New version is bad | Repeat step 3 with the previous package |
| See why the handoff failed | On stock: `cat /tmp/handoff.log`. For a kernel crash: `ls /sys/fs/pstore/` |

Things that have caused failures before:

- `root.squashfs` must be padded to 4 KiB. Never build it with `-nopad`, or the kernel panics at boot.
- `rootfs_data` must be formatted by stock, because stock cannot read a volume our kernel formatted. The
  installer does this.
- Do not re-enable the stock Wi-Fi driver if it was disabled for the handoff.

## First-time setup on a stock router

The installer only **updates** a router that already has the handoff hook. To add the hook to a stock
JIDU6801 you own, follow these projects first. They are third-party, so read them before running anything:

1. Get root on the stock firmware with [idu-unlock](https://github.com/wpfyorg/idu-unlock).
2. Create the `handoff` volume and install the hook, stager and kernel module by following
   [jidu_autoboot](https://github.com/AKoo7/jidu_autoboot) (`INSTALL_GUIDE.md`, sections 2-5).
3. Come back to [step 2](#2-build-the-package) here.

The stager and payload packer are downloaded from jidu_autoboot at a pinned commit during the build.
That project currently has no licence file, so its code is not copied into this repository.
