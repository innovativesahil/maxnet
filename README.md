<div align="center">

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/maxnet-logo-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/maxnet-logo-light.svg">
  <img alt="MAXNET" src="docs/images/maxnet-logo-dark.svg" width="460">
</picture>

<br><br>

### High-Velocity Linux 6.18 Router OS for JioRouter AX6000 &amp; AirFiber IDU
Unlock SuperSpeed USB 3.0 tethering, Multi-USB Hub virtual networking, recursive Mesh topology, hardware-accelerated switching, and clean root control.

<br>

<img src="https://img.shields.io/github/v/release/ohhmax/maxnet?style=for-the-badge&color=06B6D4&labelColor=0F172A&label=RELEASE" alt="Release">&nbsp;
<img src="https://img.shields.io/badge/KERNEL-LINUX%206.18.66-10B981?style=for-the-badge&labelColor=0F172A" alt="Kernel Linux 6.18">&nbsp;
<img src="https://img.shields.io/badge/WI--FI%206-AX6000%20DUAL--BAND-8B5CF6?style=for-the-badge&labelColor=0F172A" alt="Wi-Fi 6 AX6000">&nbsp;
<img src="https://img.shields.io/badge/USB%203.0-UP%20TO%201.36%20Gbps-F59E0B?style=for-the-badge&labelColor=0F172A" alt="USB 3.0 1.36 Gbps">&nbsp;
<img src="https://img.shields.io/github/license/ohhmax/maxnet?style=for-the-badge&color=EC4899&labelColor=0F172A&label=LICENSE" alt="MIT License">&nbsp;
<img src="https://img.shields.io/github/stars/ohhmax/maxnet?style=for-the-badge&color=6366F1&labelColor=0F172A&label=STARS" alt="Stars">

<br><br>

<img src="https://img.shields.io/badge/PORTAL-ohhmax.github.io%2Fmaxnet-0284C7?style=flat-square&labelColor=1E293B" alt="Portal">&nbsp;
<img src="https://img.shields.io/badge/RELEASES-github.com%2Fohhmax%2Fmaxnet%2Freleases-059669?style=flat-square&labelColor=1E293B" alt="Releases">&nbsp;
<img src="https://img.shields.io/badge/MODELS-11%20ROUTER%20PROFILES-7C3AED?style=flat-square&labelColor=1E293B" alt="11 Models">&nbsp;
<img src="https://img.shields.io/badge/STACK-BBR%20%2B%20CAKE%20%2B%20PPE-DB2777?style=flat-square&labelColor=1E293B" alt="Stack">

</div>

<br>

---

<table>
  <tr>
    <td width="50%" valign="top">
      <img src="https://img.shields.io/badge/TOPOLOGY-06B6D4?style=flat-square&labelColor=0F172A" alt="Topology"><br><br>
      <strong>Recursive Mesh &amp; Live Client Mapping</strong><br>
      <sub>Automatic controller and satellite Mesh discovery, accurate per-port LAN vs Wi-Fi client mapping, zero-lag RAM snapshot caching, and seamless <code>.lan</code> / <code>.local</code> host resolution.</sub>
    </td>
    <td width="50%" valign="top">
      <img src="https://img.shields.io/badge/USB%20ENGINE-F59E0B?style=flat-square&labelColor=0F172A" alt="USB Engine"><br><br>
      <strong>Multi-USB Hub &amp; ADB Multiplexer</strong><br>
      <sub>SuperSpeed <code>DWC3</code>/<code>xHCI</code> tuning, <code>63 KB</code> RNDIS frame aggregation, dedicated <code>10.200.0.x</code> virtual IPs per handset/modem over hubs, and direct <code>adb connect</code> across LAN.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <img src="https://img.shields.io/badge/MULTI--WAN-10B981?style=flat-square&labelColor=0F172A" alt="Multi-WAN"><br><br>
      <strong>Sub-Second Failover &amp; Low Latency</strong><br>
      <sub>Load balance or fail over seamlessly across fiber WAN and up to 6 USB uplinks (<code>RNDIS</code>, <code>CDC-NCM</code>, <code>QMI</code>, <code>MBIM</code>) powered by <code>tcp_bbr</code>, <code>fq_codel</code>, and <code>CAKE</code> SQM.</sub>
    </td>
    <td width="50%" valign="top">
      <img src="https://img.shields.io/badge/ROOT%20CONTROL-8B5CF6?style=flat-square&labelColor=0F172A" alt="Root Control"><br><br>
      <strong>Zero-Bloat UI &amp; Enterprise Tools</strong><br>
      <sub>Zero carrier locks or background telemetry. Crisp adaptive dark/light WebUI, browser root terminal, Tailscale WireGuard VPN, Samba 4 USB NAS, and instant webhook alerts.</sub>
    </td>
  </tr>
</table>

<br>

> [!IMPORTANT]
> **Important Download &amp; Update Notice (Read Before Flashing)**
> * **Already on MAXNET OS?** Verified stable updates automatically appear in the **WebUI &rarr; Updates** section inside your router dashboard. Do **not** manually flash raw/untested GitHub Releases CI builds directly over your live router.
> * **Installing from Stock OEM / Another Firmware?** **Never** download or flash firmware directly from GitHub Releases. Always download the official verified images exclusively from **[ohhmax.github.io/maxnet](https://ohhmax.github.io/maxnet)** and strictly follow the step-by-step installation guide provided there to avoid partition mismatches or bootloader bricks.

> [!TIP]
> **Verified Kernel &amp; Fabric Performance:** Live testing on Linux `6.18.66` hits **1.36 Gbps** over USB 3.0 RNDIS (`0` retransmits), **941 Mbps** full wire rate across 1 GbE LAN (`0` retransmits), and **610+ Mbps** end-to-end over Wi-Fi 6 (`80 MHz`), with `GSBUSCFG` burst tuning, `1 us` / `2 us` xHCI IRQ moderation, and EDMA per-flow TX queue hashing.

<br>

<details open>
<summary><strong>WebUI Gallery &nbsp;(Adaptive Dark &amp; Light Showcase)</strong></summary>
<br>

Screenshots automatically adapt to your GitHub theme. Full capture archive lives inside `docs/images/`.

<table>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/desktop_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/desktop_light.png">
        <img src="docs/images/desktop_dark.png" alt="Live Topology &amp; Telemetry Dock">
      </picture>
      <br><sub><strong>Live Topology &amp; Telemetry Dock</strong></sub>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/settings_hub_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/settings_hub_light.png">
        <img src="docs/images/settings_hub_dark.png" alt="Settings Hub &amp; Search">
      </picture>
      <br><sub><strong>Settings Hub &amp; Search</strong></sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/adb_device_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/adb_device_light.png">
        <img src="docs/images/adb_device_dark.png" alt="ADBMAX Phone &amp; SMS Console">
      </picture>
      <br><sub><strong>ADBMAX Phone &amp; SMS Console</strong></sub>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/usb_wan_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/usb_wan_light.png">
        <img src="docs/images/usb_wan_dark.png" alt="Multi-USB WAN Failover">
      </picture>
      <br><sub><strong>Multi-USB WAN Failover</strong></sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/wifi_settings_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/wifi_settings_light.png">
        <img src="docs/images/wifi_settings_dark.png" alt="Wi-Fi 6 Radio Management">
      </picture>
      <br><sub><strong>Wi-Fi 6 Radios &amp; Roaming</strong></sub>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/tailscale_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/tailscale_light.png">
        <img src="docs/images/tailscale_dark.png" alt="Tailscale WireGuard Mesh VPN">
      </picture>
      <br><sub><strong>Tailscale WireGuard Mesh VPN</strong></sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/smb_storage_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/smb_storage_light.png">
        <img src="docs/images/smb_storage_dark.png" alt="Samba 4 USB Storage">
      </picture>
      <br><sub><strong>Samba 4 USB Storage</strong></sub>
    </td>
    <td width="50%" align="center">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/terminal_dark.png">
        <source media="(prefers-color-scheme: light)" srcset="docs/images/terminal_light.png">
        <img src="docs/images/terminal_dark.png" alt="Embedded Root Web Terminal">
      </picture>
      <br><sub><strong>Embedded Root Web Terminal</strong></sub>
    </td>
  </tr>
</table>

</details>

<details>
<summary><strong>Core Architecture &amp; Kernel Optimization Highlights</strong></summary>
<br>

1. **Unified Operation Modes &amp; Fast Roaming**
   - Seamless switching between `Router`, `Mesh Node`, `Access Point`, `Repeater`, and `Bridge` modes with `802.11r/k/v` fast roaming.
   - Recursive node discovery cleanly separates downstream Wi-Fi clients from upstream LAN ports.
   - RAM-cached topology snapshots keep WebUI refreshes instantaneous without spiking CPU usage.

2. **SuperSpeed USB 3.0 &amp; Multi-Device Hub Pipeline**
   - Supports Android tethering and 5G cellular modems across `RNDIS`, `CDC-NCM`, `CDC-Ether`, `QMI`, `MBIM`, and `RMNET`.
   - Kernel-level `DWC3` DMA burst configuration (`GSBUSCFG0` INCR16/8/4, `GSBUSCFG1` `PIPETRANSLIMIT=0xf`), low-latency `xHCI` interrupt moderation (`1 us` IPQ95xx / `2 us` Filogic), and `63 KB` RNDIS URB framing.
   - Each USB modem or handset receives an isolated `10.200.0.1`..`10.200.0.64` virtual IP via `nftables` `1:1 DNAT`, plus an ADB TCP multiplexer (`:15600`) for direct `adb connect 10.200.0.1:5555` over LAN.

3. **Platform Hardware Acceleration &amp; Traffic Control**
   - **Qualcomm IPQ95xx:** Per-flow EDMA TX ring hashing (eliminating TCP reordering across cores), tuned NAPI weights (`256` RX / `512` TX), `25 us` TX completion mitigation, `1.2 GHz` fixed-voltage min-freq stability floor, and `ath11k frame_mode=2`.
   - **MediaTek Filogic 830 (`MT7986A`):** Hardware `PPE` flow offload + Wireless Ethernet Dispatch (`WED`) + `mt76` threaded NAPI, implicit TXBF, and `bridger` acceleration for gigabit switching.
   - **Congestion &amp; Memory Guard:** Built-in `tcp_bbr`, `fq_codel`, selectable `CAKE` SQM, proactive memory compaction, and `256 MB` `zstd` ZRAM.

4. **Storage, VPN, Alerts &amp; OTA Updates**
   - Auto-mounts `EXT4`, `F2FS`, `exFAT`, `NTFS`, and `FAT32` USB drives on `\\10.0.0.1\Pendrive` (`smb.lan`, `disk.lan`) via Samba 4 when enabled.
   - Built-in Tailscale subnet router / exit node, 30-day traffic accounting, physical button gestures, night LED scheduling, Discord/Telegram/ntfy webhooks, and SHA-256 verified OTA upgrades.

</details>

<details>
<summary><strong>Supported Hardware &amp; Specifications (11 Router Profiles)</strong></summary>
<br>

### Qualcomm IPQ95xx Family

| Model | SoC Platform | RAM | Flash | Ethernet | Wireless (Wi-Fi 6 AX6000) | USB | Status |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `JIDU6911` | `IPQ9554` / `qcom,ipq9574` | 512 MB DDR4 | 256 MB SPI-NAND | 5x 1 GbE (`QCA8075`) | Internal `WCSS` 2.4G + PCIe `QCN9074` 5G | USB 3.0 (`5 Gbps`) | Supported |
| `JIDU6811` | `IPQ9554` / `qcom,ipq9574` | 512 MB DDR4 | 256 MB SPI-NAND | 5x 1 GbE (`QCA8075`) | Internal `WCSS` 2.4G + PCIe `QCN9074` 5G | USB 3.0 (`5 Gbps`) | Supported |
| `JIDU6611` | `IPQ9554` | 512 MB DDR4 | 256 MB SPI-NAND | 5x 1 GbE (`QCA8075`) | Internal `WCSS` 2.4G + PCIe `QCN9074` 5G | USB 3.0 (`5 Gbps`) | Supported |
| `JIDU6411` | `IPQ9554` | 512 MB DDR4 | 256 MB SPI-NAND | 5x 1 GbE (`QCA8075`) | Internal `WCSS` 2.4G + PCIe `QCN9074` 5G | USB 3.0 (`5 Gbps`) | Supported |
| `JIDU6111` | `IPQ9554` | 512 MB DDR4 | 256 MB SPI-NAND | 5x 1 GbE (`QCA8075`) | Internal `WCSS` 2.4G + PCIe `QCN9074` 5G | USB 3.0 (`5 Gbps`) | Supported |

### MediaTek Filogic 830 Family

| Model | SoC Platform | RAM | Flash | USB | Wireless (Wi-Fi 6 AX6000) | Ethernet / Offload | Status |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `JIDU6J01` | `MT7986A` | 512 MB DDR | 256 MB SPI-NAND | USB 2.0 (`480 Mbps`) | Integrated `MT7986` 2.4G + 5G | 5x 1 GbE (`MT7531`), PPE + WED | Supported |
| `JIDU6601` / `6701` / `6201` | `MT7986A` (`jidu6j01`) | 512 MB DDR | 256 MB SPI-NAND | USB 2.0 (`480 Mbps`) | Integrated `MT7986` 2.4G + 5G | 5x 1 GbE (`MT7531`), PPE + WED | Supported |
| `JIDU6401` | `MT7986A` | 512 MB DDR | 256 MB SPI-NAND | USB 2.0 (`480 Mbps`) | Integrated `MT7986` 2.4G + 5G | 5x 1 GbE (`MT7531`), PPE + WED | Supported |
| `JIDU6101` | `MT7986A` | 512 MB DDR | 256 MB SPI-NAND | USB 2.0 (`480 Mbps`) | Integrated `MT7986` 2.4G + 5G | 5x 1 GbE (`MT7531`), PPE + WED | Supported |
| `JIDU6801` | `MT7986A` | 512 MB DDR | 256 MB SPI-NAND | USB 2.0 (`480 Mbps`) | Integrated `MT7986` 2.4G + 5G | 5x 1 GbE (`MT7531`), PPE + WED | Experimental (Telpa U-Boot) |

> [!NOTE]
> **Hardware Notes:** All supported devices expose `5x 1 GbE` ports (`wan` + `lan1`..`lan4`). MediaTek Filogic boards carry `USB 2.0` (`480 Mbps`) while Qualcomm IPQ95xx boards carry `USB 3.0` (`5 Gbps`). Qualcomm IPQ95xx routes with `nf_flow_table` + `shortcut-fe` offload, per-flow EDMA TX hashing, and `90C` thermal protection; MediaTek `MT7986A` uses hardware `PPE` + `WED` acceleration.

</details>

<details>
<summary><strong>Default Access &amp; First-Boot Security Hardening</strong></summary>
<br>

| Service / Interface | Default Address / Value | Notes |
| :--- | :--- | :--- |
| Router Gateway &amp; WebUI | `http://10.0.0.1` (`/24`) | `MAXNET.lan`, `MAXNET.local` (`10.0.0.100`..`249` DHCP pool) |
| USB / ADB Virtual Subnet | `10.200.0.1`..`10.200.0.64` | Connect directly via `adb connect 10.200.0.1:5555` |
| Default Wi-Fi SSIDs | `MAXNET` (2.4 GHz) / `MAXNET-5G` (5 GHz) | Open on clean factory flash for initial setup |
| SSH Console | `ssh root@10.0.0.1` | Bound strictly to `lan` bridge |
| Browser Root Terminal | `http://10.0.0.1:7681` | Bound strictly to `@lan` |
| USB File Share | `\\10.0.0.1\Pendrive` | `smb.lan` / `disk.lan` (disabled until enabled in WebUI) |

> [!CAUTION]
> **Lock Down After Clean Factory Flash:** Fresh factory installs start with open Wi-Fi and an empty `root` password on LAN for quick bench onboarding. Secure your router immediately after boot:
>
> 1. Set root password: `passwd root`
> 2. Disable `ttyd` when not needed: `uci set ttyd.@ttyd[0].enable='0' && uci commit ttyd && /etc/init.d/ttyd stop`
> 3. Enable WPA2/WPA3 on both radios:
>    ```bash
>    uci set wireless.default_radio0.encryption='sae-mixed' && uci set wireless.default_radio0.key='StrongPassphraseHere'
>    uci set wireless.default_radio1.encryption='sae-mixed' && uci set wireless.default_radio1.key='StrongPassphraseHere'
>    uci commit wireless && wifi reload
>    ```
> 4. Add SSH public keys to `/etc/dropbear/authorized_keys`.

</details>

<details>
<summary><strong>Firmware Upgrade, First-Time Flashing &amp; Troubleshooting</strong></summary>
<br>

### Upgrade MAXNET Firmware (Existing MAXNET Users)
Use the built-in **WebUI &rarr; Updates** section on your MAXNET router — stable, verified releases are delivered directly there automatically. Avoid manually downloading and flashing unverified CI builds from GitHub Releases.

### First-Time Flash from Stock OEM or Other Firmware
> [!WARNING]
> **Do NOT flash files directly from GitHub Releases on stock OEM or third-party routers.**
> Always download the verified initial installation files exclusively from **[ohhmax.github.io/maxnet](https://ohhmax.github.io/maxnet)** and follow the model-specific guide there before flashing:

* Always back up OEM calibration and bootloader partitions first (`0:ART` / `MFG` on Qualcomm; `Factory` / `BL2` / `MFG` on MediaTek).
* Test non-destructively in RAM using the official initramfs image from `ohhmax.github.io/maxnet` over UART TFTP (`192.168.1.2` &rarr; `0x46000000`).
* On MediaTek **JIDU6801** (Telpa U-Boot), never use the stock U-Boot HTTP failsafe page (`Synchronous Abort`). Follow the exact serial/strip instructions on **[ohhmax.github.io/maxnet](https://ohhmax.github.io/maxnet)**.

### Quick Troubleshooting
* **WebUI unreachable:** Connect your device to `lan1`..`lan4` or `MAXNET` Wi-Fi (`10.0.0.0/24`), not the `wan` port.
* **USB / ADB missing on `10.200.0.x`:** Confirm USB debugging authorization is accepted on the phone and inspect `dmesg` or the WebUI ADB console.

</details>

<br>

---

<div align="center">

<img src="https://img.shields.io/badge/ARCHITECT%20%26%20DEVELOPER-MAHENDRA%20MALI%20(MAX)-0F172A?style=flat-square&labelColor=06B6D4" alt="Developer">&nbsp;
<img src="https://img.shields.io/badge/WEB%20PORTAL-ohhmax.github.io%2Fmaxnet-0F172A?style=flat-square&labelColor=8B5CF6" alt="Portal">&nbsp;
<img src="https://img.shields.io/badge/LICENSE-MIT-0F172A?style=flat-square&labelColor=10B981" alt="License">

<br><br>

<sub><strong>MAXNET Router OS</strong> &nbsp;&bull;&nbsp; Engineered for maximum throughput, clarity, and control.</sub>

</div>
