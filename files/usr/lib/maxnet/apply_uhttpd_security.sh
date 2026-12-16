#!/bin/sh
# Ensure uhttpd stays strictly on localhost backend and verify :80 + :443 web listeners.
HTTPS_MODE="${1:-}"
SEC_FILE="/etc/maxnet_security.json"
LOG_FILE="/tmp/maxnet_uhttpd_apply.log"

is_port_up() {
    local p="$1"
    if command -v netstat >/dev/null 2>&1; then
        netstat -tlpn 2>/dev/null | grep -qE ":${p}[[:space:]]" && return 0
    fi
    if command -v ss >/dev/null 2>&1; then
        ss -tlpn 2>/dev/null | grep -qE "[:.]${p}[[:space:]]" && return 0
    fi
    return 1
}

# Keep uhttpd bound only to localhost:8080 so maxnet_wsd owns :80 and :443 cleanly
if uci -q get uhttpd.main.listen_http 2>/dev/null | grep -qE '0\.0\.0\.0:80|\[::\]:80' || [ -n "$(uci -q get uhttpd.main.listen_https 2>/dev/null)" ]; then
    uci -q delete uhttpd.main.listen_http
    uci add_list uhttpd.main.listen_http='127.0.0.1:8080'
    uci add_list uhttpd.main.listen_http='[::1]:8080'
    uci -q delete uhttpd.main.listen_https
    uci set uhttpd.main.redirect_https=0
    uci commit uhttpd
    /etc/init.d/uhttpd restart >>"$LOG_FILE" 2>&1 || true
    /etc/init.d/maxnet_wsd restart >>"$LOG_FILE" 2>&1 || true
fi

if [ "$HTTPS_MODE" = "true" ]; then
    tls_ok=0
    for _i in 1 2 3 4 5 6; do
        if is_port_up 443 && is_port_up 80 && [ -s /etc/uhttpd.crt ] && [ -s /etc/uhttpd.key ]; then
            tls_ok=1
            break
        fi
        if ! is_port_up 443 && [ -x /etc/init.d/maxnet_wsd ]; then
            /etc/init.d/maxnet_wsd restart >>"$LOG_FILE" 2>&1 || true
        fi
        sleep 1
    done

    if [ "$tls_ok" -ne 1 ] && [ -f "$SEC_FILE" ] && command -v jq >/dev/null 2>&1; then
        jq '. + {"force_https":false}' "$SEC_FILE" > "${SEC_FILE}.tmp" 2>/dev/null && mv -f "${SEC_FILE}.tmp" "$SEC_FILE"
    fi
fi
