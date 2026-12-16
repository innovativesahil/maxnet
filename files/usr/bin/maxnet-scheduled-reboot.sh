#!/bin/sh
# Daily reboot scheduler; only acts on explicit persistent UCI enablement.
CFG_CACHE="/tmp/.maxnet_reboot_cfg.cache"
ENABLED=""
REBOOT_TIME=""

refresh_reboot_cfg() {
    if [ ! -f "$CFG_CACHE" ] || [ /etc/config/system -nt "$CFG_CACHE" ]; then
        ENABLED=$(uci -q get system.maxnet_settings.auto_reboot_enabled 2>/dev/null || echo 0)
        REBOOT_TIME=$(uci -q get system.maxnet_settings.auto_reboot_time 2>/dev/null || echo "")
        printf '%s\t%s\n' "$ENABLED" "$REBOOT_TIME" > "$CFG_CACHE.tmp" 2>/dev/null && mv -f "$CFG_CACHE.tmp" "$CFG_CACHE" 2>/dev/null || true
    elif IFS='	' read -r ENABLED REBOOT_TIME < "$CFG_CACHE" 2>/dev/null; then
        :
    else
        ENABLED=0
        REBOOT_TIME=""
    fi
}

run_scheduled_reboot_check() {
    refresh_reboot_cfg
    [ "$ENABLED" = "1" ] || return 0
    case "$REBOOT_TIME" in
        [01][0-9]:[0-5][0-9]|2[0-3]:[0-5][0-9]) ;;
        *) return 0 ;;
    esac

    NOW=$(date '+%H:%M' 2>/dev/null)
    [ "$NOW" = "$REBOOT_TIME" ] || return 0
    TODAY=$(date '+%Y-%m-%d' 2>/dev/null)
    MARKER=/etc/maxnet_auto_reboot_last_date
    LAST=""
    [ -r "$MARKER" ] && IFS= read -r LAST < "$MARKER" 2>/dev/null || true
    if [ "$LAST" != "$TODAY" ]; then
        printf '%s\n' "$TODAY" > "$MARKER" || return 1
        logger -t maxnet-scheduled-reboot "Executing configured daily reboot at $REBOOT_TIME"
        sync
        /sbin/reboot
    fi
}

if [ "${1:-}" = --check ]; then
    rm -f "$CFG_CACHE"
    run_scheduled_reboot_check
    exit $?
fi

while :; do
    run_scheduled_reboot_check
    sleep 30
done
