#!/bin/sh
# OpenWrt Storage Security & Default Credential Manager
# Generates a per-device random default password (stored 0600) so Dufs (:5000)
# and Samba (SMB) go live automatically AND securely on USB drive plug-in.

STORAGE_KEY_FILE="/etc/maxnet_storage.key"
DUFS_CONF_FILE="/etc/dufs.json"
DEFAULT_STORAGE_USER="openwrt"

generate_storage_secret() {
    local secret="" attempts=0
    while [ "${#secret}" -lt 12 ] && [ "$attempts" -lt 8 ]; do
        secret=$(dd if=/dev/urandom bs=128 count=1 2>/dev/null | tr -dc 'A-HJ-NP-Za-km-z2-9' | cut -c1-12)
        attempts=$((attempts + 1))
    done
    [ "${#secret}" -ge 8 ] || secret="Mn$(date +%s | tail -c 7)x9"
    printf '%s' "$secret"
}

get_or_init_storage_key() {
    local cur=""
    if [ -s "$STORAGE_KEY_FILE" ]; then
        cur=$(tr -d '\r\n' < "$STORAGE_KEY_FILE" 2>/dev/null)
    fi
    if [ -z "$cur" ]; then
        cur=$(generate_storage_secret)
        umask 077
        printf '%s\n' "$cur" > "$STORAGE_KEY_FILE"
        chmod 600 "$STORAGE_KEY_FILE" 2>/dev/null || true
    fi
    printf '%s' "$cur"
}

ensure_storage_system_user() {
    local uname="${1:-$DEFAULT_STORAGE_USER}"
    [ -n "$uname" ] || uname="$DEFAULT_STORAGE_USER"
    if ! grep -q "^${uname}:" /etc/passwd 2>/dev/null; then
        echo "${uname}:x:1000:1000:OpenWrt Storage:/mnt/pendrive:/bin/false" >> /etc/passwd
    fi
}

ensure_storage_default_credentials() {
    local def_pass dufs_u dufs_p dufs_open cur_smb_u has_smb_pw=0

    def_pass=$(get_or_init_storage_key)
    ensure_storage_system_user "$DEFAULT_STORAGE_USER"

    # 1. Initialize /etc/dufs.json if missing or unauthenticated (unless admin explicitly allowed open access)
    if [ ! -f "$DUFS_CONF_FILE" ] || ! jq -e 'type=="object"' "$DUFS_CONF_FILE" >/dev/null 2>&1; then
        jq -cn \
            --arg u "$DEFAULT_STORAGE_USER" \
            --arg p "$def_pass" \
            '{status:"ok",enabled:true,port:5000,path:"/mnt/storage",allow_upload:true,allow_delete:true,user:$u,pass:$p,has_auth:true,allow_open:false,manual_disabled:false}' \
            > "${DUFS_CONF_FILE}.tmp" && mv -f "${DUFS_CONF_FILE}.tmp" "$DUFS_CONF_FILE"
        chmod 600 "$DUFS_CONF_FILE" 2>/dev/null || true
    else
        dufs_u=$(jq -r '.user // ""' "$DUFS_CONF_FILE" 2>/dev/null)
        dufs_p=$(jq -r '.pass // ""' "$DUFS_CONF_FILE" 2>/dev/null)
        dufs_open=$(jq -r 'if .allow_open == true then "true" else "false" end' "$DUFS_CONF_FILE" 2>/dev/null)
        if [ "$dufs_open" != "true" ] && { [ -z "$dufs_u" ] || [ -z "$dufs_p" ]; }; then
            [ -n "$dufs_u" ] || dufs_u="$DEFAULT_STORAGE_USER"
            jq --arg u "$dufs_u" --arg p "$def_pass" \
                '. + {user:$u, pass:$p, has_auth:true, allow_open:false}' \
                "$DUFS_CONF_FILE" > "${DUFS_CONF_FILE}.tmp" && mv -f "${DUFS_CONF_FILE}.tmp" "$DUFS_CONF_FILE"
            chmod 600 "$DUFS_CONF_FILE" 2>/dev/null || true
        fi
    fi

    # 2. Initialize Samba credentials safely if smbpasswd has no active hash for the configured user
    cur_smb_u=$(uci -q get samba4.pendrive.users 2>/dev/null || true)
    if [ -n "$cur_smb_u" ] && [ -s /etc/samba/smbpasswd ] && grep -q "^${cur_smb_u}:" /etc/samba/smbpasswd 2>/dev/null; then
        has_smb_pw=1
    fi

    if [ "$has_smb_pw" -eq 0 ]; then
        ensure_storage_system_user "$DEFAULT_STORAGE_USER"
        mkdir -p /etc/samba 2>/dev/null || true
        if command -v smbpasswd >/dev/null 2>&1; then
            printf '%s\n%s\n' "$def_pass" "$def_pass" | smbpasswd -s -a "$DEFAULT_STORAGE_USER" >/dev/null 2>&1 || true
        fi
        uci -q set samba4.pendrive.users="$DEFAULT_STORAGE_USER"
        uci -q set samba4.pendrive.guest_ok="no"
        uci -q set samba4.pendrive.force_root="1"
        uci commit samba4 2>/dev/null || true
    else
        [ "$(uci -q get samba4.pendrive.force_root 2>/dev/null || echo 0)" = "1" ] || {
            uci -q set samba4.pendrive.force_root="1"
            uci commit samba4 2>/dev/null || true
        }
    fi
}

sync_storage_credentials() {
    local uname="${1:-$DEFAULT_STORAGE_USER}" upass="$2" is_custom="${3:-1}" skip_dufs_restart="${4:-0}"
    local qt smb_en dufs_en
    [ -n "$uname" ] || uname="$DEFAULT_STORAGE_USER"
    [ -n "$upass" ] || return 1

    ensure_storage_system_user "$uname"
    mkdir -p /etc/samba 2>/dev/null || true
    if command -v smbpasswd >/dev/null 2>&1; then
        printf '%s\n%s\n' "$upass" "$upass" | smbpasswd -s -a "$uname" >/dev/null 2>&1 || true
    fi
    uci -q set samba4.pendrive.users="$uname"
    uci -q set samba4.pendrive.guest_ok="no"
    uci -q set samba4.pendrive.force_root="1"
    uci commit samba4 2>/dev/null || true

    printf '%s\n' "$is_custom" > /etc/maxnet_smb_custom 2>/dev/null || true
    jq -cn --arg u "$uname" --arg p "$upass" --argjson custom "$([ "$is_custom" = "1" ] && echo true || echo false)" \
        '{username:$u,password:$p,custom:$custom}' > /etc/maxnet_smb.json.tmp 2>/dev/null && \
        chmod 600 /etc/maxnet_smb.json.tmp 2>/dev/null && mv -f /etc/maxnet_smb.json.tmp /etc/maxnet_smb.json 2>/dev/null || true

    qt=$(head -c 16 /dev/urandom 2>/dev/null | hexdump -v -e '/1 "%02x"' 2>/dev/null || cat /proc/sys/kernel/random/uuid 2>/dev/null | tr -d '-')
    if [ ! -f "$DUFS_CONF_FILE" ] || ! jq -e 'type=="object"' "$DUFS_CONF_FILE" >/dev/null 2>&1; then
        jq -cn --arg u "$uname" --arg p "$upass" --arg qt "$qt" \
            '{status:"ok",enabled:true,port:5000,path:"/mnt/storage",allow_upload:true,allow_delete:true,user:$u,pass:$p,quick_token:$qt,has_auth:true,allow_open:false,manual_disabled:false}' \
            > "${DUFS_CONF_FILE}.tmp" && chmod 600 "${DUFS_CONF_FILE}.tmp" 2>/dev/null && mv -f "${DUFS_CONF_FILE}.tmp" "$DUFS_CONF_FILE"
    else
        jq --arg u "$uname" --arg p "$upass" --arg qt "$qt" \
            '. + {user:$u,pass:$p,quick_token:$qt,has_auth:true,allow_open:false}' "$DUFS_CONF_FILE" \
            > "${DUFS_CONF_FILE}.tmp" 2>/dev/null && chmod 600 "${DUFS_CONF_FILE}.tmp" 2>/dev/null && mv -f "${DUFS_CONF_FILE}.tmp" "$DUFS_CONF_FILE"
    fi

    [ -x /usr/bin/maxnet_storage_manager.sh ] && /usr/bin/maxnet_storage_manager.sh --update >/dev/null 2>&1 || true
    smb_en=$(uci -q get samba4.@samba[0].enabled 2>/dev/null || echo "0")
    if [ "$smb_en" = "1" ] && [ -x /etc/init.d/samba4 ]; then
        /etc/init.d/samba4 restart >/dev/null 2>&1 || /etc/init.d/samba4 start >/dev/null 2>&1 || true
    fi
    if [ "$skip_dufs_restart" != "1" ] && [ -x /etc/init.d/dufs ]; then
        dufs_en=$(jq -r 'if .enabled == true then "true" else "false" end' "$DUFS_CONF_FILE" 2>/dev/null || echo "false")
        [ "$dufs_en" = "true" ] && /etc/init.d/dufs restart >/dev/null 2>&1 || true
    fi
    return 0
}

sync_storage_guest() {
    local req="${1:-false}" guest_ok="no" allow_open="false" u_cur p_cur has_auth="false"
    case "$req" in
        true|1|yes) guest_ok="yes"; allow_open="true" ;;
        *) guest_ok="no"; allow_open="false" ;;
    esac

    uci -q set samba4.pendrive.guest_ok="$guest_ok"
    uci commit samba4 2>/dev/null || true

    if [ -f "$DUFS_CONF_FILE" ] && jq -e 'type=="object"' "$DUFS_CONF_FILE" >/dev/null 2>&1; then
        u_cur=$(jq -r '.user // ""' "$DUFS_CONF_FILE" 2>/dev/null || echo "")
        p_cur=$(jq -r '.pass // ""' "$DUFS_CONF_FILE" 2>/dev/null || echo "")
        [ -n "$u_cur" ] && [ -n "$p_cur" ] && has_auth="true"
        jq --argjson ao "$allow_open" --argjson ha "$has_auth" \
            '. + {allow_open:$ao,has_auth:$ha}' "$DUFS_CONF_FILE" \
            > "${DUFS_CONF_FILE}.tmp" 2>/dev/null && chmod 600 "${DUFS_CONF_FILE}.tmp" 2>/dev/null && mv -f "${DUFS_CONF_FILE}.tmp" "$DUFS_CONF_FILE"
    fi

    [ -x /usr/bin/maxnet_storage_manager.sh ] && /usr/bin/maxnet_storage_manager.sh --update >/dev/null 2>&1 || true
    return 0
}
