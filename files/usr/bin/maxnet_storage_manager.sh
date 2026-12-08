#!/bin/sh
# ==============================================================================
# MAXNET ENTERPRISE MULTI-DRIVE AUTO-MOUNT & DYNAMIC SAMBA EXPORTER
# Automatically mounts ANY number of Pendrives, Hard Drives & SSDs
# Generates Dynamic Samba Shares for \\10.0.0.1\<Share> and \\smb.lan\<Share>
# Supports on-demand fallback local storage when enabled without external drive
# ==============================================================================

STORAGE_BASE="/mnt/storage"
LEGACY_BASE="/mnt/pendrive"
SMB_CONF="/etc/samba/smb.conf"
SMB_TEMPLATE="/etc/samba/smb.conf.template"
STATUS_FILE="/tmp/storage_status.json"
PREV_DISKS_FILE="/tmp/storage_prev_disks.tmp"

[ -r /usr/lib/maxnet/storage_auth.sh ] && . /usr/lib/maxnet/storage_auth.sh 2>/dev/null || true

mkdir -p "$STORAGE_BASE" "$LEGACY_BASE"

# Ensure FUSE kernel module is loaded for high-speed NTFS
KVER=$(uname -r 2>/dev/null)
lsmod | grep -q fuse || insmod "/lib/modules/${KVER}/fuse.ko" 2>/dev/null || modprobe fuse 2>/dev/null || true

update_samba_shares() {
    local nb_host guest_raw guest_ok smb_users valid_line
    type ensure_storage_default_credentials >/dev/null 2>&1 && ensure_storage_default_credentials || true

    nb_host=$(uci -q get system.@system[0].hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null || echo "MAXNET")
    nb_host=$(printf '%s' "$nb_host" | tr 'a-z' 'A-Z' | tr -cd 'A-Z0-9-' | cut -c1-15)
    [ -n "$nb_host" ] || nb_host="MAXNET"

    guest_raw=$(uci -q get samba4.pendrive.guest_ok 2>/dev/null || echo "no")
    case "$guest_raw" in
        1|yes|true) guest_ok="yes" ;;
        *) guest_ok="no" ;;
    esac
    smb_users=$(uci -q get samba4.pendrive.users 2>/dev/null || echo "maxnet")
    [ -n "$smb_users" ] || smb_users="maxnet"
    if [ "$guest_ok" = "yes" ]; then
        valid_line="	force user = root"
    else
        valid_line="	valid users = $smb_users
	force user = root"
    fi

    # Generate base smb.conf
    cat << EOF > "$SMB_CONF.tmp"
[global]
	netbios name = $nb_host
	server string = MAXNET High-Speed Multi-Drive Storage
	workgroup = WORKGROUP
	security = user
	map to guest = Bad User
	passdb backend = smbpasswd
	smb encrypt = auto
	max connections = 0
	socket options = TCP_NODELAY IPTOS_LOWDELAY SO_KEEPALIVE SO_RCVBUF=131072 SO_SNDBUF=131072
	aio read size = 16384
	aio write size = 16384
	use sendfile = yes
	min receivefile size = 16384
	deadtime = 15
	local master = yes
	os level = 65
	preferred master = yes
EOF

    has_shares=0
    # Add each mounted drive share using its exact volume label / mount folder
    for m in "$STORAGE_BASE"/*; do
        [ -d "$m" ] || continue
        sname=$(basename "$m")
        has_shares=1
        cat << EOF >> "$SMB_CONF.tmp"

[$sname]
	comment = Fast USB Storage ($sname)
	path = $m
	browseable = yes
	read only = no
	guest ok = $guest_ok
$valid_line
	create mask = 0664
	directory mask = 0775
EOF
    done

    # If no external drives mounted, provide fallback share if user explicitly enabled samba
    if [ "$has_shares" -eq 0 ]; then
        samba_user_enabled=0
        [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" = "1" ] && samba_user_enabled=1
        if [ "$samba_user_enabled" -eq 0 ] && /etc/init.d/samba4 enabled 2>/dev/null; then
            samba_user_enabled=1
        fi
        if [ "$samba_user_enabled" -eq 1 ]; then
            mkdir -p "$LEGACY_BASE"
            chmod 775 "$LEGACY_BASE" 2>/dev/null
            cat << EOF >> "$SMB_CONF.tmp"

[Pendrive]
	comment = Fast Router Storage
	path = $LEGACY_BASE
	browseable = yes
	read only = no
	guest ok = $guest_ok
$valid_line
	create mask = 0664
	directory mask = 0775

[Storage]
	comment = Fast Router Storage
	path = $LEGACY_BASE
	browseable = yes
	read only = no
	guest ok = $guest_ok
$valid_line
	create mask = 0664
	directory mask = 0775
EOF
        fi
    fi

    mv "$SMB_CONF.tmp" "$SMB_CONF"

    samba_user_enabled=0
    [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" = "1" ] && samba_user_enabled=1
    if [ "$samba_user_enabled" -eq 0 ] && /etc/init.d/samba4 enabled 2>/dev/null; then
        samba_user_enabled=1
    fi

    # Reload or restart Samba without dropping active sessions
    if [ -n "$CURR_DISKS" ] || [ "$samba_user_enabled" -eq 1 ]; then
        if pgrep smbd >/dev/null; then
            killall -HUP smbd 2>/dev/null
        else
            /etc/init.d/samba4 start 2>/dev/null || smbd -D
        fi
    else
        # No disks mounted and user has not enabled samba: stop smbd to conserve ~20MB RAM
        if pgrep smbd >/dev/null; then
            /etc/init.d/samba4 stop 2>/dev/null || killall smbd 2>/dev/null
        fi
    fi
}

if [ "$1" = "--update" ] || [ "$1" = "-u" ]; then
    CURR_DISKS=""
    for disk in /dev/sd[a-z]; do
        [ -b "$disk" ] || continue
        parts=$(ls ${disk}[0-9]* 2>/dev/null)
        if [ -n "$parts" ]; then
            CURR_DISKS="$CURR_DISKS $parts"
        else
            CURR_DISKS="$CURR_DISKS $disk"
        fi
    done
    CURR_DISKS=$(echo "$CURR_DISKS" | xargs)
    update_samba_shares
    exit 0
fi

# Always reconcile Samba & Dufs configs on daemon startup
rm -f "$PREV_DISKS_FILE" 2>/dev/null || true

while true; do
    CURR_DISKS=""
    DISKS_JSON="["
    first=1
    primary_mounted=0

    # Discover all storage block devices (partitions or whole disks if unpartitioned)
    DEV_LIST=""
    for disk in /dev/sd[a-z]; do
        [ -b "$disk" ] || continue
        parts=$(ls ${disk}[0-9]* 2>/dev/null)
        if [ -n "$parts" ]; then
            DEV_LIST="$DEV_LIST $parts"
        else
            DEV_LIST="$DEV_LIST $disk"
        fi
    done



    for part in $DEV_LIST; do
        [ -b "$part" ] || continue
        pname=$(basename "$part")
        CURR_DISKS="$CURR_DISKS $pname"

        label="Drive-$pname"
        [ "$pname" = "sda" ] || [ "$pname" = "sda1" ] && label="Pendrive"

        mount_target="$STORAGE_BASE/$label"
        mkdir -p "$mount_target"

        AUTO_MOUNT="1"
        [ -f /etc/maxnet_automount ] && AUTO_MOUNT=$(cat /etc/maxnet_automount 2>/dev/null | tr -d '[:space:]')
        # Check if already mounted (only mount automatically if auto-mount is enabled)
        if ! grep -qs "$mount_target" /proc/mounts && [ "$AUTO_MOUNT" != "0" ]; then
            mount -t ext4 -o rw,noatime "$part" "$mount_target" 2>/dev/null || \
            ntfs-3g -o rw,big_writes,noatime,async "$part" "$mount_target" 2>/dev/null || \
            mount -t vfat -o rw,noatime,utf8=1 "$part" "$mount_target" 2>/dev/null || \
            mount -t exfat -o rw,noatime "$part" "$mount_target" 2>/dev/null || \
            mount "$part" "$mount_target" 2>/dev/null
        fi
        chmod 775 "$mount_target" 2>/dev/null
        disk_base=$(printf '%s' "$pname" | sed -E 's/^(sd[a-z]+)[0-9]+$/\1/; s/^(nvme[0-9]+n[0-9]+)p[0-9]+$/\1/')
        if [ -r "/sys/block/${disk_base}/queue/read_ahead_kb" ]; then
            cur_ra=$(cat "/sys/block/${disk_base}/queue/read_ahead_kb" 2>/dev/null || echo 0)
            [ "${cur_ra:-0}" -lt 2048 ] 2>/dev/null && echo 2048 > "/sys/block/${disk_base}/queue/read_ahead_kb" 2>/dev/null || true
        fi
        if [ -r "/sys/block/${disk_base}/queue/max_hw_sectors_kb" ] && [ -w "/sys/block/${disk_base}/queue/max_sectors_kb" ]; then
            hw_max=$(cat "/sys/block/${disk_base}/queue/max_hw_sectors_kb" 2>/dev/null || echo 120)
            [ "$hw_max" -gt 1024 ] 2>/dev/null && hw_max=1024
            cur_ms=$(cat "/sys/block/${disk_base}/queue/max_sectors_kb" 2>/dev/null || echo 0)
            [ "$hw_max" -gt "${cur_ms:-0}" ] 2>/dev/null && echo "$hw_max" > "/sys/block/${disk_base}/queue/max_sectors_kb" 2>/dev/null || true
        fi

        # Maintain legacy /mnt/pendrive symlink / bind for the primary drive
        if [ "$primary_mounted" -eq 0 ] && grep -qs "$mount_target" /proc/mounts; then
            if ! grep -qs "$LEGACY_BASE" /proc/mounts; then
                mount --bind "$mount_target" "$LEGACY_BASE" 2>/dev/null
            fi
            primary_mounted=1
        fi

        # Drive statistics & live filesystem type
        fstype=$(awk -v mp="$mount_target" '$2==mp{print $3; exit}' /proc/mounts 2>/dev/null)
        [ -z "$fstype" ] && fstype="unknown"
        df_out=$(df -h "$mount_target" 2>/dev/null | tail -n 1)
        tot_sp=$(echo "$df_out" | awk '{print $2}')
        used_sp=$(echo "$df_out" | awk '{print $3}')
        free_sp=$(echo "$df_out" | awk '{print $4}')
        used_pct=$(echo "$df_out" | awk '{print $5}' | tr -d '%')
        [ -z "$tot_sp" ] && tot_sp="--"
        [ -z "$free_sp" ] && free_sp="--"

        LAN_IP=""
        if [ -r /usr/lib/maxnet/net_helpers.sh ]; then
            . /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
            LAN_IP=$(type get_runtime_lan_ip >/dev/null 2>&1 && get_runtime_lan_ip || echo "")
        fi
        [ -z "$LAN_IP" ] && LAN_IP=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2}' | awk -F/ '{print $1}' | head -n 1)
        [ -z "$LAN_IP" ] && LAN_IP="10.0.0.1"
        share_unc="\\\\${LAN_IP}\\$label"
        safe_unc=$(echo "$share_unc" | sed 's/\\/\\\\/g')
        item="{\"partition\":\"$pname\",\"label\":\"$label\",\"mount\":\"$mount_target\",\"fs\":\"${fstype:-unknown}\",\"total_space\":\"$tot_sp\",\"free_space\":\"$free_sp\",\"used_pct\":\"${used_pct:-0}\",\"share_name\":\"$label\",\"share_path\":\"$safe_unc\"}"

        [ "$first" -eq 0 ] && DISKS_JSON="$DISKS_JSON,"
        DISKS_JSON="$DISKS_JSON$item"
        first=0
    done

    CURR_DISKS=$(echo "$CURR_DISKS" | xargs)

    if [ -z "$CURR_DISKS" ]; then
        # No USB storage attached: return empty drives list (do not broadcast internal flash)
        DISKS_JSON="[]"
    else
        DISKS_JSON="$DISKS_JSON]"
    fi

    # Check if disk state or samba user-enabled state changed
    PREV_STATE_KEY=""
    [ -f "$PREV_DISKS_FILE" ] && PREV_STATE_KEY=$(cat "$PREV_DISKS_FILE" 2>/dev/null)
    PREV_DISKS_PART="${PREV_STATE_KEY%%__*}"
    samba_user_enabled=0
    [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" = "1" ] && samba_user_enabled=1
    if [ "$samba_user_enabled" -eq 0 ] && /etc/init.d/samba4 enabled 2>/dev/null; then
        samba_user_enabled=1
    fi
    STATE_KEY="${CURR_DISKS}__${samba_user_enabled}"

    if [ "$STATE_KEY" != "$PREV_STATE_KEY" ]; then
        echo "$STATE_KEY" > "$PREV_DISKS_FILE"
        PREV_STATE_KEY="$STATE_KEY"
        if [ -n "$CURR_DISKS" ]; then
            type ensure_storage_default_credentials >/dev/null 2>&1 && ensure_storage_default_credentials || true
            # Newly plugged USB drive: automatically bring Samba and Dufs (:5000) live with password auth
            if [ -z "$PREV_DISKS_PART" ]; then
                if [ ! -f /etc/maxnet_smb_manual_off ]; then
                    uci -q set samba4.@samba[0].enabled="1" 2>/dev/null || true
                    uci commit samba4 2>/dev/null || true
                    /etc/init.d/samba4 enable >/dev/null 2>&1 || true
                fi
                if ! jq -e '.manual_disabled == true' /etc/dufs.json >/dev/null 2>&1; then
                    if [ -f /etc/dufs.json ]; then
                        jq '. + {enabled:true, manual_disabled:false}' /etc/dufs.json > /etc/dufs.json.tmp 2>/dev/null && mv -f /etc/dufs.json.tmp /etc/dufs.json
                    fi
                    /etc/init.d/dufs enable >/dev/null 2>&1 || true
                fi
            fi
        else
            # Drive removed: clear manual-off locks so the next USB plug-in auto-starts securely
            rm -f /etc/maxnet_smb_manual_off 2>/dev/null || true
            if [ -f /etc/dufs.json ] && jq -e '.manual_disabled == true' /etc/dufs.json >/dev/null 2>&1; then
                jq '. + {manual_disabled:false}' /etc/dufs.json > /etc/dufs.json.tmp 2>/dev/null && mv -f /etc/dufs.json.tmp /etc/dufs.json
            fi
        fi
        update_samba_shares
        if [ -n "$CURR_DISKS" ] && jq -e '.enabled == true' /etc/dufs.json >/dev/null 2>&1; then
            /etc/init.d/dufs restart >/dev/null 2>&1 || /etc/init.d/dufs start >/dev/null 2>&1 || true
        elif [ -z "$CURR_DISKS" ] && ! jq -e '.force_local == true' /etc/dufs.json >/dev/null 2>&1; then
            /etc/init.d/dufs stop >/dev/null 2>&1 || true
        fi
    fi

    # Write atomic storage status JSON in RAM
    cat << JSON > "$STATUS_FILE.tmp"
{
  "updated_at": $(date +%s),
  "total_drives": $([ -n "$CURR_DISKS" ] && echo "$CURR_DISKS" | wc -w || echo 0),
  "drives": $DISKS_JSON
}
JSON
    mv "$STATUS_FILE.tmp" "$STATUS_FILE"

    sleep 5
done
