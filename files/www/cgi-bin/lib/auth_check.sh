#!/bin/sh
# ==============================================================================
# OpenWrt ENTERPRISE CGI AUTHENTICATION GUARDIAN
# POSIX-Compliant Central Session Authorization Verifier
# Copyright (c) 2026 Mahendra Mali - Max. All Rights Reserved.
# ==============================================================================

SESS_DIR="${SESS_DIR:-/tmp/sessions}"
AUTH_IDLE_TIMEOUT=604800 # 7 days session idle timeout

send_unauthorized() {
    printf "Status: 401 Unauthorized\r\n"
    printf "Content-Type: application/json\r\n"
    printf "Cache-Control: no-cache, no-store, must-revalidate\r\n\r\n"
    printf '{"error":"Unauthorized","message":"Authentication required or session expired"}\n'
    exit 0
}

require_auth() {
    # Allow preflight OPTIONS requests cleanly
    if [ "${REQUEST_METHOD:-}" = "OPTIONS" ]; then
        printf "Status: 204 No Content\r\n"
        printf "Content-Type: text/plain\r\n\r\n"
        exit 0
    fi

    # Enforce same-origin CSRF protection on browser state-changing requests
    case "${REQUEST_METHOD:-}" in
        POST|PUT|DELETE|PATCH)
            if [ -n "${HTTP_ORIGIN:-}" ] && [ -n "${HTTP_HOST:-}" ]; then
                _orig_host="${HTTP_ORIGIN#http://}"
                _orig_host="${_orig_host#https://}"
                _orig_host="${_orig_host%%/*}"
                _orig_lc=$(printf '%s' "$_orig_host" | tr 'A-Z' 'a-z')
                _host_lc=$(printf '%s' "$HTTP_HOST" | tr 'A-Z' 'a-z')
                if [ "$_orig_lc" != "$_host_lc" ]; then
                    printf "Status: 403 Forbidden\r\n"
                    printf "Content-Type: application/json\r\n"
                    printf "Cache-Control: no-cache, no-store, must-revalidate\r\n\r\n"
                    printf '{"error":"Forbidden","message":"Cross-origin request blocked by CSRF policy"}\n'
                    exit 0
                fi
            fi
            ;;
    esac

    AUTH_TOKEN=""

    # 1. Check Authorization header (Bearer <token> or raw token)
    if [ -n "${HTTP_AUTHORIZATION:-}" ]; then
        AUTH_TOKEN=$(printf "%s" "$HTTP_AUTHORIZATION" | sed -e 's/^[bB][eE][aA][rR][eE][rR][ ]*//' -e 's/[ ]*$//')
    fi

    # 2. Check X-Session-Token header
    if [ -z "$AUTH_TOKEN" ] && [ -n "${HTTP_X_SESSION_TOKEN:-}" ]; then
        AUTH_TOKEN="$HTTP_X_SESSION_TOKEN"
    fi

    # 3. Check Cookie header (maxnet_token=... or token=...)
    if [ -z "$AUTH_TOKEN" ] && [ -n "${HTTP_COOKIE:-}" ]; then
        AUTH_TOKEN=$(printf "%s" "$HTTP_COOKIE" | sed -n 's/.*maxnet_token=\([a-f0-9]\{32\}\).*/\1/p')
        [ -z "$AUTH_TOKEN" ] && AUTH_TOKEN=$(printf "%s" "$HTTP_COOKIE" | sed -n 's/.*token=\([a-f0-9]\{32\}\).*/\1/p')
    fi

    # 4. Check query string (?token=... or &token=...)
    if [ -z "$AUTH_TOKEN" ] && [ -n "${QUERY_STRING:-}" ]; then
        AUTH_TOKEN=$(printf "%s" "$QUERY_STRING" | tr '&' '\n' | awk -F= '$1=="token"{print $2}')
        [ -z "$AUTH_TOKEN" ] && AUTH_TOKEN=$(printf "%s" "$QUERY_STRING" | sed -n 's/.*token=\([a-f0-9]\{32\}\).*/\1/p')
    fi

    # 5. Check small JSON body for POST requests if token not yet found (skip binary/multipart uploads)
    if [ -z "$AUTH_TOKEN" ] && [ "${REQUEST_METHOD:-}" = "POST" ]; then
        _is_valid_cl=0
        case "${CONTENT_LENGTH:-}" in
            ''|*[!0-9]*) ;;
            *) [ "${CONTENT_LENGTH:-0}" -gt 0 ] 2>/dev/null && [ "${CONTENT_LENGTH:-0}" -le 65536 ] 2>/dev/null && _is_valid_cl=1 ;;
        esac
        case "${CONTENT_TYPE:-}" in
            multipart/*|application/octet-stream*) _is_valid_cl=0 ;;
        esac
        if [ "$_is_valid_cl" -eq 1 ]; then
            if [ -z "${POST_DATA:-}" ]; then
                POST_DATA=$(head -c "$CONTENT_LENGTH" 2>/dev/null)
                export POST_DATA
            fi
            if [ -n "$POST_DATA" ]; then
                if command -v jq >/dev/null 2>&1; then
                    AUTH_TOKEN=$(printf "%s" "$POST_DATA" | jq -r '.token // empty' 2>/dev/null)
                fi
                if [ -z "$AUTH_TOKEN" ]; then
                    AUTH_TOKEN=$(printf "%s" "$POST_DATA" | sed -n 's/.*"token"[ ]*:[ ]*"\([a-f0-9]*\)".*/\1/p')
                fi
            fi
        fi
    fi

    # Strict token format validation: exactly 32 hex characters
    if [ -z "$AUTH_TOKEN" ] || ! printf "%s" "$AUTH_TOKEN" | grep -Eq '^[a-f0-9]{32}$'; then
        send_unauthorized
    fi

    SESS_FILE="$SESS_DIR/$AUTH_TOKEN"
    if [ ! -f "$SESS_FILE" ] || [ ! -s "$SESS_FILE" ]; then
        send_unauthorized
    fi

    # Check session expiration (idle timeout 30 min)
    NOW=$(date +%s)
    LAST_ACTIVE=""
    if command -v jq >/dev/null 2>&1; then
        LAST_ACTIVE=$(jq -r '.last_active // .created // 0' "$SESS_FILE" 2>/dev/null)
    fi
    if [ -z "$LAST_ACTIVE" ] || [ "$LAST_ACTIVE" = "0" ]; then
        LAST_ACTIVE=$(awk -F: '/"last_active"/{gsub(/[^0-9]/,"",$2); print $2}' "$SESS_FILE" 2>/dev/null)
    fi
    [ -z "$LAST_ACTIVE" ] && LAST_ACTIVE=0

    IDLE_SEC=$((NOW - LAST_ACTIVE))
    if [ "$IDLE_SEC" -gt "$AUTH_IDLE_TIMEOUT" ]; then
        rm -f "$SESS_FILE"
        send_unauthorized
    fi

    # Refresh last_active in session file (use PID to prevent concurrent rename race)
    TMP_SESS="$SESS_DIR/.tmp_${AUTH_TOKEN}_$$"
    if command -v jq >/dev/null 2>&1; then
        jq --argjson now "$NOW" '.last_active = $now' "$SESS_FILE" > "$TMP_SESS" 2>/dev/null && mv -f "$TMP_SESS" "$SESS_FILE"
    fi

    export CURRENT_AUTH_TOKEN="$AUTH_TOKEN"
    return 0
}

# Reject GET requests on state-changing CGI actions to stop cross-site GET CSRF
require_post_method() {
    if [ "${REQUEST_METHOD:-}" != "POST" ]; then
        printf "Status: 405 Method Not Allowed\r\n"
        printf "Content-Type: application/json\r\n"
        printf "Cache-Control: no-cache, no-store, must-revalidate\r\n\r\n"
        printf '{"status":"error","error":"Method Not Allowed","message":"POST required for state-changing action"}\n'
        exit 0
    fi
}

# Read HTTP POST body once without losing payload already consumed by require_auth.
read_post_body() {
    local max_len="${1:-65536}"
    if [ -n "${POST_DATA:-}" ]; then
        printf '%s' "$POST_DATA"
        return 0
    fi
    case "${CONTENT_LENGTH:-}" in
        ''|*[!0-9]*) return 1 ;;
    esac
    [ "$CONTENT_LENGTH" -gt 0 ] 2>/dev/null && [ "$CONTENT_LENGTH" -le "$max_len" ] 2>/dev/null || return 1
    POST_DATA=$(head -c "$CONTENT_LENGTH" 2>/dev/null)
    export POST_DATA
    printf '%s' "$POST_DATA"
}

get_internal_webhook_key() {
    local key_file="/tmp/.maxnet_internal_key"
    if [ ! -s "$key_file" ]; then
        local umask_old
        umask_old=$(umask)
        umask 077
        head -c 24 /dev/urandom 2>/dev/null | hexdump -ve '1/1 "%02x"' > "${key_file}.tmp.$$" 2>/dev/null
        [ -s "${key_file}.tmp.$$" ] && mv -f "${key_file}.tmp.$$" "$key_file" 2>/dev/null || rm -f "${key_file}.tmp.$$"
        chmod 600 "$key_file" 2>/dev/null || true
        umask "$umask_old"
    fi
    cat "$key_file" 2>/dev/null
}

is_trusted_internal_request() {
    # Direct CLI execution from local root script (not via uhttpd CGI)
    [ -z "${GATEWAY_INTERFACE:-}" ] && [ "$(id -u 2>/dev/null || echo 1)" = "0" ] && return 0
    # Loopback HTTP request carrying the root-only internal token and no proxy headers
    case "${REMOTE_ADDR:-}" in
        127.0.0.1|::1|::ffff:127.0.0.1) ;;
        *) return 1 ;;
    esac
    [ -n "${HTTP_X_REAL_IP:-}" ] || [ -n "${HTTP_X_FORWARDED_FOR:-}" ] && return 1
    local expected provided="${HTTP_X_OpenWrt_INTERNAL:-}"
    if [ -z "$provided" ] && [ -n "${HTTP_AUTHORIZATION:-}" ]; then
        case "$HTTP_AUTHORIZATION" in
            Internal\ *) provided="${HTTP_AUTHORIZATION#Internal }" ;;
        esac
    fi
    [ -n "$provided" ] || return 1
    expected=$(cat /tmp/.maxnet_internal_key 2>/dev/null || true)
    [ -n "$expected" ] && [ "$provided" = "$expected" ]
}
