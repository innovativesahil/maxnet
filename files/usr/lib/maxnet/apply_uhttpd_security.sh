#!/bin/sh
# Detached helper to safely apply uhttpd HTTP/HTTPS configuration after CGI finishes.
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

sleep 1
if [ "$(pidof uhttpd >/dev/null 2>&1; echo $?)" -eq 0 ]; then
    /etc/init.d/uhttpd reload >>"$LOG_FILE" 2>&1 || /etc/init.d/uhttpd restart >>"$LOG_FILE" 2>&1 || true
else
    /etc/init.d/uhttpd start >>"$LOG_FILE" 2>&1 || true
fi

if [ "$HTTPS_MODE" = "true" ]; then
    tls_ok=0
    for _i in 1 2 3 4 5 6; do
        if is_port_up 443 && is_port_up 80; then
            tls_ok=1
            break
        fi
        sleep 1
    done

    if [ "$tls_ok" -ne 1 ]; then
        uci -q delete uhttpd.main.listen_https
        uci set uhttpd.main.redirect_https=0
        if [ -z "$(uci -q get uhttpd.main.listen_http)" ]; then
            uci add_list uhttpd.main.listen_http='0.0.0.0:80'
            uci add_list uhttpd.main.listen_http='[::]:80'
        fi
        uci commit uhttpd
        if [ -f "$SEC_FILE" ] && command -v jq >/dev/null 2>&1; then
            jq '. + {"force_https":false}' "$SEC_FILE" > "${SEC_FILE}.tmp" 2>/dev/null && mv -f "${SEC_FILE}.tmp" "$SEC_FILE"
        fi
        /etc/init.d/uhttpd restart >>"$LOG_FILE" 2>&1 || /etc/init.d/uhttpd start >>"$LOG_FILE" 2>&1 || true
    fi
else
    http_ok=0
    for _i in 1 2 3 4; do
        if is_port_up 80; then
            http_ok=1
            break
        fi
        sleep 1
    done
    if [ "$http_ok" -ne 1 ]; then
        /etc/init.d/uhttpd restart >>"$LOG_FILE" 2>&1 || /etc/init.d/uhttpd start >>"$LOG_FILE" 2>&1 || true
    fi
fi
