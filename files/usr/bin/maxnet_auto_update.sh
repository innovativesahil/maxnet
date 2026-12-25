#!/bin/sh
# ==============================================================================
# OpenWrt AUTONOMOUS DUAL-CHANNEL BACKGROUND AUTO-UPDATE CHECKER
# Scheduled via /etc/crontabs/root. Default Auto-Update ON, Channel STABLE.
#   - Channel "stable" (default 11k+ users): ONLY installs pushed releases (.push_update == true or .tested == true)
#     with optional staged rollout_pct canary bucket check & yank kill-switch (.yanked != true).
#   - Channel "beta" (opt-in testers/dev): automatically picks newest non-yanked GitHub build directly
#     without needing manual JSON push edits!
# ==============================================================================
export PATH="/usr/sbin:/usr/bin:/sbin:/bin:$PATH"

AUTO_FLAG_FILE="/etc/maxnet_auto_update"
CHAN_FILE="/etc/maxnet_ota_channel"
LOCK_DIR="/tmp/maxnet_ota.lock"
FAILED_BUILD_FILE="/tmp/ota_failed_build"
UPDATES_CACHE="/tmp/ota_auto_manifest.json"
SYS_MAX_LOAD_1M=350 # 3.50 load x100 guard

# 1. Check user Auto-Update preference (default ON unless explicitly set to "0")
if [ -f "$AUTO_FLAG_FILE" ]; then
    VAL=$(cat "$AUTO_FLAG_FILE" 2>/dev/null | tr -d ' \r\n')
    [ "$VAL" = "0" ] && exit 0
fi

# 2. Resolve OTA Channel ("stable" by default; "beta" or legacy "staging" for testers)
ACTIVE_CHANNEL="stable"
if [ -f "$CHAN_FILE" ]; then
    RAW_CH=$(cat "$CHAN_FILE" 2>/dev/null | tr -d ' \r\n')
    case "$RAW_CH" in
        beta|staging) ACTIVE_CHANNEL="beta" ;;
    esac
fi

# 3. Wait until system has booted cleanly for at least 3 minutes
UPTIME_SEC=$(cut -d. -f1 /proc/uptime 2>/dev/null || echo 0)
case "$UPTIME_SEC" in ''|*[!0-9]*) UPTIME_SEC=0 ;; esac
[ "$UPTIME_SEC" -lt 180 ] && exit 0

# 4. Skip if an OTA / sysupgrade task is already active
[ -d "$LOCK_DIR" ] && exit 0
pgrep -x sysupgrade >/dev/null 2>&1 && exit 0

# 5. Avoid heavy OTA download during high CPU saturation
LOAD_X100=$(awk '{printf "%d", $1 * 100}' /proc/loadavg 2>/dev/null || echo 0)
[ "${LOAD_X100:-0}" -gt "$SYS_MAX_LOAD_1M" ] && exit 0

# 6. Identify running hardware model & current build
BOARD_NAME=$(cat /tmp/sysinfo/board_name 2>/dev/null || tr '\0' '\n' < /proc/device-tree/compatible 2>/dev/null | head -n 1)
DEV_KEY=""
case "$BOARD_NAME" in
    *6911*) DEV_KEY="jidu6911" ;;
    *6811*) DEV_KEY="jidu6811" ;;
    *6611*) DEV_KEY="jidu6611" ;;
    *6411*) DEV_KEY="jidu6411" ;;
    *6111*) DEV_KEY="jidu6111" ;;
    *6401*) DEV_KEY="jidu6401" ;;
    *6801*) DEV_KEY="jidu6801" ;;
    *6601*) DEV_KEY="jidu6601" ;;
    *6701*) DEV_KEY="jidu6701" ;;
    *6101*) DEV_KEY="jidu6101" ;;
    *6j01*) DEV_KEY="jidu6j01" ;;
    *) DEV_KEY="unknown" ;;
esac
[ "$DEV_KEY" = "unknown" ] && exit 0

CURRENT_BUILD=$(grep '^BUILD=' /etc/maxnet_version 2>/dev/null | cut -d'=' -f2 | tr -d '"' | tr -d "'")
[ -z "$CURRENT_BUILD" ] && CURRENT_BUILD=$(grep -o '#[0-9]*' /etc/banner 2>/dev/null | tr -d '#' | head -n 1)
case "$CURRENT_BUILD" in ''|*[!0-9]*) CURRENT_BUILD=0 ;; esac
[ "$CURRENT_BUILD" -le 0 ] && exit 0

# 7. Fetch HTTPS release manifest cleanly
MANIFEST_URL="https://raw.githubusercontent.com/innovativesahil/maxnet/main/updates/${DEV_KEY}.json"
curl -f -sL --connect-timeout 6 --max-time 12 -o "${UPDATES_CACHE}.tmp.$$" "$MANIFEST_URL" 2>/dev/null || {
    rm -f "${UPDATES_CACHE}.tmp.$$"
    exit 0
}
if ! jq -e 'type == "object" and (.versions | type == "array")' "${UPDATES_CACHE}.tmp.$$" >/dev/null 2>&1; then
    rm -f "${UPDATES_CACHE}.tmp.$$"
    exit 0
fi
mv -f "${UPDATES_CACHE}.tmp.$$" "$UPDATES_CACHE"

# Deterministic device rollout bucket (0..99) from factory br-lan/eth MAC for canary rollouts
DEV_MAC=$(cat /sys/class/net/br-lan/address /sys/class/net/eth0/address 2>/dev/null | head -n 1 | tr -cd '0-9a-fA-F:')
ROLLOUT_BUCKET=0
case "$DEV_MAC" in
    ??:??:??:??:??:??)
        _m5=${DEV_MAC#*:*:*:*:}; _m5=${_m5%:*}
        _m6=${DEV_MAC##*:}
        ROLLOUT_BUCKET=$(( ((0x${_m5:-0} * 31) + 0x${_m6:-0}) % 100 ))
        ;;
esac

# 8. Resolve candidate build cleanly according to channel rules
if [ "$ACTIVE_CHANNEL" = "beta" ]; then
    LATEST_ENTRY=$(jq -c '[.versions[]? | select((.yanked // false) != true and (.disabled // false) != true)] | sort_by(.build) | last // empty' "$UPDATES_CACHE" 2>/dev/null)
else
    LATEST_ENTRY=$(jq -c --argjson bkt "$ROLLOUT_BUCKET" \
        '[.versions[]? | select((.push_update == true or .tested == true) and (.yanked // false) != true and (.disabled // false) != true) | select(((.rollout_pct // 100) | tonumber) > $bkt)] | sort_by(.build) | last // empty' \
        "$UPDATES_CACHE" 2>/dev/null)
fi
[ -n "$LATEST_ENTRY" ] || exit 0

LATEST_BUILD=$(printf '%s' "$LATEST_ENTRY" | jq -r '.build // 0')
LATEST_VER=$(printf '%s' "$LATEST_ENTRY" | jq -r '.version // empty')
BIN_URL=$(printf '%s' "$LATEST_ENTRY" | jq -r '.url // empty')
EXPECTED_SUM=$(printf '%s' "$LATEST_ENTRY" | jq -r '.sha256 // empty')
FILE_SIZE=$(printf '%s' "$LATEST_ENTRY" | jq -r '.size // .size_bytes // 41943040')

case "$LATEST_BUILD" in ''|*[!0-9]*) exit 0 ;; esac
[ "$LATEST_BUILD" -gt "$CURRENT_BUILD" ] || exit 0

# 9. Do not retry a build that already failed SHA-256 or sysupgrade validation in this uptime
if [ -f "$FAILED_BUILD_FILE" ]; then
    FAILED_B=$(cat "$FAILED_BUILD_FILE" 2>/dev/null | tr -dc '0-9')
    [ "$FAILED_B" = "$LATEST_BUILD" ] && exit 0
fi

# 10. Strict pre-flight URL & SHA-256 gates
case "$BIN_URL" in https://*) ;; *) exit 0 ;; esac
[ -n "$EXPECTED_SUM" ] || exit 0

logger -t maxnet_auto_update "Detected [${ACTIVE_CHANNEL}] update v${LATEST_VER} (b${LATEST_BUILD} > b${CURRENT_BUILD}); launching background OTA worker."
OpenWrt_OTA_SOURCE="auto" exec /usr/bin/maxnet_ota_worker.sh "flash" "$BIN_URL" "$EXPECTED_SUM" "$FILE_SIZE" "$LATEST_VER" "$LATEST_BUILD" "2.2.0" "$DEV_KEY"
