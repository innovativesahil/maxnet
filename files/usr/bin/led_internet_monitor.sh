#!/bin/sh
# MAXNET OS LED Internet Monitor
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
        on|solid)
            echo none > "$p/trigger" 2>/dev/null
            echo 1 > "$p/brightness" 2>/dev/null
            ;;
        off|none)
            echo none > "$p/trigger" 2>/dev/null
            echo 0 > "$p/brightness" 2>/dev/null
            ;;
        blink|timer)
            echo timer > "$p/trigger" 2>/dev/null
            echo 500 > "$p/delay_on" 2>/dev/null
            echo 500 > "$p/delay_off" 2>/dev/null
            ;;
        heartbeat)
            echo heartbeat > "$p/trigger" 2>/dev/null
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
    total=$((rx + tx))
    delta=0
    if [ "$dev" = "$LAST_DEV" ] && [ "$total" -gt "$LAST_BYTES" ]; then
        delta=$((total - LAST_BYTES))
    fi
    LAST_DEV="$dev"
    LAST_BYTES="$total"
    # Active throughput (>= 32 KB moved in 5s) proves link is carrying real internet traffic despite speedtest ping bufferbloat
    [ "$delta" -ge 32768 ] || return 1
    gw=$(ip -4 route show default 2>/dev/null | awk '{print $3; exit}')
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
WAIT_DEBOUNCE=3
MAX_FAIL=5

while true; do
    [ -z "$LED_GREEN" ] && LED_GREEN=$(find_led_path "green")
    [ -z "$LED_BLUE" ] && LED_BLUE=$(find_led_path "blue")
    [ -z "$LED_RED" ] && LED_RED=$(find_led_path "red")

    LED_AUTO=true
    [ -f "$CONF_FILE" ] && LED_AUTO=$(jq -r '.led_auto // true' "$CONF_FILE" 2>/dev/null)

    if [ -d "/tmp/opmode_gesture.lock" ]; then
        sleep 2
        continue
    fi

    if [ "$LED_AUTO" = "false" ]; then
        apply_manual_leds
    else
        if check_connectivity; then
            FAIL_COUNT=0
            WAIT_COUNT=0
            WAS_ONLINE=1
            led_state_online
        else
            OP_MODE=$(uci -q get maxnet_mesh.local.mode || echo "router")
            LAN_GW=$(ip route show default 2>/dev/null | awk '{print $3; exit}')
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
