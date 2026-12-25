#!/bin/sh
# Shared network inspection helpers for OpenWrt CGI scripts and daemons.

get_runtime_lan_ip() {
    local ip mode rep_ip
    mode=$(uci -q get maxnet_mesh.local.mode 2>/dev/null)
    if [ "$mode" = "repeater" ] && [ "$(uci -q get network.repeater_bridge.proto 2>/dev/null)" = "relay" ]; then
        rep_ip=$(cat /tmp/maxnet_repeater_active_ip 2>/dev/null | tr -d '[:space:]')
        [ -n "$rep_ip" ] || rep_ip=$(uci -q get network.repeater_bridge.ipaddr 2>/dev/null | awk '{print $1}' | cut -d/ -f1)
        if [ -n "$rep_ip" ]; then
            printf '%s' "$rep_ip"
            return 0
        fi
    fi
    ip=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / && $2 !~ /^10\.0\.0\.254\// {print $2; exit}' | cut -d/ -f1)
    [ -z "$ip" ] && ip=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2; exit}' | cut -d/ -f1)
    [ -z "$ip" ] && ip=$(uci -q get network.lan.ipaddr 2>/dev/null | awk '{print $1}' | cut -d/ -f1)
    [ -z "$ip" ] && ip="192.168.100.1"
    printf '%s' "$ip"
}

get_runtime_lan_prefix() {
    local ip pfx mask mode
    ip="${1:-$(get_runtime_lan_ip)}"
    pfx=$(ip -4 -o addr show 2>/dev/null | awk -v ip="$ip" '$4 ~ ("^" ip "/") {split($4,a,"/"); print a[2]; exit}')
    if [ -z "$pfx" ]; then
        mode=$(uci -q get maxnet_mesh.local.mode 2>/dev/null)
        if [ "$mode" = "repeater" ]; then
            mask=$(uci -q get network.repeater_bridge.netmask 2>/dev/null)
        fi
        [ -n "$mask" ] || mask=$(uci -q get network.lan.netmask 2>/dev/null)
        pfx=$(mask_to_prefix "${mask:-255.255.255.0}")
    fi
    case "$pfx" in
        [1-9]|[12][0-9]|3[0-2]) ;;
        *) pfx=24 ;;
    esac
    printf '%s' "$pfx"
}

get_runtime_lan_cidr() {
    local pfx="${1:-}" ip="${2:-}"
    [ -n "$ip" ] || ip=$(get_runtime_lan_ip)
    if [ -n "$pfx" ]; then
        pfx=$(mask_to_prefix "$pfx")
    else
        pfx=$(get_runtime_lan_prefix "$ip")
    fi
    ipv4_calc_cidr "$ip" "$pfx"
}

# Detect router's active non-deprecated global unicast (2000::/3) IPv6 address at runtime.
get_runtime_public_ipv6() {
    local wan_dev="" cand="" ifc=""
    wan_dev=$(ip route show default 2>/dev/null | awk 'NR==1 {for (i=1;i<=NF;i++) if ($i=="dev") {print $(i+1); exit}}')
    [ -z "$wan_dev" ] && wan_dev=$(ip -6 route show default 2>/dev/null | awk 'NR==1 {for (i=1;i<=NF;i++) if ($i=="dev") {print $(i+1); exit}}')
    for ifc in $wan_dev br-lan $(ls /sys/class/net 2>/dev/null); do
        [ -n "$ifc" ] && [ -d "/sys/class/net/$ifc" ] || continue
        case "$ifc" in lo|tailscale*|tun*|tap*|sit*) continue ;; esac
        cand=$(ip -6 addr show dev "$ifc" scope global -deprecated 2>/dev/null | awk '/inet6 [23][0-9a-f:]+/ {sub(/\/.*/,"",$2); print $2; exit}')
        [ -z "$cand" ] && cand=$(ip -6 addr show dev "$ifc" scope global 2>/dev/null | awk '/inet6 [23][0-9a-f:]+/ {sub(/\/.*/,"",$2); print $2; exit}')
        if [ -n "$cand" ]; then
            printf '%s' "$cand"
            return 0
        fi
    done
    return 1
}

# Ensure global unicast IPv6 forwarding from WAN to LAN clients and native non-NAT66 P2P routing are configured.
ensure_global_ipv6_forward_rule() {
    local changed=0 wan_z=""
    command -v uci >/dev/null 2>&1 || return 1
    uci -q get firewall.@zone[1] >/dev/null 2>&1 || return 1
    wan_z="@zone[1]"
    if [ ! -f /etc/maxnet_fw_p2p_init ]; then
        if [ "$(uci -q get firewall.${wan_z}.masq6 2>/dev/null)" = "1" ]; then
            uci -q set "firewall.${wan_z}.masq6=0"
            changed=1
        fi
        touch /etc/maxnet_fw_p2p_init 2>/dev/null || true
    fi
    if [ "$(uci -q get firewall.ipv6_p2p_nat.path 2>/dev/null)" != "/usr/lib/maxnet/fw4_ipv6_p2p.sh" ]; then
        uci -q set firewall.ipv6_p2p_nat=include
        uci -q set firewall.ipv6_p2p_nat.type='script'
        uci -q set firewall.ipv6_p2p_nat.path='/usr/lib/maxnet/fw4_ipv6_p2p.sh'
        uci -q set firewall.ipv6_p2p_nat.fw4_compatible='1'
        uci -q set firewall.ipv6_p2p_nat.enabled='1'
        changed=1
    fi
    if ! uci -q get firewall.maxnet_global_v6_fwd >/dev/null 2>&1; then
        uci -q set firewall.maxnet_global_v6_fwd=rule
        uci -q set firewall.maxnet_global_v6_fwd.name='Allow-Global-IPv6-Forward'
        uci -q set firewall.maxnet_global_v6_fwd.src='wan'
        uci -q set firewall.maxnet_global_v6_fwd.dest='lan'
        uci -q delete firewall.maxnet_global_v6_fwd.proto 2>/dev/null || true
        uci -q add_list firewall.maxnet_global_v6_fwd.proto='tcp'
        uci -q add_list firewall.maxnet_global_v6_fwd.proto='udp'
        uci -q add_list firewall.maxnet_global_v6_fwd.proto='icmp'
        uci -q set firewall.maxnet_global_v6_fwd.dest_ip='2000::/3'
        uci -q set firewall.maxnet_global_v6_fwd.family='ipv6'
        uci -q set firewall.maxnet_global_v6_fwd.target='ACCEPT'
        uci -q set firewall.maxnet_global_v6_fwd.enabled='1'
        changed=1
    fi
    if [ "$changed" -eq 1 ]; then
        uci commit firewall 2>/dev/null || true
        return 0
    fi
    return 1
}

# Keep Personal Cloud storage port reachable over WAN IPv6 only when storage sharing is enabled.
sync_dufs_firewall_rule() {
    local enabled="${1:-false}" port="${2:-5000}" changed=0 want_en="0"
    command -v uci >/dev/null 2>&1 || return 0
    uci -q get firewall.@zone[1] >/dev/null 2>&1 || return 0
    case "$port" in ''|*[!0-9]*) port=5000 ;; esac
    [ "$enabled" = "true" ] && want_en="1"
    if [ "$(uci -q get firewall.maxnet_storage_v6.enabled 2>/dev/null)" != "$want_en" ] || \
       [ "$(uci -q get firewall.maxnet_storage_v6.dest_port 2>/dev/null)" != "$port" ] || \
       [ "$(uci -q get firewall.maxnet_storage_v6.target 2>/dev/null)" != "ACCEPT" ]; then
        uci -q set firewall.maxnet_storage_v6=rule
        uci -q set firewall.maxnet_storage_v6.name='Allow-Storage-IPv6'
        uci -q set firewall.maxnet_storage_v6.src='wan'
        uci -q set firewall.maxnet_storage_v6.proto='tcp'
        uci -q set firewall.maxnet_storage_v6.dest_port="$port"
        uci -q set firewall.maxnet_storage_v6.family='ipv6'
        uci -q set firewall.maxnet_storage_v6.target='ACCEPT'
        uci -q set firewall.maxnet_storage_v6.enabled="$want_en"
        uci commit firewall 2>/dev/null || true
        changed=1
    fi
    if ensure_global_ipv6_forward_rule; then
        changed=1
    fi
    if [ "$changed" -eq 1 ] && [ -x /etc/init.d/firewall ]; then
        /etc/init.d/firewall reload >/dev/null 2>&1 || true
    fi
}

# Emit space-separated "<port_no>=<label>:<is_wifi>" pairs read dynamically from sysfs brport.
get_bridge_port_map() {
    local br="${1:-br-lan}" out="" p phex pdec ifname label is_wifi
    for p in "/sys/class/net/$br/brif"/*; do
        [ -r "$p/port_no" ] || continue
        phex=$(cat "$p/port_no" 2>/dev/null)
        pdec=$(printf '%d' "$phex" 2>/dev/null || echo "")
        [ -n "$pdec" ] || continue
        ifname=$(basename "$p")
        is_wifi=0
        case "$ifname" in
            lan[0-9]*)
                label="LAN_${ifname#lan}"
                ;;
            wan*)
                label="WAN_Port"
                ;;
            phy*|wlan*|ath*|wl*)
                label="WiFi"
                is_wifi=1
                ;;
            *)
                label="$ifname"
                ;;
        esac
        out="${out}${out:+ }${pdec}=${label}:${is_wifi}"
    done
    printf '%s' "$out"
}

# Keep /etc/hosts and avahi-daemon aligned with the active router role and runtime IP.
sync_router_identity_hosts() {
    local explicit_ip="${1:-}" mode host h_lower lan_ip avahi_if="br-lan" wwan_json w_ip w_if
    mode=$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")
    [ -n "$mode" ] || mode="router"
    host=$(uci -q get system.@system[0].hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null || echo "home-router")
    host=$(printf '%s' "$host" | tr -cd 'a-zA-Z0-9.-')
    [ -n "$host" ] || host="OpenWrt"
    h_lower=$(printf '%s' "$host" | tr 'A-Z' 'a-z')

    lan_ip="$explicit_ip"
    [ -n "$lan_ip" ] || lan_ip=$(get_runtime_lan_ip 2>/dev/null || echo "192.168.100.1")

    if [ "$mode" = "repeater" ]; then
        wwan_json=$(ubus -t 2 call network.interface.wwan status 2>/dev/null)
        w_ip=$(printf '%s' "$wwan_json" | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
        w_if=$(printf '%s' "$wwan_json" | jq -r '.l3_device // .device // empty' 2>/dev/null)
        if [ -n "$w_ip" ] && [ "$w_ip" != "null" ]; then
            case "$lan_ip" in
                ""|192.168.254.1|172.30.254.1|10.254.254.1) lan_ip="$w_ip" ;;
            esac
            [ -n "$w_if" ] && [ -d "/sys/class/net/$w_if" ] && avahi_if="$w_if"
        fi
    fi

    awk -v hl="$h_lower" '
        /^127\.0\.0\.1[[:space:]]/ || /^::1[[:space:]]/ || /^ff02::/ { print; next }
        {
            low = tolower($0)
            if (low ~ /(maxnet\.lan|maxnet\.local|maxnet-gateway|smb\.lan|smb\.local|disk\.lan|disk\.local)/) next
            if (hl != "" && index(low, " " hl ".lan") > 0) next
            if (NF >= 2) print
        }
    ' /etc/hosts 2>/dev/null > "/tmp/hosts.maxnet.tmp.$$" || true
    if ! grep -q '^127\.0\.0\.1' "/tmp/hosts.maxnet.tmp.$$" 2>/dev/null; then
        printf '127.0.0.1 localhost\n::1 localhost ip6-localhost ip6-loopback\nff02::1 ip6-allnodes\nff02::2 ip6-allrouters\n' > "/tmp/hosts.maxnet.tmp.$$"
    fi

    if [ "$mode" = "router" ] || [ "$mode" = "wisp" ] || { [ "$mode" = "repeater" ] && [ "$avahi_if" != "br-lan" ]; }; then
        if [ "$h_lower" = "maxnet" ]; then
            printf '%s openwrt.lan %s maxnet smb.lan disk.lan\n' "$lan_ip" "$host" >> "/tmp/hosts.maxnet.tmp.$$"
        else
            printf '%s %s.lan %s openwrt.lan maxnet smb.lan disk.lan\n' "$lan_ip" "$h_lower" "$host" >> "/tmp/hosts.maxnet.tmp.$$"
        fi
    elif [ "$(uci -q get network.lan.proto 2>/dev/null)" = "static" ] && [ -n "$lan_ip" ]; then
        printf '%s %s.lan %s\n' "$lan_ip" "$h_lower" "$host" >> "/tmp/hosts.maxnet.tmp.$$"
    fi
    mv -f "/tmp/hosts.maxnet.tmp.$$" /etc/hosts 2>/dev/null || true

    rm -f /etc/avahi/hosts 2>/dev/null || true
    if [ -f /etc/avahi/avahi-daemon.conf ]; then
        awk -v h="$host" -v ifn="$avahi_if" '
            BEGIN { saw_host = 0; saw_allow = 0; in_srv = 0 }
            /^\[server\]/ { in_srv = 1; print; next }
            /^\[/ {
                if (in_srv && !saw_host) { print "host-name=" h; saw_host = 1 }
                if (in_srv && !saw_allow) { print "allow-interfaces=" ifn; saw_allow = 1 }
                in_srv = 0
                print
                next
            }
            in_srv && /^host-name=/ { print "host-name=" h; saw_host = 1; next }
            in_srv && /^(allow-interfaces=|#allow-interfaces=)/ { print "allow-interfaces=" ifn; saw_allow = 1; next }
            { print }
            END {
                if (in_srv && !saw_host) print "host-name=" h
                if (in_srv && !saw_allow) print "allow-interfaces=" ifn
            }
        ' /etc/avahi/avahi-daemon.conf > "/tmp/avahi.conf.tmp.$$" 2>/dev/null && mv -f "/tmp/avahi.conf.tmp.$$" /etc/avahi/avahi-daemon.conf 2>/dev/null || rm -f "/tmp/avahi.conf.tmp.$$" 2>/dev/null
    fi

    killall -HUP dnsmasq 2>/dev/null || true
    if [ -x /etc/init.d/avahi-daemon ]; then
        /etc/init.d/avahi-daemon restart >/dev/null 2>&1 || /etc/init.d/avahi-daemon reload >/dev/null 2>&1 || true
    fi
}


# Convert dotted IPv4 netmask or numeric string to CIDR prefix length (1..32, default 24).
mask_to_prefix() {
    awk -v m="${1:-255.255.255.0}" '
        BEGIN {
            if (m ~ /^[0-9]+$/) {
                p = int(m)
                print (p >= 1 && p <= 32 ? p : 24)
                exit
            }
            if (split(m, o, ".") != 4) { print 24; exit }
            bits = 0; seen_zero = 0
            for (i = 1; i <= 4; i++) {
                v = o[i] + 0
                if (o[i] !~ /^[0-9]+$/ || v < 0 || v > 255) { print 24; exit }
                for (b = 7; b >= 0; b--) {
                    p2 = 2 ^ b
                    if (v >= p2) {
                        if (seen_zero) { print 24; exit }
                        bits++; v -= p2
                    } else {
                        seen_zero = 1
                    }
                }
            }
            print (bits >= 1 && bits <= 32 ? bits : 24)
        }
    '
}

# Compute canonical <network>/<prefix> CIDR for any IPv4 address and prefix length (1..32).
ipv4_calc_cidr() {
    local ip="${1:-192.168.100.1}" pfx="${2:-24}"
    awk -v ip="$ip" -v p="$pfx" '
        BEGIN {
            p = int(p + 0)
            if (p < 1 || p > 32) p = 24
            if (split(ip, a, ".") != 4) { print "192.168.100.0/24"; exit 1 }
            for (i = 1; i <= 4; i++) {
                if (a[i] !~ /^[0-9]+$/ || a[i] + 0 < 0 || a[i] + 0 > 255) {
                    print "192.168.100.0/24"; exit 1
                }
            }
            ip_int = ((a[1] + 0) * 16777216) + ((a[2] + 0) * 65536) + ((a[3] + 0) * 256) + (a[4] + 0)
            sz = 2 ^ (32 - p)
            net = int(ip_int / sz) * sz
            o1 = int(net / 16777216) % 256
            o2 = int(net / 65536) % 256
            o3 = int(net / 256) % 256
            o4 = int(net) % 256
            printf "%d.%d.%d.%d/%d\n", o1, o2, o3, o4, p
        }
    '
}

# Validate and canonicalize comma- or whitespace-separated IPv4/IPv6 subnet CIDRs for Tailscale.
normalize_tailscale_routes_csv() {
    local raw="$1" out="" seen="," item addr pfx canon
    raw=$(printf '%s' "$raw" | tr ' \t\r\n' ',,,,')
    for item in $(printf '%s' "$raw" | tr ',' ' '); do
        [ -n "$item" ] || continue
        case "$item" in
            0.0.0.0/0|::/0)
                return 1
                ;;
            *.*.*.*/*)
                addr="${item%%/*}"
                pfx="${item#*/}"
                case "$pfx" in ''|*[!0-9]*) return 1 ;; esac
                [ "$pfx" -ge 1 ] 2>/dev/null && [ "$pfx" -le 32 ] 2>/dev/null || return 1
                canon=$(ipv4_calc_cidr "$addr" "$pfx" 2>/dev/null) || return 1
                ;;
            *:*/*)
                addr="${item%%/*}"
                pfx="${item#*/}"
                case "$pfx" in ''|*[!0-9]*) return 1 ;; esac
                [ "$pfx" -ge 1 ] 2>/dev/null && [ "$pfx" -le 128 ] 2>/dev/null || return 1
                canon="$item"
                ;;
            *)
                return 1
                ;;
        esac
        case "$seen" in
            *,"$canon",*) ;;
            *) seen="${seen}${canon},"; out="${out}${out:+,}${canon}" ;;
        esac
    done
    [ -n "$out" ] || return 1
    printf '%s' "$out"
}

# Resolve effective advertised Tailscale routes from prefix preset ("auto", 8..30, "custom") and live LAN IP,
# merging any user custom CIDRs cleanly so adding extra /24 or /16 subnets never drops the router's own LAN.
resolve_tailscale_routes() {
    local pmode="${1:-auto}" custom_csv="${2:-}" ip="${3:-}" lan_pfx="${4:-}" base_cidr="" merged_raw=""
    [ -n "$ip" ] || ip=$(get_runtime_lan_ip)
    [ -n "$lan_pfx" ] || lan_pfx=$(get_runtime_lan_prefix "$ip")
    case "$pmode" in
        custom)
            if [ -n "$custom_csv" ] && normalize_tailscale_routes_csv "$custom_csv" 2>/dev/null; then
                return 0
            fi
            ipv4_calc_cidr "$ip" "$lan_pfx"
            ;;
        *)
            case "$pmode" in
                [1-9]|[12][0-9]|3[0-2]) base_cidr=$(ipv4_calc_cidr "$ip" "$pmode") ;;
                *) base_cidr=$(ipv4_calc_cidr "$ip" "$lan_pfx") ;;
            esac
            if [ -n "$(printf '%s' "$custom_csv" | tr -d ' ,\t\r\n')" ]; then
                merged_raw="${base_cidr},${custom_csv}"
                if normalize_tailscale_routes_csv "$merged_raw" 2>/dev/null; then
                    return 0
                fi
            fi
            printf '%s' "$base_cidr"
            ;;
    esac
}

# Keep Tailscale advertised LAN subnet synchronized when router IP or netmask changes.
sync_tailscale_lan_routes() {
    local ip="${1:-$(get_runtime_lan_ip)}" mask="${2:-}" prefs_file="/etc/tailscale_prefs.json"
    local lan_pfx pmode share_lan custom_csv new_cidr cur_json
    [ -n "$mask" ] && lan_pfx=$(mask_to_prefix "$mask") || lan_pfx=$(get_runtime_lan_prefix "$ip")
    if [ ! -f "$prefs_file" ]; then
        if [ -S /var/run/tailscale/tailscaled.sock ] && command -v tailscale >/dev/null 2>&1; then
            local live_routes
            live_routes=$(curl -s --max-time 1 --unix-socket /var/run/tailscale/tailscaled.sock http://local-tailscaled.sock/localapi/v0/prefs 2>/dev/null | jq -r '(.AdvertiseRoutes // []) | map(select(. != "0.0.0.0/0" and . != "::/0")) | join(",")' 2>/dev/null)
            case "$live_routes" in ""|*,*) return 0 ;; esac
            pmode="${live_routes##*/}"
            case "$pmode" in [1-9]|[12][0-9]|3[0-2]) ;; *) pmode="auto" ;; esac
            new_cidr=$(resolve_tailscale_routes "$pmode" "" "$ip" "$lan_pfx")
            [ -n "$new_cidr" ] && tailscale set "--advertise-routes=$new_cidr" >/dev/null 2>&1 || true
        fi
        return 0
    fi
    pmode=$(jq -r '.subnet_prefix // "auto"' "$prefs_file" 2>/dev/null)
    share_lan=$(jq -r '.share_lan // false' "$prefs_file" 2>/dev/null)
    custom_csv=$(jq -r '.custom_routes // ""' "$prefs_file" 2>/dev/null)
    [ "$pmode" = "custom" ] && return 0
    new_cidr=$(resolve_tailscale_routes "$pmode" "$custom_csv" "$ip" "$lan_pfx")
    [ -n "$new_cidr" ] || return 0

    cur_json=$(jq --arg cr "$new_cidr" '.computed_route = $cr' "$prefs_file" 2>/dev/null)
    if [ -n "$cur_json" ]; then
        printf '%s\n' "$cur_json" > "${prefs_file}.tmp.$$" && mv -f "${prefs_file}.tmp.$$" "$prefs_file"
    fi

    if [ "$share_lan" = "true" ] && [ -S /var/run/tailscale/tailscaled.sock ] && command -v tailscale >/dev/null 2>&1; then
        timeout 8 tailscale set "--advertise-routes=$new_cidr" >/dev/null 2>&1 || true
    fi
}

# Re-apply all deferred settings from /etc/tailscale_prefs.json once daemon is online.
apply_saved_tailscale_prefs() {
    local prefs_file="/etc/tailscale_prefs.json"
    [ -f "$prefs_file" ] && [ -S /var/run/tailscale/tailscaled.sock ] && command -v tailscale >/dev/null 2>&1 || return 0
    local share_lan snat stateful exit_node exit_ip exit_lan accept_r accept_d ssh_m shields adv_c webc nf_mode hname pmode custom_csv lan_ip lan_pfx adv_arg=""
    share_lan=$(jq -r '.share_lan // false' "$prefs_file" 2>/dev/null || echo false)
    snat=$(jq -r 'if has("snat_subnet_routes") then (.snat_subnet_routes | tostring) else "true" end' "$prefs_file" 2>/dev/null || echo true)
    stateful=$(jq -r '.stateful_filtering // false' "$prefs_file" 2>/dev/null || echo false)
    exit_node=$(jq -r '.exit_node // false' "$prefs_file" 2>/dev/null || echo false)
    exit_ip=$(jq -r '.exit_node_ip // ""' "$prefs_file" 2>/dev/null || true)
    exit_lan=$(jq -r '.exit_node_allow_lan // false' "$prefs_file" 2>/dev/null || echo false)
    accept_r=$(jq -r '.accept_routes // false' "$prefs_file" 2>/dev/null || echo false)
    accept_d=$(jq -r 'if has("accept_dns") then (.accept_dns | tostring) else "true" end' "$prefs_file" 2>/dev/null || echo true)
    ssh_m=$(jq -r '.ssh // false' "$prefs_file" 2>/dev/null || echo false)
    shields=$(jq -r '.shields_up // false' "$prefs_file" 2>/dev/null || echo false)
    adv_c=$(jq -r '.advertise_connector // false' "$prefs_file" 2>/dev/null || echo false)
    webc=$(jq -r '.webclient // false' "$prefs_file" 2>/dev/null || echo false)
    nf_mode=$(jq -r '.netfilter_mode // "on"' "$prefs_file" 2>/dev/null || echo on)
    hname=$(jq -r '.hostname // ""' "$prefs_file" 2>/dev/null || true)
    pmode=$(jq -r '.subnet_prefix // "auto"' "$prefs_file" 2>/dev/null || echo auto)
    custom_csv=$(jq -r '.custom_routes // ""' "$prefs_file" 2>/dev/null || true)
    if [ "$share_lan" = "true" ]; then
        lan_ip=$(get_runtime_lan_ip)
        lan_pfx=$(get_runtime_lan_prefix "$lan_ip")
        adv_arg=$(resolve_tailscale_routes "$pmode" "$custom_csv" "$lan_ip" "$lan_pfx")
    fi
    set -- set \
        "--snat-subnet-routes=$snat" \
        "--stateful-filtering=$stateful" \
        "--advertise-routes=$adv_arg" \
        "--advertise-exit-node=$exit_node" \
        "--exit-node=$exit_ip" \
        "--exit-node-allow-lan-access=$exit_lan" \
        "--accept-routes=$accept_r" \
        "--accept-dns=$accept_d" \
        "--ssh=$ssh_m" \
        "--shields-up=$shields" \
        "--advertise-connector=$adv_c" \
        "--netfilter-mode=$nf_mode" \
        "--webclient=$webc"
    [ -n "$hname" ] && set -- "$@" "--hostname=$hname"
    timeout 10 tailscale "$@" >/dev/null 2>&1 || true
}

# Convert CIDR prefix length (8..30) to dotted IPv4 netmask.
prefix_to_mask() {
    awk -v p="${1:-24}" '
        BEGIN {
            if (p + 0 < 8 || p + 0 > 30) p = 24
            m = 4294967296 - (2 ^ (32 - p))
            o1 = int(m / 16777216) % 256
            o2 = int(m / 65536) % 256
            o3 = int(m / 256) % 256
            o4 = m % 256
            printf "%d.%d.%d.%d\n", o1, o2, o3, o4
        }
    '
}

# Normalize netmask or numeric prefix into dotted IPv4 mask.
normalize_ipv4_mask() {
    case "$1" in
        [0-9]|[12][0-9]|3[0-2]) prefix_to_mask "$1" ;;
        *.*.*.*) printf '%s\n' "$1" ;;
        *) printf '255.255.255.0\n' ;;
    esac
}

# Returns 0 if (ip1, mask1) and (ip2, mask2) overlap, 1 otherwise.
ipv4_subnets_overlap() {
    local ip1="$1" m1 gw1 ip2="$3" m2
    m1=$(normalize_ipv4_mask "${2:-255.255.255.0}")
    m2=$(normalize_ipv4_mask "${4:-255.255.255.0}")
    [ -n "$ip1" ] && [ -n "$ip2" ] || return 1
    awk -v ip1="$ip1" -v m1="$m1" -v ip2="$ip2" -v m2="$m2" '
        function to_int(s,    a) {
            if (split(s, a, ".") != 4) return -1
            return (a[1] * 16777216) + (a[2] * 65536) + (a[3] * 256) + a[4]
        }
        BEGIN {
            i1 = to_int(ip1); n1 = to_int(m1)
            i2 = to_int(ip2); n2 = to_int(m2)
            if (i1 < 0 || n1 < 0 || i2 < 0 || n2 < 0) exit 1
            sz1 = 4294967296 - n1; sz2 = 4294967296 - n2
            s1 = int(i1 / sz1) * sz1; e1 = s1 + sz1 - 1
            s2 = int(i2 / sz2) * sz2; e2 = s2 + sz2 - 1
            exit ((s1 <= e2 && s2 <= e1) ? 0 : 1)
        }
    '
}

# Returns 0 if candidate IP is strictly inside (net_ip, mask).
ipv4_in_subnet() {
    local cand="$1" net_ip="$2" mask
    mask=$(normalize_ipv4_mask "${3:-255.255.255.0}")
    [ -n "$cand" ] && [ -n "$net_ip" ] || return 1
    awk -v c="$cand" -v n="$net_ip" -v m="$mask" '
        function to_int(s,    a) {
            if (split(s, a, ".") != 4) return -1
            return (a[1] * 16777216) + (a[2] * 65536) + (a[3] * 256) + a[4]
        }
        BEGIN {
            ci = to_int(c); ni = to_int(n); mi = to_int(m)
            if (ci < 0 || ni < 0 || mi < 0) exit 1
            sz = 4294967296 - mi
            exit ((int(ci / sz) == int(ni / sz)) ? 0 : 1)
        }
    '
}

# Pick a non-overlapping private /24 LAN gateway IP relative to WWAN subnet.
pick_noncolliding_lan_ip() {
    local w_ip="$1" w_mask="$2" pref="${3:-192.168.100.1}" l_mask="${4:-255.255.255.0}" cand
    if [ -n "$pref" ] && ! ipv4_subnets_overlap "$pref" "$l_mask" "$w_ip" "$w_mask"; then
        printf '%s\n' "$pref"
        return 0
    fi
    for cand in 10.0.10.1 10.0.20.1 10.10.0.1 192.168.100.1 172.16.10.1; do
        if ! ipv4_subnets_overlap "$cand" "255.255.255.0" "$w_ip" "$w_mask"; then
            printf '%s\n' "$cand"
            return 0
        fi
    done
    printf '10.99.99.1\n'
}

# Pick a non-overlapping out-of-band /24 fallback management IP for br-lan in L2 relayd repeater mode.
# Relayd requires br-lan NOT to share the upstream WWAN IP subnet so kernel routing table 16800
# always routes upstream/default traffic via phy0-sta0 while -L <WWAN_IP> serves local management UI.
pick_repeater_mgmt_ip() {
    local w_ip="$1" w_mask="$2"
    if ! ipv4_subnets_overlap "192.168.254.1" "255.255.255.0" "$w_ip" "${w_mask:-255.255.255.0}"; then
        printf '192.168.254.1\n'
        return 0
    fi
    if ! ipv4_subnets_overlap "172.30.254.1" "255.255.255.0" "$w_ip" "${w_mask:-255.255.255.0}"; then
        printf '172.30.254.1\n'
        return 0
    fi
    printf '10.254.254.1\n'
}

# Sync dhcp.lan.dhcp_option 3 (router) and 6 (DNS) cleanly to current LAN IP.
# Never inject unrequested 1.1.1.1/8.8.8.8 client bypasses; DHCP clients use the router IP
# so dnsmasq enforces configured WAN/AdGuard resolvers cleanly.
sync_lan_dhcp_options() {
    local lan_ip="$1" extra_dns="$2" mix_fallback="${3:-0}" dns_csv srv opt filtered=""
    [ -n "$lan_ip" ] || return 1
    dns_csv="$lan_ip"
    if [ "$mix_fallback" = "1" ] && [ -n "$extra_dns" ]; then
        for srv in $extra_dns; do
            [ -n "$srv" ] && [ "$srv" != "$lan_ip" ] && dns_csv="${dns_csv},${srv}"
        done
    fi
    while IFS= read -r opt; do
        opt="${opt#\'}"; opt="${opt%\'}"
        case "$opt" in
            ""|3,*|6,*) ;;
            *) filtered="${filtered}${filtered:+
}${opt}" ;;
        esac
    done <<EOF_DOPT
$(uci -d '
' -q get dhcp.lan.dhcp_option 2>/dev/null)
EOF_DOPT
    uci -q delete dhcp.lan.dhcp_option 2>/dev/null || true
    uci -q add_list dhcp.lan.dhcp_option="3,${lan_ip}"
    uci -q add_list dhcp.lan.dhcp_option="6,${dns_csv}"
    if [ -n "$filtered" ]; then
        printf '%s\n' "$filtered" | while IFS= read -r opt; do
            [ -n "$opt" ] && uci -q add_list dhcp.lan.dhcp_option="$opt"
        done
    fi
    uci commit dhcp 2>/dev/null || true
}

# Sync dnsmasq upstream resolver precedence so custom DNS / AdGuard never silently mixes
# with default public resolvers unless user explicitly chooses non-strict fallback.
sync_dnsmasq_upstream_mode() {
    local strict_mode="${1:-0}" custom_servers="$2" srv has_srv=0
    uci -q delete dhcp.@dnsmasq[0].server 2>/dev/null || true
    for srv in $custom_servers; do
        [ -n "$srv" ] || continue
        uci -q add_list dhcp.@dnsmasq[0].server="$srv"
        has_srv=1
    done
    uci -q set dhcp.@dnsmasq[0].allservers='0'
    if [ "$strict_mode" = "1" ] && [ "$has_srv" -eq 1 ]; then
        uci -q set dhcp.@dnsmasq[0].noresolv='1'
    else
        uci -q set dhcp.@dnsmasq[0].noresolv='0'
    fi
    uci commit dhcp 2>/dev/null || true
}

# Enforce multicast_to_unicast=0 and hairpin_mode=0 across all AP bridge ports on br-lan.
sync_ap_brport_defaults() {
    local iface brp
    for iface in $(uci -q show wireless 2>/dev/null | sed -n "s/^wireless\.\([^.=]*\)=wifi-iface$/\1/p"); do
        [ "$(uci -q get "wireless.${iface}.mode" 2>/dev/null)" = "sta" ] && continue
        if [ "$(uci -q get "wireless.${iface}.multicast_to_unicast" 2>/dev/null)" != "0" ]; then
            uci -q set "wireless.${iface}.multicast_to_unicast=0"
        fi
    done
    uci -q commit wireless 2>/dev/null || true
    for brp in /sys/class/net/phy*-ap*/brport /sys/class/net/wlan*/brport; do
        [ -d "$brp" ] || continue
        [ -w "${brp}/multicast_to_unicast" ] && echo 0 > "${brp}/multicast_to_unicast" 2>/dev/null || true
        [ -w "${brp}/hairpin_mode" ] && echo 0 > "${brp}/hairpin_mode" 2>/dev/null || true
    done
}

# On repeater (relayd L3 pseudo-bridge, no NAT), disable flowtable bypass so single-radio AP+STA fq_codel/AQL paces fairly without stalled flows.
# On WISP (NAT router), keep software flowtable active and pause WED HW hijack.
sync_flow_offload_for_mode() {
    local mode="${1:-$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo router)}" cur_hw bak_hw cur_sw bak_sw
    uci -q get firewall.@defaults[0] >/dev/null 2>&1 || return 0
    cur_sw=$(uci -q get firewall.@defaults[0].flow_offloading 2>/dev/null || echo "0")
    cur_hw=$(uci -q get firewall.@defaults[0].flow_offloading_hw 2>/dev/null || echo "0")
    case "$mode" in
        repeater)
            uci -q get maxnet_mesh.backup >/dev/null 2>&1 || uci -q set maxnet_mesh.backup=backup 2>/dev/null || true
            [ -n "$(uci -q get maxnet_mesh.backup.flow_offloading 2>/dev/null)" ] || uci -q set maxnet_mesh.backup.flow_offloading="$cur_sw" 2>/dev/null || true
            [ -n "$(uci -q get maxnet_mesh.backup.flow_offloading_hw 2>/dev/null)" ] || uci -q set maxnet_mesh.backup.flow_offloading_hw="$cur_hw" 2>/dev/null || true
            uci -q commit maxnet_mesh 2>/dev/null || true
            [ "$cur_sw" = "0" ] || uci -q set firewall.@defaults[0].flow_offloading='0'
            [ "$cur_hw" = "0" ] || uci -q set firewall.@defaults[0].flow_offloading_hw='0'
            uci -q commit firewall 2>/dev/null || true
            ;;
        wisp)
            uci -q get maxnet_mesh.backup >/dev/null 2>&1 || uci -q set maxnet_mesh.backup=backup 2>/dev/null || true
            [ -n "$(uci -q get maxnet_mesh.backup.flow_offloading_hw 2>/dev/null)" ] || uci -q set maxnet_mesh.backup.flow_offloading_hw="$cur_hw" 2>/dev/null || true
            bak_sw=$(uci -q get maxnet_mesh.backup.flow_offloading 2>/dev/null || echo "")
            if [ -n "$bak_sw" ]; then
                [ "$cur_sw" = "$bak_sw" ] || uci -q set firewall.@defaults[0].flow_offloading="$bak_sw"
                uci -q delete maxnet_mesh.backup.flow_offloading 2>/dev/null || true
            else
                [ "$cur_sw" = "1" ] || uci -q set firewall.@defaults[0].flow_offloading='1'
            fi
            [ "$cur_hw" = "0" ] || uci -q set firewall.@defaults[0].flow_offloading_hw='0'
            uci -q commit maxnet_mesh 2>/dev/null || true
            uci -q commit firewall 2>/dev/null || true
            ;;
        *)
            bak_sw=$(uci -q get maxnet_mesh.backup.flow_offloading 2>/dev/null || echo "")
            bak_hw=$(uci -q get maxnet_mesh.backup.flow_offloading_hw 2>/dev/null || echo "")
            if [ -n "$bak_sw" ]; then
                [ "$cur_sw" = "$bak_sw" ] || uci -q set firewall.@defaults[0].flow_offloading="$bak_sw"
                uci -q delete maxnet_mesh.backup.flow_offloading 2>/dev/null || true
            fi
            if [ -n "$bak_hw" ]; then
                [ "$cur_hw" = "$bak_hw" ] || uci -q set firewall.@defaults[0].flow_offloading_hw="$bak_hw"
                uci -q delete maxnet_mesh.backup.flow_offloading_hw 2>/dev/null || true
            fi
            uci -q commit maxnet_mesh 2>/dev/null || true
            uci -q commit firewall 2>/dev/null || true
            ;;
    esac
}

# Place wwan/wwan6 cleanly into either lan (relayd L2 repeater) or wan (WISP/Router) zone.
set_wwan_firewall_zone() {
    local target_zone="${1:-wan}" wan_masq="${2:-1}" i=0 zname lan_z="" wan_z="" cur tok z
    while uci -q get "firewall.@zone[$i]" >/dev/null 2>&1; do
        zname=$(uci -q get "firewall.@zone[$i].name")
        [ "$zname" = "lan" ] && lan_z="@zone[$i]"
        [ "$zname" = "wan" ] && wan_z="@zone[$i]"
        i=$((i + 1))
    done
    # Normalize both UCI lists and space-separated string options so wwan/wwan6 never stay stale in wan
    for z in "$lan_z" "$wan_z"; do
        [ -n "$z" ] || continue
        cur=$(uci -q get "firewall.${z}.network" 2>/dev/null || true)
        uci -q delete "firewall.${z}.network" 2>/dev/null || true
        for tok in $cur; do
            tok="${tok#\'}"; tok="${tok%\'}"
            tok="${tok#\"}"; tok="${tok%\"}"
            [ -n "$tok" ] || continue
            case "$tok" in
                wwan|wwan6) continue ;;
                *) uci -q add_list "firewall.${z}.network=${tok}" ;;
            esac
        done
    done
    if [ "$target_zone" = "lan" ] && [ -n "$lan_z" ]; then
        uci -q add_list "firewall.${lan_z}.network=wwan"
        uci -q add_list "firewall.${lan_z}.network=wwan6"
    elif [ -n "$wan_z" ]; then
        uci -q add_list "firewall.${wan_z}.network=wwan"
        uci -q add_list "firewall.${wan_z}.network=wwan6"
    fi
    if [ -n "$wan_z" ]; then
        uci -q set "firewall.${wan_z}.masq=${wan_masq}"
        uci -q set "firewall.${wan_z}.masq6=${wan_masq}"
    fi
    uci commit firewall 2>/dev/null || true
}

remove_lan_failsafe_iface() {
    if uci -q get network.lan_failsafe >/dev/null 2>&1; then
        /sbin/ifdown lan_failsafe >/dev/null 2>&1 || true
        uci -q delete network.lan_failsafe 2>/dev/null || true
        uci commit network 2>/dev/null || true
        /etc/init.d/network reload >/dev/null 2>&1 || true
    fi
    ip addr del 192.168.100.254/24 dev br-lan 2>/dev/null || true
}

ensure_lan_failsafe_iface() {
    local mode cur_proto cur_ip fb_ip="${1:-192.168.100.254}"
    mode=$(uci -q get maxnet_mesh.local.mode || echo "router")
    cur_proto=$(uci -q get network.lan.proto || echo "static")
    case "$mode" in
        mesh_node|ap|bridge)
            [ "$cur_proto" = "dhcp" ] || { remove_lan_failsafe_iface; return 0; }
            cur_ip=$(ubus -t 2 call network.interface.lan status 2>/dev/null | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
            if [ -n "$cur_ip" ] && [ "$cur_ip" != "null" ]; then
                remove_lan_failsafe_iface
                return 0
            fi
            if [ "$(uci -q get network.lan_failsafe.ipaddr)" != "$fb_ip" ] || \
               [ "$(uci -q get network.lan_failsafe.device)" != "br-lan" ]; then
                uci -q set network.lan_failsafe=interface
                uci -q set network.lan_failsafe.proto='static'
                uci -q set network.lan_failsafe.device='br-lan'
                uci -q set network.lan_failsafe.ipaddr="$fb_ip"
                uci -q set network.lan_failsafe.netmask='255.255.255.0'
                uci commit network 2>/dev/null || true
                /etc/init.d/network reload >/dev/null 2>&1 || true
            fi
            /sbin/ifup lan_failsafe >/dev/null 2>&1 || true
            ip -4 a show dev br-lan 2>/dev/null | grep -q "inet ${fb_ip}/" || \
                ip addr add "${fb_ip}/24" dev br-lan 2>/dev/null || true
            ;;
        *)
            remove_lan_failsafe_iface
            ;;
    esac
}

clear_reboot_required_flags() {
    rm -f /var/run/maxnet_reboot_required /var/run/maxnet_reboot_reason /var/run/maxnet_reboot_boot_id 2>/dev/null || true
}

sync_reboot_required_state() {
    [ -f /var/run/maxnet_reboot_required ] || return 0
    local cur_boot saved_boot reason cfg_ip rt_ip
    cur_boot=$(cat /proc/sys/kernel/random/boot_id 2>/dev/null | tr -d '\r\n ')
    saved_boot=$(cat /var/run/maxnet_reboot_boot_id 2>/dev/null | tr -d '\r\n ')
    if [ -n "$saved_boot" ] && [ -n "$cur_boot" ] && [ "$saved_boot" != "$cur_boot" ]; then
        clear_reboot_required_flags
        return 0
    fi
    reason=$(cat /var/run/maxnet_reboot_reason 2>/dev/null || echo "")
    case "$reason" in
        *LAN\ IP\ address\ changed*)
            cfg_ip=$(uci -q get network.lan.ipaddr | awk '{print $1}' | cut -d/ -f1)
            rt_ip=$(get_runtime_lan_ip)
            if [ -n "$cfg_ip" ] && [ "$cfg_ip" = "$rt_ip" ]; then
                clear_reboot_required_flags
                return 0
            fi
            ;;
    esac
}

# Save non-internal LAN IP as backup only when it won't overwrite real router IP with recovery IP.
save_real_backup_lan_ip() {
    local cand="$1" existing
    [ -n "$cand" ] || cand=$(uci -q get network.lan.ipaddr | awk '{print $1}' | cut -d/ -f1)
    [ -n "$cand" ] || return 0
    case "$cand" in
        192.168.254.1|172.30.254.1|10.254.254.1) return 0 ;;
    esac
    if [ -z "$(uci -q get maxnet_mesh.backup)" ]; then
        uci -q set maxnet_mesh.backup=backup
    fi
    uci -q set maxnet_mesh.backup.lan_ip="$cand"
    uci -q set maxnet_mesh.backup.netmask="$(uci -q get network.lan.netmask || echo '255.255.255.0')"
    uci commit maxnet_mesh 2>/dev/null || true
}

flush_relayd_routing_tables() {
    local tbl
    for tbl in 16800 16801 16802; do
        while ip rule show 2>/dev/null | grep -qE "lookup ${tbl}\$"; do
            ip rule del table "$tbl" 2>/dev/null || break
        done
        ip route flush table "$tbl" 2>/dev/null || true
    done
    while ip rule show 2>/dev/null | grep -qE "^106:.*lookup 106\$"; do
        ip rule del priority 106 2>/dev/null || break
    done
}

# Acquire a short-lived filesystem lock around Stage-2 / Stage-1 repeater state transitions.
lock_repeater_sync() {
    local lock="/tmp/.maxnet_repeater_sync.lock" i=0 now mt owner_pid
    while ! mkdir "$lock" 2>/dev/null; do
        if [ -f "$lock/ts" ]; then
            now=$(date +%s 2>/dev/null || echo 0)
            mt=$(cat "$lock/ts" 2>/dev/null || echo 0)
            owner_pid=$(cat "$lock/pid" 2>/dev/null || true)
            if { [ -n "$owner_pid" ] && ! kill -0 "$owner_pid" 2>/dev/null; } || { [ "$now" -gt 0 ] && [ "$((now - mt))" -ge 45 ]; }; then
                rm -rf "$lock" 2>/dev/null || true
                continue
            fi
        fi
        i=$((i + 1))
        [ "$i" -ge 30 ] && return 1
        sleep 1
    done
    date +%s > "$lock/ts" 2>/dev/null || true
    printf '%s\n' "$$" > "$lock/pid" 2>/dev/null || true
    return 0
}

unlock_repeater_sync() {
    local lock="/tmp/.maxnet_repeater_sync.lock" owner_pid
    owner_pid=$(cat "$lock/pid" 2>/dev/null || true)
    if [ -z "$owner_pid" ] || [ "$owner_pid" = "$$" ]; then
        rm -rf "$lock" 2>/dev/null || true
    fi
}

# Verify relayd is running with live PF_PACKET 0x0800+0x0806 sockets bound to BOTH sta_if and br-lan ifindexes.
relayd_sockets_healthy() {
    local w_if="${1:-}" w_ip="${2:-}" pid sta_idx br_idx
    if [ -z "$w_if" ] || [ -z "$w_ip" ]; then
        local wj
        wj=$(ubus -t 2 call network.interface.wwan status 2>/dev/null)
        [ -z "$w_if" ] && w_if=$(printf '%s' "$wj" | jq -r '.l3_device // .device // empty' 2>/dev/null)
        [ -z "$w_ip" ] && w_ip=$(printf '%s' "$wj" | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
    fi
    [ -n "$w_if" ] && [ -n "$w_ip" ] || return 1
    sta_idx=$(cat "/sys/class/net/${w_if}/ifindex" 2>/dev/null || true)
    br_idx=$(cat "/sys/class/net/br-lan/ifindex" 2>/dev/null || true)
    [ -n "$sta_idx" ] && [ -n "$br_idx" ] || return 1
    pid=$(pgrep -x relayd 2>/dev/null | head -n 1)
    [ -n "$pid" ] && [ -r "/proc/${pid}/net/packet" ] && [ -r "/proc/${pid}/cmdline" ] || return 1

    local cmdline pkt_tbl
    cmdline=$(tr '\0' ' ' < "/proc/${pid}/cmdline" 2>/dev/null || true)
    case " $cmdline " in
        *" -I br-lan "*|*" -Ibr-lan "*) ;;
        *) return 1 ;;
    esac
    case " $cmdline " in
        *" -I ${w_if} "*|*" -I${w_if} "*) ;;
        *) return 1 ;;
    esac
    case " $cmdline " in
        *" -L ${w_ip} "*|*" -L${w_ip} "*) ;;
        *) return 1 ;;
    esac

    pkt_tbl=$(cat "/proc/${pid}/net/packet" 2>/dev/null || true)
    printf '%s\n' "$pkt_tbl" | awk -v si="$sta_idx" -v bi="$br_idx" '
        NR == 1 { next }
        {
            proto = $4; ifx = $5;
            if (proto == "0800" && ifx == si) sip=1;
            if (proto == "0806" && ifx == si) sarp=1;
            if (proto == "0800" && ifx == bi) bip=1;
            if (proto == "0806" && ifx == bi) barp=1;
        }
        END { exit !(sip && sarp && bip && barp) }
    ' || return 1

    ip rule show 2>/dev/null | grep -qE "lookup 16800\$" || return 1
    return 0
}

# Stage-2 Repeater Activation: only invoke when wwan is UP with a valid IPv4 address.
apply_repeater_bridge_live() {
    local delay_sec="${1:-0}" iface_action="${2:-}" mode wwan_json w_up w_ip w_if w_mask_len w_mask w_gw cur_lan mgmt_ip need_reload=0 had_stage1=0 drop_changed=0 boot_first_sync=0 sta_idx="" br_idx="" cur_ifindexes="" prev_ifindexes=""
    mode=$(uci -q get maxnet_mesh.local.mode || echo "router")
    [ "$mode" = "repeater" ] || return 1
    [ -f /tmp/maxnet_repeater_boot_synced ] || boot_first_sync=1

    wwan_json=$(ubus -t 2 call network.interface.wwan status 2>/dev/null)
    w_up=$(printf '%s' "$wwan_json" | jq -r '.up // false' 2>/dev/null)
    w_ip=$(printf '%s' "$wwan_json" | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
    w_if=$(printf '%s' "$wwan_json" | jq -r '.l3_device // .device // "phy0-sta0"' 2>/dev/null)
    w_mask_len=$(printf '%s' "$wwan_json" | jq -r '.["ipv4-address"][0].mask // 24' 2>/dev/null)
    w_gw=$(printf '%s' "$wwan_json" | jq -r '.route[]? | select(.target == "0.0.0.0") | .nexthop // empty' 2>/dev/null | head -n 1)
    [ -n "$w_gw" ] || w_gw=$(ip -4 route show dev "$w_if" 2>/dev/null | awk '/default via/ {print $3; exit}')
    [ -n "$w_gw" ] || w_gw=$(ip -4 route show dev phy0-sta0 2>/dev/null | awk '/default via/ {print $3; exit}')
    [ -n "$w_gw" ] || w_gw=$(ip -4 route show dev phy1-sta0 2>/dev/null | awk '/default via/ {print $3; exit}')
    [ "$w_up" = "true" ] && [ -n "$w_ip" ] && [ "$w_ip" != "null" ] || return 1

    lock_repeater_sync || true

    w_mask=$(prefix_to_mask "$w_mask_len")
    cur_lan=$(uci -q get network.lan.ipaddr | awk '{print $1}' | cut -d/ -f1)
    save_real_backup_lan_ip "$cur_lan"
    remove_lan_failsafe_iface

    mgmt_ip=$(pick_repeater_mgmt_ip "$w_ip" "$w_mask")
    [ "$(uci -q get dhcp.lan.ignore)" != "1" ] && { need_reload=1; had_stage1=1; }
    [ "$(uci -q get network.lan.ipaddr)" != "$mgmt_ip" ] && need_reload=1
    [ "$(uci -q get network.lan.proto)" != "static" ] && need_reload=1

    uci -q set network.lan.proto='static'
    uci -q set network.lan.ipaddr="$mgmt_ip"
    uci -q set network.lan.netmask='255.255.255.0'
    uci -q delete network.lan.gateway
    uci -q delete network.lan.dns
    uci -q delete network.lan.ip6assign
    uci -q delete network.lan6

    uci -q set network.wwan6=interface
    uci -q set network.wwan6.proto='dhcpv6'
    uci -q set network.wwan6.device='@wwan'
    uci -q set network.wwan6.reqaddress='try'
    uci -q set network.wwan6.reqprefix='no'

    # Lock real upstream gateway (-G) on repeater_bridge so relayd never hijacks table 16800/16802 to a random LAN host
    uci -q set network.repeater_bridge=interface
    uci -q set network.repeater_bridge.proto='relay'
    uci -q delete network.repeater_bridge.network
    uci -q add_list network.repeater_bridge.network='lan'
    uci -q add_list network.repeater_bridge.network='wwan'
    uci -q set network.repeater_bridge.ipaddr="$w_ip"
    if [ -n "$w_gw" ]; then
        uci -q set network.repeater_bridge.gateway="$w_gw"
    else
        uci -q delete network.repeater_bridge.gateway
    fi
    uci -q set network.repeater_bridge.forward_bcast='1'
    uci -q set network.repeater_bridge.forward_dhcp='1'
    uci -q set network.repeater_bridge.expiry='120'
    uci -q set network.repeater_bridge.retry='5'
    uci -q set network.repeater_bridge.table='16800'
    uci -q set network.repeater_bridge.auto='0'
    br_dev_sec=$(uci -q show network 2>/dev/null | sed -n "s/^network\.\([^.=]*\)\.name='br-lan'$/\1/p" | head -n 1)
    if [ -n "$br_dev_sec" ]; then
        uci -q set "network.${br_dev_sec}.igmp_snooping=0"
        uci -q set "network.${br_dev_sec}.multicast_querier=0"
    fi
    uci commit network 2>/dev/null || true

    # Clear stale IPv6 relay masters (e.g. wan6/wan_usb6) so odhcpd relays cleanly via wwan6 only
    for dsec in $(uci -q show dhcp | sed -n 's/^dhcp\.\([^.=]*\)=dhcp$/\1/p'); do
        case "$dsec" in lan|wwan6) continue ;; esac
        if [ "$(uci -q get dhcp.${dsec}.master)" = "1" ]; then
            uci -q delete "dhcp.${dsec}.master"
            uci -q delete "dhcp.${dsec}.ra"
            uci -q delete "dhcp.${dsec}.dhcpv6"
            uci -q delete "dhcp.${dsec}.ndp"
        fi
    done
    uci -q set dhcp.lan.ignore='1'
    uci -q set dhcp.lan.dhcpv4='disabled'
    uci -q set dhcp.lan.ra='relay'
    uci -q set dhcp.lan.dhcpv6='relay'
    uci -q set dhcp.lan.ndp='relay'
    uci -q set dhcp.lan.ra_mininterval='3'
    uci -q set dhcp.lan.ra_maxinterval='10'
    uci -q delete dhcp.lan.ra_flags 2>/dev/null || true
    uci -q add_list dhcp.lan.ra_flags='other-config'
    uci -q set dhcp.wwan6=dhcp
    uci -q set dhcp.wwan6.interface='wwan6'
    uci -q set dhcp.wwan6.master='1'
    uci -q set dhcp.wwan6.ra='relay'
    uci -q set dhcp.wwan6.dhcpv6='relay'
    uci -q set dhcp.wwan6.ndp='relay'
    uci -q set dhcp.wwan6.ignore='1'
    uci commit dhcp 2>/dev/null || true

    set_wwan_firewall_zone 'lan' '0'
    sync_flow_offload_for_mode 'repeater'
    [ -d /sys/class/net/br-lan/bridge ] && echo 0 > /sys/class/net/br-lan/bridge/multicast_snooping 2>/dev/null || true
    [ -x /etc/init.d/bridger ] && /etc/init.d/bridger stop >/dev/null 2>&1 || true

    # Tune repeater AP radios once so single-radio AP+STA bursts don't drop phones via low_ack, MU-EDCA, or m2u isolate
    local wifi_changed=0
    for ap_if in default_radio0 default_radio1; do
        uci -q get "wireless.${ap_if}" >/dev/null 2>&1 || continue
        if [ "$(uci -q get "wireless.${ap_if}.disassoc_low_ack")" != "0" ]; then
            uci -q set "wireless.${ap_if}.disassoc_low_ack=0"
            wifi_changed=1
        fi
        if [ "$(uci -q get "wireless.${ap_if}.multicast_to_unicast")" != "0" ]; then
            uci -q set "wireless.${ap_if}.multicast_to_unicast=0"
            wifi_changed=1
        fi
        if [ "$(uci -q get "wireless.${ap_if}.isolate")" != "0" ]; then
            uci -q set "wireless.${ap_if}.isolate=0"
            wifi_changed=1
        fi
    done
    if uci -q get wireless.radio1 >/dev/null 2>&1; then
        if [ "$(uci -q get wireless.radio1.he_mu_beamformer)" != "0" ]; then
            uci -q set wireless.radio1.he_mu_beamformer='0'
            wifi_changed=1
        fi
        if [ "$(uci -q get wireless.radio1.he_bss_color)" != "42" ]; then
            uci -q set wireless.radio1.he_bss_color='42'
            wifi_changed=1
        fi
    fi
    [ "$wifi_changed" -eq 1 ] && uci commit wireless 2>/dev/null || true

    local prev_active_ip=""
    prev_active_ip=$(cat /tmp/maxnet_repeater_active_ip 2>/dev/null || true)
    prev_ifindexes=$(cat /tmp/maxnet_repeater_ifindexes 2>/dev/null || true)
    sta_idx=$(cat "/sys/class/net/${w_if}/ifindex" 2>/dev/null || true)
    br_idx=$(cat "/sys/class/net/br-lan/ifindex" 2>/dev/null || true)
    cur_ifindexes="${sta_idx}:${br_idx}:${w_if}"
    printf '%s' "$w_ip" > /tmp/maxnet_repeater_active_ip
    printf '%s' "$cur_ifindexes" > /tmp/maxnet_repeater_ifindexes
    [ "$w_ip" != "$cur_lan" ] && printf '%s' "$w_ip" > /tmp/maxnet_repeater_subnet_shifted

    if [ "$(uci -q get maxnet_mesh.local.mode)" = "repeater" ]; then
        for dsec in $(uci -q show dropbear 2>/dev/null | sed -n 's/^dropbear\.\([^.=]*\)=dropbear$/\1/p'); do
            [ -n "$(uci -q get "dropbear.${dsec}.Interface")" ] && { uci -q delete "dropbear.${dsec}.Interface"; drop_changed=1; }
            [ -n "$(uci -q get "dropbear.${dsec}.DirectInterface")" ] && { uci -q delete "dropbear.${dsec}.DirectInterface"; drop_changed=1; }
        done
        if [ "$drop_changed" -eq 1 ]; then
            uci commit dropbear 2>/dev/null || true
        fi
        local ssh_pref
        ssh_pref=$(jq -r 'if has("ssh_enable") then (.ssh_enable | tostring) else "true" end' /etc/maxnet_security.json 2>/dev/null || echo "true")
        if [ "$ssh_pref" != "false" ] && ! grep -q '00000000:0016 .* 0A ' /proc/net/tcp 2>/dev/null; then
            drop_changed=1
        fi
    fi

    if [ "$delay_sec" -gt 0 ] 2>/dev/null; then
        sleep "$delay_sec"
    fi

    # Avoid tearing down relayd on benign DHCP renewals only when interface indexes, IP, and sockets already match.
    if [ "$boot_first_sync" -eq 0 ] && [ "$need_reload" -eq 0 ] && [ "$wifi_changed" -eq 0 ] && [ "$iface_action" != "ifup" ] && \
       [ "$prev_active_ip" = "$w_ip" ] && [ "$prev_ifindexes" = "$cur_ifindexes" ] && relayd_sockets_healthy "$w_if" "$w_ip"; then
        [ -n "$w_gw" ] && [ -n "$w_if" ] && {
            ip route replace "${w_gw}/32" dev "$w_if" scope link 2>/dev/null || true
            ip route replace default via "$w_gw" dev "$w_if" metric 20 2>/dev/null || true
        }
        [ -x /etc/hotplug.d/iface/35-repeater-opt ] && sh /etc/hotplug.d/iface/35-repeater-opt --force >/dev/null 2>&1 || true
        unlock_repeater_sync
        return 0
    fi

    [ "$need_reload" -eq 1 ] && /etc/init.d/network reload >/dev/null 2>&1 || true
    [ -n "$w_gw" ] && [ -n "$w_if" ] && {
        ip route replace "${w_gw}/32" dev "$w_if" scope link 2>/dev/null || true
        ip route replace default via "$w_gw" dev "$w_if" metric 20 2>/dev/null || true
    }
    /etc/init.d/firewall reload >/dev/null 2>&1 || true
    [ "$need_reload" -eq 1 ] && /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
    /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
    [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
    sleep 1
    killall -q relayd 2>/dev/null || true
    if [ "$prev_active_ip" != "$w_ip" ]; then
        ip neigh flush dev br-lan 2>/dev/null || true
    else
        ip neigh flush dev br-lan nud failed 2>/dev/null || true
    fi
    flush_relayd_routing_tables
    if [ -n "$w_gw" ] && [ -n "$w_if" ]; then
        ping -c 1 -W 1 -I "$w_if" "$w_gw" >/dev/null 2>&1 || true
    fi
    if command -v relayd >/dev/null 2>&1 && [ -x /etc/init.d/relayd ]; then
        /etc/init.d/relayd start >/dev/null 2>&1 || true
        pgrep -x relayd >/dev/null 2>&1 || /etc/init.d/relayd restart >/dev/null 2>&1 || true
        (
            sleep 4
            [ "$(uci -q get maxnet_mesh.local.mode 2>/dev/null)" = "repeater" ] || exit 0
            [ -s /tmp/maxnet_repeater_active_ip ] || exit 0
            relayd_sockets_healthy "" "" || /etc/init.d/relayd restart >/dev/null 2>&1 || true
        ) </dev/null >/dev/null 2>&1 &
    fi
    sync_router_identity_hosts "$w_ip" >/dev/null 2>&1 || true
    type sync_tailscale_lan_routes >/dev/null 2>&1 && sync_tailscale_lan_routes "$w_ip" "$w_mask" >/dev/null 2>&1 || true
    [ -x /etc/hotplug.d/iface/35-repeater-opt ] && sh /etc/hotplug.d/iface/35-repeater-opt --force >/dev/null 2>&1 || true
    if [ "${OpenWrt_SKIP_WSD_RESTART:-0}" != "1" ] && [ -x /etc/init.d/maxnet_wsd ]; then
        /etc/init.d/maxnet_wsd restart >/dev/null 2>&1 || true
    fi
    [ "$wifi_changed" -eq 1 ] && /sbin/wifi reload >/dev/null 2>&1 || true
    touch /tmp/maxnet_repeater_boot_synced 2>/dev/null || true
    if [ "$drop_changed" -eq 1 ]; then
        /etc/init.d/dropbear restart >/dev/null 2>&1 || true
    fi
    if [ "$had_stage1" -eq 1 ] || { [ -n "$prev_active_ip" ] && [ "$prev_active_ip" != "$w_ip" ]; }; then
        kick_lan_wifi_clients_renew >/dev/null 2>&1 || true
    fi
    unlock_repeater_sync
    return 0
}

# Gently bounce wireless LAN clients so phones/laptops renew DHCP immediately after IP or mode shift.
kick_lan_wifi_clients_renew() {
    local obj mac
    for obj in $(ubus list 'hostapd.*' 2>/dev/null); do
        for mac in $(ubus -t 2 call "$obj" get_clients 2>/dev/null | jq -r '.clients // {} | keys[]' 2>/dev/null); do
            ubus -t 2 call "$obj" del_client "{\"addr\":\"$mac\",\"reason\":1,\"deauth\":true,\"ban_time\":0}" >/dev/null 2>&1 || true
        done
    done
}

# Stage-1 Recovery: restore reachable local static IP + DHCP server when repeater has no uplink.
teardown_repeater_to_stage1() {
    local restore_ip="${1:-$(uci -q get maxnet_mesh.backup.lan_ip)}" restore_mask
    [ -n "$restore_ip" ] || restore_ip="192.168.100.1"
    restore_mask=$(uci -q get maxnet_mesh.backup.netmask || echo "255.255.255.0")

    lock_repeater_sync || true
    uci -q delete network.repeater_bridge
    uci -q delete network.wwan6
    uci -q delete network.lan6
    uci -q set network.lan.proto='static'
    uci -q set network.lan.ipaddr="$restore_ip"
    uci -q set network.lan.netmask="$restore_mask"
    uci -q delete network.lan.gateway
    uci -q delete network.lan.dns
    uci -q set network.lan.ip6assign='60'
    uci commit network 2>/dev/null || true

    uci -q delete dhcp.wwan6
    uci -q delete dhcp.wwan
    uci -q set dhcp.lan.ignore='0'
    uci -q set dhcp.lan.dhcpv4='server'
    uci -q set dhcp.lan.force='1'
    uci -q set dhcp.lan.ra='hybrid'
    uci -q set dhcp.lan.dhcpv6='hybrid'
    uci -q set dhcp.lan.ndp='hybrid'
    uci -q set dhcp.lan.ra_slaac='1'
    sync_lan_dhcp_options "$restore_ip"

    set_wwan_firewall_zone 'wan' '1'
    sync_router_identity_hosts "$restore_ip" >/dev/null 2>&1 || true
    rm -f /tmp/maxnet_repeater_active_ip /tmp/maxnet_repeater_ifindexes /tmp/maxnet_repeater_subnet_shifted /tmp/maxnet_repeater_boot_synced 2>/dev/null || true
    [ -x /etc/init.d/bridger ] && /etc/init.d/bridger start >/dev/null 2>&1 || true

    [ -x /etc/init.d/relayd ] && /etc/init.d/relayd stop >/dev/null 2>&1 || true
    flush_relayd_routing_tables
    if [ "$(uci -q get maxnet_mesh.local.mode)" != "repeater" ]; then
        local d_rst=0
        for dsec in $(uci -q show dropbear 2>/dev/null | sed -n 's/^dropbear\.\([^.=]*\)=dropbear$/\1/p'); do
            [ "$(uci -q get "dropbear.${dsec}.Interface")" != "lan" ] && {
                uci -q set "dropbear.${dsec}.Interface=lan"
                d_rst=1
            }
        done
        [ "$d_rst" -eq 1 ] && {
            uci commit dropbear 2>/dev/null || true
            /etc/init.d/dropbear restart >/dev/null 2>&1 || true
        }
    fi
    /etc/init.d/network reload >/dev/null 2>&1 || true
    /etc/init.d/firewall reload >/dev/null 2>&1 || true
    /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
    /etc/init.d/odhcpd restart >/dev/null 2>&1 || true
    /etc/init.d/avahi-daemon restart >/dev/null 2>&1 || true
    unlock_repeater_sync
    type sync_tailscale_lan_routes >/dev/null 2>&1 && sync_tailscale_lan_routes "$restore_ip" "$restore_mask" >/dev/null 2>&1 || true
    [ -x /etc/init.d/maxnet_wsd ] && /etc/init.d/maxnet_wsd restart >/dev/null 2>&1 || true
    kick_lan_wifi_clients_renew >/dev/null 2>&1 || true
}

get_br_lan_section() {
    local sec
    sec=$(uci -q show network 2>/dev/null | sed -n "s/^network\.\([^.=]*\)\.name='br-lan'$/\1/p" | head -n 1)
    [ -n "$sec" ] || sec="@device[0]"
    printf '%s' "$sec"
}

get_default_lan_switch_ports() {
    local ports="" p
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

detect_wan_port_mode() {
    local dev_sec br_ports wl_dev
    dev_sec=$(get_br_lan_section)
    br_ports=$(uci -q get "network.${dev_sec}.ports" 2>/dev/null || true)
    if printf '%s\n' "$br_ports" | grep -qw "wan" || { [ -z "$br_ports" ] && [ -d /sys/class/net/wan/brport ]; }; then
        echo "wan_as_lan"
        return 0
    fi
    wl_dev=$(uci -q get network.wan_lan.device 2>/dev/null || true)
    if [ "$wl_dev" = "lan1" ] && ! printf '%s\n' "$br_ports" | grep -qw "lan1"; then
        echo "lan_as_wan_1"
        return 0
    fi
    if [ "$wl_dev" = "lan4" ] && ! printf '%s\n' "$br_ports" | grep -qw "lan4"; then
        echo "lan_as_wan_4"
        return 0
    fi
    echo "standard"
}

is_client_on_bridge_port() {
    local client_ip="${1#::ffff:}" port_dev="$2" mac="" pno_hex="" pno=""
    [ -n "$client_ip" ] && [ -n "$port_dev" ] && [ -d "/sys/class/net/$port_dev/brport" ] || return 1
    mac=$(ip neigh show "$client_ip" 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="lladdr"){print tolower($(i+1)); exit}}')
    [ -z "$mac" ] && mac=$(awk -v ip="$client_ip" '$1==ip {print tolower($4); exit}' /proc/net/arp 2>/dev/null)
    [ -n "$mac" ] && [ "$mac" != "00:00:00:00:00:00" ] || return 1
    if [ -r "/sys/class/net/$port_dev/brport/port_no" ]; then
        IFS= read -r pno_hex < "/sys/class/net/$port_dev/brport/port_no" 2>/dev/null || pno_hex=""
        [ -n "$pno_hex" ] && pno=$(printf '%d' "$pno_hex" 2>/dev/null || echo "")
    fi
    if [ -n "$pno" ] && command -v brctl >/dev/null 2>&1; then
        brctl showmacs br-lan 2>/dev/null | awk -v p="$pno" -v m="$mac" 'NR>1 && $1==p && tolower($2)==m && $3=="no" {found=1; exit} END{exit(found?0:1)}' && return 0
    fi
    bridge fdb show dev "$port_dev" 2>/dev/null | grep -iq "$mac"
}

backup_wan_port_mode_state() {
    local bak_dir="/tmp/maxnet_wan_mode_backup"
    # Preserve the last confirmed baseline while an unconfirmed remap is pending
    [ -f /tmp/maxnet_wan_mode_pending ] && [ -s "$bak_dir/network" ] && return 0
    mkdir -p "$bak_dir"
    cp -f /etc/config/network "$bak_dir/network" 2>/dev/null || true
    cp -f /etc/config/firewall "$bak_dir/firewall" 2>/dev/null || true
    cp -f /etc/config/maxnet_mesh "$bak_dir/maxnet_mesh" 2>/dev/null || true
    [ -s /etc/topology_layers.json ] && cp -f /etc/topology_layers.json "$bak_dir/topology_layers.json" 2>/dev/null || true
}

rollback_wan_port_mode() {
    local bak_dir="/tmp/maxnet_wan_mode_backup" skip_live="${1:-0}" restored_mode="standard"
    rm -f /tmp/maxnet_wan_mode_pending
    [ -s "$bak_dir/network" ] || return 1
    cp -f "$bak_dir/network" /etc/config/network
    [ -s "$bak_dir/firewall" ] && cp -f "$bak_dir/firewall" /etc/config/firewall
    [ -s "$bak_dir/maxnet_mesh" ] && cp -f "$bak_dir/maxnet_mesh" /etc/config/maxnet_mesh
    [ -s "$bak_dir/topology_layers.json" ] && cp -f "$bak_dir/topology_layers.json" /etc/topology_layers.json
    restored_mode=$(detect_wan_port_mode 2>/dev/null || echo "standard")
    if [ "$skip_live" != "1" ]; then
        /sbin/ifdown wan_lan >/dev/null 2>&1 || true
        /sbin/ifdown wan_lan6 >/dev/null 2>&1 || true
        brctl delif br-lan wan >/dev/null 2>&1 || true
        apply_wan_port_mode_live "$restored_mode" >/dev/null 2>&1 || {
            /etc/init.d/network reload >/dev/null 2>&1 || true
            /etc/init.d/firewall reload >/dev/null 2>&1 || true
            [ -x /etc/init.d/multilinkd ] && /etc/init.d/multilinkd restart >/dev/null 2>&1 || true
        }
    fi
    logger -t maxnet_net "Auto-rolled back WAN/LAN port mapping to $restored_mode"
    return 0
}

apply_wan_port_mode_live() {
    local mode="$1" op_mode wan_lan_dev=""
    op_mode=$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")
    [ "$mode" = "lan_as_wan_1" ] && wan_lan_dev="lan1"
    [ "$mode" = "lan_as_wan_4" ] && wan_lan_dev="lan4"

    if [ "$mode" = "wan_as_lan" ]; then
        ubus -t 3 call network reload >/dev/null 2>&1 || /etc/init.d/network reload >/dev/null 2>&1 || true
        brctl addif br-lan wan 2>/dev/null || true
        ip link set dev wan up 2>/dev/null || true
    elif [ -n "$wan_lan_dev" ]; then
        brctl delif br-lan "$wan_lan_dev" 2>/dev/null || true
        ubus -t 3 call network reload >/dev/null 2>&1 || /etc/init.d/network reload >/dev/null 2>&1 || true
        /sbin/ifup wan >/dev/null 2>&1 || true
        /sbin/ifup wan_lan >/dev/null 2>&1 || true
        /sbin/ifup wan_lan6 >/dev/null 2>&1 || true
    else
        brctl delif br-lan wan 2>/dev/null || true
        ubus -t 3 call network reload >/dev/null 2>&1 || /etc/init.d/network reload >/dev/null 2>&1 || true
        [ "$op_mode" = "router" ] && { /sbin/ifup wan >/dev/null 2>&1 || true; /sbin/ifup wan6 >/dev/null 2>&1 || true; }
    fi

    /etc/init.d/firewall reload >/dev/null 2>&1 || true
    [ -x /etc/init.d/multilinkd ] && /etc/init.d/multilinkd restart >/dev/null 2>&1 || true
}

apply_wan_port_mode() {
    local mode="$1" skip_live="${2:-0}" op_mode dev_sec default_ports new_ports wan_zone_sec wan_lan_dev="" p
    case "$mode" in
        standard|wan_as_lan|lan_as_wan_1|lan_as_wan_4) ;;
        *) WAN_PORT_ERR="Unsupported WAN port mode: $mode"; return 1 ;;
    esac

    op_mode=$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")
    case "$mode" in
        lan_as_wan_1|lan_as_wan_4)
            if [ "$op_mode" != "router" ]; then
                WAN_PORT_ERR="Secondary LAN-as-WAN Failover requires Router mode (active mode: $op_mode)."
                return 1
            fi
            ;;
    esac

    dev_sec=$(get_br_lan_section)
    default_ports=$(get_default_lan_switch_ports)
    wan_zone_sec=$(uci -q show firewall 2>/dev/null | sed -n "s/^firewall\.\([^.=]*\)\.name='wan'$/\1/p" | head -n 1)
    [ -n "$wan_zone_sec" ] || wan_zone_sec="@zone[1]"

    case "$mode" in
        standard)
            [ -d /sys/class/net/wan ] || { WAN_PORT_ERR="Physical WAN port not present on hardware."; return 1; }
            new_ports="$default_ports"
            ;;
        wan_as_lan)
            [ -d /sys/class/net/wan ] || { WAN_PORT_ERR="Physical WAN port not present on hardware."; return 1; }
            new_ports="$default_ports wan"
            ;;
        lan_as_wan_1)
            [ -d /sys/class/net/lan1 ] || { WAN_PORT_ERR="Physical LAN 1 port not present on hardware."; return 1; }
            wan_lan_dev="lan1"
            new_ports=""
            for p in $default_ports; do
                [ "$p" = "lan1" ] && continue
                new_ports="$new_ports $p"
            done
            new_ports=$(printf '%s' "$new_ports" | xargs)
            ;;
        lan_as_wan_4)
            [ -d /sys/class/net/lan4 ] || { WAN_PORT_ERR="Physical LAN 4 port not present on hardware."; return 1; }
            wan_lan_dev="lan4"
            new_ports=""
            for p in $default_ports; do
                [ "$p" = "lan4" ] && continue
                new_ports="$new_ports $p"
            done
            new_ports=$(printf '%s' "$new_ports" | xargs)
            ;;
    esac

    backup_wan_port_mode_state

    # 1. Reconfigure br-lan bridge port membership cleanly
    uci -q delete "network.${dev_sec}.ports"
    for p in $new_ports; do
        uci -q add_list "network.${dev_sec}.ports=$p"
    done

    # 2. Configure primary wan / secondary wan_lan interfaces and firewall wan zone
    uci -q del_list "firewall.${wan_zone_sec}.network=wan_lan" 2>/dev/null || true
    uci -q del_list "firewall.${wan_zone_sec}.network=wan_lan6" 2>/dev/null || true

    if [ "$mode" = "wan_as_lan" ]; then
        uci -q delete network.wan_lan 2>/dev/null || true
        uci -q delete network.wan_lan6 2>/dev/null || true
        uci -q set network.wan.disabled='1'
        uci -q set network.wan6.disabled='1'
    elif [ -n "$wan_lan_dev" ]; then
        uci -q delete network.wan.disabled 2>/dev/null || true
        uci -q delete network.wan6.disabled 2>/dev/null || true
        [ -z "$(uci -q get network.wan.proto)" ] && uci -q set network.wan.proto='dhcp'
        [ -z "$(uci -q get network.wan.device)" ] && uci -q set network.wan.device='wan'
        uci -q set network.wan.metric='20'

        uci -q set network.wan_lan='interface'
        uci -q set "network.wan_lan.device=$wan_lan_dev"
        uci -q set network.wan_lan.proto='dhcp'
        uci -q set network.wan_lan.metric='30'
        uci -q set network.wan_lan.defaultroute='1'

        uci -q set network.wan_lan6='interface'
        uci -q set "network.wan_lan6.device=$wan_lan_dev"
        uci -q set network.wan_lan6.proto='dhcpv6'
        uci -q set network.wan_lan6.reqaddress='try'
        uci -q set network.wan_lan6.reqprefix='auto'
        uci -q set network.wan_lan6.metric='30'

        uci -q add_list "firewall.${wan_zone_sec}.network=wan_lan"
        uci -q add_list "firewall.${wan_zone_sec}.network=wan_lan6"
    else
        # standard
        uci -q delete network.wan_lan 2>/dev/null || true
        uci -q delete network.wan_lan6 2>/dev/null || true
        if [ "$op_mode" = "router" ]; then
            uci -q delete network.wan.disabled 2>/dev/null || true
            uci -q delete network.wan6.disabled 2>/dev/null || true
            [ -z "$(uci -q get network.wan.proto)" ] && uci -q set network.wan.proto='dhcp'
            [ -z "$(uci -q get network.wan.device)" ] && uci -q set network.wan.device='wan'
        else
            uci -q set network.wan.disabled='1'
            uci -q set network.wan6.disabled='1'
        fi
    fi

    uci -q set "maxnet_mesh.local.wan_port_mode=$mode"
    uci commit network
    uci commit firewall
    uci commit maxnet_mesh

    # Sync /etc/topology_layers.json so UI topology stays coherent across reboots
    if [ -s /etc/topology_layers.json ] && command -v jq >/dev/null 2>&1; then
        jq --arg m "$mode" 'if .tree then .tree.wan_mode = $m else . end' /etc/topology_layers.json > /etc/topology_layers.json.tmp.$$ 2>/dev/null \
            && mv -f /etc/topology_layers.json.tmp.$$ /etc/topology_layers.json 2>/dev/null || rm -f /etc/topology_layers.json.tmp.$$
    fi

    # Live netifd & bridge hardware reconfiguration unless deferred by CGI response flush
    if [ "$skip_live" != "1" ]; then
        apply_wan_port_mode_live "$mode"
    fi
    return 0
}
