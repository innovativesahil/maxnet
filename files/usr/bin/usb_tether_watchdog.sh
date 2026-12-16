#!/bin/sh
# USB 3.0 Tethering Self-Healing Watchdog (Intelligent State Guard & High-Speed Protocol Orchestrator)
export HOME=/root
export ADB_MDNS_OPENSCREEN=0

PIDFILE="/var/run/usb_tether_watchdog.pid"
LOCKDIR="/var/lock/usb_tether_watchdog.lock"
mkdir -p /var/run /var/lock 2>/dev/null || true
if ! mkdir "$LOCKDIR" 2>/dev/null; then
    _old_pid=$(cat "$PIDFILE" 2>/dev/null || echo "")
    if [ -n "$_old_pid" ] && [ "$_old_pid" != "$$" ] && kill -0 "$_old_pid" 2>/dev/null; then
        exit 0
    fi
    rm -rf "$LOCKDIR" 2>/dev/null || true
    mkdir "$LOCKDIR" 2>/dev/null || exit 0
fi
printf '%s\n' "$$" > "$PIDFILE" 2>/dev/null || true
trap 'rm -rf "$LOCKDIR" "$PIDFILE" 2>/dev/null || true' EXIT INT TERM

FAIL_COUNT=0
LAST_V6_SOLICIT=0
LAST_V6_AUDIT=0
LAST_AUTH_BOUNCE=0
LAST_TETH_RECOVERY=0

read_sys_val() {
    local _v=""
    if [ -r "$1" ]; then
        IFS= read -r _v < "$1" 2>/dev/null || true
    fi
    printf '%s' "${_v:-${2:-}}"
}

get_teth_gw() {
    local _if="$1" _gw="" _nsec="wan_usb"
    _gw=$(ip -4 route show table all dev "$_if" 2>/dev/null | awk '/^default/ {for(i=1;i<=NF;i++) if($i=="via"){print $(i+1); exit}}')
    if [ -z "$_gw" ]; then
        case "$_if" in
            usb[1-5]) _nsec="wan_usb${_if#usb}" ;;
        esac
        _gw=$(ubus -t 2 call "network.interface.${_nsec}" status 2>/dev/null | jq -r '[.route[]?, .inactive.route[]?] | map(select(.target == "0.0.0.0" and (.nexthop // "") != "")) | .[0].nexthop // empty' 2>/dev/null)
    fi
    printf '%s' "$_gw"
}

get_usb_bus_node() {
    local _if="$1" _n=""
    _n=$(readlink -f "/sys/class/net/$_if/device/.." 2>/dev/null)
    if [ -n "$_n" ] && [ -f "$_n/authorized" ]; then
        printf '%s' "$_n"
        return 0
    fi
    _n=$(readlink -f "/sys/class/net/$_if/device/../.." 2>/dev/null)
    printf '%s' "$_n"
}

ensure_usb_ipv6() {
    local _if _cur_pfx _prev_pfx _carrier _ra _need_audit=0 now_s
    now_s=$(date +%s 2>/dev/null || echo 0)
    if [ $((now_s - LAST_V6_AUDIT)) -ge 30 ]; then
        LAST_V6_AUDIT="$now_s"
        _need_audit=1
    fi
    for _if in usb0 usb1 usb2 usb3 usb4 usb5 ncm0; do
        [ -d "/sys/class/net/$_if" ] || continue
        _carrier=$(read_sys_val "/sys/class/net/$_if/carrier" "0")
        [ "$_carrier" = "1" ] || continue
        _ra=$(read_sys_val "/proc/sys/net/ipv6/conf/$_if/accept_ra" "0")
        if [ "$_ra" != "2" ]; then
            sysctl -w "net.ipv6.conf.$_if.disable_ipv6=0" >/dev/null 2>&1 || true
            sysctl -w "net.ipv6.conf.$_if.accept_ra=2" >/dev/null 2>&1 || true
            sysctl -w "net.ipv6.conf.$_if.accept_ra_defrtr=1" >/dev/null 2>&1 || true
            sysctl -w "net.ipv6.conf.$_if.accept_ra_pinfo=1" >/dev/null 2>&1 || true
            sysctl -w "net.ipv6.conf.$_if.router_solicitations=3" >/dev/null 2>&1 || true
            sysctl -w "net.ipv6.conf.$_if.proxy_ndp=1" >/dev/null 2>&1 || true
            ip link set "$_if" allmulticast on 2>/dev/null || true
            logger -t usb_watchdog "Restored accept_ra=2 on $_if"
            _need_audit=1
        fi
        [ "$_need_audit" -eq 1 ] || continue
        if ! ip -6 route show dev "$_if" 2>/dev/null | grep -q '^default'; then
            if [ $((now_s - LAST_V6_SOLICIT)) -ge 45 ]; then
                LAST_V6_SOLICIT="$now_s"
                logger -t usb_watchdog "No IPv6 default route on $_if; soliciting router advertisement..."
                # Never drop accept_ra=0 on an interface with an active global address; solicit RA cleanly
                if ! ip -6 addr show dev "$_if" scope link 2>/dev/null | grep -q 'inet6 fe80:'; then
                    sysctl -w "net.ipv6.conf.$_if.disable_ipv6=1" >/dev/null 2>&1 || true
                    sysctl -w "net.ipv6.conf.$_if.disable_ipv6=0" >/dev/null 2>&1 || true
                elif ! ip -6 addr show dev "$_if" scope global 2>/dev/null | grep -q 'inet6 [23]'; then
                    sysctl -w "net.ipv6.conf.$_if.accept_ra=0" >/dev/null 2>&1 || true
                fi
                sysctl -w "net.ipv6.conf.$_if.accept_ra=2" >/dev/null 2>&1 || true
                sysctl -w "net.ipv6.conf.$_if.accept_ra_defrtr=1" >/dev/null 2>&1 || true
                sysctl -w "net.ipv6.conf.$_if.accept_ra_pinfo=1" >/dev/null 2>&1 || true
                sysctl -w "net.ipv6.conf.$_if.router_solicitations=3" >/dev/null 2>&1 || true
                ip link set "$_if" allmulticast on 2>/dev/null || true
                command -v rdisc6 >/dev/null 2>&1 && rdisc6 -1 "$_if" >/dev/null 2>&1 || true
            fi
        fi
        _cur_pfx=$(ip -6 addr show dev "$_if" scope global 2>/dev/null | awk '
            /inet6 [23][0-9a-fA-F:]+/ { addr=$2; sub(/\/.*/, "", addr); next }
            addr != "" && /valid_lft/ {
                if ($0 ~ /preferred_lft 0sec/) { addr=""; next }
                vl=0; for(i=1;i<=NF;i++) if($i=="valid_lft") { v=$(i+1); gsub(/[^0-9]/,"",v); vl=(v==""?999999:v+0) }
                if (vl > best_vl) { best_vl=vl; best_addr=addr }
                addr=""
            }
            END {
                if (best_addr == "") exit
                if (index(best_addr, "::") > 0) {
                    split(best_addr, lr, "::")
                    nl = (lr[1]==""?0:split(lr[1], l, ":")); nr = (lr[2]==""?0:split(lr[2], r, ":"))
                    z = 8 - nl - nr; k = 0
                    for (i=1; i<=nl; i++) h[++k] = l[i]
                    for (i=1; i<=z; i++) h[++k] = "0"
                    for (i=1; i<=nr; i++) h[++k] = r[i]
                } else { split(best_addr, h, ":") }
                if (h[1] != "") printf "%s:%s:%s:%s::/64\n", h[1], h[2], h[3], h[4]
            }')
        _prev_pfx=$(read_sys_val "/tmp/maxnet_usb_v6_prefix" "")
        if [ -n "$_cur_pfx" ] && { [ "$_cur_pfx" != "$_prev_pfx" ] || ! pgrep -x odhcpd >/dev/null 2>&1; }; then
            if [ -n "$_prev_pfx" ] && [ "$_prev_pfx" != "$_cur_pfx" ]; then
                _old_head="${_prev_pfx%%::/64}"
                if ! ip -6 addr show scope global 2>/dev/null | grep -qiF "$_old_head:"; then
                    ip -6 route show dev br-lan proto static 2>/dev/null | awk -v p="${_old_head}:" 'index($1, p) == 1 && $1 !~ /\/64$/ {print $1}' | while read -r _oldr; do
                        ip -6 route del "$_oldr" dev br-lan proto static 2>/dev/null || true
                    done
                fi
            fi
            printf '%s\n' "$_cur_pfx" > /tmp/maxnet_usb_v6_prefix 2>/dev/null || true
            sysctl -w net.ipv6.conf.br-lan.proxy_ndp=1 >/dev/null 2>&1 || true
            sysctl -w net.ipv6.conf.br-lan.accept_untracked_na=1 >/dev/null 2>&1 || true
            if pgrep -x odhcpd >/dev/null 2>&1; then
                /etc/init.d/odhcpd reload >/dev/null 2>&1 || /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
            else
                /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
            fi
            ip -6 neigh flush dev br-lan nud failed 2>/dev/null || true
            logger -t usb_watchdog "Synced odhcpd IPv6 relay for prefix $_cur_pfx on $_if"
        fi
    done
}

has_usb_adb_iface() {
    local _d _cls _sub
    for _d in /sys/bus/usb/devices/*/*:*/bInterfaceClass; do
        [ -r "$_d" ] || continue
        IFS= read -r _cls < "$_d" 2>/dev/null || _cls=""
        if [ "$_cls" = "ff" ]; then
            IFS= read -r _sub < "${_d%/*}/bInterfaceSubClass" 2>/dev/null || _sub=""
            [ "$_sub" = "42" ] && return 0
        fi
    done
    return 1
}

while true; do
    sleep 12

    # Respect manual USB tethering disable toggle set from Router/ADB controls (keeps ADB online without re-forcing RNDIS)
    if [ -f /etc/maxnet_adb_tether_off ]; then
        FAIL_COUNT=0
        continue
    fi

    # If no USB tether interface (usb0..usb5, ncm0) and no USB ADB device connected, skip recovery cleanly with 0 forks!
    if [ ! -d /sys/class/net/usb0 ] && [ ! -d /sys/class/net/ncm0 ] && [ ! -d /sys/class/net/usb1 ] && ! has_usb_adb_iface; then
        FAIL_COUNT=0
        continue
    fi

    # Keep IPv6 RA / default route alive continuously across carrier/netifd transitions
    ensure_usb_ipv6

    # 1. Check if external internet (IPv4 or IPv6) is alive
    if ping -c 2 -W 3 8.8.8.8 >/dev/null 2>&1 || ping -c 1 -W 2 1.1.1.1 >/dev/null 2>&1 || ping6 -c 1 -W 2 2001:4860:4860::8888 >/dev/null 2>&1; then
        FAIL_COUNT=0
        continue
    fi

    # 2. Check if local phone gateway is alive across all tables / netifd status
    GW=""
    for _cand in usb0 ncm0 usb1; do
        [ -d "/sys/class/net/$_cand" ] || continue
        GW=$(get_teth_gw "$_cand")
        [ -n "$GW" ] && break
    done
    if [ -n "$GW" ] && ping -c 1 -W 2 "$GW" >/dev/null 2>&1; then
        # USB link to phone is healthy; WAN cellular is just temporarily latent/busy
        FAIL_COUNT=0
        continue
    fi

    FAIL_COUNT=$((FAIL_COUNT + 1))
    logger -t usb_watchdog "Gateway/Internet ping failed (fail count: $FAIL_COUNT)"

    # Require 2 consecutive failures (~20s) before taking recovery actions
    if [ "$FAIL_COUNT" -ge 2 ]; then
        logger -t usb_watchdog "Link genuinely down, initiating recovery..."

        # Determine active or available tether interface
        TETH_IF="usb0"
        ifconfig ncm0 >/dev/null 2>&1 && TETH_IF="ncm0"

        # Detect wedged USB3 rndis_host / cdc_ncm TX watchdog stall or frozen RX before retrying DHCP
        USB_BUS_NODE=$(get_usb_bus_node "$TETH_IF")
        TETH_GW=$(get_teth_gw "$TETH_IF")
        TETH_HAS_IP=$(ip -4 -o addr show dev "$TETH_IF" 2>/dev/null | awk 'NR==1{print $4}')
        TETH_CARRIER=$(read_sys_val "/sys/class/net/$TETH_IF/carrier" "0")

        if [ -n "$USB_BUS_NODE" ] && [ -f "$USB_BUS_NODE/authorized" ]; then
            LAST_WDOG_ERR=$(dmesg 2>/dev/null | grep -E "${TETH_IF}: NETDEV WATCHDOG: transmit queue|xhci-hcd.*(ERROR|timed out)" | tail -n 1)
            PREV_WDOG_ERR=$(read_sys_val "/tmp/maxnet_usb_wd_last_err" "")
            WDOG_STALLED=0
            if [ -n "$LAST_WDOG_ERR" ] && [ "$LAST_WDOG_ERR" != "$PREV_WDOG_ERR" ]; then
                WDOG_STALLED=1
            fi
            if [ "$WDOG_STALLED" -eq 0 ] && [ "$FAIL_COUNT" -ge 3 ] && [ "$TETH_CARRIER" = "1" ] && { [ -z "$TETH_GW" ] || ! ping -c 1 -W 2 "$TETH_GW" >/dev/null 2>&1; }; then
                RX_BEFORE=$(read_sys_val "/sys/class/net/$TETH_IF/statistics/rx_packets" "0")
                TX_BEFORE=$(read_sys_val "/sys/class/net/$TETH_IF/statistics/tx_packets" "0")
                [ -n "$TETH_GW" ] && ping -c 1 -W 1 -I "$TETH_IF" "$TETH_GW" >/dev/null 2>&1 || true
                sleep 1
                RX_AFTER=$(read_sys_val "/sys/class/net/$TETH_IF/statistics/rx_packets" "0")
                TX_AFTER=$(read_sys_val "/sys/class/net/$TETH_IF/statistics/tx_packets" "0")
                if [ "${TX_AFTER:-0}" -gt "${TX_BEFORE:-0}" ] && [ "${RX_AFTER:-0}" = "${RX_BEFORE:-0}" ]; then
                    NOW_AUTH=$(date +%s 2>/dev/null || echo 0)
                    if [ $((NOW_AUTH - LAST_AUTH_BOUNCE)) -ge 300 ]; then
                        WDOG_STALLED=1
                        LAST_AUTH_BOUNCE="$NOW_AUTH"
                    fi
                fi
            fi
            if [ "$WDOG_STALLED" -eq 1 ]; then
                # Never yank USB authorized mid-tether while ADB confirms phone is alive in TetheredState unless kernel hit a real xHCI/TX-watchdog stall
                _adb_up=0
                has_usb_adb_iface && timeout 2 adb devices 2>/dev/null | grep -q "device$" && _adb_up=1
                if [ -n "$LAST_WDOG_ERR" ] || [ "$_adb_up" -eq 0 ]; then
                    if [ -z "$TETH_GW" ] || ! ping -c 1 -W 2 "$TETH_GW" >/dev/null 2>&1; then
                        [ -n "$LAST_WDOG_ERR" ] && printf '%s\n' "$LAST_WDOG_ERR" > /tmp/maxnet_usb_wd_last_err 2>/dev/null || true
                        LAST_AUTH_BOUNCE=$(date +%s 2>/dev/null || echo "$LAST_AUTH_BOUNCE")
                        logger -t usb_watchdog "Detected kernel USB TX/RX stall on $TETH_IF; power-cycling USB endpoint authorization..."
                        echo 0 > "$USB_BUS_NODE/authorized" 2>/dev/null
                        sleep 2
                        echo 1 > "$USB_BUS_NODE/authorized" 2>/dev/null
                        sleep 8
                        ifup wan_usb 2>/dev/null
                        sleep 10
                        if ping -c 1 -W 2 8.8.8.8 >/dev/null 2>&1 || ping -c 1 -W 2 1.1.1.1 >/dev/null 2>&1; then
                            logger -t usb_watchdog "Recovered from TX stall via USB re-authorization"
                            FAIL_COUNT=0
                            continue
                        fi
                    fi
                fi
            fi
        fi

        # Only renew DHCP if interface has carrier; avoid killing an active udhcpc or tearing down a reachable gateway
        if ifconfig "$TETH_IF" >/dev/null 2>&1; then
            ethtool -K "$TETH_IF" gro on rx-udp-gro-forwarding off 2>/dev/null || true
            ip link set dev "$TETH_IF" txqueuelen 160 2>/dev/null || true
            if [ "$TETH_CARRIER" = "1" ] && [ -n "$TETH_HAS_IP" ] && [ -n "$TETH_GW" ]; then
                if ping -c 1 -W 2 "$TETH_GW" >/dev/null 2>&1; then
                    logger -t usb_watchdog "$TETH_IF carrier, IP $TETH_HAS_IP, and gw $TETH_GW reachable; skipping destructive wan_usb teardown."
                    FAIL_COUNT=0
                    continue
                fi
            elif [ "$TETH_CARRIER" = "1" ]; then
                # Wait cleanly if attached phone just booted (<50s) so CarrierConfig/EntitlementManager finishes before cycling RNDIS
                if timeout 2 adb devices 2>/dev/null | grep -q "device$"; then
                    _ph_up=$(timeout 2 adb shell 'awk "{print int(\$1)}" /proc/uptime 2>/dev/null' 2>/dev/null | tr -cd '0-9')
                    if [ -n "$_ph_up" ] && [ "$_ph_up" -lt 50 ] 2>/dev/null; then
                        logger -t usb_watchdog "Phone booted ${_ph_up}s ago; waiting for carrier provisioning before tether recovery..."
                        sleep 8
                        continue
                    fi
                fi
                if pgrep -f "udhcpc.*-i $TETH_IF" >/dev/null 2>&1 && [ -z "$TETH_HAS_IP" ]; then
                    logger -t usb_watchdog "Waiting 8s for active udhcpc DHCP lease on $TETH_IF..."
                    sleep 8
                else
                    ifup wan_usb
                    sleep 10
                fi
                if ping -c 1 -W 2 8.8.8.8 >/dev/null 2>&1 || ping -c 1 -W 2 1.1.1.1 >/dev/null 2>&1; then
                    logger -t usb_watchdog "Recovered via DHCP on wan_usb"
                    FAIL_COUNT=0
                    continue
                fi
            fi
        fi

        # Check phone status via ADB
        if timeout 3 adb devices 2>/dev/null | grep -q "device$"; then
            ADB_SER=$(timeout 3 adb get-serialno 2>/dev/null | tr -d '\r\n ')
            [ -z "$ADB_SER" ] && ADB_SER="default"
            USB_STATE=$(timeout 3 adb shell getprop sys.usb.state 2>/dev/null | tr -d '\r\n ')
            TETH_DUMP=$(timeout 4 adb shell dumpsys tethering 2>/dev/null)
            CONF_PROTO=$(uci -q get usb_wan.global.tether_proto || echo "ncm")
            TARGET_PROTO="rndis"
            if [ "$CONF_PROTO" = "ncm" ] || [ "$CONF_PROTO" = "auto" ]; then
                if echo "$TETH_DUMP" | grep -q "tetherableNcmRegexs: \[\]" || [ -f "/tmp/usb_ncm_unsupported_${ADB_SER}" ]; then
                    TARGET_PROTO="rndis"
                    if [ ! -f "/tmp/usb_ncm_unsupported_${ADB_SER}" ]; then
                        touch "/tmp/usb_ncm_unsupported_${ADB_SER}"
                        logger -t usb_watchdog "Handset $ADB_SER reports tetherableNcmRegexs: []; using USB 3.0 SuperSpeed RNDIS"
                    fi
                else
                    TARGET_PROTO="ncm"
                fi
            fi
            TETH_ACTIVE=0
            echo "$TETH_DUMP" | grep -qE "(rndis|ncm|usb)[0-9]+ - TetheredState" && TETH_ACTIVE=1
            logger -t usb_watchdog "Phone ADB detected ($ADB_SER). sys.usb.state=$USB_STATE tethered=$TETH_ACTIVE target=$TARGET_PROTO"

            case "$USB_STATE" in
                *rndis*|*ncm*)
                    if [ "$TETH_ACTIVE" -eq 1 ] && [ "$(cat /sys/class/net/$TETH_IF/carrier 2>/dev/null || echo 0)" = "1" ]; then
                        if [ "$TARGET_PROTO" = "ncm" ] && ! echo "$USB_STATE" | grep -q "ncm"; then
                            logger -t usb_watchdog "Upgrading active USB 3.0 tether from RNDIS to high-speed CDC-NCM..."
                            adb shell svc usb setFunctions ncm 2>/dev/null
                            sleep 6
                            if [ "$(cat /sys/class/net/$TETH_IF/carrier 2>/dev/null || echo 0)" != "1" ]; then
                                logger -t usb_watchdog "CDC-NCM had no carrier on $ADB_SER; reverting to SuperSpeed RNDIS"
                                touch "/tmp/usb_ncm_unsupported_${ADB_SER}"
                                adb shell svc usb setFunctions rndis 2>/dev/null
                                sleep 6
                            fi
                        fi
                        if ! ip -4 -o addr show dev "$TETH_IF" >/dev/null 2>&1 || [ -z "$(ip -4 -o addr show dev "$TETH_IF" 2>/dev/null)" ]; then
                            ifup wan_usb
                            sleep 10
                        fi
                    else
                        _now_rec=$(date +%s 2>/dev/null || echo 0)
                        if [ $((_now_rec - LAST_TETH_RECOVERY)) -lt 60 ]; then
                            FAIL_COUNT=0
                            sleep 10
                            continue
                        fi
                        LAST_TETH_RECOVERY="$_now_rec"
                        logger -t usb_watchdog "USB function $USB_STATE active without TetheredState/carrier; cleanly re-arming $TARGET_PROTO..."
                        ifdown wan_usb >/dev/null 2>&1 || true
                        adb shell svc power stayon true 2>/dev/null || true
                        adb shell settings put global stay_on_while_plugged_in 7 2>/dev/null || true
                        adb shell settings put global tether_offload_disabled 0 2>/dev/null || true
                        adb shell "svc usb setFunctions; sleep 2; svc usb setFunctions $TARGET_PROTO" >/dev/null 2>&1
                        sleep 5
                        if ! adb shell dumpsys tethering 2>/dev/null | grep -qE "(rndis|ncm|usb)[0-9]+ - TetheredState"; then
                            adb shell "input keyevent 224; am start -a android.settings.TETHER_SETTINGS; sleep 2; input tap 931 873; sleep 1" >/dev/null 2>&1
                            if ! adb shell dumpsys tethering 2>/dev/null | grep -qE "(rndis|ncm|usb)[0-9]+ - TetheredState"; then
                                adb shell "input tap 540 873" >/dev/null 2>&1
                            fi
                            sleep 4
                        fi
                        if [ "$TARGET_PROTO" = "ncm" ] && [ "$(cat /sys/class/net/$TETH_IF/carrier 2>/dev/null || echo 0)" != "1" ]; then
                            logger -t usb_watchdog "CDC-NCM did not establish carrier on $ADB_SER; falling back to SuperSpeed RNDIS"
                            touch "/tmp/usb_ncm_unsupported_${ADB_SER}"
                            adb shell "svc usb setFunctions; sleep 2; svc usb setFunctions rndis" >/dev/null 2>&1
                            sleep 6
                        fi
                        ifup wan_usb
                        sleep 10
                    fi
                    ;;
                *)
                    _now_rec=$(date +%s 2>/dev/null || echo 0)
                    if [ $((_now_rec - LAST_TETH_RECOVERY)) -lt 60 ]; then
                        FAIL_COUNT=0
                        sleep 10
                        continue
                    fi
                    LAST_TETH_RECOVERY="$_now_rec"
                    logger -t usb_watchdog "No tethering USB function active ($USB_STATE); starting $TARGET_PROTO..."
                    adb shell svc power stayon true 2>/dev/null || true
                    adb shell settings put global stay_on_while_plugged_in 7 2>/dev/null || true
                    adb shell dumpsys deviceidle disable 2>/dev/null || true
                    adb shell settings put global tether_offload_disabled 0 2>/dev/null || true
                    adb shell "svc usb setFunctions $TARGET_PROTO; am start -a android.settings.TETHER_SETTINGS" >/dev/null 2>&1
                    sleep 5
                    if ! adb shell dumpsys tethering 2>/dev/null | grep -qE "(rndis|ncm|usb)[0-9]+ - TetheredState"; then
                        adb shell "am force-stop com.android.settings; input keyevent 224; am start -a android.settings.TETHER_SETTINGS; sleep 2; input tap 931 873; sleep 1" >/dev/null 2>&1
                        if ! adb shell dumpsys tethering 2>/dev/null | grep -qE "(rndis|ncm|usb)[0-9]+ - TetheredState"; then
                            adb shell "input tap 540 873" >/dev/null 2>&1
                        fi
                        sleep 4
                    fi
                    if [ "$TARGET_PROTO" = "ncm" ] && [ "$(cat /sys/class/net/$TETH_IF/carrier 2>/dev/null || echo 0)" != "1" ]; then
                        touch "/tmp/usb_ncm_unsupported_${ADB_SER}"
                        adb shell "svc usb setFunctions rndis; am start -a android.settings.TETHER_SETTINGS" >/dev/null 2>&1
                        sleep 6
                    fi
                    ifup wan_usb
                    sleep 10
                    ;;
            esac
        fi

        # If still down after soft recovery, perform USB bus rebind ONLY if no interface exists AND NO ADB handset is physically attached
        HAS_ANY_DEV=$(timeout 3 adb devices 2>/dev/null | tail -n +2 | grep -v '^$' | wc -l)
        if ! ifconfig usb0 >/dev/null 2>&1 && ! ifconfig ncm0 >/dev/null 2>&1 && [ "$HAS_ANY_DEV" -eq 0 ]; then
            logger -t usb_watchdog "No USB tethering interface and no ADB device detected. Attempting USB bus recovery..."
            for usbdev in /sys/bus/usb/drivers/usb/*-*; do
                [ -d "$usbdev" ] || continue
                dname=$(basename "$usbdev")
                # Never unbind USB mass-storage drives (08) or hubs (09)
                is_stor_or_hub=0
                [ "$(cat "$usbdev/bDeviceClass" 2>/dev/null)" = "09" ] && is_stor_or_hub=1
                for _ifc in "$usbdev"/$dname:*; do
                    [ -d "$_ifc" ] || continue
                    case "$(cat "$_ifc/bInterfaceClass" 2>/dev/null)" in 08|09) is_stor_or_hub=1 ;; esac
                done
                [ "$is_stor_or_hub" -eq 1 ] && continue
                logger -t usb_watchdog "Rebinding USB device $dname"
                echo "$dname" > /sys/bus/usb/drivers/usb/unbind 2>/dev/null || true
                sleep 1
                echo "$dname" > /sys/bus/usb/drivers/usb/bind 2>/dev/null || true
            done
            sleep 3
            ifup wan_usb
        fi

        FAIL_COUNT=0
        sleep 10
    fi
done
