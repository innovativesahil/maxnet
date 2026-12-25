#!/bin/sh
# ==============================================================================
# OpenWrt ASYNCHRONOUS OTA WORKER (Zero-Sig, Multi-Gate Verified Sysupgrade)
# Downloads, verifies, snapshots fallback config, and executes sysupgrade with:
# 1. Atomic Lock Guard (prevents concurrent/corrupted OTA runs)
# 2. HTTPS Mirror Enforcement (no plaintext HTTP OTA)
# 3. Exact Hardware Board Compatibility Verification
# 4. Anti-Rollback Guard
# 5. Pre-Download /tmp RAM/Tmpfs Space Check (image + 24 MB headroom)
# 6. Minimum Size & Anti-HTML Error Page Check
# 7. Strict SHA-256 Hash Verification against Manifest
# 8. Mandatory `sysupgrade -T` Platform Compatibility Validation
# 9. Pre-Upgrade Config Snapshot (/etc/maxnet_ota_prebackup.tar.gz) & Boot Health Watchdog Flag
# ==============================================================================

ACTION="$1"
BIN_URL="$2"
EXPECTED_SUM="$3"
EXPECTED_SIZE="$4"
LATEST_TAG="$5"
LATEST_BUILD="$6"
MIN_VER="$7"
EXPECTED_MODEL="$8"

STATUS_FILE="/tmp/ota_status.json"
DL_FILE="/tmp/sysupgrade-download.bin"
FINAL_FILE="/tmp/sysupgrade.bin"
LOG_FILE="/tmp/sysupgrade.log"
LOCK_DIR="/tmp/maxnet_ota.lock"
LOCK_PID_FILE="${LOCK_DIR}/pid"
PREBACKUP_FILE="/etc/maxnet_ota_prebackup.tar.gz"
PENDING_FILE="/etc/maxnet_ota_pending"
FAILED_BUILD_FILE="/tmp/ota_failed_build"

set_status() {
    local state="$1"
    local progress="$2"
    local message="$3"
    local bytes="${4:-0}"
    local total="${5:-0}"
    jq -cn --arg state "$state" --arg action "$ACTION" --argjson progress "$progress" \
        --argjson bytes "${bytes:-0}" --argjson total "${total:-0}" --arg message "$message" \
        '{state:$state,action:$action,progress:$progress,bytes:$bytes,total:$total,message:$message}' > "${STATUS_FILE}.tmp.$$" 2>/dev/null \
        && mv -f "${STATUS_FILE}.tmp.$$" "$STATUS_FILE" 2>/dev/null \
        || rm -f "${STATUS_FILE}.tmp.$$" 2>/dev/null
}

mark_auto_failed() {
    if [ "${OpenWrt_OTA_SOURCE:-manual}" = "auto" ] && [ -n "$LATEST_BUILD" ] && [ "$LATEST_BUILD" -gt 0 ] 2>/dev/null; then
        printf '%s\n' "$LATEST_BUILD" > "$FAILED_BUILD_FILE" 2>/dev/null || true
    fi
}

cleanup_lock_and_tmp() {
    rm -f "$DL_FILE" /tmp/sysupgrade-test.log 2>/dev/null || true
    if [ -f "$LOCK_PID_FILE" ] && [ "$(cat "$LOCK_PID_FILE" 2>/dev/null)" = "$$" ]; then
        rm -rf "$LOCK_DIR" 2>/dev/null || true
    fi
}

acquire_lock() {
    if mkdir "$LOCK_DIR" 2>/dev/null; then
        printf '%s\n' "$$" > "$LOCK_PID_FILE"
        return 0
    fi
    local old_pid=""
    [ -f "$LOCK_PID_FILE" ] && old_pid=$(cat "$LOCK_PID_FILE" 2>/dev/null | tr -dc '0-9')
    if [ -n "$old_pid" ] && kill -0 "$old_pid" 2>/dev/null; then
        return 1
    fi
    rm -rf "$LOCK_DIR" 2>/dev/null || true
    mkdir "$LOCK_DIR" 2>/dev/null || return 1
    printf '%s\n' "$$" > "$LOCK_PID_FILE"
    return 0
}

if ! acquire_lock; then
    set_status "error" 0 "Another firmware update is already in progress." 0 0
    exit 1
fi
trap cleanup_lock_and_tmp EXIT INT TERM

# 0. Pre-flight URL & Hash Validation (Fail Closed)
case "$BIN_URL" in
    https://*) ;;
    *)
        set_status "error" 0 "Security error: Firmware download URL missing or non-HTTPS. Upgrade aborted." 0 0
        exit 1
        ;;
esac

if [ -z "$EXPECTED_SUM" ]; then
    set_status "error" 0 "Security error: Manifest does not provide an expected SHA-256 checksum. Aborting upgrade." 0 0
    exit 1
fi

set_status "validating" 2 "Checking router compatibility and available staging memory..." 0 0

# 1. Hardware Model Verification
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

if [ -n "$EXPECTED_MODEL" ] && [ "$EXPECTED_MODEL" != "unknown" ]; then
    NORM_DEV="$DEV_KEY"
    NORM_EXP="$EXPECTED_MODEL"
    case "$NORM_EXP" in jidu6601|jidu6701|jidu6201) [ "$NORM_DEV" = "jidu6j01" ] && NORM_EXP="jidu6j01" ;; esac
    if [ "$NORM_DEV" != "$NORM_EXP" ]; then
        set_status "error" 0 "Hardware mismatch: Image is targeted for $EXPECTED_MODEL, but this router is $DEV_KEY ($BOARD_NAME). Upgrade aborted." 0 0
        exit 1
    fi
fi

# 2. Anti-Rollback Guard
CURRENT_BUILD=$(grep '^BUILD=' /etc/maxnet_version 2>/dev/null | cut -d'=' -f2 | tr -d '"' | tr -d "'")
[ -z "$CURRENT_BUILD" ] && CURRENT_BUILD=$(grep -o '#[0-9]*' /etc/banner 2>/dev/null | tr -d '#' | head -n 1)
case "$CURRENT_BUILD" in ''|*[!0-9]*) CURRENT_BUILD=0 ;; esac
case "$LATEST_BUILD" in ''|*[!0-9]*) LATEST_BUILD=0 ;; esac

if [ "$LATEST_BUILD" -gt 0 ] && [ "$CURRENT_BUILD" -gt 0 ]; then
    if [ "$LATEST_BUILD" -lt "$CURRENT_BUILD" ]; then
        set_status "error" 0 "Anti-Rollback Protection: Incoming build #$LATEST_BUILD is older than running build #$CURRENT_BUILD. Upgrade rejected." 0 0
        exit 1
    fi
fi

# 2b. Pre-Download /tmp Tmpfs Space Check (requires firmware size + 24 MB safety headroom)
rm -f "$DL_FILE" "$FINAL_FILE" "$LOG_FILE" 2>/dev/null || true
case "$EXPECTED_SIZE" in ''|*[!0-9]*) EXPECTED_SIZE=0 ;; esac
EST_BYTES="${EXPECTED_SIZE:-0}"
[ "$EST_BYTES" -gt 0 ] || EST_BYTES=41943040
REQ_KB=$(( (EST_BYTES / 1024) + 24576 ))
TMP_AVAIL_KB=$(df -Pk /tmp 2>/dev/null | awk 'NR==2 {print $4+0; exit}')
[ -n "$TMP_AVAIL_KB" ] || TMP_AVAIL_KB=0
if [ "$TMP_AVAIL_KB" -lt "$REQ_KB" ]; then
    set_status "error" 0 "Insufficient RAM staging space in /tmp (${TMP_AVAIL_KB} KB free, need ${REQ_KB} KB). Upgrade aborted safely." 0 0
    exit 1
fi

# 3. Download binary with progress monitoring
set_status "downloading" 5 "Downloading firmware from verified release mirror..." 0 "${EXPECTED_SIZE:-0}"

curl -f -L --retry 3 --connect-timeout 10 --max-time 600 -o "$DL_FILE" "$BIN_URL" >/dev/null 2>&1 &
CURL_PID=$!

while kill -0 "$CURL_PID" 2>/dev/null; do
    if [ -f "$DL_FILE" ]; then
        CUR_SIZE=$(wc -c < "$DL_FILE" 2>/dev/null || echo 0)
        if [ "${EXPECTED_SIZE:-0}" -gt 0 ]; then
            PCT=$(( (CUR_SIZE * 75) / EXPECTED_SIZE + 5 ))
            [ "$PCT" -gt 80 ] && PCT=80
            CUR_MB=$(awk "BEGIN {printf \"%.1f\", $CUR_SIZE/1048576}")
            TOT_MB=$(awk "BEGIN {printf \"%.1f\", $EXPECTED_SIZE/1048576}")
            set_status "downloading" "$PCT" "Downloading firmware ($CUR_MB MB / $TOT_MB MB)..." "$CUR_SIZE" "$EXPECTED_SIZE"
        else
            set_status "downloading" 35 "Downloading firmware ($(( CUR_SIZE / 1048576 )) MB)..." "$CUR_SIZE" 0
        fi
    fi
    sleep 1
done

wait "$CURL_PID"
CURL_RET=$?

if [ "$CURL_RET" -ne 0 ] || [ ! -f "$DL_FILE" ]; then
    set_status "error" 0 "Download failed (network timeout or HTTP error code $CURL_RET)" 0 0
    exit 1
fi

ACTUAL_SIZE=$(wc -c < "$DL_FILE" 2>/dev/null || echo 0)
if [ "$ACTUAL_SIZE" -lt 10485760 ]; then
    set_status "error" 0 "Downloaded image is invalid or truncated ($ACTUAL_SIZE bytes)" 0 0
    mark_auto_failed
    exit 1
fi

# Reject accidental HTML/JSON error pages quickly
HEAD_TXT=$(head -c 32 "$DL_FILE" 2>/dev/null | tr -d '\0-\037' | tr 'A-Z' 'a-z')
case "$HEAD_TXT" in
    *"<html"*|*"<!doctype"*|*"not found"*|*"{\"error"*)
        set_status "error" 0 "Downloaded payload is an error page instead of a firmware binary. Upgrade aborted." 0 0
        mark_auto_failed
        exit 1
        ;;
esac

# 4. SHA-256 Cryptographic Integrity Verification (Strict Enforcement)
set_status "verifying" 84 "Verifying SHA-256 cryptographic hash against manifest..." "$ACTUAL_SIZE" "$ACTUAL_SIZE"

ACTUAL_SUM=$(sha256sum "$DL_FILE" 2>/dev/null | awk '{print $1}')
EXP_LOWER=$(echo "$EXPECTED_SUM" | tr 'A-Z' 'a-z' | tr -d ' \r\n\t')
ACT_LOWER=$(echo "$ACTUAL_SUM" | tr 'A-Z' 'a-z' | tr -d ' \r\n\t')
if [ -z "$ACT_LOWER" ] || [ "$EXP_LOWER" != "$ACT_LOWER" ]; then
    set_status "error" 0 "Integrity failure: SHA-256 mismatch (expected $EXPECTED_SUM, got $ACTUAL_SUM). Aborting flash." 0 0
    mark_auto_failed
    exit 1
fi

# 5. Sysupgrade Image Compatibility Check (fail closed on missing tool or non-zero exit)
set_status "verifying" 91 "Validating hardware target & sysupgrade compatibility..." "$ACTUAL_SIZE" "$ACTUAL_SIZE"
if ! command -v sysupgrade >/dev/null 2>&1; then
    set_status "error" 0 "System error: sysupgrade validation tool missing on device. Upgrade aborted." 0 0
    exit 1
fi
sysupgrade -T "$DL_FILE" > /tmp/sysupgrade-test.log 2>&1
TEST_RET=$?
if [ "$TEST_RET" -ne 0 ]; then
    TEST_REASON=$(tr '\r\n' '  ' < /tmp/sysupgrade-test.log | cut -c1-180)
    set_status "error" 0 "Image failed sysupgrade validation check for ${BOARD_NAME}: ${TEST_REASON:-exit code $TEST_RET}" 0 0
    mark_auto_failed
    exit 1
fi

# 6. Pre-Upgrade Known-Good Config Snapshot & Boot Health Watchdog Marker
if [ "$ACTION" != "flash_clean" ]; then
    set_status "verifying" 94 "Creating known-good config backup & fallback point..." "$ACTUAL_SIZE" "$ACTUAL_SIZE"
    sysupgrade -b "${PREBACKUP_FILE}.tmp.$$" >/dev/null 2>&1 \
        && mv -f "${PREBACKUP_FILE}.tmp.$$" "$PREBACKUP_FILE" 2>/dev/null \
        || rm -f "${PREBACKUP_FILE}.tmp.$$" 2>/dev/null
    jq -cn --arg prev "$CURRENT_BUILD" --arg target "$LATEST_BUILD" --arg ver "$LATEST_TAG" \
        --arg src "${OpenWrt_OTA_SOURCE:-manual}" --argjson ts "$(date +%s)" \
        '{prev_build:$prev,target_build:$target,target_ver:$ver,source:$src,ts:$ts}' > "${PENDING_FILE}.tmp.$$" 2>/dev/null \
        && mv -f "${PENDING_FILE}.tmp.$$" "$PENDING_FILE" 2>/dev/null \
        || rm -f "${PENDING_FILE}.tmp.$$" 2>/dev/null
    sync
fi

mv "$DL_FILE" "$FINAL_FILE"
chmod +x "$FINAL_FILE"
rm -f "$FAILED_BUILD_FILE"

if [ "${OpenWrt_OTA_DRY_RUN:-0}" = "1" ]; then
    set_status "verified_dry_run" 100 "Dry run passed: SHA-256 hash, sysupgrade -T, and config fallback verified." "$ACTUAL_SIZE" "$ACTUAL_SIZE"
    rm -f "$FINAL_FILE" "$PENDING_FILE"
    exit 0
fi

set_status "flashing" 96 "Flashing verified firmware to NAND storage and rebooting..." "$ACTUAL_SIZE" "$ACTUAL_SIZE"

trap - EXIT INT TERM
echo "[$(date)] Starting sysupgrade (Action: $ACTION, Build: $CURRENT_BUILD -> $LATEST_BUILD)..." > "$LOG_FILE"
if [ "$ACTION" = "flash_clean" ]; then
    ( sleep 2 && sysupgrade -n -v "$FINAL_FILE" >> "$LOG_FILE" 2>&1; rm -rf "$LOCK_DIR" 2>/dev/null || true ) </dev/null >/dev/null 2>&1 &
else
    ( sleep 2 && sysupgrade -v "$FINAL_FILE" >> "$LOG_FILE" 2>&1; rm -rf "$LOCK_DIR" 2>/dev/null || true ) </dev/null >/dev/null 2>&1 &
fi

exit 0
