#!/bin/sh
# ==============================================================================
# OpenWrt Universal Router Role & Mesh Transition Engine
# Supports ALL 6 Roles across Qualcomm IPQ95xx & MediaTek Filogic models:
#   1) router    : Main Router (WAN, LAN, DHCP, NAT, Firewall, DNS, QoS, Mesh Controller)
#   2) mesh_node : Mesh Node (Push Join, SSID Sync, 802.11r/k/v Roaming, Backhaul)
#   3) ap        : Access Point (Standalone Non-Mesh LAN/Wi-Fi + ETH Backhaul)
#   4) repeater  : Wi-Fi Repeater (WWAN Uplink + relayd L2 Extender)
#   5) bridge    : Bridge (br-lan L2 Switch + WAN/LAN Port Map + 802.1Q VLAN)
#   6) wisp      : WISP (Wi-Fi WAN + NAT + Firewall + Local DHCP + Local Wi-Fi)
# ==============================================================================

TARGET_MODE="${1:-router}"
AP_IP_MODE="${2:-dhcp}"
STATIC_IP="${3:-}"
STATIC_MASK="${4:-255.255.255.0}"
STATIC_GW="${5:-}"
STATIC_DNS="${6:-}"
EXTRA_ARG1="${7:-}"
EXTRA_ARG2="${8:-}"

CFG="maxnet_mesh"
CFG_FILE="/etc/config/maxnet_mesh"

. /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
. /usr/lib/maxnet/wifi_reg_caps.sh 2>/dev/null || true

ensure_cfg() {
    if [ ! -f "$CFG_FILE" ]; then
        cat << 'EOF_MESH' > "$CFG_FILE"

config settings 'local'
	option mode 'router'
	option ap_ip_mode 'dhcp'
	option auto_sync_wifi '1'
	option roaming_enabled '1'
EOF_MESH
        chmod 600 "$CFG_FILE"
    fi
}

gen_hex32() {
    if command -v openssl >/dev/null 2>&1; then
        openssl rand -hex 32 2>/dev/null
    else
        head -c 32 /dev/urandom | hexdump -ve '1/1 "%02x"'
    fi
}

compute_mobility_domain() {
    local ctrl_id="$1"
    [ -z "$ctrl_id" ] && ctrl_id=$(uci -q get "${CFG}.local.device_id" || cat /sys/class/net/br-lan/address 2>/dev/null || echo "maxnet")
    printf 'maxnet-ft-domain-v1|%s' "$(printf '%s' "$ctrl_id" | tr 'A-Z' 'a-z')" | sha256sum 2>/dev/null | head -c 4
}

find_br_lan_device_sec() {
    local s
    s=$(uci -q show network | grep "\.name='br-lan'" | cut -d'.' -f2 | cut -d'=' -f1 | head -n1)
    [ -z "$s" ] && s="@device[0]"
    printf '%s' "$s"
}

get_all_physical_ports() {
    # Discover DSA/PPE switch ports safely without picking up CPU conduit eth0
    local ports="" p
    if [ -r /etc/board.json ] && command -v jq >/dev/null 2>&1; then
        ports=$(jq -r '[(.network.lan.ports // []), [(.network.wan.device // empty)]] | flatten | unique | .[]' /etc/board.json 2>/dev/null | tr '\n' ' ')
    fi
    if [ -z "$(printf '%s' "$ports" | tr -d ' ')" ]; then
        for p in lan1 lan2 lan3 lan4 lan5 wan; do
            [ -d "/sys/class/net/$p" ] && ports="$ports $p"
        done
    fi
    [ -z "$(printf '%s' "$ports" | tr -d ' ')" ] && ports="lan1 lan2 lan3 lan4 wan"
    printf '%s' "$ports" | xargs
}

get_default_lan_ports() {
    local ports=""
    if [ -r /etc/board.json ] && command -v jq >/dev/null 2>&1; then
        ports=$(jq -r '(.network.lan.ports // []) | .[]' /etc/board.json 2>/dev/null | tr '\n' ' ')
    fi
    if [ -z "$(printf '%s' "$ports" | tr -d ' ')" ]; then
        for p in lan1 lan2 lan3 lan4; do
            [ -d "/sys/class/net/$p" ] && ports="$ports $p"
        done
    fi
    [ -z "$(printf '%s' "$ports" | tr -d ' ')" ] && ports="lan1 lan2 lan3 lan4"
    printf '%s' "$ports" | xargs
}

snapshot_router_backup_once() {
    local cur_mode="$1"
    if [ "$cur_mode" != "router" ] && [ "$cur_mode" != "wisp" ]; then
        return 0
    fi
    if [ "$cur_mode" = "wisp" ] && [ -f /tmp/maxnet_repeater_subnet_shifted ]; then
        return 0
    fi
    local old_ips old_ip old_mask old_ign old_wan_proto old_wan_dis
    old_ips=$(uci -q get network.lan.ipaddr || echo "192.168.100.1")
    old_ip=$(printf '%s\n' "$old_ips" | tr ' ' '\n' | grep -v '^10\.0\.0\.254' | head -n1 | cut -d/ -f1)
    [ -z "$old_ip" ] && old_ip="192.168.100.1"
    old_mask=$(uci -q get network.lan.netmask || echo "255.255.255.0")
    old_ign=$(uci -q get dhcp.lan.ignore || echo "0")
    old_wan_proto=$(uci -q get network.wan.proto || echo "dhcp")
    old_wan_dis=$(uci -q get network.wan.disabled || echo "0")

    uci -q set "${CFG}.backup=backup"
    uci -q set "${CFG}.backup.lan_ip=$old_ip"
    uci -q set "${CFG}.backup.has_alias=0"
    uci -q set "${CFG}.backup.netmask=$old_mask"
    uci -q set "${CFG}.backup.dhcp_ignore=$old_ign"
    uci -q set "${CFG}.backup.wan_proto=$old_wan_proto"
    uci -q set "${CFG}.backup.wan_disabled=$old_wan_dis"
}

clear_bridge_vlans() {
    local dev_sec wan_zone_sec
    dev_sec=$(find_br_lan_device_sec)
    uci -q delete "network.${dev_sec}.vlan_filtering"
    for vsec in $(uci -q show network | sed -n 's/^network\.\([^=]*\)=bridge-vlan$/\1/p'); do
        uci -q delete "network.${vsec}"
    done
    uci -q set "network.lan.device=br-lan"
    # Clear stale secondary WAN port remapping when transitioning operating modes
    /sbin/ifdown wan_lan >/dev/null 2>&1 || true
    /sbin/ifdown wan_lan6 >/dev/null 2>&1 || true
    uci -q delete network.wan_lan 2>/dev/null || true
    uci -q delete network.wan_lan6 2>/dev/null || true
    for wan_zone_sec in $(uci -q show firewall 2>/dev/null | sed -n 's/^firewall\.\([^.=]*\)\.name=.\?wan.\?$/\1/p'); do
        uci -q del_list "firewall.${wan_zone_sec}.network=wan_lan" 2>/dev/null || true
        uci -q del_list "firewall.${wan_zone_sec}.network=wan_lan6" 2>/dev/null || true
    done
    uci -q commit firewall 2>/dev/null || true
    uci -q set "${CFG}.local.wan_port_mode=standard" 2>/dev/null || true
    rm -f /tmp/maxnet_wan_mode_pending /tmp/maxnet_wan_mode_rollback_done 2>/dev/null || true
}

apply_bridge_ports_list() {
    local dev_sec="$1"
    local req_ports="$2"
    uci -q delete "network.${dev_sec}.ports"
    for p in $req_ports; do
        case "$p" in
            wan|lan[0-9]|lan[0-9][0-9])
                uci -q add_list "network.${dev_sec}.ports=$p"
                ;;
        esac
    done
}

apply_upstream_ip_config() {
    local ip_mode="${1:-dhcp}"
    local s_ip="$2"
    local s_mask="${3:-255.255.255.0}"
    local s_gw="$4"
    local s_dns="$5"
    local role_name="${6:-ap}"

    uci -q delete network.lan.ipaddr
    uci -q delete network.lan.gateway
    uci -q delete network.lan.dns
    uci -q delete network.lan.hostname
    uci -q delete network.lan.ip6assign
    uci -q delete network.@globals[0].ula_prefix 2>/dev/null || uci -q delete network.globals.ula_prefix 2>/dev/null || true
    uci -q delete network.lan6
    uci -q delete network.wwan6
    uci -q delete dhcp.wwan
    uci -q delete dhcp.wwan6
    type remove_lan_failsafe_iface >/dev/null 2>&1 && remove_lan_failsafe_iface

    if [ "$ip_mode" = "static" ] && [ -n "$s_ip" ]; then
        uci -q set network.lan.proto='static'
        uci -q set network.lan.ipaddr="$s_ip"
        uci -q set network.lan.netmask="$s_mask"
        [ -n "$s_gw" ] && uci -q set network.lan.gateway="$s_gw"
        if [ -n "$s_dns" ]; then
            for s in $s_dns; do uci -q add_list "network.lan.dns=$s"; done
        elif [ -n "$s_gw" ]; then
            uci -q add_list "network.lan.dns=$s_gw"
            uci -q add_list "network.lan.dns=1.1.1.1"
        fi
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.ap_ip_mode=static"
        uci -q set "${CFG}.local.ap_static_ip=$s_ip"
    else
        local host_name
        host_name=$(uci -q get system.@system[0].hostname || echo "home-router")
        uci -q delete network.lan.netmask
        uci -q set network.lan.proto='dhcp'
        uci -q set network.lan.hostname="$host_name"
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.ap_ip_mode=dhcp"
        uci -q delete "${CFG}.local.ap_static_ip"
    fi

    # Enable IPv6 client management (DHCPv6 + SLAAC RA) on bridge roles
    uci -q set network.lan6=interface
    uci -q set network.lan6.device='@lan'
    uci -q set network.lan6.proto='dhcpv6'
    uci -q set network.lan6.reqaddress='try'
    uci -q set network.lan6.reqprefix='no'
    sysctl -w net.ipv6.conf.br-lan.accept_ra=2 >/dev/null 2>&1 || true

    uci -q set dhcp.lan.ignore='1'
    uci -q set dhcp.lan.dhcpv4='disabled'
    uci -q set dhcp.lan.ra='disabled'
    uci -q set dhcp.lan.dhcpv6='disabled'
    uci -q set dhcp.lan.ndp='disabled'
    uci -q delete dhcp.lan.force
    uci -q delete dhcp.lan.dhcp_option
    uci -q set "${CFG}.local.mode=$role_name"
}

restore_lan_dhcp_server() {
    local restore_ip restore_mask
    restore_ip=$(uci -q get "${CFG}.backup.lan_ip" || echo "192.168.100.1")
    [ -z "$restore_ip" ] && restore_ip="192.168.100.1"
    restore_mask=$(uci -q get "${CFG}.backup.netmask" || echo "255.255.255.0")
    [ -z "$restore_mask" ] && restore_mask="255.255.255.0"

    type remove_lan_failsafe_iface >/dev/null 2>&1 && remove_lan_failsafe_iface
    type flush_relayd_routing_tables >/dev/null 2>&1 && flush_relayd_routing_tables
    local cur_target_mode d_sec d_mod=0
    cur_target_mode=$(uci -q get "${CFG}.local.mode" 2>/dev/null || echo "")
    if [ "$cur_target_mode" = "repeater" ]; then
        for d_sec in $(uci -q show dropbear 2>/dev/null | sed -n 's/^dropbear\.\([^.=]*\)=dropbear$/\1/p'); do
            [ -n "$(uci -q get "dropbear.${d_sec}.Interface")" ] && { uci -q delete "dropbear.${d_sec}.Interface"; d_mod=1; }
            [ -n "$(uci -q get "dropbear.${d_sec}.DirectInterface")" ] && { uci -q delete "dropbear.${d_sec}.DirectInterface"; d_mod=1; }
        done
    else
        for d_sec in $(uci -q show dropbear 2>/dev/null | sed -n 's/^dropbear\.\([^.=]*\)=dropbear$/\1/p'); do
            [ "$(uci -q get "dropbear.${d_sec}.Interface")" != "lan" ] && {
                uci -q set "dropbear.${d_sec}.Interface=lan"
                d_mod=1
            }
        done
    fi
    if [ "$d_mod" -eq 1 ]; then
        uci -q commit dropbear
        /etc/init.d/dropbear restart >/dev/null 2>&1 || true
    fi
    uci -q delete network.lan6
    uci -q delete network.wwan6
    uci -q delete dhcp.wwan
    uci -q delete dhcp.wwan6
    uci -q delete network.lan.ipaddr
    uci -q delete network.lan.gateway
    uci -q delete network.lan.dns
    uci -q delete network.lan.hostname
    uci -q set network.lan.proto='static'
    uci -q set network.lan.ipaddr="$restore_ip"
    uci -q set network.lan.netmask="$restore_mask"
    uci -q set network.@globals[0].ula_prefix="$(uci -q get network.@globals[0].ula_prefix || uci -q get network.globals.ula_prefix || echo 'fd00::/48')" 2>/dev/null || true
    uci -q set network.lan.ip6assign='60'
    uci -q add_list network.lan.dns="1.1.1.1"
    uci -q add_list network.lan.dns="8.8.8.8"

    uci -q set dhcp.lan.ignore='0'
    uci -q set dhcp.lan.dhcpv4='server'
    uci -q set dhcp.lan.ra='hybrid'
    uci -q set dhcp.lan.dhcpv6='hybrid'
    uci -q set dhcp.lan.ndp='hybrid'
    uci -q set dhcp.lan.ra_slaac='1'
    uci -q set dhcp.lan.ra_default='1'
    uci -q set dhcp.lan.ra_mininterval='3'
    uci -q set dhcp.lan.ra_maxinterval='10'
    uci -q delete dhcp.lan.ra_flags 2>/dev/null || true
    uci -q add_list dhcp.lan.ra_flags='other-config'
    uci -q set dhcp.wan_usb6=dhcp
    uci -q set dhcp.wan_usb6.interface='wan_usb6'
    uci -q set dhcp.wan_usb6.master='1'
    uci -q set dhcp.wan_usb6.ra='relay'
    uci -q set dhcp.wan_usb6.dhcpv6='relay'
    uci -q set dhcp.wan_usb6.ndp='relay'
    uci -q set dhcp.wan_usb6.ignore='1'
    uci -q delete dhcp.lan.dns 2>/dev/null || true
    uci -q set dhcp.lan.force='1'
    if type sync_lan_dhcp_options >/dev/null 2>&1; then
        sync_lan_dhcp_options "$restore_ip"
    else
        uci -q delete dhcp.lan.dhcp_option
        uci -q add_list dhcp.lan.dhcp_option="3,$restore_ip"
        uci -q add_list dhcp.lan.dhcp_option="6,$restore_ip,1.1.1.1,8.8.8.8"
    fi
}

hostapd_supports_opt() {
    local opt="$1" bin=""
    [ -e /usr/sbin/wpad ] && bin=/usr/sbin/wpad
    [ -z "$bin" ] && [ -e /usr/sbin/hostapd ] && bin=/usr/sbin/hostapd
    [ -n "$bin" ] && tr '\0' '\n' < "$bin" 2>/dev/null | grep -Fxq "$opt"
}

set_local_roaming_state() {
    local enable="$1"
    local mob_dom="$2"
    local bss_ok=0
    hostapd_supports_opt "bss_transition" && bss_ok=1
    [ -z "$mob_dom" ] && mob_dom=$(compute_mobility_domain "$(uci -q get ${CFG}.local.paired_controller_id || uci -q get ${CFG}.local.device_id)")
    for sec in default_radio0 default_radio1; do
        uci -q get "wireless.${sec}" >/dev/null 2>&1 || continue
        local enc
        enc=$(uci -q get "wireless.${sec}.encryption" || echo "none")
        if [ "$enable" = "1" ]; then
            if [ "$enc" != "none" ] && [ -n "$enc" ]; then
                uci -q set "wireless.${sec}.ieee80211r=1"
                uci -q set "wireless.${sec}.ft_over_ds=1"
                uci -q set "wireless.${sec}.ft_psk_generate_local=1"
                uci -q set "wireless.${sec}.mobility_domain=$mob_dom"
            else
                uci -q set "wireless.${sec}.ieee80211r=0"
            fi
            uci -q set "wireless.${sec}.ieee80211k=1"
            uci -q set "wireless.${sec}.rrm_neighbor_report=1"
            uci -q set "wireless.${sec}.rrm_beacon_report=1"
            if [ "$bss_ok" -eq 1 ]; then
                uci -q set "wireless.${sec}.bss_transition=1"
            else
                uci -q delete "wireless.${sec}.bss_transition"
            fi
        else
            uci -q set "wireless.${sec}.ieee80211r=0"
        fi
    done
    uci -q commit wireless
}

clear_repeater_relay() {
    uci -q delete network.repeater_bridge
    type flush_relayd_routing_tables >/dev/null 2>&1 && flush_relayd_routing_tables
    if uci -q get wireless.wwan >/dev/null 2>&1; then
        uci -q set wireless.wwan.disabled='1'
    fi
    for _rap in $(uci -q show wireless 2>/dev/null | sed -n 's/^wireless\.\([^.=]*\)=wifi-iface$/\1/p'); do
        [ "$(uci -q get "wireless.${_rap}.mode" 2>/dev/null || echo ap)" = "sta" ] && continue
        [ "$(uci -q get "wireless.${_rap}.disassoc_low_ack")" = "0" ] && uci -q set "wireless.${_rap}.disassoc_low_ack=1"
    done
    for _rd in $(uci -q show wireless 2>/dev/null | sed -n 's/^wireless\.\([^.=]*\)=wifi-device$/\1/p'); do
        [ "$(uci -q get "wireless.${_rd}.band" 2>/dev/null || true)" = "5g" ] || continue
        [ "$(uci -q get "wireless.${_rd}.he_mu_beamformer")" = "0" ] && uci -q set "wireless.${_rd}.he_mu_beamformer=1"
        [ "$(uci -q get "wireless.${_rd}.he_bss_color")" = "42" ] && uci -q delete "wireless.${_rd}.he_bss_color"
    done
    uci -q commit wireless
}

ensure_wan_firewall_nat() {
    local masq_val="$1"
    local wan_z
    wan_z=$(uci -q show firewall | sed -n "s/^firewall\.\(@zone\[[0-9]*\]\)\.name='wan'$/\1/p" | head -n1)
    [ -z "$wan_z" ] && wan_z="@zone[1]"
    if uci -q get "firewall.${wan_z}" >/dev/null 2>&1; then
        uci -q set "firewall.${wan_z}.masq=$masq_val"
        uci -q set "firewall.${wan_z}.masq6=$masq_val"
        if [ "$masq_val" = "1" ]; then
            uci -q set "firewall.${wan_z}.mtu_fix=1"
        fi
        uci -q commit firewall
    fi
}

ensure_cfg
CUR_MODE=$(uci -q get "${CFG}.local.mode" || echo "router")
DEV_SEC=$(find_br_lan_device_sec)

case "$TARGET_MODE" in
    set_ap_ip|set_node_ip)
        KEEP_MODE="$CUR_MODE"
        case "$KEEP_MODE" in
            mesh_node|ap|bridge|repeater) ;;
            *) KEEP_MODE="mesh_node" ;;
        esac
        if [ "$KEEP_MODE" = "repeater" ]; then
            if [ "$AP_IP_MODE" = "static" ] && [ -n "$STATIC_IP" ]; then
                uci -q set "${CFG}.backup=backup"
                uci -q set "${CFG}.backup.lan_ip=$STATIC_IP"
                uci -q set "${CFG}.backup.netmask=${STATIC_MASK:-255.255.255.0}"
                uci -q commit "$CFG"
            fi
            [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
            clear_repeater_relay
            restore_lan_dhcp_server
            uci -q commit network
            uci -q commit dhcp
            /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
            /etc/init.d/network reload >/dev/null 2>&1 || true
            exit 0
        fi
        apply_upstream_ip_config "$AP_IP_MODE" "$STATIC_IP" "$STATIC_MASK" "$STATIC_GW" "$STATIC_DNS" "$KEEP_MODE"
        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        if [ "$AP_IP_MODE" = "dhcp" ] && type ensure_lan_failsafe_iface >/dev/null 2>&1; then
            ( sleep 15; ensure_lan_failsafe_iface ) </dev/null >/dev/null 2>&1 &
        fi
        exit 0
        ;;

    set_roaming)
        ROAM_FLAG="${AP_IP_MODE:-1}"
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.roaming_enabled=$ROAM_FLAG"
        uci -q commit "$CFG"
        chmod 600 "$CFG_FILE"
        set_local_roaming_state "$ROAM_FLAG" ""
        /sbin/wifi reload >/dev/null 2>&1 || true
        exit 0
        ;;

    set_bridge_vlan)
        # AP_IP_MODE=stp(0|1), STATIC_IP=ports, STATIC_MASK=vlan_en(0|1), STATIC_GW=vid, STATIC_DNS=tagged_ports, EXTRA_ARG1=untagged_ports
        STP_VAL="${AP_IP_MODE:-0}"
        BR_PORTS="${STATIC_IP:-$(get_all_physical_ports)}"
        VLAN_EN="${STATIC_MASK:-0}"
        VLAN_ID="${STATIC_GW:-1}"
        TAGGED_PORTS="${STATIC_DNS:-}"
        UNTAGGED_PORTS="${EXTRA_ARG1:-$BR_PORTS}"

        clear_bridge_vlans
        uci -q set "network.${DEV_SEC}.stp=$STP_VAL"
        apply_bridge_ports_list "$DEV_SEC" "$BR_PORTS"
        uci -q set "${CFG}.bridge=bridge_cfg"
        uci -q set "${CFG}.bridge.stp=$STP_VAL"
        uci -q set "${CFG}.bridge.ports=$BR_PORTS"
        uci -q set "${CFG}.bridge.vlan_enabled=$VLAN_EN"
        uci -q set "${CFG}.bridge.vlan_id=$VLAN_ID"
        uci -q set "${CFG}.bridge.tagged_ports=$TAGGED_PORTS"
        uci -q set "${CFG}.bridge.untagged_ports=$UNTAGGED_PORTS"

        if [ "$VLAN_EN" = "1" ] && [ -n "$VLAN_ID" ]; then
            uci -q set "network.${DEV_SEC}.vlan_filtering=1"
            uci -q set "network.br_vlan_mgmt=bridge-vlan"
            uci -q set "network.br_vlan_mgmt.device=br-lan"
            uci -q set "network.br_vlan_mgmt.vlan=$VLAN_ID"
            for p in $BR_PORTS; do
                if printf ' %s ' "$TAGGED_PORTS" | grep -q " $p "; then
                    uci -q add_list "network.br_vlan_mgmt.ports=${p}:t"
                elif printf ' %s ' "$UNTAGGED_PORTS" | grep -q " $p "; then
                    uci -q add_list "network.br_vlan_mgmt.ports=${p}:u*"
                fi
            done
            uci -q set "network.lan.device=br-lan.${VLAN_ID}"
        fi
        uci -q commit "$CFG"
        uci -q commit network
        chmod 600 "$CFG_FILE"
        /etc/init.d/network reload >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        exit 0
        ;;

    mesh_node)
        snapshot_router_backup_once "$CUR_MODE"
        clear_bridge_vlans
        clear_repeater_relay

        SECRET=$(uci -q get "${CFG}.local.pairing_secret")
        if [ -z "$SECRET" ] || [ "${#SECRET}" -lt 64 ]; then
            SECRET=$(gen_hex32)
            uci -q set "${CFG}.local=settings"
            uci -q set "${CFG}.local.pairing_secret=$SECRET"
        fi
        ALL_PORTS=$(get_all_physical_ports)
        apply_bridge_ports_list "$DEV_SEC" "$ALL_PORTS"
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
        uci -q get wireless.wwan >/dev/null 2>&1 && uci -q set wireless.wwan.disabled='1' && uci -q commit wireless
        type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '0' || ensure_wan_firewall_nat '0'
        type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'mesh_node'

        apply_upstream_ip_config "$AP_IP_MODE" "$STATIC_IP" "$STATIC_MASK" "$STATIC_GW" "$STATIC_DNS" "mesh_node"
        uci -q set "${CFG}.local.auto_sync_wifi=1"
        [ -z "$(uci -q get ${CFG}.local.roaming_enabled)" ] && uci -q set "${CFG}.local.roaming_enabled=1"
        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"

        set_local_roaming_state "$(uci -q get ${CFG}.local.roaming_enabled || echo 1)" ""
        brctl addif br-lan wan 2>/dev/null || true
        ip link set dev wan up 2>/dev/null || true
        /sbin/ifdown wan >/dev/null 2>&1 || true
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        ( sleep 1; ip -6 addr flush dev br-lan scope global deprecated 2>/dev/null || true ) </dev/null >/dev/null 2>&1 &
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
        type reconcile_radio_after_mode_leave >/dev/null 2>&1 && reconcile_radio_after_mode_leave >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        type schedule_5g_post_apply_verify >/dev/null 2>&1 && schedule_5g_post_apply_verify
        if [ "$AP_IP_MODE" = "dhcp" ] && type ensure_lan_failsafe_iface >/dev/null 2>&1; then
            ( sleep 15; ensure_lan_failsafe_iface ) </dev/null >/dev/null 2>&1 &
        fi
        ( sleep 3; curl -sS --max-time 4 "http://127.0.0.1:7682/mesh/local/join_now" >/dev/null 2>&1 || true ) </dev/null >/dev/null 2>&1 &
        ;;

    ap)
        snapshot_router_backup_once "$CUR_MODE"
        clear_bridge_vlans
        clear_repeater_relay

        ALL_PORTS=$(get_all_physical_ports)
        apply_bridge_ports_list "$DEV_SEC" "$ALL_PORTS"
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
        uci -q get wireless.wwan >/dev/null 2>&1 && uci -q set wireless.wwan.disabled='1' && uci -q commit wireless
        type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '0' || ensure_wan_firewall_nat '0'
        type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'ap'

        # Standalone Access Point does NOT mesh-sync with any Main Router
        uci -q delete "${CFG}.local.paired_controller_id"
        uci -q delete "${CFG}.local.paired_controller_name"
        uci -q delete "${CFG}.local.paired_controller_ip"
        uci -q set "${CFG}.local.auto_sync_wifi=0"

        apply_upstream_ip_config "$AP_IP_MODE" "$STATIC_IP" "$STATIC_MASK" "$STATIC_GW" "$STATIC_DNS" "ap"
        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"

        brctl addif br-lan wan 2>/dev/null || true
        ip link set dev wan up 2>/dev/null || true
        /sbin/ifdown wan >/dev/null 2>&1 || true
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        ( sleep 1; ip -6 addr flush dev br-lan scope global deprecated 2>/dev/null || true ) </dev/null >/dev/null 2>&1 &
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
        type reconcile_radio_after_mode_leave >/dev/null 2>&1 && reconcile_radio_after_mode_leave >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        type schedule_5g_post_apply_verify >/dev/null 2>&1 && schedule_5g_post_apply_verify
        if [ "$AP_IP_MODE" = "dhcp" ] && type ensure_lan_failsafe_iface >/dev/null 2>&1; then
            ( sleep 15; ensure_lan_failsafe_iface ) </dev/null >/dev/null 2>&1 &
        fi
        ;;

    bridge)
        snapshot_router_backup_once "$CUR_MODE"
        clear_bridge_vlans
        clear_repeater_relay

        ALL_PORTS=$(uci -q get "${CFG}.bridge.ports" || get_all_physical_ports)
        STP_VAL=$(uci -q get "${CFG}.bridge.stp" || echo "0")
        uci -q set "network.${DEV_SEC}.stp=$STP_VAL"
        apply_bridge_ports_list "$DEV_SEC" "$ALL_PORTS"
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
        uci -q get wireless.wwan >/dev/null 2>&1 && uci -q set wireless.wwan.disabled='1' && uci -q commit wireless
        type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '0' || ensure_wan_firewall_nat '0'
        type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'bridge'

        uci -q delete "${CFG}.local.paired_controller_id"
        uci -q delete "${CFG}.local.paired_controller_name"
        uci -q delete "${CFG}.local.paired_controller_ip"

        apply_upstream_ip_config "$AP_IP_MODE" "$STATIC_IP" "$STATIC_MASK" "$STATIC_GW" "$STATIC_DNS" "bridge"
        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"

        # Re-apply saved VLAN config if previously enabled
        if [ "$(uci -q get ${CFG}.bridge.vlan_enabled)" = "1" ]; then
            "$0" set_bridge_vlan "$STP_VAL" "$ALL_PORTS" "1" \
                "$(uci -q get ${CFG}.bridge.vlan_id || echo 1)" \
                "$(uci -q get ${CFG}.bridge.tagged_ports || echo wan)" \
                "$(uci -q get ${CFG}.bridge.untagged_ports || echo lan1 lan2 lan3 lan4)"
            exit 0
        fi
        brctl addif br-lan wan 2>/dev/null || true
        ip link set dev wan up 2>/dev/null || true
        /sbin/ifdown wan >/dev/null 2>&1 || true
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        ( sleep 1; ip -6 addr flush dev br-lan scope global deprecated 2>/dev/null || true ) </dev/null >/dev/null 2>&1 &
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
        type reconcile_radio_after_mode_leave >/dev/null 2>&1 && reconcile_radio_after_mode_leave >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        type schedule_5g_post_apply_verify >/dev/null 2>&1 && schedule_5g_post_apply_verify
        if [ "$AP_IP_MODE" = "dhcp" ] && type ensure_lan_failsafe_iface >/dev/null 2>&1; then
            ( sleep 15; ensure_lan_failsafe_iface ) </dev/null >/dev/null 2>&1 &
        fi
        ;;

    repeater)
        snapshot_router_backup_once "$CUR_MODE"
        clear_bridge_vlans

        LAN_PORTS=$(get_default_lan_ports)
        apply_bridge_ports_list "$DEV_SEC" "$LAN_PORTS"
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
        uci -q delete "${CFG}.local.paired_controller_id"
        uci -q delete "${CFG}.local.paired_controller_name"
        uci -q delete "${CFG}.local.paired_controller_ip"
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.mode=repeater"
        uci -q commit "$CFG"
        chmod 600 "$CFG_FILE"

        brctl delif br-lan wan 2>/dev/null || true
        /sbin/ifdown wan >/dev/null 2>&1 || true

        WWAN_UP=$(ubus -t 2 call network.interface.wwan status 2>/dev/null | jq -r '.up // false' 2>/dev/null)
        WWAN_IP=$(ubus -t 2 call network.interface.wwan status 2>/dev/null | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
        WWAN_DIS=$(uci -q get wireless.wwan.disabled || echo "0")

        if { [ "$CUR_MODE" = "wisp" ] || [ "$CUR_MODE" = "repeater" ]; } && \
           [ "$WWAN_DIS" != "1" ] && [ "$WWAN_UP" = "true" ] && [ -n "$WWAN_IP" ] && [ "$WWAN_IP" != "null" ] && \
           command -v relayd >/dev/null 2>&1 && type apply_repeater_bridge_live >/dev/null 2>&1; then
            # Stage 2: Uplink already up (e.g. WISP -> Repeater); activate L2 relayd cleanly
            apply_repeater_bridge_live 0 >/dev/null 2>&1 || true
        else
            # Stage 1 Safe State: NEVER wipe LAN IP or DHCP before user scans & connects Wi-Fi!
            clear_repeater_relay
            [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
            rm -f /tmp/maxnet_repeater_active_ip /tmp/maxnet_repeater_subnet_shifted 2>/dev/null || true
            if [ "$CUR_MODE" != "repeater" ] && uci -q get wireless.wwan >/dev/null 2>&1; then
                uci -q set wireless.wwan.disabled='1'
                uci -q commit wireless
            fi
            restore_lan_dhcp_server
            type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '0' || ensure_wan_firewall_nat '0'
            type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'repeater'
            uci -q commit network
            uci -q commit dhcp
            /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
            /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
            /etc/init.d/network reload >/dev/null 2>&1 || true
            /etc/init.d/firewall reload >/dev/null 2>&1 || true
            /sbin/wifi reload >/dev/null 2>&1 || true
        fi
        ;;

    wisp)
        snapshot_router_backup_once "$CUR_MODE"
        clear_bridge_vlans
        clear_repeater_relay
        [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
        rm -f /tmp/maxnet_repeater_active_ip 2>/dev/null || true
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.mode=wisp"
        uci -q commit "$CFG"
        restore_lan_dhcp_server

        LAN_PORTS=$(get_default_lan_ports)
        apply_bridge_ports_list "$DEV_SEC" "$LAN_PORTS"
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
        uci -q set network.wwan6=interface
        uci -q set network.wwan6.device='@wwan'
        uci -q set network.wwan6.proto='dhcpv6'
        uci -q set network.wwan6.reqaddress='try'
        uci -q set network.wwan6.reqprefix='auto'
        uci -q set dhcp.wwan6=dhcp
        uci -q set dhcp.wwan6.interface='wwan6'
        uci -q set dhcp.wwan6.master='1'
        uci -q set dhcp.wwan6.ra='relay'
        uci -q set dhcp.wwan6.dhcpv6='relay'
        uci -q set dhcp.wwan6.ndp='relay'
        uci -q set dhcp.wwan6.ignore='1'
        type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '1' || ensure_wan_firewall_nat '1'
        type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'wisp'

        if [ "$CUR_MODE" != "wisp" ] && [ "$CUR_MODE" != "repeater" ] && uci -q get wireless.wwan >/dev/null 2>&1; then
            uci -q set wireless.wwan.disabled='1'
            uci -q commit wireless
        fi

        uci -q delete "${CFG}.local.paired_controller_id"
        uci -q delete "${CFG}.local.paired_controller_name"
        uci -q delete "${CFG}.local.paired_controller_ip"

        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"

        brctl delif br-lan wan 2>/dev/null || true
        /sbin/ifdown wan >/dev/null 2>&1 || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        /sbin/ifup wwan >/dev/null 2>&1 || true
        /sbin/ifup wwan6 >/dev/null 2>&1 || true
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
        WWAN_UP=$(ubus -t 2 call network.interface.wwan status 2>/dev/null | jq -r '.up // false' 2>/dev/null)
        if [ "$WWAN_UP" = "true" ]; then
            ACTION=ifup INTERFACE=wwan sh /etc/hotplug.d/iface/40-maxnet-wwan >/dev/null 2>&1 || true
        fi
        ;;

    router|*)
        clear_bridge_vlans
        clear_repeater_relay
        [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
        rm -f /tmp/maxnet_repeater_active_ip /tmp/maxnet_repeater_subnet_shifted /tmp/maxnet_wifi_connect_pending 2>/dev/null || true
        if uci -q get wireless.wwan >/dev/null 2>&1; then
            uci -q set wireless.wwan.disabled='1'
            uci -q commit wireless
        fi
        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.mode=router"
        uci -q commit "$CFG"
        restore_lan_dhcp_server

        LAN_PORTS=$(get_default_lan_ports)
        apply_bridge_ports_list "$DEV_SEC" "$LAN_PORTS"
        RESTORE_WAN_PROTO=$(uci -q get "${CFG}.backup.wan_proto" || echo "dhcp")
        [ -z "$RESTORE_WAN_PROTO" ] && RESTORE_WAN_PROTO="dhcp"
        uci -q delete network.wan.disabled
        uci -q delete network.wan6.disabled
        uci -q set network.wan6.proto='dhcpv6'
        uci -q set network.wan6.reqaddress='try'
        uci -q set network.wan6.reqprefix='auto'
        uci -q set network.wan.proto="$RESTORE_WAN_PROTO"
        type set_wwan_firewall_zone >/dev/null 2>&1 && set_wwan_firewall_zone 'wan' '1' || ensure_wan_firewall_nat '1'
        type sync_flow_offload_for_mode >/dev/null 2>&1 && sync_flow_offload_for_mode 'router'

        uci -q set "${CFG}.local=settings"
        uci -q set "${CFG}.local.mode=router"
        uci -q set "${CFG}.local.auto_sync_wifi=1"
        [ -z "$(uci -q get ${CFG}.local.roaming_enabled)" ] && uci -q set "${CFG}.local.roaming_enabled=1"
        uci -q delete "${CFG}.local.paired_controller_id"
        uci -q delete "${CFG}.local.paired_controller_name"
        uci -q delete "${CFG}.local.paired_controller_ip"

        uci -q commit "$CFG"
        uci -q commit network
        uci -q commit dhcp
        chmod 600 "$CFG_FILE"

        brctl delif br-lan wan 2>/dev/null || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
        /sbin/ifup wan >/dev/null 2>&1 || true
        /sbin/ifup wan6 >/dev/null 2>&1 || true
        /sbin/ifup wan_usb6 >/dev/null 2>&1 || true
        /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
        /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
        type reconcile_radio_after_mode_leave >/dev/null 2>&1 && reconcile_radio_after_mode_leave >/dev/null 2>&1 || true
        /sbin/wifi reload >/dev/null 2>&1 || true
        type schedule_5g_post_apply_verify >/dev/null 2>&1 && schedule_5g_post_apply_verify
        ;;
esac

type sync_router_identity_hosts >/dev/null 2>&1 && ( sleep 2; sync_router_identity_hosts ) </dev/null >/dev/null 2>&1 &

exit 0
