<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/maxnet-logo-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/maxnet-logo-light.svg">
  <img src="docs/images/maxnet-logo-dark.svg" alt="MaxNet" width="380">
</picture>

### Community firmware for Jio AirFiber IDU routers

**An OpenWrt-based firmware with a custom WebUI, advanced networking, USB connectivity, and device management.**

<p>
  <a href="https://ohhmax.github.io/maxnet"><img src="https://img.shields.io/badge/Website-MaxNet%20Portal-0F766E?style=for-the-badge&logo=googlechrome&logoColor=white" alt="MaxNet Portal"></a>
  <a href="https://github.com/ohhmax/maxnet"><img src="https://img.shields.io/badge/GitHub-Repository-181717?style=for-the-badge&logo=github&logoColor=white" alt="GitHub Repository"></a>
</p>

<p>
  <img src="https://img.shields.io/badge/BASE-OpenWrt%20Master-0284C7?style=flat-square&labelColor=0F172A" alt="OpenWrt base">
  <img src="https://img.shields.io/badge/KERNEL-Linux%206.18-059669?style=flat-square&labelColor=0F172A" alt="Linux kernel 6.18">
  <img src="https://img.shields.io/badge/PLATFORMS-IPQ95xx%20%7C%20MT7986A-475569?style=flat-square&labelColor=0F172A" alt="Supported platforms">
  <img src="https://img.shields.io/badge/ARCHITECTURE-ARM64-7C3AED?style=flat-square&labelColor=0F172A" alt="ARM64">
  <img src="https://img.shields.io/badge/LICENSE-MIT%20%2B%20GPL--2.0%20%2B%20upstream-334155?style=flat-square&labelColor=0F172A" alt="Licensing">
</p>

<p>
  <b>Router firmware · Network management · USB multi-WAN · ADB integration</b>
</p>

</div>

---

> [!CAUTION]
> **Read before flashing:** Installing custom firmware can permanently damage your router, erase its configuration, or void its warranty. Always identify your exact hardware model, back up important partitions, and test the matching `initramfs.itb` in RAM before performing a permanent installation. You are responsible for the flashing process.

> [!IMPORTANT]
> **Choose the correct installation path**
> - **Already running MaxNet?** Install supported updates through **WebUI → Updates**.
> - **Coming from vendor firmware?** Follow the model-specific instructions on the [MaxNet Portal](https://ohhmax.github.io/maxnet). Do not flash raw GitHub Release files directly unless the model-specific guide instructs you to.

## Navigation

- [Overview](#-overview)
- [Features](#-features)
- [Screenshots](#-webui-preview)
- [How MaxNet is built](#-how-maxnet-is-built)
- [Device compatibility](#-device-compatibility)
- [Installation guide](#-installation-guide)
- [First-time setup](#-first-time-setup)
- [Security checklist](#-security-checklist)
- [Known limitations](#-known-limitations)
- [Build from source](#-build-from-source)
- [Contributing](#-contributing)
- [Licenses](#-licenses)
- [Disclaimer](#%EF%B8%8F-disclaimer)

---

## 🌐 Overview

**MaxNet** is an **unofficial, community-developed firmware based on [OpenWrt](https://github.com/openwrt/openwrt)** for Jio AirFiber IDU routers.

It combines an OpenWrt base with custom Linux kernel patches, device-tree support, networking services, and a purpose-built web interface. The firmware is designed for Qualcomm IPQ95xx and MediaTek MT7986A (Filogic 830) hardware.

Instead of relying on the vendor interface, MaxNet provides a custom Preact WebUI and a Go-based WebSocket/HTTPS daemon called `maxnet_wsd`.

### At a glance

| Area | What it provides |
| :--- | :--- |
| **Platform** | Qualcomm IPQ95xx and MediaTek MT7986A profiles |
| **Kernel** | Linux 6.18 |
| **Base** | OpenWrt Master |
| **Interface** | Custom Preact WebUI |
| **Backend** | Go WebSocket/HTTPS daemon (`maxnet_wsd`) |
| **Networking** | Router, Mesh Node, AP, Bridge, and Repeater modes |
| **Connectivity** | Ethernet, Wi-Fi repeater, and supported USB network devices |

## ✨ Features

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>🧩 OpenWrt control</h3>
      <p>OpenWrt-based system with root SSH access, UCI configuration, nftables, ZRAM, and advanced network controls.</p>
      <sub>Linux 6.18 · Device-specific DTS · BBR · CAKE SQM</sub>
    </td>
    <td width="50%" valign="top">
      <h3>🔌 USB multi-WAN</h3>
      <p>Use supported USB-connected phones and modems as network uplinks. Configure balancing or failover alongside Ethernet and Wi-Fi WAN.</p>
      <sub>RNDIS · CDC-NCM · CDC-Ether · QMI · MBIM · RMNET</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>📱 ADB device integration</h3>
      <p>Connect USB Android devices through the LAN ADB multiplexer and view available phone telemetry.</p>
      <sub>Virtual IP mapping · ADB over LAN · Battery · Thermal · Signal</sub>
    </td>
    <td width="50%" valign="top">
      <h3>🖥️ Custom WebUI</h3>
      <p>Manage router features through a custom interface with adaptive light and dark themes, backed by the MaxNet daemon.</p>
      <sub>Preact · TypeScript · Go · WebSocket · HTTPS</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>📡 Repeater and mesh networking</h3>
      <p>Use relay-based repeater networking with IPv4 and IPv6 recovery mechanisms and multiple operating modes.</p>
      <sub>relayd · wwan · wwan6 · NDP relay recovery</sub>
    </td>
    <td width="50%" valign="top">
      <h3>🌍 Remote access and storage</h3>
      <p>Use Tailscale and Funnel for supported remote-access workflows, plus USB storage sharing through DuFS and Samba 4.</p>
      <sub>Tailscale · Funnel · DuFS · Samba 4 · Browser terminal</sub>
    </td>
  </tr>
</table>

### More technical capabilities

- **Kernel and driver work:** USB `rndis_host` / `cdc_ncm` support, Qualcomm DWC3/xHCI/EDMA/WCSS patches, and MediaTek PPE/RX ring changes.
- **Network performance:** BBR, FQ-CoDel, CAKE SQM support, and system tuning.
- **Memory management:** 256 MB ZRAM using `zstd` with `lzo-rle` fallback, plus memory and conntrack tuning.
- **USB device networking:** Multi-uplink management through `multilinkd.sh` (`fib_multipath_hash_policy=1`) and supported USB network drivers.
- **ADB networking:** USB Android devices can be mapped to virtual addresses in the `10.200.0.1`–`10.200.0.64` range through the ADB multiplexer (`:15600`).
- **OTA framework:** Model-specific manifests in `updates/<model>.json`, with SHA-256 checking in the runtime update worker (`maxnet_ota_worker.sh`).

Feature availability depends on the router model, hardware, connected devices, and firmware build.

## 🖥️ WebUI preview

The WebUI supports adaptive light and dark themes.

<details>
<summary><b>View WebUI screenshots</b></summary>

<table>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/desktop_light.png">
        <img src="docs/images/desktop_dark.png" alt="MaxNet topology overview">
      </picture>
      <br><b>Network topology</b>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/settings_hub_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/settings_hub_light.png">
        <img src="docs/images/settings_hub_dark.png" alt="MaxNet settings hub">
      </picture>
      <br><b>Settings hub</b>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/usb_wan_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/usb_wan_light.png">
        <img src="docs/images/usb_wan_dark.png" alt="USB WAN configuration">
      </picture>
      <br><b>USB multi-WAN</b>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/adb_device_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/adb_device_light.png">
        <img src="docs/images/adb_device_dark.png" alt="ADB device console">
      </picture>
      <br><b>ADB device console</b>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/wifi_settings_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/wifi_settings_light.png">
        <img src="docs/images/wifi_settings_dark.png" alt="Wi-Fi settings">
      </picture>
      <br><b>Wi-Fi settings</b>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/tailscale_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/tailscale_light.png">
        <img src="docs/images/tailscale_dark.png" alt="Tailscale and Funnel settings">
      </picture>
      <br><b>Tailscale and Funnel</b>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/smb_storage_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/smb_storage_light.png">
        <img src="docs/images/smb_storage_dark.png" alt="USB storage settings">
      </picture>
      <br><b>USB storage</b>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/terminal_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/terminal_light.png">
        <img src="docs/images/terminal_dark.png" alt="Browser terminal">
      </picture>
      <br><b>Browser terminal</b>
    </td>
  </tr>
</table>
</details>

## ⚙️ How MaxNet is built

MaxNet is more than a theme or a renamed stock interface. It combines several layers:

| Layer | Implementation |
| :--- | :--- |
| Operating system | OpenWrt Master |
| Kernel | Linux 6.18 with platform-specific patches |
| Hardware support | Board DTS/DTSI files and target profile registration |
| Web interface | Preact and TypeScript |
| Backend service | Go `maxnet_wsd` daemon |
| Network services | OpenWrt services plus MaxNet scripts and daemons |
| Updates | Model-specific JSON manifests and update worker |

### Main customizations

| Component | What MaxNet adds |
| :--- | :--- |
| Kernel patches | USB networking, Qualcomm and MediaTek platform changes, scheduling and network tuning |
| Device trees | Jio IPQ95xx and MT7986A board definitions and profiles |
| Memory tuning | ZRAM, VM settings, conntrack and CPU-frequency tuning |
| ADB integration | Virtual IP mapping, nftables redirection, phone telemetry and USB watchdog |
| Repeater engine | `relayd`, `wwan` / `wwan6` handling and IPv6 NDP relay recovery |
| WebUI and daemon | Preact frontend, Go WebSocket/HTTPS service and CGI APIs |
| OTA updater | Per-model manifests, SHA-256 checking and `sysupgrade` worker |

Relevant source locations include:

- `target/linux/qualcommbe/patches-6.18/`
- `target/linux/mediatek/patches-6.18/`
- `target/linux/qualcommbe/dts/`
- `target/linux/mediatek/dts/`
- `frontend/`
- `tools/maxnet_wsd/`
- `files/www/cgi-bin/`
- `updates/`

## 📦 Device compatibility

**Only install firmware built for your exact hardware model.** Similar model names do not guarantee compatible hardware or flash layouts.

### Hardware-tested devices

| Router model | SoC | Hardware details | Test status |
| :--- | :--- | :--- | :--- |
| `JIDU6911` | Qualcomm IPQ9574 / IPQ9554 | 5 × 1 GbE, USB 3.0, internal 2.4 GHz and PCIe QCN9074 5 GHz | **Hardware tested** |
| `JIDU6801` | MediaTek MT7986A | 5 × 1 GbE with MT7531, USB 2.0, integrated 2.4 GHz and 5 GHz | **Hardware tested** (Telpa U-Boot) |

### Additional profiles (not hardware-verified in this test cycle)

| Router model | SoC | Notes |
| :--- | :--- | :--- |
| `JIDU6811`, `JIDU6611`, `JIDU6411`, `JIDU6111` | Qualcomm IPQ9574 / IPQ9554 | Profiles and DTS definitions are present |
| `JIDU6101`, `JIDU6401`, `JIDU6J01` (`6601` / `6701` / `6201` aliases) | MediaTek MT7986A | Profiles are present; `JIDU6101` derives from upstream OpenWrt and has swapped chassis LAN labels |
| `ipq9570-kiwi-dvk` | Qualcomm IPQ9570 | DTS exists but the profile is not registered in `add_device.py` |

> [!WARNING]
> Build metadata may mark profiles as tested even when physical hardware validation has not been completed. In the current test cycle, the hardware-tested devices listed above are `JIDU6911` and `JIDU6801`. For other profiles, RAM-boot the matching `initramfs.itb` and validate hardware before flashing.

For model-specific firmware and installation information, visit the **[MaxNet Portal](https://ohhmax.github.io/maxnet)**.

## 🚀 Installation guide

This section summarizes the repository's UART/TFTP installation workflow. Follow the portal's instructions for your exact router model before proceeding.

> [!NOTE]
> **JIDU6801 with a handoff install:** do not use the steps below. Follow [docs/FLASH-JIDU6801.md](docs/FLASH-JIDU6801.md).

### 1. Prepare your tools

You will need:

- A **3.3 V USB-to-UART adapter**.
- Serial settings: `115200 8N1`, hardware flow control disabled.
- A serial terminal such as `minicom`.
- A local TFTP server, such as `tftpd-hpa`.
- A PC connected by Ethernet to a router LAN port.

For the documented example, configure the PC's wired interface as `192.168.1.2/24`.

Download both files for your exact model from the [MaxNet Portal](https://ohhmax.github.io/maxnet):

- `initramfs.itb` — temporary RAM boot image.
- `sysupgrade.bin` — permanent firmware image.

### 2. Back up the vendor firmware

Before writing to router storage, inspect `/proc/mtd` and back up the bootloader, calibration, and other important partitions to external storage or another machine using USB or SCP.

Partition names vary by platform:

| Platform | Important partition names to identify |
| :--- | :--- |
| Qualcomm | `0:ART` / `ART`, `0:APPSBL` / `APPSBL`, `MFG` |
| MediaTek | `BL2`, `Factory` (`mtd2`), `FIP` (`mtd3`), `MFG` (`mtd6`) |

If the bootloader is locked, the vendor environment may expose credentials through commands such as `gm_factory_init.sh get uboot_passwd` or `/usr/bin/jioMfgData get ubootPasswd`.

**Do not assume partition numbers are identical across models. Verify the actual layout on your device.**

### 3. Test MaxNet in RAM

Connect UART, start the serial terminal, power on the router, and interrupt U-Boot.

Set up your TFTP server with the matching `initramfs.itb` file.

<details>
<summary><b>MediaTek MT7986A (U-Boot prompt: MT7986&gt;)</b></summary>

The documented Telpa U-Boot HTTP failsafe webpage can trigger a synchronous abort. Use the serial/TFTP method below instead.

```bash
setenv ipaddr 192.168.1.10
setenv serverip 192.168.1.2
tftpboot 0x46000000 initramfs.itb
fdt addr $(fdtcontroladdr)
fdt rm /signature
bootm 0x46000000
```

</details>

<details>
<summary><b>Qualcomm IPQ9574 (U-Boot prompt: IPQ9574#)</b></summary>

```bash
setenv ipaddr 192.168.1.10
setenv serverip 192.168.1.2
dcache off
icache off
setenv fdt_high
setenv initrd_high
setenv bootargs "console=ttyMSM0,115200n8 earlycon"
tftpboot 0x46000000 initramfs.itb
bootm 0x46000000
```

</details>

> [!IMPORTANT]
> RAM boot is a test step, not a permanent installation. Confirm that the correct board boots and that its essential hardware works before proceeding.

### 4. Flash from the RAM-booted system

After MaxNet has booted successfully in RAM, upload the model-matched firmware image to `/tmp/sysupgrade.bin`.

Example connection:

```bash
ssh root@10.0.0.1
```

**MediaTek MT7986A**

```bash
sysupgrade -v -n /tmp/sysupgrade.bin
```

**Qualcomm IPQ9574**

Verify the exact model and image before using the force option:

```bash
sysupgrade -F -v -n /tmp/sysupgrade.bin
```

The documented Qualcomm boot environment setup is:

```bash
setenv bootcmd "ubi part ubi; ubi read 0x44000000 kernel; bootm 0x44000000"
setenv fdt_high
setenv initrd_high
saveenv
reset
```

> [!CAUTION]
> The commands above are platform-specific examples from this project. Incorrect image selection, partition assumptions, or bootloader environment changes can make a router unbootable. Do not copy commands to a different model without checking its dedicated instructions.

### 5. Recovery

If installation fails or the router becomes inaccessible:

1. Reconnect through UART.
2. Interrupt U-Boot.
3. RAM-boot the matching `initramfs.itb` over TFTP.
4. Restore the appropriate vendor partition backups if necessary, or perform a clean `sysupgrade -n` using a verified image.

Use the model-specific recovery procedure from the [MaxNet Portal](https://ohhmax.github.io/maxnet).

## 🧭 First-time setup

After a successful installation:

1. **Connect to the router.** Use `lan1`–`lan4`, or connect to the default `MAXNET` (2.4 GHz) / `MAXNET-5G` (5 GHz) network.
2. **Open the WebUI.** Visit `https://10.0.0.1`.
3. **Accept the initial certificate warning.** The router uses a self-signed HTTPS certificate.
4. **Sign in.** The documented clean-install default is user `root` with an empty password.
5. **Set a strong administrator password immediately.** Use WebUI → Security or run `passwd root` over SSH.
6. **Secure both Wi-Fi networks.** Enable WPA2/WPA3 encryption and configure strong passphrases.
7. **Set your regulatory country code.** Do not leave the default or fallback country configuration unchanged.
8. **Choose an operating mode.** Select Router, Mesh Node, AP, Bridge, or Repeater as appropriate.
9. **Configure your uplink.** Connect Ethernet WAN, a supported USB-tethered phone/modem, or an upstream Wi-Fi network.

<details>
<summary><b>Default connection details</b></summary>

| Setting | Default |
| :--- | :--- |
| Router address | `10.0.0.1/24` |
| Web interface | `https://10.0.0.1` |
| Username | `root` |
| Initial password | Empty on clean install |
| 2.4 GHz SSID | `MAXNET` |
| 5 GHz SSID | `MAXNET-5G` |
| Initial Wi-Fi encryption | Open / disabled |

These defaults are intended for initial setup and must be secured immediately.

</details>

## 🔐 Security checklist

Fresh installation defaults are designed for initial onboarding, not for a permanently exposed network. Complete this checklist before using MaxNet on an untrusted or production network.

| Priority | Component | Initial behavior / concern | Required action |
| :--- | :--- | :--- | :--- |
| **Critical** | Root account | Clean setup removes the root password; authentication accepts an empty password in this state | Set a strong password immediately using `passwd root` or WebUI Security |
| **Critical** | Wi-Fi | `MAXNET` and `MAXNET-5G` are initially configured without encryption | Enable WPA2/WPA3 and set strong passwords |
| **High** | SSH | Dropbear uses port `22`; password and root-password authentication are enabled (binds to `lan` in router mode, all interfaces in repeater mode) | Set a strong root password and configure authorized keys |
| **High** | Web terminal | `ttyd` listens on `@lan:7681` with `/bin/login -f root` behind MaxNet daemon token checks | Disable it if it is not needed |
| **High** | DuFS / Samba | Storage credentials are generated and stored in configuration files; Samba share configuration uses `force_root` | Change storage credentials and avoid sharing on untrusted LANs |
| **High** | ADB keys | The WebUI has an authenticated action (`export_keys`) that exports `/root/.android/adbkey` | Restrict administrator access and rotate keys if sessions are shared |
| **Medium** | TLS / cookies | Per-device self-signed RSA-2048 certificate; `maxnet_token` cookie uses `SameSite=Lax` without `HttpOnly`/`Secure` | Verify certificate fingerprints and keep access on trusted LAN/VPN |
| **High** | OTA verification | Runtime updater enforces HTTPS, SHA-256 checksums, hardware target match, and `sysupgrade -T` (no detached signature files); manual `.bin` upload checks size and `sysupgrade -T` only | Verify image hashes independently before flashing |

### Disable the Web terminal if unused

```bash
uci set ttyd.@ttyd[0].enable='0'
uci commit ttyd
/etc/init.d/ttyd stop
```

### Security recommendations

- Never expose router administration directly to the public internet.
- Use a strong, unique administrator password.
- Keep WebUI and SSH access limited to trusted LAN or VPN users.
- Secure Wi-Fi before connecting client devices.
- Change storage credentials and review shared-folder permissions.
- Verify firmware checksums and signatures independently before manual flashing.
- Back up configuration and important device partitions before major changes.

## ⚠️ Known limitations

The following repository-level limitations should be understood before deployment:

1. **OTA signatures:** The runtime update path enforces HTTPS, SHA-256 verification, hardware model checks, and `sysupgrade -T` without detached signature files. Manual WebUI uploads validate size (>= 10 MB) and `sysupgrade -T` without an external SHA-256 manifest.
2. **Initial security defaults:** Clean installs start with an empty root password and open Wi-Fi until the administrator changes them.
3. **Hardware validation:** Build manifests currently mark all 11 model files as `"tested": true` on build 69, but the current test cycle has hardware coverage for `JIDU6911` and `JIDU6801`.
4. **Regulatory country fallback:** `wifi_defaults.sh` falls back to country `US` when the country is unset (`00`). Configure the correct local regulatory country after boot.
5. **Stale source comment:** `.github/scripts/add_device.py` contains a comment saying Wi-Fi is removed; Wi-Fi is enabled in `.github/scripts/write_config.py`.
6. **Committed build outputs:** Compiled binaries (`files/usr/bin/dufs`, `files/usr/bin/maxnet_wsd`, `files/usr/bin/checkpass`) and compiled frontend assets (`files/www/dist/`) are committed directly to the repository.

This list describes known repository behavior and may change as the project develops. Check the source and release notes for the version you are installing.

## 🛠️ Build from source

### Requirements

The documented build environment uses Ubuntu 22.04 in CI and Node.js 20.

Install or prepare:

- Standard OpenWrt build prerequisites (`git`, `python3`, `make`, compiler tools, and related host dependencies).
- Node.js and npm for the frontend.
- Go 1.22 or newer for `maxnet_wsd`.

### Build the frontend

```bash
cd frontend
npm ci
npm run build
```

### Build the Go daemon

```bash
cd tools/maxnet_wsd
GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ../../files/usr/bin/maxnet_wsd .
```

### Build firmware

From the repository root:

```bash
./build_firmware.sh qualcommbe
```

For MediaTek:

```bash
./build_firmware.sh mediatek
```

Firmware artifacts are generated under:

```text
../openwrt/bin/targets/<target>/
```

CI build workflows:

- `.github/workflows/maxnet.yml`
- `.github/workflows/build-model.yml`

The build configuration is generated using `.github/scripts/write_config.py`.

## 🤝 Contributing

Contributions, bug reports, and tested improvements are welcome.

Before opening a pull request:

1. Describe the hardware model and platform.
2. Explain the change and its expected behavior.
3. Test firmware changes on the relevant hardware.
4. Run the Go tests:

   ```bash
   cd tools/maxnet_wsd
   go test ./...
   ```

5. Build the frontend:

   ```bash
   cd frontend
   npm run build
   ```

### Reporting a bug

Include the following information:

- Router model (`JIDUxxxx`).
- MaxNet version and build from `/etc/maxnet_version`.
- SoC platform.
- Current operation mode.
- Steps to reproduce the issue.
- Relevant, sanitized `logread`, `dmesg`, and `ip addr` output.

Remove passwords, private keys, tokens, serial numbers, and other sensitive information before sharing logs.

### Reporting a security vulnerability

Do not publish unpatched security issues in public discussions.

Use GitHub's **Private Vulnerability Reporting**:

[Repository → Security → Advisories → Report a vulnerability](https://github.com/ohhmax/maxnet/security/advisories/new)

## 📄 Licenses

MaxNet contains original code and components derived from or distributed under different upstream licenses. **Do not apply the MIT license to GPL-derived code.**

| Component | License |
| :--- | :--- |
| Linux 6.18 kernel patches in `target/linux/*/patches-6.18/` | GPL-2.0 (or later where specified upstream) |
| OpenWrt-derived scripts and base components | GPL-2.0 (or applicable upstream license) |
| Device-tree files in `target/linux/*/dts/` | Per-file SPDX header: GPL-2.0 OR MIT / BSD-3-Clause where specified |
| Original MaxNet scripts, `frontend/`, `tools/maxnet_wsd/`, `checkpass.c`, `.github/scripts/` | MIT |
| Third-party binaries (`dufs 0.47.0` etc.) and packages | Their respective upstream licenses |

Original MaxNet code is copyright **© 2026 Mahendra Mali - Max**. See the repository's `LICENSE` file and individual SPDX headers for exact terms.

## ⚖️ Disclaimer

MaxNet is an independent community project. It is **not affiliated with, endorsed by, or supported by Jio, Reliance, or the OpenWrt project**.

Jio and related names are trademarks of their respective owners. OpenWrt is an upstream open-source project. MaxNet is community firmware built on that base.

Flashing custom firmware may brick your device, erase data, or void your warranty. Hardware compatibility and feature availability vary by model. Always verify the exact device profile and follow the documented recovery procedure.

**Use MaxNet at your own risk.**

---

<div align="center">

**MaxNet · Community firmware for Jio AirFiber IDU routers**

[Website](https://ohhmax.github.io/maxnet) · [GitHub](https://github.com/ohhmax/maxnet)

</div>
