#!/bin/sh
# ==============================================================================
# OpenWrt ENTERPRISE MULTI-WAN BONDING & INTERNET HEALTH DAEMON
# High-Performance ECMP L4 Multipath Routing for USB Tethering & Ethernet WAN
# Zero CPU Overhead | Parallel Health Probes | Flow-Balanced Aggregation
# ==============================================================================

STATUS_FILE="/tmp/multilink_status.json"
PREV_STATS="/tmp/multilink_prev.tmp"
ACTIVE_SIG_FILE="/tmp/multilink_active_sig.tmp"
PIDFILE="/var/run/multilinkd.pid"

# Single Instance Protection
if [ -f "$PIDFILE" ]; then
    OLD_PID=$(cat "$PIDFILE" 2>/dev/null)
    if [ -n "$OLD_PID" ] && [ -d "/proc/$OLD_PID" ] && [ "$OLD_PID" != "$$" ]; then
        exit 0
    fi
fi
echo "$$" > "$PIDFILE"
trap 'rm -f "$PIDFILE"; exit' INT TERM EXIT

# Configure Linux kernel FIB for Layer 4 Multipath (IP + Port hashing)
sysctl -w net.ipv4.fib_multipath_hash_policy=1 >/dev/null 2>&1
sysctl -w net.ipv4.fib_multipath_use_neigh=1 >/dev/null 2>&1

read_line_val() {
    local _v=""
    if [ -r "$1" ]; then
        IFS= read -r _v < "$1" 2>/dev/null || true
    fi
    printf '%s' "${_v:-${2:-}}"
}

get_speed_type() {
    dev="$1"
    case "$dev" in
        wan|lan[1-4]|pppoe-*|ppp*)
            echo "wan"
            return
            ;;
        wwan*|phy*-sta*|wlan*)
            echo "repeater"
            return
            ;;
    esac
    usb_spd=$(read_line_val "/sys/class/net/$dev/device/../speed" "")
    [ -z "$usb_spd" ] && usb_spd=$(read_line_val "/sys/class/net/$dev/device/speed" "480")
    case "$usb_spd" in ''|*[!0-9]*) usb_spd=480 ;; esac
    if [ "$usb_spd" -ge 5000 ]; then
        echo "usb3"
    elif [ "$usb_spd" -le 12 ]; then
        echo "usb1"
    else
        echo "usb2"
    fi
}

get_dev_model() {
    dev="$1"
    case "$dev" in
        pppoe-*|ppp*)
            echo "PPPoE Broadband WAN ($dev)"
            return
            ;;
        wan)
            echo "Gigabit Ethernet WAN"
            return
            ;;
        lan[1-4])
            echo "Secondary Ethernet WAN ($dev)"
            return
            ;;
        wwan*|phy*-sta*|wlan*)
            echo "Wi-Fi Repeater WAN ($dev)"
            return
            ;;
    esac
    prod=$(read_line_val "/sys/class/net/$dev/device/../product" "")
    [ -z "$prod" ] && prod=$(read_line_val "/sys/class/net/$dev/device/product" "")
    manuf=$(read_line_val "/sys/class/net/$dev/device/../manufacturer" "")
    [ -z "$manuf" ] && manuf=$(read_line_val "/sys/class/net/$dev/device/manufacturer" "")
    if [ -n "$prod" ]; then
        case "${manuf} ${prod}" in
            "SAMSUNG SAMSUNG_Android"*) echo "Samsung Android" ;;
            *) printf '%s %s\n' "$manuf" "$prod" | sed 's/^ *//; s/ *$//; s/  */ /g' ;;
        esac
    else
        echo "USB Modem ($dev)"
    fi
}

get_gateway() {
    dev="$1"
    # 1. Try direct kernel route lookup (fast, no ubus socket)
    gw=$(ip -4 route show dev "$dev" 2>/dev/null | awk '/default via/ {print $3; exit}')
    if [ -n "$gw" ]; then
        echo "$gw"
        return
    fi
    # 2. Try udhcpc lease
    if [ -f "/var/run/udhcpc-$dev.leases" ]; then
        gw=$(awk -F= '/router/ {print $2; exit}' "/var/run/udhcpc-$dev.leases" 2>/dev/null)
        if [ -n "$gw" ]; then
            echo "$gw"
            return
        fi
    fi
    # 3. Fallback to ubus dump only if needed
    if [ -z "$UBUS_DUMP" ]; then
        UBUS_DUMP=$(ubus -t 2 call network.interface dump 2>/dev/null || true)
    fi
    if [ -n "$UBUS_DUMP" ]; then
        gw=$(echo "$UBUS_DUMP" | jq -r --arg d "$dev" '.interface[] | select(.device == $d or .l3_device == $d) | (.route[]? | select(.target == "0.0.0.0") | .nexthop) // (.inactive.route[]? | select(.target == "0.0.0.0") | .nexthop) // .data.dhcpserver // empty' 2>/dev/null | head -n 1)
        if [ -n "$gw" ] && [ "$gw" != "null" ]; then
            echo "$gw"
            return
        fi
    fi
    # 4. Fallback: Android standard subnet gateway (.129 or .1)
    ip_addr=$(ip -4 a show dev "$dev" 2>/dev/null | awk '/inet / {print $2}' | awk -F'/' '{print $1}' | head -n 1)
    if [ -n "$ip_addr" ]; then
        prefix=$(echo "$ip_addr" | awk -F. '{print $1"."$2"."$3}')
        if [ "$prefix" = "192.168.42" ]; then
            echo "192.168.42.129"
            return
        fi
        echo "${prefix}.1"
        return
    fi
    echo ""
}

MODE_CACHE="/tmp/.multilink_mode.cache"
CUR_OP_MODE=""

get_cached_op_mode() {
    if [ ! -f "$MODE_CACHE" ] || [ /etc/config/maxnet_mesh -nt "$MODE_CACHE" ]; then
        CUR_OP_MODE=$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")
        printf '%s\n' "$CUR_OP_MODE" > "$MODE_CACHE.tmp" 2>/dev/null && mv -f "$MODE_CACHE.tmp" "$MODE_CACHE" 2>/dev/null || true
    elif IFS= read -r CUR_OP_MODE < "$MODE_CACHE" 2>/dev/null; then
        :
    else
        CUR_OP_MODE="router"
    fi
}

while true; do
    get_cached_op_mode
    if [ "$CUR_OP_MODE" = "repeater" ] || [ "$CUR_OP_MODE" = "ap" ] || [ "$CUR_OP_MODE" = "mesh_node" ] || [ "$CUR_OP_MODE" = "bridge" ]; then
        sleep 5
        continue
    fi
    NOW=$(date +%s)
    UBUS_DUMP=""
    PREV_TIME=0
    [ -f "$PREV_STATS" ] && IFS=' ' read -r _k PREV_TIME < "$PREV_STATS" 2>/dev/null || true
    case "$PREV_TIME" in ''|*[!0-9]*) PREV_TIME=0 ;; esac
    TIME_DELTA=$((NOW - PREV_TIME))
    [ "$TIME_DELTA" -le 0 ] && TIME_DELTA=1

    CANDIDATE_DEVS=""

    # Check Ethernet WAN (direct unbridged wan, or unbridged LAN-as-WAN failover port)
    if [ -d "/sys/class/net/wan" ] && [ ! -d "/sys/class/net/wan/brport" ]; then
        wan_carrier=$(read_line_val "/sys/class/net/wan/carrier" "0")
        [ "$wan_carrier" = "1" ] && CANDIDATE_DEVS="wan"
    fi

    # Check unbridged Secondary LAN-as-WAN port (lan1 or lan4) cached by /etc/config/network mtime
    WAN_LAN_CACHE="/tmp/.multilink_wan_lan.cache"
    if [ ! -f "$WAN_LAN_CACHE" ] || [ /etc/config/network -nt "$WAN_LAN_CACHE" ]; then
        wl_dev=$(uci -q get network.wan_lan.device 2>/dev/null || true)
        printf '%s\n' "$wl_dev" > "${WAN_LAN_CACHE}.tmp" 2>/dev/null && mv -f "${WAN_LAN_CACHE}.tmp" "$WAN_LAN_CACHE" 2>/dev/null || true
    else
        IFS= read -r wl_dev < "$WAN_LAN_CACHE" 2>/dev/null || wl_dev=""
    fi
    case "$wl_dev" in
        lan[1-4])
            if [ -d "/sys/class/net/$wl_dev" ] && [ ! -d "/sys/class/net/$wl_dev/brport" ]; then
                wl_carrier=$(read_line_val "/sys/class/net/$wl_dev/carrier" "0")
                [ "$wl_carrier" = "1" ] && CANDIDATE_DEVS="$CANDIDATE_DEVS $wl_dev"
            fi
            ;;
    esac

    # Check PPPoE/PPP, USB/tether, and Wireless STA interfaces
    for d in /sys/class/net/pppoe-* /sys/class/net/ppp* /sys/class/net/usb* /sys/class/net/rndis* /sys/class/net/ncm* /sys/class/net/wwan* /sys/class/net/phy*-sta* /sys/class/net/eth*; do
        [ -d "$d" ] || continue
        iname="${d##*/}"
        case "$iname" in
            lan*|br-lan|lo|wan) continue ;;
            eth*)
                # Skip internal SoC DSA conduits and bridge slave ports; only allow USB Ethernet dongles
                [ -d "$d/dsa" ] || [ -d "$d/brport" ] && continue
                case "$(readlink -f "$d/device" 2>/dev/null)" in
                    */usb*) ;;
                    *) continue ;;
                esac
                ;;
        esac
        CANDIDATE_DEVS="$CANDIDATE_DEVS $iname"
    done

    # Parallel Internet Health Probe (1 probe packet per link, timeout 1s)
    for iface in $CANDIDATE_DEVS; do
        (
            carrier=$(read_line_val "/sys/class/net/$iface/carrier" "0")
            case "$iface" in
                pppoe-*|ppp*)
                    oper=$(read_line_val "/sys/class/net/$iface/operstate" "unknown")
                    [ "$oper" = "up" ] || [ "$oper" = "unknown" ] && carrier="1"
                    ;;
            esac
            ip_addr=$(ip -4 a show dev "$iface" 2>/dev/null | awk '/inet / {split($2,a,"/"); print a[1]; exit}')
            gw=$(get_gateway "$iface")
            if [ -z "$gw" ]; then
                gw=$(ip -4 a show dev "$iface" 2>/dev/null | awk '/peer / {for (i=1;i<=NF;i++) if ($i=="peer") {split($(i+1),a,"/"); print a[1]; exit}}')
            fi
            health_v4="0"
            health_v6="0"
            if [ "$carrier" = "1" ] && [ -n "$ip_addr" ] && [ -n "$gw" ]; then
                tbl_id=100
                case "$iface" in
                    usb0) tbl_id=100 ;;
                    usb1) tbl_id=101 ;;
                    usb2) tbl_id=102 ;;
                    usb3) tbl_id=103 ;;
                    usb4) tbl_id=104 ;;
                    usb5) tbl_id=105 ;;
                    wan)  tbl_id=99 ;;
                    lan[1-4]) tbl_id=97 ;;
                    pppoe-*|ppp*) tbl_id=98 ;;
                    *) tbl_id=106 ;;
                esac
                ip route replace default via "$gw" dev "$iface" table $tbl_id 2>/dev/null || ip route replace default dev "$iface" table $tbl_id 2>/dev/null
                stale_rules=$(ip rule show 2>/dev/null | awk -v p="${tbl_id}:" -v ip="$ip_addr" -v t="$tbl_id" '$1 == p && $0 ~ ("lookup " t "$") { for (i=1;i<=NF;i++) if ($i=="from" && $(i+1)!=ip) print $(i+1) }')
                for _sip in $stale_rules; do
                    ip rule del from "$_sip" table $tbl_id priority $tbl_id 2>/dev/null || true
                done
                if ! ip rule show 2>/dev/null | grep -qE "from ${ip_addr} .*lookup ${tbl_id}$|from ${ip_addr} lookup ${tbl_id} "; then
                    ip rule del from "$ip_addr" table $tbl_id priority $tbl_id 2>/dev/null || true
                    ip rule add from "$ip_addr" table $tbl_id priority $tbl_id 2>/dev/null || true
                fi
                if ping -c 1 -W 2 -I "$ip_addr" 1.1.1.1 >/dev/null 2>&1 || ping -c 1 -W 2 -I "$ip_addr" 8.8.8.8 >/dev/null 2>&1; then
                    health_v4="1"
                fi
            fi
            if [ "$carrier" = "1" ] && [ "$health_v4" != "1" ]; then
                ip6_addr=$(ip -6 -o addr show dev "$iface" scope global 2>/dev/null | awk '{split($4,a,"/"); if (a[1] !~ /^fe80:/) {print a[1]; exit}}')
                if [ -n "$ip6_addr" ]; then
                    if ping6 -c 1 -W 2 -I "$iface" 2606:4700:4700::1111 >/dev/null 2>&1 || ping6 -c 1 -W 2 -I "$iface" 2001:4860:4860::8888 >/dev/null 2>&1; then
                        health_v6="1"
                    fi
                fi
            fi
            health="0"
            [ "$health_v4" = "1" ] || [ "$health_v6" = "1" ] && health="1"
            printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$health" "$carrier" "$ip_addr" "$gw" "$health_v4" "$health_v6" > "/tmp/health_$iface.tmp"
        ) &
    done
    wait

    # Build Links Data & Evaluate Online Gateways
    ONLINE_DEVS=""
    ONLINE_V4_DEVS=""
    ONLINE_GW_PARTS=""
    SINGLE_GW=""
    SINGLE_DEV=""
    FALLBACK_GW=""
    FALLBACK_DEV=""
    ONLINE_COUNT=0
    ONLINE_V4_COUNT=0
    TOTAL_SLOTS=0
    LINKS_JSON="["
    first=1
    NEW_STATS="__TIME__ $NOW"
    SUM_RATE_TENTHS=0

    for iface in $CANDIDATE_DEVS; do
        TOTAL_SLOTS=$((TOTAL_SLOTS + 1))
        health="0"; carrier="0"; ip_addr=""; gw=""; health_v4="0"; health_v6="0"
        [ -r "/tmp/health_$iface.tmp" ] && IFS='	' read -r health carrier ip_addr gw health_v4 health_v6 < "/tmp/health_$iface.tmp" 2>/dev/null || true
        stype=$(get_speed_type "$iface")
        model=$(get_dev_model "$iface")

        if [ "$health" = "1" ]; then
            st="CONNECTED"
            ONLINE_COUNT=$((ONLINE_COUNT + 1))
            ONLINE_DEVS="$ONLINE_DEVS $iface"

            if [ "$health_v4" = "1" ]; then
                ONLINE_V4_COUNT=$((ONLINE_V4_COUNT + 1))
                ONLINE_V4_DEVS="$ONLINE_V4_DEVS $iface"
                # Dynamic weighting for proportionate bandwidth aggregation (e.g. 500M 5G + 50M 4G):
                # USB 3.0 / 5G / Fiber WAN gets weight 5, USB 2.0 / 4G gets weight 1
                weight=1
                if [ "$stype" = "usb3" ] || [ "$stype" = "wan" ]; then
                    weight=5
                else
                    case "$model" in *[Ss][Aa][Mm][Ss][Uu][Nn][Gg]*|*5[Gg]*|*[Nn][Rr]*) weight=5 ;; esac
                fi

                if [ -n "$gw" ]; then
                    ONLINE_GW_PARTS="$ONLINE_GW_PARTS nexthop via $gw dev $iface weight $weight"
                else
                    ONLINE_GW_PARTS="$ONLINE_GW_PARTS nexthop dev $iface weight $weight"
                fi
                SINGLE_GW="$gw"
                SINGLE_DEV="$iface"
            elif [ -z "$FALLBACK_DEV" ] && [ -n "$gw" ]; then
                FALLBACK_DEV="$iface"
                FALLBACK_GW="$gw"
            fi
        elif [ -n "$ip_addr" ] && [ "$carrier" = "1" ]; then
            st="NO_INTERNET"
            if [ -z "$FALLBACK_DEV" ] && [ -n "$gw" ]; then
                FALLBACK_DEV="$iface"
                FALLBACK_GW="$gw"
            fi
        else
            st="STANDBY"
            if [ -n "$(ip -4 route show default dev "$iface" 2>/dev/null)" ]; then
                ip route del default dev "$iface" 2>/dev/null
            fi
        fi

        rx_b=$(read_line_val "/sys/class/net/$iface/statistics/rx_bytes" "0")
        tx_b=$(read_line_val "/sys/class/net/$iface/statistics/tx_bytes" "0")
        prev_tot=0
        [ -f "$PREV_STATS" ] && prev_tot=$(awk -v dev="$iface" '$1==dev {print $2; exit}' "$PREV_STATS" 2>/dev/null || echo 0)
        rate_line=$(awk -v rx="$rx_b" -v tx="$tx_b" -v prev="${prev_tot:-0}" -v delta="$TIME_DELTA" 'BEGIN {
            tot = rx + tx;
            mbps = (prev > 0 && tot >= prev && delta > 0) ? ((tot - prev) * 8 / delta / 1000000) : 0;
            printf "%.0f\t%.1f\t%.0f", tot, mbps, mbps * 10
        }')
        IFS='	' read -r tot_b rate_mbps rate_tenths <<EOF
$rate_line
EOF
        NEW_STATS="${NEW_STATS}
${iface} ${tot_b:-0}"
        SUM_RATE_TENTHS=$((SUM_RATE_TENTHS + ${rate_tenths:-0}))

        slot_label="USB"
        [ "$stype" = "usb3" ] && slot_label="USB 3.0"
        [ "$stype" = "usb2" ] && slot_label="USB 2.0"
        [ "$stype" = "wan" ] && slot_label="Gigabit WAN"
        [ "$stype" = "repeater" ] && slot_label="Wi-Fi Repeater"
        case "$iface" in
            pppoe-*|ppp*) slot_label="PPPoE WAN" ;;
        esac

        item="{\"id\":\"$iface\",\"slot\":$TOTAL_SLOTS,\"label\":\"$slot_label #$TOTAL_SLOTS\",\"type\":\"$stype\",\"status\":\"$st\",\"model\":\"$model\",\"ip\":\"${ip_addr:---}\",\"gw\":\"${gw:---}\",\"speed_mbps\":${rate_mbps:-0.0},\"rx_bytes\":$rx_b,\"tx_bytes\":$tx_b}"

        [ "$first" -eq 0 ] && LINKS_JSON="$LINKS_JSON,"
        LINKS_JSON="$LINKS_JSON$item"
        first=0
    done
    LINKS_JSON="$LINKS_JSON]"

    printf '%s\n' "$NEW_STATS" > "$PREV_STATS.new" && mv -f "$PREV_STATS.new" "$PREV_STATS"

    # Clean NO_INTERNET routes only when a healthy IPv4 uplink is active (or a different fallback owns main)
    if [ "$ONLINE_V4_COUNT" -gt 0 ]; then
        for iface in $CANDIDATE_DEVS; do
            case " $ONLINE_V4_DEVS " in
                *" $iface "*) ;;
                *)
                    [ -n "$(ip -4 route show default dev "$iface" 2>/dev/null)" ] && ip route del default dev "$iface" 2>/dev/null
                    ;;
            esac
        done
    elif [ -n "$FALLBACK_DEV" ]; then
        for iface in $CANDIDATE_DEVS; do
            [ "$iface" = "$FALLBACK_DEV" ] && continue
            [ -n "$(ip -4 route show default dev "$iface" 2>/dev/null)" ] && ip route del default dev "$iface" 2>/dev/null
        done
    fi

    # Install / Update Dynamic Route only if state changed
    CURR_SIG=""
    if [ "$ONLINE_V4_COUNT" -gt 1 ]; then
        MODE="ECMP L4 BALANCED"
        CURR_SIG="ECMP:$ONLINE_GW_PARTS"
    elif [ "$ONLINE_V4_COUNT" -eq 1 ]; then
        MODE="FAILOVER SINGLE ACTIVE"
        if [ -n "$SINGLE_GW" ]; then
            CURR_SIG="SINGLE:via $SINGLE_GW dev $SINGLE_DEV"
        else
            CURR_SIG="SINGLE:dev $SINGLE_DEV"
        fi
    elif [ "$ONLINE_COUNT" -gt 0 ]; then
        MODE="FAILOVER SINGLE ACTIVE"
        if [ -n "$FALLBACK_DEV" ]; then
            if [ -n "$FALLBACK_GW" ]; then
                CURR_SIG="FALLBACK:via $FALLBACK_GW dev $FALLBACK_DEV"
            else
                CURR_SIG="FALLBACK:dev $FALLBACK_DEV"
            fi
        else
            CURR_SIG="IPV6_ONLINE"
        fi
    elif [ -n "$FALLBACK_DEV" ]; then
        MODE="OFFLINE"
        if [ -n "$FALLBACK_GW" ]; then
            CURR_SIG="FALLBACK:via $FALLBACK_GW dev $FALLBACK_DEV"
        else
            CURR_SIG="FALLBACK:dev $FALLBACK_DEV"
        fi
    else
        MODE="OFFLINE"
        CURR_SIG="OFFLINE"
    fi

    PREV_SIG=""
    [ -r "$ACTIVE_SIG_FILE" ] && IFS= read -r PREV_SIG < "$ACTIVE_SIG_FILE" 2>/dev/null || true

    # Reapply route only if signature changed or kernel default route is missing
    ROUTE_EXISTS=$(ip -4 route show default 2>/dev/null)
    if [ "$CURR_SIG" != "$PREV_SIG" ] || [ -z "$ROUTE_EXISTS" ]; then
        if [ "$ONLINE_V4_COUNT" -gt 1 ]; then
            ip route replace default scope global $ONLINE_GW_PARTS 2>/dev/null
        elif [ "$ONLINE_V4_COUNT" -eq 1 ]; then
            HAS_ECMP=$(printf '%s\n' "$ROUTE_EXISTS" | grep -c 'nexthop')
            HAS_DEV_DEFAULT=$(printf '%s\n' "$ROUTE_EXISTS" | grep -c "dev $SINGLE_DEV")
            APPLY_SINGLE=1
            case "$SINGLE_DEV" in
                pppoe-*|ppp*)
                    [ "${HAS_ECMP:-0}" -eq 0 ] && [ "${HAS_DEV_DEFAULT:-0}" -gt 0 ] && APPLY_SINGLE=0
                    ;;
            esac
            if [ "$APPLY_SINGLE" -eq 1 ]; then
                if [ -n "$SINGLE_GW" ]; then
                    ip route replace default scope global via "$SINGLE_GW" dev "$SINGLE_DEV" 2>/dev/null
                else
                    ip route replace default scope global dev "$SINGLE_DEV" 2>/dev/null
                fi
            fi
        elif [ -n "$FALLBACK_DEV" ]; then
            # Keep a fallback default route in main so ICMP-blocked/recovering uplinks and DNS do not hit Network unreachable
            if [ -n "$FALLBACK_GW" ]; then
                ip route replace default scope global via "$FALLBACK_GW" dev "$FALLBACK_DEV" 2>/dev/null
            else
                ip route replace default scope global dev "$FALLBACK_DEV" 2>/dev/null
            fi
        fi
        printf '%s\n' "$CURR_SIG" > "$ACTIVE_SIG_FILE"
    fi

    TOTAL_COMBINED_MBPS="$((SUM_RATE_TENTHS / 10)).$((SUM_RATE_TENTHS % 10))"

    cat << JSON > "$STATUS_FILE.tmp"
{
  "updated_at": $NOW,
  "active_count": $ONLINE_COUNT,
  "total_slots": $TOTAL_SLOTS,
  "mode": "$MODE",
  "combined_speed_mbps": $TOTAL_COMBINED_MBPS,
  "links": $LINKS_JSON
}
JSON
    mv -f "$STATUS_FILE.tmp" "$STATUS_FILE"

    sleep 5
done
