#!/bin/sh
# Keep USB tethering (usb*, ncm*, rndis*, wwan*) out of nftables flowtable so carrier TTL/HopLimit=65,
# cellular MSS clamping, and multi-WAN policy routing marks apply on every packet,
# while preserving full hardware/software flow offloading on Ethernet/Wi-Fi.
HANDLE=$(nft -a list chain inet fw4 forward 2>/dev/null | awk '/flow (offload|add) @ft/{print $NF; exit}')
if [ -n "$HANDLE" ] && ! nft list chain inet fw4 forward 2>/dev/null | grep -q 'iifname != { "usb\*", "ncm\*"'; then
    nft replace rule inet fw4 forward handle "$HANDLE" 'iifname != { "usb*", "ncm*", "rndis*", "wwan*" } oifname != { "usb*", "ncm*", "rndis*", "wwan*" } meta l4proto { tcp, udp } flow add @ft' 2>/dev/null || true
fi
exit 0
