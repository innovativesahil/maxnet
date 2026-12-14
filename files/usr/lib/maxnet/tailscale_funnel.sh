#!/bin/sh
# Shared Tailscale Funnel controller for /cgi-bin/tailscale, /etc/init.d/tailscale, and /cgi-bin/device.

TS_FUNNEL_CONF="/etc/tailscale_funnel.json"
TS_SOCK="/var/run/tailscale/tailscaled.sock"
TS_FUNNEL_ERR=""

ts_funnel_default_storage_port() {
    local p
    p=$(jq -r '.port // 5000' /etc/dufs.json 2>/dev/null || echo 5000)
    case "$p" in ''|*[!0-9]*) p=5000 ;; esac
    [ "$p" -ge 1 ] 2>/dev/null && [ "$p" -le 65535 ] 2>/dev/null || p=5000
    printf '%s' "$p"
}

ts_funnel_default_lan_ip() {
    local ip=""
    [ -r /usr/lib/maxnet/net_helpers.sh ] && {
        type get_runtime_lan_ip >/dev/null 2>&1 || . /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
        ip=$(get_runtime_lan_ip 2>/dev/null || true)
    }
    [ -n "$ip" ] || ip="127.0.0.1"
    printf '%s' "$ip"
}

ts_funnel_read_conf() {
    local def_ip raw
    def_ip=$(ts_funnel_default_lan_ip)
    if [ -s "$TS_FUNNEL_CONF" ]; then
        raw=$(cat "$TS_FUNNEL_CONF" 2>/dev/null)
        if printf '%s' "$raw" | jq -e 'type == "object"' >/dev/null 2>&1; then
            printf '%s' "$raw" | jq -cn --arg dip "$def_ip" --slurpfile c "$TS_FUNNEL_CONF" '
                ($c[0] // {}) as $o |
                ($o.custom_port == true) as $cp |
                ($o.custom_lan == true) as $cl |
                (($o.mode // "https") |
                  if . == "custom_http" or . == "http" then "http"
                  elif . == "custom_tcp" or . == "tcp" then "tcp"
                  else "https" end) as $m |
                {
                    enabled: ($o.enabled == true),
                    mode: $m,
                    custom_port: $cp,
                    https_port: (if $cp then (($o.https_port // "443") | tostring) else "443" end),
                    custom_lan: $cl,
                    target_host: (if $cl and (($o.target_host // "") != "") then $o.target_host else $dip end),
                    target_port: (if (($o.target_port // 0) | tonumber? // 0) > 0 then ($o.target_port | tonumber)
                                  elif $m == "http" then 80
                                  else 443 end),
                    router_ip: $dip
                }'
            return 0
        fi
    fi
    jq -cn --arg dip "$def_ip" '{enabled:false, mode:"https", custom_port:false, https_port:"443", custom_lan:false, target_host:$dip, target_port:443, router_ip:$dip}'
}

ts_funnel_host_fmt() {
    local h="$1"
    case "$h" in
        *:*)
            case "$h" in \[*\]) printf '%s' "$h" ;; *) printf '[%s]' "$h" ;; esac
            ;;
        *) printf '%s' "$h" ;;
    esac
}

ts_funnel_public_url() {
    local dns="$1" en="$2" mode="$3" port="$4" hp=""
    dns=$(printf '%s' "$dns" | sed 's/\.$//')
    [ "$en" = "true" ] && [ -n "$dns" ] || { printf ''; return 0; }
    [ "$port" = "443" ] && hp="$dns" || hp="${dns}:${port}"
    case "$mode" in
        tcp|custom_tcp) printf 'tcp://%s:%s' "$dns" "$port" ;;
        *) printf 'https://%s/' "$hp" ;;
    esac
}

apply_tailscale_funnel() {
    TS_FUNNEL_ERR=""
    local cfg en mode port thost tport st_json bstate online acl_ok host_fmt out="" rc=0
    cfg=$(ts_funnel_read_conf)
    en=$(printf '%s' "$cfg" | jq -r '.enabled')
    mode=$(printf '%s' "$cfg" | jq -r '.mode')
    port=$(printf '%s' "$cfg" | jq -r '.https_port')
    thost=$(printf '%s' "$cfg" | jq -r '.target_host')
    tport=$(printf '%s' "$cfg" | jq -r '.target_port')

    [ -S "$TS_SOCK" ] || {
        [ "$en" != "true" ] && return 0
        TS_FUNNEL_ERR="Tailscale daemon is not running."
        return 1
    }

    if [ "$en" != "true" ]; then
        timeout 6 tailscale funnel reset >/dev/null 2>&1 || true
        return 0
    fi

    case "$port" in
        443|8443|10000) ;;
        *) TS_FUNNEL_ERR="Tailscale Funnel only supports public ports 443, 8443, or 10000."; return 1 ;;
    esac
    case "$mode" in
        https|http|tcp|custom_https|custom_http|custom_tcp|full_storage|shares_only) ;;
        *) TS_FUNNEL_ERR="Unsupported protocol mode."; return 1 ;;
    esac
    case "$thost" in
        ''|*[!A-Za-z0-9.:_-]*) TS_FUNNEL_ERR="Invalid target host address."; return 1 ;;
    esac
    case "$tport" in
        ''|*[!0-9]*) TS_FUNNEL_ERR="Invalid target port (must be 1-65535)."; return 1 ;;
    esac
    [ "$tport" -ge 1 ] && [ "$tport" -le 65535 ] || { TS_FUNNEL_ERR="Target port out of range (1-65535)."; return 1; }

    st_json=$(curl -s --max-time 2 --unix-socket "$TS_SOCK" http://local-tailscaled.sock/localapi/v0/status 2>/dev/null || true)
    bstate=$(printf '%s' "$st_json" | jq -r '.BackendState // ""' 2>/dev/null)
    online=$(printf '%s' "$st_json" | jq -r '.Self.Online // false' 2>/dev/null)
    acl_ok=$(printf '%s' "$st_json" | jq -r '((.Self.CapMap // {}) | has("funnel"))' 2>/dev/null || echo false)
    if [ "$bstate" != "Running" ] || [ "$online" != "true" ]; then
        TS_FUNNEL_ERR="Tailscale must be connected and online before enabling Funnel."
        return 1
    fi
    if [ "$acl_ok" != "true" ]; then
        TS_FUNNEL_ERR="Funnel ACL capability is not enabled on this tailnet (add funnel nodeAttr in Tailscale Admin -> Access Controls)."
        return 1
    fi

    host_fmt=$(ts_funnel_host_fmt "$thost")
    timeout 6 tailscale funnel reset >/dev/null 2>&1 || true
    case "$mode" in
        http|custom_http)
            out=$(timeout 10 tailscale funnel --bg "--https=${port}" "http://${host_fmt}:${tport}" 2>&1)
            rc=$?
            ;;
        tcp|custom_tcp)
            out=$(timeout 10 tailscale funnel --bg "--tcp=${port}" "tcp://${host_fmt}:${tport}" 2>&1)
            rc=$?
            ;;
        *)
            out=$(timeout 10 tailscale funnel --bg "--https=${port}" "https+insecure://${host_fmt}:${tport}" 2>&1)
            rc=$?
            ;;
    esac
    if [ "$rc" -ne 0 ]; then
        if [ "$rc" -eq 124 ] || [ "$rc" -eq 143 ]; then
            TS_FUNNEL_ERR="Tailscale Funnel timed out talking to daemon."
        else
            TS_FUNNEL_ERR=$(printf '%s' "$out" | tr '\r\n' ' ' | head -c 260)
        fi
        [ -n "$TS_FUNNEL_ERR" ] || TS_FUNNEL_ERR="tailscale funnel command failed."
        return 1
    fi
    if [ "$mode" != "tcp" ] && [ "$mode" != "custom_tcp" ]; then
        local dns_warm
        dns_warm=$(printf '%s' "$st_json" | jq -r '.Self.DNSName // ""' 2>/dev/null | sed 's/\.$//')
        [ -n "$dns_warm" ] && timeout 15 tailscale cert --cert-file - --key-file - "$dns_warm" >/dev/null 2>&1 </dev/null &
    fi
    return 0
}

emit_tailscale_funnel_json() {
    local cfg en mode cport port clan thost tport rip st_json sc_json dns="" acl_ok=false active=false pub_url="" hp=""
    local sub="" dom_suffix="" magic_suffix=""
    cfg=$(ts_funnel_read_conf)
    en=$(printf '%s' "$cfg" | jq -r '.enabled')
    mode=$(printf '%s' "$cfg" | jq -r '.mode')
    cport=$(printf '%s' "$cfg" | jq -r '.custom_port')
    port=$(printf '%s' "$cfg" | jq -r '.https_port')
    clan=$(printf '%s' "$cfg" | jq -r '.custom_lan')
    thost=$(printf '%s' "$cfg" | jq -r '.target_host')
    tport=$(printf '%s' "$cfg" | jq -r '.target_port')
    rip=$(printf '%s' "$cfg" | jq -r '.router_ip')
    if [ -S "$TS_SOCK" ]; then
        st_json=$(curl -s --max-time 2 --unix-socket "$TS_SOCK" http://local-tailscaled.sock/localapi/v0/status 2>/dev/null || true)
        dns=$(printf '%s' "$st_json" | jq -r '.Self.DNSName // ""' 2>/dev/null | sed 's/\.$//')
        magic_suffix=$(printf '%s' "$st_json" | jq -r '.CurrentTailnet.MagicDNSSuffix // ""' 2>/dev/null | sed 's/^\.//; s/\.$//')
        case "$dns" in
            *.*)
                sub="${dns%%.*}"
                dom_suffix=".${dns#*.}"
                ;;
            *)
                sub=$(printf '%s' "$st_json" | jq -r '.Self.HostName // ""' 2>/dev/null)
                [ -n "$magic_suffix" ] && dom_suffix=".${magic_suffix}"
                ;;
        esac
        acl_ok=$(printf '%s' "$st_json" | jq -r '((.Self.CapMap // {}) | has("funnel"))' 2>/dev/null || echo false)
        sc_json=$(curl -s --max-time 2 --unix-socket "$TS_SOCK" http://local-tailscaled.sock/localapi/v0/serve-config 2>/dev/null || echo 'null')
        if [ -n "$dns" ] && printf '%s' "$sc_json" | jq -e --arg hp "${dns}:${port}" '(.AllowFunnel // {})[$hp] == true' >/dev/null 2>&1; then
            active=true
            pub_url=$(ts_funnel_public_url "$dns" true "$mode" "$port")
        fi
    fi
    jq -cn \
        --argjson enabled "$en" \
        --argjson active "$active" \
        --argjson acl_capable "$acl_ok" \
        --arg mode "$mode" \
        --argjson custom_port "$cport" \
        --arg https_port "$port" \
        --argjson custom_lan "$clan" \
        --arg target_host "$thost" \
        --argjson target_port "$tport" \
        --arg router_ip "$rip" \
        --arg dns_name "$dns" \
        --arg subdomain "$sub" \
        --arg domain_suffix "$dom_suffix" \
        --arg public_url "$pub_url" \
        --arg error "$TS_FUNNEL_ERR" \
        '{enabled:$enabled, active:$active, acl_capable:$acl_capable, mode:$mode, custom_port:$custom_port, https_port:$https_port, custom_lan:$custom_lan, target_host:$target_host, target_port:$target_port, router_ip:$router_ip, dns_name:$dns_name, subdomain:$subdomain, domain_suffix:$domain_suffix, public_url:$public_url, error:$error}'
}

emit_tailscale_funnel_active_only() {
    [ -s "$TS_FUNNEL_CONF" ] || { echo '{"active":false,"public_url":""}'; return 0; }
    local en
    en=$(jq -r '.enabled // false' "$TS_FUNNEL_CONF" 2>/dev/null || echo false)
    [ "$en" = "true" ] || { echo '{"active":false,"public_url":""}'; return 0; }
    emit_tailscale_funnel_json | jq -cn --slurpfile f /dev/stdin '{active:($f[0].active // false), public_url:($f[0].public_url // "")}' 2>/dev/null || echo '{"active":false,"public_url":""}'
}
