#!/bin/sh
# OpenWrt OS LED Internet Monitor
# Red: Boot/Error | Blue Blink: Awaiting Uplink | Green: Internet Online

CONF_FILE="/etc/maxnet_hardware.json"

find_led_path() {
    local color="$1"
    for p in /sys/class/leds/${color}:status /sys/class/leds/*${color}* /sys/class/leds/led-${color}; do
        if [ -d "$p" ]; then
            echo "$p"
            return 0
        fi
    done
    return 1
}

LED_GREEN=$(find_led_path "green")
LED_BLUE=$(find_led_path "blue")
LED_RED=$(find_led_path "red")

set_led_mode() {
    local p="$1"
    local mode="$2"
    [ -z "$p" ] || [ ! -d "$p" ] && return

    case "$mode" in
    "default-on" | on | solid)
      echo default-on > "$p/trigger" 2>/dev/null || { echo none > "$p/trigger" 2>/dev/null; echo 1 > "$p/brightness" 2>/dev/null; }
      ;;
    off | none)
      echo none > "$p/trigger" 2>/dev/null
      echo 0 > "$p/brightness" 2>/dev/null
      ;;
    blink | timer)
      echo timer > "$p/trigger" 2>/dev/null
      echo 500 > "$p/delay_on" 2>/dev/null
      echo 500 > "$p/delay_off" 2>/dev/null
      ;;
    heartbeat)
      echo heartbeat > "$p/trigger" 2>/dev/null
      ;;
    *)
      echo "$mode" > "$p/trigger" 2>/dev/null || true
      ;;
  esac
}

led_state_online() {
    set_led_mode "$LED_RED" off
    set_led_mode "$LED_BLUE" off
    set_led_mode "$LED_GREEN" on
}

led_state_waiting() {
    set_led_mode "$LED_RED" off
    set_led_mode "$LED_GREEN" off
    set_led_mode "$LED_BLUE" blink
}

led_state_error() {
    set_led_mode "$LED_GREEN" off
    set_led_mode "$LED_BLUE" off
    set_led_mode "$LED_RED" on
}

apply_manual_leds() {
    [ ! -f "$CONF_FILE" ] && return
    R_TRIG=$(jq -r '.led_manual.red // "none"' "$CONF_FILE" 2>/dev/null)
    G_TRIG=$(jq -r '.led_manual.green // "none"' "$CONF_FILE" 2>/dev/null)
    B_TRIG=$(jq -r '.led_manual.blue // "none"' "$CONF_FILE" 2>/dev/null)

    set_led_mode "$LED_RED" "$R_TRIG"
    set_led_mode "$LED_GREEN" "$G_TRIG"
    set_led_mode "$LED_BLUE" "$B_TRIG"
}

get_default_dev() {
    local dev
    dev=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev") {print $(i+1); exit}}')
    [ -n "$dev" ] || dev=$(ip -6 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev") {print $(i+1); exit}}')
    printf '%s' "$dev"
}

LAST_DEV=""
LAST_BYTES=0

check_active_traffic_flow() {
    local dev gw rx tx total delta
    dev=$(get_default_dev)
    [ -n "$dev" ] && [ -r "/sys/class/net/$dev/statistics/rx_bytes" ] || return 1
    rx=$(cat "/sys/class/net/$dev/statistics/rx_bytes" 2>/dev/null || echo 0)
    tx=$(cat "/sys/class/net/$dev/statistics/tx_bytes" 2>/dev/null || echo 0)
    case "$rx" in ''|*[!0-9]*) rx=0 ;; esac
    case "$tx" in ''|*[!0-9]*) tx=0 ;; esac
    total=$((rx + tx))
    delta=0
    if [ "$dev" = "$LAST_DEV" ] && [ "$total" -gt "$LAST_BYTES" ]; then
        delta=$((total - LAST_BYTES))
    fi
    LAST_DEV="$dev"
    LAST_BYTES="$total"
    # Active throughput (>= 32 KB moved in 5s) proves link is carrying real internet traffic despite speedtest ping bufferbloat
    [ "$delta" -ge 32768 ] || return 1
    gw=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="via"){print $(i+1); exit}}')
    [ -n "$gw" ] && ping -c 1 -W 1 -q "$gw" >/dev/null 2>&1 && return 0
    return 1
}

check_connectivity() {
    # 1. Check if default IPv4 or IPv6 gateway exists
    if ! ip -4 route show default 2>/dev/null | grep -q default && ! ip -6 route show default 2>/dev/null | grep -q default; then
        return 1
    fi

    # 2. Multilink daemon status if active
    if [ -f "/tmp/multilink_status.json" ]; then
        if grep -q '"active_count": [1-9]' "/tmp/multilink_status.json" 2>/dev/null; then
            return 0
        fi
    fi

    # 3. Probe IPv4 & IPv6 DNS endpoints (2s timeout survives mild speedtest bufferbloat)
    if ping -c 1 -W 2 -q 1.1.1.1 >/dev/null 2>&1 || \
       ping -c 1 -W 2 -q 8.8.8.8 >/dev/null 2>&1 || \
       ping6 -c 1 -W 2 -q 2606:4700:4700::1111 >/dev/null 2>&1 || \
       ping6 -c 1 -W 2 -q 2001:4860:4860::8888 >/dev/null 2>&1; then
        return 0
    fi

    # 4. If heavy speed test is actively passing traffic while ICMP is queued, remain Online
    check_active_traffic_flow && return 0

    return 1
}

# Initial State: Blue Blinking (Awaiting Internet)
led_state_waiting

FAIL_COUNT=0
WAIT_COUNT=0
WAS_ONLINE=0
WAS_QUIET=0
WAIT_DEBOUNCE=3
MAX_FAIL=5

CONF_STAMP=""
LED_AUTO="true"
LED_PROFILE="auto"
CACHED_Q_EN="false"
CACHED_Q_START="23:00"
CACHED_Q_END="06:00"

refresh_led_conf_cache() {
    local stamp parsed old_ifs
    if [ ! -f "$CONF_FILE" ]; then
        CONF_STAMP=""
        LED_AUTO="true"; LED_PROFILE="auto"
        CACHED_Q_EN="false"; CACHED_Q_START="23:00"; CACHED_Q_END="06:00"
        return 0
    fi
    stamp=$(ls -l "$CONF_FILE" 2>/dev/null || true)
    [ "$stamp" = "$CONF_STAMP" ] && return 0
    parsed=$(jq -r '[
        (if has("led_auto") then (.led_auto | tostring) else "true" end),
        (.led_profile // "auto"),
        (.led_quiet.enabled // false | tostring),
        (.led_quiet.start // "23:00"),
        (.led_quiet.end // "06:00")
    ] | @tsv' "$CONF_FILE" 2>/dev/null || true)
    if [ -n "$parsed" ]; then
        CONF_STAMP="$stamp"
        old_ifs="$IFS"
        IFS='	'
        set -- $parsed
        IFS="$old_ifs"
        LED_AUTO="${1:-true}"
        LED_PROFILE="${2:-auto}"
        CACHED_Q_EN="${3:-false}"
        CACHED_Q_START="${4:-23:00}"
        CACHED_Q_END="${5:-06:00}"
    fi
}

is_quiet_hours_active() {
    local q_en q_start q_end sh sm eh em cur_m start_m end_m
    q_en="$CACHED_Q_EN"
    [ "$q_en" = "true" ] || return 1
    q_start="$CACHED_Q_START"
    q_end="$CACHED_Q_END"
    case "$q_start" in [0-1][0-9]:[0-5][0-9]|2[0-3]:[0-5][0-9]) ;; *) return 1 ;; esac
    case "$q_end" in [0-1][0-9]:[0-5][0-9]|2[0-3]:[0-5][0-9]) ;; *) return 1 ;; esac
    sh="${q_start%:*}"; sm="${q_start#*:}"
    eh="${q_end%:*}"; em="${q_end#*:}"
    # Strip leading zeros safely for BusyBox ash (10#$x is a bashism and 08/09 fail octal)
    sh="${sh#0}"; sm="${sm#0}"; eh="${eh#0}"; em="${em#0}"
    start_m=$((sh * 60 + sm))
    end_m=$((eh * 60 + em))
    cur_m=$(date '+%H %M' 2>/dev/null | awk '{print ($1+0)*60 + ($2+0)}')
    [ -n "$cur_m" ] || return 1
    [ "$start_m" -eq "$end_m" ] && return 1
    if [ "$start_m" -lt "$end_m" ]; then
        [ "$cur_m" -ge "$start_m" ] && [ "$cur_m" -lt "$end_m" ] && return 0
    else
        { [ "$cur_m" -ge "$start_m" ] || [ "$cur_m" -lt "$end_m" ]; } && return 0
    fi
    return 1
}

apply_profile_leds() {
    local prof="$1" tval dev_net
    case "$prof" in
        stealth)
            set_led_mode "$LED_RED" off
            set_led_mode "$LED_GREEN" off
            set_led_mode "$LED_BLUE" off
            ;;
        heartbeat)
            set_led_mode "$LED_RED" off
            set_led_mode "$LED_BLUE" off
            set_led_mode "$LED_GREEN" heartbeat
            ;;
        traffic)
            set_led_mode "$LED_RED" off
            set_led_mode "$LED_BLUE" off
            if [ -n "$LED_GREEN" ] && [ -d "$LED_GREEN" ]; then
                dev_net=$(get_default_dev)
                [ -n "$dev_net" ] || dev_net="wan"
                echo netdev > "$LED_GREEN/trigger" 2>/dev/null || true
                echo "$dev_net" > "$LED_GREEN/device_name" 2>/dev/null || true
                echo 1 > "$LED_GREEN/rx" 2>/dev/null || true
                echo 1 > "$LED_GREEN/tx" 2>/dev/null || true
            fi
            ;;
        thermal)
            tval=$(cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null || echo 45000)
            case "$tval" in ''|*[!0-9]*) tval=45000 ;; esac
            set_led_mode "$LED_BLUE" off
            if [ "$tval" -gt 75000 ]; then
                set_led_mode "$LED_GREEN" off
                if [ -n "$LED_RED" ] && [ -d "$LED_RED" ]; then
                    echo timer > "$LED_RED/trigger" 2>/dev/null || true
                    echo 250 > "$LED_RED/delay_on" 2>/dev/null || true
                    echo 250 > "$LED_RED/delay_off" 2>/dev/null || true
                fi
            else
                set_led_mode "$LED_RED" off
                set_led_mode "$LED_GREEN" default-on
            fi
            ;;
        *)
            apply_manual_leds
            ;;
    esac
}

while true; do
    [ -z "$LED_GREEN" ] && LED_GREEN=$(find_led_path "green")
    [ -z "$LED_BLUE" ] && LED_BLUE=$(find_led_path "blue")
    [ -z "$LED_RED" ] && LED_RED=$(find_led_path "red")

    refresh_led_conf_cache

    if [ -d "/tmp/opmode_gesture.lock" ]; then
        sleep 2
        continue
    fi

    if is_quiet_hours_active; then
        WAS_QUIET=1
        set_led_mode "$LED_RED" off
        set_led_mode "$LED_GREEN" off
        set_led_mode "$LED_BLUE" off
        sleep 10
        continue
    fi
    if [ "$WAS_QUIET" -eq 1 ]; then
        WAS_QUIET=0
        WAS_ONLINE=0
        FAIL_COUNT=0
        WAIT_COUNT=0
    fi

    if [ "$LED_PROFILE" != "auto" ] || [ "$LED_AUTO" = "false" ]; then
        apply_profile_leds "$LED_PROFILE"
    else
        if check_connectivity; then
            FAIL_COUNT=0
            WAIT_COUNT=0
            WAS_ONLINE=1
            led_state_online
        else
            OP_MODE=$(uci -q get maxnet_mesh.local.mode || echo "router")
            LAN_GW=$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="via"){print $(i+1); exit}}')
            if { [ "$OP_MODE" = "mesh_node" ] || [ "$OP_MODE" = "ap" ] || [ "$OP_MODE" = "bridge" ] || [ "$OP_MODE" = "repeater" ]; } && [ -n "$LAN_GW" ] && ping -c 1 -W 2 -q "$LAN_GW" >/dev/null 2>&1; then
                # Require consecutive misses before leaving Green LED so speedtest bufferbloat never flickers Blue
                FAIL_COUNT=0
                WAIT_COUNT=$((WAIT_COUNT + 1))
                if [ "$WAS_ONLINE" -eq 0 ] || [ "$WAIT_COUNT" -ge "$WAIT_DEBOUNCE" ]; then
                    WAS_ONLINE=0
                    led_state_waiting
                fi
            else
                WAIT_COUNT=$((WAIT_COUNT + 1))
                FAIL_COUNT=$((FAIL_COUNT + 1))
                if [ "$FAIL_COUNT" -ge "$MAX_FAIL" ]; then
                    WAS_ONLINE=0
                    led_state_error
                elif [ "$WAS_ONLINE" -eq 0 ] || [ "$WAIT_COUNT" -ge "$WAIT_DEBOUNCE" ]; then
                    WAS_ONLINE=0
                    led_state_waiting
                fi
            fi
        fi
    fi

    sleep 5
done
