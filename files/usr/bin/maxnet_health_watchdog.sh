#!/bin/sh
# ==============================================================================
# OpenWrt OS 2-HOUR 5-MINUTE RECURRING HEALTH & KERNEL LOG WATCHDOG DAEMON
# Engineered & Developed by Mahendra Mali - Max (c) 2026
# ==============================================================================

AUDIT_LOG="/var/log/maxnet_health_audit.log"
WEBHOOK_URL="http://127.0.0.1:8080/cgi-bin/webhooks"
CONF_FILE="/etc/maxnet_webhooks.json"
PIDFILE="/var/run/maxnet_health_watchdog.pid"

# Single Instance Protection
if [ -f "$PIDFILE" ]; then
    OLD_PID=$(cat "$PIDFILE" 2>/dev/null)
    if [ -n "$OLD_PID" ] && [ -d "/proc/$OLD_PID" ] && [ "$OLD_PID" != "$$" ]; then
        exit 0
    fi
fi
echo "$$" > "$PIDFILE"
trap 'rm -f "$PIDFILE"; exit' INT TERM EXIT

mkdir -p /var/log

dispatch_alert() {
    title="$1"
    msg="$2"
    level="$3"
    ev_type="$4"

    [ ! -f "$CONF_FILE" ] && return
    m_en=$(jq -r '.master_enabled // false' "$CONF_FILE" 2>/dev/null)
    [ "$m_en" != "true" ] && return

    [ -r /www/cgi-bin/lib/auth_check.sh ] && . /www/cgi-bin/lib/auth_check.sh 2>/dev/null || true
    ikey=""
    type get_internal_webhook_key >/dev/null 2>&1 && ikey=$(get_internal_webhook_key)

    payload=$(jq -c -n --arg t "$title" --arg m "$msg" --arg l "$level" --arg et "$ev_type" \
        '{action:"dispatch", title:$t, message:$m, level:$l, event_type:$et}')
    
    ( curl -s -m 6 -X POST "$WEBHOOK_URL" \
        -H "Content-Type: application/json" \
        -H "Authorization: Internal ${ikey}" \
        -d "$payload" </dev/null >/dev/null 2>&1 ) &
}

CYCLE=0

rotate_audit_log() {
    [ -f "$AUDIT_LOG" ] || return 0
    local sz
    sz=$(wc -c < "$AUDIT_LOG" 2>/dev/null || echo 0)
    if [ "${sz:-0}" -gt 65536 ] 2>/dev/null; then
        tail -n 120 "$AUDIT_LOG" > "${AUDIT_LOG}.tmp" 2>/dev/null && mv -f "${AUDIT_LOG}.tmp" "$AUDIT_LOG" || true
        rm -f "${AUDIT_LOG}.tmp"
    fi
}

log_msg() {
    rotate_audit_log
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1" >> "$AUDIT_LOG"
}

log_msg "=== OpenWrt CONTINUOUS HEALTH & KERNEL WATCHDOG STARTED (5-Min Intervals) ==="

while true; do
    CYCLE=$((CYCLE + 1))
    TS=$(date '+%Y-%m-%d %H:%M:%S')

    # 1. CPU Utilization & Load Average
    LOAD=$(cat /proc/loadavg | awk '{print $1", "$2", "$3}')
    
    # Calculate CPU % from /proc/stat
    read -r cpu u n s i io irq sirq st _ < /proc/stat
    prev_idle=$i
    prev_total=$((u + n + s + i + io + irq + sirq + st))
    sleep 1
    read -r cpu u n s i io irq sirq st _ < /proc/stat
    curr_idle=$i
    curr_total=$((u + n + s + i + io + irq + sirq + st))
    diff_idle=$((curr_idle - prev_idle))
    diff_total=$((curr_total - prev_total))
    if [ "$diff_total" -gt 0 ]; then
        CPU_USAGE=$((100 * (diff_total - diff_idle) / diff_total))
    else
        CPU_USAGE=0
    fi

    # 2. Memory Utilization
    MEM_TOTAL=$(awk '/MemTotal/ {print $2}' /proc/meminfo)
    MEM_FREE=$(awk '/MemFree/ {print $2}' /proc/meminfo)
    MEM_AVAIL=$(awk '/MemAvailable/ {print $2}' /proc/meminfo 2>/dev/null || echo "$MEM_FREE")
    MEM_USED=$(( (MEM_TOTAL - MEM_AVAIL) * 100 / MEM_TOTAL ))

    # 3. Kernel Log Audit (dmesg)
    DMESG_ERRS=$(dmesg | tail -n 100 | grep -iE 'kernel panic|fatal|oom-killer|segmentation fault|out of memory' | tail -n 5)
    DMESG_WARNS=$(dmesg | tail -n 50 | grep -iE 'warn|error|fail' | grep -v -iE 'loop|link' | tail -n 3)

    # 4. System Log Audit (logread)
    LOGREAD_ERRS=$(logread | tail -n 100 | grep -iE 'syntax error|crash|terminated abnormally|bad substitution' | tail -n 5)

    # 5. Core Services Health Check & Auto-Healing
    PROC_UHTTPD=$(pgrep uhttpd >/dev/null && echo "OK" || echo "DOWN")
    PROC_WSD=$(pgrep -x maxnet_wsd >/dev/null && echo "OK" || echo "DOWN")
    PROC_MONITOR=$(pgrep -f maxnet_alert_monitor.sh >/dev/null && echo "OK" || echo "DOWN")
    PROC_DNSMASQ=$(pgrep dnsmasq >/dev/null && echo "OK" || echo "DOWN")

    # Protect essential resident control-plane services including maxnet_wsd, uhttpd, dropbear, and relayd
    for p in procd ubusd netifd dnsmasq hostapd wpa_supplicant odhcpd uhttpd maxnet_wsd dropbear relayd; do
        for pid in $(pidof "$p" 2>/dev/null); do
            echo -1000 > "/proc/$pid/oom_score_adj" 2>/dev/null || true
        done
    done
    for p in tailscaled smbd dufs; do
        for pid in $(pidof "$p" 2>/dev/null); do
            echo 50 > "/proc/$pid/oom_score_adj" 2>/dev/null || true
        done
    done

    # Self-healing if any daemon was killed
    if [ "$PROC_UHTTPD" = "DOWN" ]; then
        /etc/init.d/uhttpd restart >/dev/null 2>&1
    fi
    if [ "$PROC_WSD" = "DOWN" ] && [ -x /etc/init.d/maxnet_wsd ]; then
        /etc/init.d/maxnet_wsd restart >/dev/null 2>&1 || true
    fi
    if [ "$PROC_DNSMASQ" = "DOWN" ]; then
        /etc/init.d/dnsmasq restart >/dev/null 2>&1
    fi
    if [ "$(uci -q get maxnet_mesh.local.mode 2>/dev/null)" = "repeater" ] && [ -x /etc/init.d/relayd ]; then
        WWAN_LIVE=$(ubus -t 2 call network.interface.wwan status 2>/dev/null | jq -r '.up // false' 2>/dev/null)
        if [ "$WWAN_LIVE" = "true" ]; then
            . /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
            if type relayd_sockets_healthy >/dev/null 2>&1; then
                relayd_sockets_healthy "" "" || ACTION=ifup INTERFACE=wwan /bin/sh /etc/hotplug.d/iface/40-maxnet-wwan >/dev/null 2>&1 || true
            elif ! pgrep -x relayd >/dev/null 2>&1; then
                /etc/init.d/relayd start >/dev/null 2>&1 || true
            fi
        fi
        STA_DEV=$(ubus -t 2 call network.interface.wwan6 status 2>/dev/null | jq -r '.l3_device // .device // empty' 2>/dev/null)
        if [ -n "$STA_DEV" ] && [ -d "/sys/class/net/$STA_DEV" ]; then
            HAS_STALE_V6=$(ip -6 addr show dev "$STA_DEV" scope global 2>/dev/null | awk '
                /inet6 [23][0-9a-fA-F:]+/ { got=1; next }
                got && /valid_lft/ {
                    if ($0 !~ /preferred_lft 0sec/) {
                        vl=0; for(i=1;i<=NF;i++) if($i=="valid_lft") { v=$(i+1); gsub(/[^0-9]/,"",v); vl=(v==""?999999:v+0) }
                        if (best == 0 || vl > best) best = vl
                        if (minv == 0 || vl < minv) minv = vl
                    }
                    got=0
                }
                END { print (best > 0 && minv > 0 && best - minv >= 60) ? 1 : 0 }')
            if [ "${HAS_STALE_V6:-0}" = "1" ]; then
                logger -t maxnet_watchdog "Stale upstream IPv6 prefix detected on $STA_DEV; refreshing wwan6"
                ifup wwan6 >/dev/null 2>&1 || true
            fi
        fi
    fi

    # 6. Physical Port Carriers
    CARRIER_LAN=""
    for p in /sys/class/net/lan*; do
        [ -d "$p" ] || continue
        pname=$(basename "$p")
        cstate=$(cat "$p/carrier" 2>/dev/null || echo 0)
        CARRIER_LAN="$CARRIER_LAN $pname:$cstate"
    done

    # Write audit block (bounded in RAM tmpfs)
    rotate_audit_log
    cat << EOF >> "$AUDIT_LOG"
--------------------------------------------------------------------------------
[CYCLE $CYCLE] - $TS
CPU Usage: ${CPU_USAGE}% | Load: $LOAD | RAM Used: ${MEM_USED}% (${MEM_AVAIL}kB free)
Core Daemons: uhttpd=$PROC_UHTTPD, wsd=$PROC_WSD, alert_monitor=$PROC_MONITOR, dnsmasq=$PROC_DNSMASQ
LAN Carriers: $CARRIER_LAN
Kernel Errors: ${DMESG_ERRS:-None detected}
Kernel Warnings: ${DMESG_WARNS:-None detected}
System Log Errors: ${LOGREAD_ERRS:-None detected}
--------------------------------------------------------------------------------
EOF

    # Anomaly Detection & Webhook Triggers
    if [ "$CPU_USAGE" -gt 45 ]; then
        dispatch_alert "CPU Spike Detected (${CPU_USAGE}%)" "OpenWrt CPU spike at ${CPU_USAGE}%. Load: ${LOAD}. System under high load." "warning" "cpu_spike"
    fi

    if [ -n "$DMESG_ERRS" ]; then
        dispatch_alert "Kernel Anomaly Detected" "Kernel log report: ${DMESG_ERRS}" "danger" "system_error"
    fi

    if [ "$PROC_UHTTPD" = "DOWN" ] || [ "$PROC_WSD" = "DOWN" ] || [ "$PROC_MONITOR" = "DOWN" ]; then
        dispatch_alert "Core Daemon Down" "Service failure detected: uhttpd=$PROC_UHTTPD, wsd=$PROC_WSD, monitor=$PROC_MONITOR" "danger" "system_error"
    fi

    # Wait 300s (5 minutes) for next cycle, minus the 1s sleep in CPU calculation
    sleep 299
done
