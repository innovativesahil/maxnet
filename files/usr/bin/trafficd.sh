#!/bin/sh
# OpenWrt Gateway Persistent Traffic & 30-Day Device History Daemon

. /usr/lib/maxnet/net_helpers.sh 2>/dev/null || exit 1

PERSIST_TSV="/etc/traffic_totals.tsv"
PERSIST_JSON="/etc/traffic_stats.json"
LIFETIME_JSON="/etc/traffic_lifetime.json"
PERSIST_HIST="/etc/device_history_30d.json"

LIVE_TSV="/tmp/traffic_totals.tsv"
LIVE_JSON="/tmp/traffic_stats.json"
LIVE_HIST="/tmp/device_history_30d.json"

# Pre-populate tmp files from persistent storage if available
[ -f "$PERSIST_JSON" ] && [ ! -f "$LIVE_JSON" ] && cp -f "$PERSIST_JSON" "$LIVE_JSON"
[ -f "$PERSIST_TSV" ] && [ ! -f "$LIVE_TSV" ] && cp -f "$PERSIST_TSV" "$LIVE_TSV"
[ -f "$PERSIST_HIST" ] && [ ! -f "$LIVE_HIST" ] && cp -f "$PERSIST_HIST" "$LIVE_HIST"

# Initialize lifetime traffic if not present
if [ ! -f "$LIFETIME_JSON" ]; then
    WAN_R=0
    WAN_T=0
    if [ -f "$PERSIST_JSON" ]; then
        R=$(jq -r '.wan.rx_bytes // 0' "$PERSIST_JSON" 2>/dev/null)
        T=$(jq -r '.wan.tx_bytes // 0' "$PERSIST_JSON" 2>/dev/null)
        [ "$R" -gt 0 ] 2>/dev/null && WAN_R=$R
        [ "$T" -gt 0 ] 2>/dev/null && WAN_T=$T
    fi
    cat << EOF > "$LIFETIME_JSON"
{
  "lifetime_rx_bytes": $WAN_R,
  "lifetime_tx_bytes": $WAN_T,
  "lifetime_total_bytes": $(($WAN_R + $WAN_T)),
  "created_at": $(date +%s),
  "last_updated": $(date +%s)
}
EOF
fi

save_and_exit() {
    [ -f "$LIVE_TSV" ] && cp -f "$LIVE_TSV" "$PERSIST_TSV"
    [ -f "$LIVE_JSON" ] && cp -f "$LIVE_JSON" "$PERSIST_JSON"
    [ -f "$LIVE_HIST" ] && cp -f "$LIVE_HIST" "$PERSIST_HIST"
    sync
    exit 0
}

trap 'save_and_exit' TERM INT HUP QUIT EXIT

LAN_IP=$(get_runtime_lan_ip)
BR_PORT_MAP=$(get_bridge_port_map br-lan)

awk -v lan_ip="$LAN_IP" -v br_port_map="$BR_PORT_MAP" \
    -f /usr/lib/maxnet/conntrack_common.awk \
    -f /usr/lib/maxnet/trafficd_loop.awk
