#!/bin/sh
# ==============================================================================
# OpenWrt ENTERPRISE MULTI-DRIVE AUTO-MOUNT & DYNAMIC SAMBA EXPORTER
# Mounts every USB/NVMe storage partition cleanly at /mnt/storage/<dev> (sda, sda1, sdb1)
# Matches professional router layout and exports per-device Samba & Dufs shares
# ==============================================================================

STORAGE_BASE="/mnt/storage"
SMB_CONF="/etc/samba/smb.conf"
STATUS_FILE="/tmp/storage_status.json"
PREV_DISKS_FILE="/tmp/storage_prev_disks.tmp"
BUSY_LOCK="/tmp/maxnet_disk_busy.lock"

[ -r /usr/lib/maxnet/storage_auth.sh ] && . /usr/lib/maxnet/storage_auth.sh 2>/dev/null || true

mkdir -p "$STORAGE_BASE"

KVER=$(uname -r 2>/dev/null)
lsmod | grep -q usb_storage || insmod "/lib/modules/${KVER}/usb-storage.ko" 2>/dev/null || modprobe usb-storage 2>/dev/null || true
lsmod | grep -q fuse || insmod "/lib/modules/${KVER}/fuse.ko" 2>/dev/null || modprobe fuse 2>/dev/null || true

is_disk_busy_locked() {
    [ -f "$BUSY_LOCK" ] || return 1
    local lock_ts now_ts
    lock_ts=$(awk '{print $1}' "$BUSY_LOCK" 2>/dev/null)
    now_ts=$(date +%s 2>/dev/null || echo 0)
    [ -n "$lock_ts" ] && [ $((now_ts - lock_ts)) -lt 200 ] 2>/dev/null
}

discover_block_targets() {
    local d p parts out=""
    for d in /dev/sd[a-z]; do
        [ -b "$d" ] || continue
        parts=""
        for p in "${d}"[0-9]*; do
            [ -b "$p" ] && parts="$parts $p"
        done
        if [ -n "$parts" ]; then
            out="$out $parts"
        else
            out="$out $d"
        fi
    done
    for d in /dev/nvme[0-9]*n[0-9]*; do
        [ -b "$d" ] || continue
        case "$(basename "$d")" in
            *p[0-9]*) continue ;;
        esac
        parts=""
        for p in "${d}p"[0-9]*; do
            [ -b "$p" ] && parts="$parts $p"
        done
        if [ -n "$parts" ]; then
            out="$out $parts"
        else
            out="$out $d"
        fi
    done
    printf '%s\n' "$out" | xargs
}

get_block_vol_meta() {
    local dev="$1" binfo lbl uuid fst
    binfo=$(/sbin/block info "$dev" 2>/dev/null || true)
    lbl=$(printf '%s' "$binfo" | sed -n 's/.*LABEL="\([^"]*\)".*/\1/p' | head -n 1)
    uuid=$(printf '%s' "$binfo" | sed -n 's/.*UUID="\([^"]*\)".*/\1/p' | head -n 1)
    fst=$(printf '%s' "$binfo" | sed -n 's/.*TYPE="\([^"]*\)".*/\1/p' | head -n 1)
    printf '%s|%s|%s\n' "$lbl" "$uuid" "$fst"
}

update_samba_shares() {
    local nb_host guest_raw guest_ok smb_users valid_line dufs_ro="no" dufs_up has_shares=0 m sname vol_lbl
    type ensure_storage_default_credentials >/dev/null 2>&1 && ensure_storage_default_credentials || true

    if [ -f /etc/dufs.json ]; then
        dufs_up=$(jq -r 'if .allow_upload == false then "false" else "true" end' /etc/dufs.json 2>/dev/null)
        [ "$dufs_up" = "false" ] && dufs_ro="yes"
    fi

    nb_host=$(uci -q get system.@system[0].hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null || echo "home-router")
    nb_host=$(printf '%s' "$nb_host" | tr 'a-z' 'A-Z' | tr -cd 'A-Z0-9-' | cut -c1-15)
    [ -n "$nb_host" ] || nb_host="OpenWrt"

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

    local st_lock="/tmp/.maxnet_storage.lock" _li=0 _now_lk _ts_lk
    while ! mkdir "$st_lock" 2>/dev/null; do
        if [ -f "$st_lock/ts" ]; then
            _now_lk=$(date +%s 2>/dev/null || echo 0)
            _ts_lk=$(cat "$st_lock/ts" 2>/dev/null || echo 0)
            if [ "$_now_lk" -gt 0 ] && [ $((_now_lk - _ts_lk)) -ge 45 ] 2>/dev/null; then
                rm -rf "$st_lock" 2>/dev/null || true
                continue
            fi
        fi
        _li=$((_li + 1))
        [ "$_li" -ge 15 ] && { rm -rf "$st_lock" 2>/dev/null || true; break; }
        sleep 1
    done
    date +%s > "$st_lock/ts" 2>/dev/null || true

    cat << EOF > "${SMB_CONF}.tmp.$$"
[global]
	netbios name = $nb_host
	server string = OpenWrt High-Speed Multi-Drive Storage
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

    for m in "$STORAGE_BASE"/*; do
        [ -d "$m" ] || continue
        grep -qs " ${m} " /proc/mounts || continue
        sname=$(basename "$m")
        vol_lbl=$(awk -v mp="$m" '$2==mp{print $1; exit}' /proc/mounts 2>/dev/null)
        [ -n "$vol_lbl" ] && vol_lbl=$(get_block_vol_meta "$vol_lbl" | cut -d'|' -f1)
        has_shares=1
        cat << EOF >> "${SMB_CONF}.tmp.$$"

[$sname]
	comment = USB Drive $sname${vol_lbl:+ ($vol_lbl)}
	path = $m
	browseable = yes
	read only = $dufs_ro
	guest ok = $guest_ok
$valid_line
	create mask = 0664
	directory mask = 0775
EOF
    done

    mv -f "${SMB_CONF}.tmp.$$" "$SMB_CONF"
    rm -rf "$st_lock" 2>/dev/null || true

    local samba_user_enabled=0
    [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" = "1" ] && samba_user_enabled=1
    if [ "$samba_user_enabled" -eq 0 ] && /etc/init.d/samba4 enabled 2>/dev/null; then
        samba_user_enabled=1
    fi

    if [ "$has_shares" -eq 1 ] && [ "$samba_user_enabled" -eq 1 ]; then
        if pgrep smbd >/dev/null; then
            killall -HUP smbd 2>/dev/null || true
        else
            /etc/init.d/samba4 start 2>/dev/null || smbd -D 2>/dev/null || true
            # Re-apply custom per-drive shares if init.d/samba4 regenerated smb.conf from UCI
            if [ -s "${SMB_CONF}" ] && ! grep -q '^\[sd\|^\[nvme' "${SMB_CONF}" 2>/dev/null; then
                killall -HUP smbd 2>/dev/null || true
            fi
        fi
    elif [ "$has_shares" -eq 0 ] || [ "$samba_user_enabled" -eq 0 ]; then
        if pgrep smbd >/dev/null; then
            /etc/init.d/samba4 stop 2>/dev/null || killall smbd 2>/dev/null || true
        fi
    fi
}

if [ "$1" = "--update" ] || [ "$1" = "-u" ]; then
    CURR_DISKS=$(discover_block_targets)
    update_samba_shares
    exit 0
fi

get_existing_external_mount() {
    local dev="$1" uuid="$2" mp fstab_tgt=""
    mp=$(awk -v dev="$dev" '$1 == dev && index($2, "/mnt/storage/") != 1 && $2 != "/mnt/storage" && $2 != "/mnt/pendrive" { print $2; exit }' /proc/mounts 2>/dev/null)
    if [ -n "$mp" ]; then
        printf '%s\n' "$mp"
        return 0
    fi
    if [ -n "$uuid" ] && [ -f /etc/config/fstab ]; then
        for s in $(uci -q show fstab 2>/dev/null | sed -n 's/^fstab\.\([^.=]*\)=mount$/\1/p'); do
            [ "$(uci -q get "fstab.${s}.enabled" 2>/dev/null || echo 1)" = "0" ] && continue
            if [ "$(uci -q get "fstab.${s}.uuid" 2>/dev/null)" = "$uuid" ] || [ "$(uci -q get "fstab.${s}.device" 2>/dev/null)" = "$dev" ]; then
                fstab_tgt=$(uci -q get "fstab.${s}.target" 2>/dev/null || true)
                case "$fstab_tgt" in
                    ""|/mnt/storage|/mnt/storage/*) ;;
                    *)
                        grep -qs " ${fstab_tgt} " /proc/mounts 2>/dev/null && {
                            printf '%s\n' "$fstab_tgt"
                            return 0
                        }
                        ;;
                esac
            fi
        done
    fi
    return 1
}

rm -f "$PREV_DISKS_FILE" 2>/dev/null || true
CACHED_LAN_IP=""
IDLE_TICK=0

while true; do
    if is_disk_busy_locked; then
        sleep 2
        continue
    fi

    DEV_LIST=$(discover_block_targets)
    if [ -z "$DEV_LIST" ] && [ -f "$STATUS_FILE" ] && [ "$IDLE_TICK" -lt 4 ]; then
        IDLE_TICK=$((IDLE_TICK + 1))
        sleep 12
        continue
    fi
    IDLE_TICK=0

    for ef in /tmp/maxnet_ejected_*; do
        [ -e "$ef" ] || continue
        en="${ef#/tmp/maxnet_ejected_}"
        [ -b "/dev/$en" ] || rm -f "$ef" 2>/dev/null || true
    done

    CURR_DISKS=""
    MOUNTED_DISKS=""
    DISKS_JSON="["
    first=1

    # Prune stale unmounted empty subdirectories under /mnt/storage
    for d in "$STORAGE_BASE"/*; do
        [ -d "$d" ] || continue
        if ! grep -qs " ${d} " /proc/mounts; then
            rmdir "$d" 2>/dev/null || true
        fi
    done

    # Migrate any legacy /mnt/pendrive or /mnt/storage/Pendrive mounts once replaced by /mnt/storage/<dev>
    for leg_mp in /mnt/pendrive /mnt/storage/Pendrive /mnt/storage/Drive-*; do
        [ -d "$leg_mp" ] || continue
        if grep -qs " ${leg_mp} " /proc/mounts; then
            leg_dev=$(awk -v mp="$leg_mp" '$2==mp{print $1; exit}' /proc/mounts 2>/dev/null)
            leg_name=$(basename "$leg_dev" 2>/dev/null)
            if [ -n "$leg_name" ] && [ -b "$leg_dev" ]; then
                if ! grep -qs " ${STORAGE_BASE}/${leg_name} " /proc/mounts; then
                    mkdir -p "${STORAGE_BASE}/${leg_name}"
                    mount --bind "$leg_mp" "${STORAGE_BASE}/${leg_name}" 2>/dev/null || true
                fi
                if grep -qs " ${STORAGE_BASE}/${leg_name} " /proc/mounts; then
                    umount "$leg_mp" 2>/dev/null || umount -l "$leg_mp" 2>/dev/null || true
                    [ "$leg_mp" != "/mnt/pendrive" ] && rmdir "$leg_mp" 2>/dev/null || true
                fi
            fi
        fi
    done

    AUTO_MOUNT="1"
    [ -f /etc/maxnet_automount ] && AUTO_MOUNT=$(tr -d '[:space:]' < /etc/maxnet_automount 2>/dev/null)

    for part in $DEV_LIST; do
        [ -b "$part" ] || continue
        pname=$(basename "$part")
        CURR_DISKS="$CURR_DISKS $pname"
        mount_target="$STORAGE_BASE/$pname"
        eject_flag="/tmp/maxnet_ejected_${pname}"

        meta=$(get_block_vol_meta "$part")
        vol_label=$(printf '%s' "$meta" | cut -d'|' -f1)
        vol_uuid=$(printf '%s' "$meta" | cut -d'|' -f2)
        probe_fs=$(printf '%s' "$meta" | cut -d'|' -f3)

        ext_mp=$(get_existing_external_mount "$part" "$vol_uuid" || true)
        active_mp="$mount_target"

        if [ -f "$eject_flag" ]; then
            if grep -qs " ${mount_target} " /proc/mounts; then
                umount "$mount_target" 2>/dev/null || true
            fi
            rmdir "$mount_target" 2>/dev/null || true
        elif [ -n "$ext_mp" ]; then
            # Partition is already mounted by user fstab outside /mnt/storage; never double-mount it
            if grep -qs " ${mount_target} " /proc/mounts; then
                umount "$mount_target" 2>/dev/null || true
            fi
            rmdir "$mount_target" 2>/dev/null || true
            active_mp="$ext_mp"
        else
            mkdir -p "$mount_target"
            if ! grep -qs " ${mount_target} " /proc/mounts && [ "$AUTO_MOUNT" != "0" ]; then
                # Avoid holding legacy /mnt/pendrive lock on single-mount filesystems
                if grep -qs "^${part} /mnt/pendrive " /proc/mounts; then
                    umount /mnt/pendrive 2>/dev/null || true
                fi
                case "$probe_fs" in
                    ntfs|ntfs3)
                        mount -t ntfs3 -o rw,noatime "$part" "$mount_target" 2>/dev/null || \
                        ntfs-3g -o rw,big_writes,noatime,async "$part" "$mount_target" 2>/dev/null || true
                        ;;
                    vfat|fat|msdos)
                        mount -t vfat -o rw,noatime,umask=000,iocharset=utf8 "$part" "$mount_target" 2>/dev/null || \
                        mount -t vfat -o rw,noatime,umask=000 "$part" "$mount_target" 2>/dev/null || true
                        ;;
                    exfat)
                        mount -t exfat -o rw,noatime,umask=000 "$part" "$mount_target" 2>/dev/null || true
                        ;;
                    ext2|ext3|ext4)
                        mount -t "$probe_fs" -o rw,noatime "$part" "$mount_target" 2>/dev/null || \
                        mount -t ext4 -o rw,noatime "$part" "$mount_target" 2>/dev/null || true
                        ;;
                    f2fs)
                        mount -t f2fs -o rw,noatime "$part" "$mount_target" 2>/dev/null || true
                        ;;
                    *)
                        mount -o rw,noatime "$part" "$mount_target" 2>/dev/null || true
                        ;;
                esac
            fi
        fi

        is_mounted=false
        if grep -qs " ${active_mp} " /proc/mounts; then
            is_mounted=true
            MOUNTED_DISKS="$MOUNTED_DISKS $pname"
        fi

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

        fstype=$(awk -v mp="$active_mp" '$2==mp{print $3; exit}' /proc/mounts 2>/dev/null)
        [ -z "$fstype" ] && fstype="${probe_fs:-unknown}"

        tot_sp="--"; free_sp="--"; used_pct="0"
        if [ "$is_mounted" = "true" ]; then
            [ "$active_mp" = "$mount_target" ] && chmod 0775 "$mount_target" 2>/dev/null || true
            df_out=$(df -h "$active_mp" 2>/dev/null | tail -n 1)
            tot_sp=$(echo "$df_out" | awk '{print $2}')
            free_sp=$(echo "$df_out" | awk '{print $4}')
            used_pct=$(echo "$df_out" | awk '{print $5}' | tr -d '%')
            [ -z "$tot_sp" ] && tot_sp="--"
            [ -z "$free_sp" ] && free_sp="--"
            [ -z "$used_pct" ] && used_pct="0"
        fi

        if [ -z "$CACHED_LAN_IP" ]; then
            if [ -r /usr/lib/maxnet/net_helpers.sh ]; then
                . /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
                CACHED_LAN_IP=$(type get_runtime_lan_ip >/dev/null 2>&1 && get_runtime_lan_ip || echo "")
            fi
            [ -z "$CACHED_LAN_IP" ] && CACHED_LAN_IP=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2}' | awk -F/ '{print $1}' | head -n 1)
        fi
        LAN_IP="${CACHED_LAN_IP:-192.168.100.1}"
        share_unc="\\\\${LAN_IP}\\${pname}"
        disp_label="${vol_label:-$pname}"

        item=$(jq -cn \
            --arg part "$pname" \
            --arg dev "$part" \
            --arg lbl "$disp_label" \
            --arg vol "$vol_label" \
            --arg uuid "$vol_uuid" \
            --arg mnt "$active_mp" \
            --arg fs "$fstype" \
            --argjson mounted "$is_mounted" \
            --arg tot "$tot_sp" \
            --arg free "$free_sp" \
            --arg pct "$used_pct" \
            --arg sname "$pname" \
            --arg spath "$share_unc" \
            '{partition:$part,dev_path:$dev,label:$lbl,volume_label:$vol,uuid:$uuid,mount:$mnt,fs:$fs,mounted:$mounted,total_space:$tot,free_space:$free,used_pct:$pct,share_name:$sname,share_path:$spath}')

        [ "$first" -eq 0 ] && DISKS_JSON="$DISKS_JSON,"
        DISKS_JSON="$DISKS_JSON$item"
        first=0
    done

    CURR_DISKS=$(echo "$CURR_DISKS" | xargs)
    MOUNTED_DISKS=$(echo "$MOUNTED_DISKS" | xargs)
    if [ -z "$CURR_DISKS" ]; then
        DISKS_JSON="[]"
    else
        DISKS_JSON="$DISKS_JSON]"
    fi

    PREV_STATE_KEY=""
    [ -f "$PREV_DISKS_FILE" ] && PREV_STATE_KEY=$(cat "$PREV_DISKS_FILE" 2>/dev/null)
    PREV_DISKS_PART="${PREV_STATE_KEY%%__*}"
    samba_user_enabled=0
    [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" = "1" ] && samba_user_enabled=1
    if [ "$samba_user_enabled" -eq 0 ] && /etc/init.d/samba4 enabled 2>/dev/null; then
        samba_user_enabled=1
    fi
    STATE_KEY="${CURR_DISKS}__${MOUNTED_DISKS}__${samba_user_enabled}"

    if [ "$STATE_KEY" != "$PREV_STATE_KEY" ]; then
        CACHED_LAN_IP=""
        echo "$STATE_KEY" > "$PREV_DISKS_FILE"
        if [ -n "$CURR_DISKS" ]; then
            type ensure_storage_default_credentials >/dev/null 2>&1 && ensure_storage_default_credentials || true
            # Only auto-start Samba/DuFS on fresh unconfigured devices; never override explicit user disable choices
            if [ -z "$PREV_DISKS_PART" ]; then
                if [ ! -f /etc/maxnet_smb_manual_off ] && [ "$(uci -q get samba4.@samba[0].enabled 2>/dev/null)" != "0" ] && /etc/init.d/samba4 enabled 2>/dev/null; then
                    uci -q set samba4.@samba[0].enabled="1" 2>/dev/null || true
                    uci commit samba4 2>/dev/null || true
                fi
                if ! jq -e '.manual_disabled == true or .enabled == false' /etc/dufs.json >/dev/null 2>&1; then
                    if [ -f /etc/dufs.json ]; then
                        jq '. + {enabled:true, manual_disabled:false}' /etc/dufs.json > /etc/dufs.json.tmp 2>/dev/null && mv -f /etc/dufs.json.tmp /etc/dufs.json
                    fi
                    /etc/init.d/dufs enable >/dev/null 2>&1 || true
                fi
            fi
        fi
        update_samba_shares
        if [ -n "$CURR_DISKS" ] && jq -e '.enabled == true and (.manual_disabled != true)' /etc/dufs.json >/dev/null 2>&1; then
            /etc/init.d/dufs restart >/dev/null 2>&1 || /etc/init.d/dufs start >/dev/null 2>&1 || true
        elif [ -z "$CURR_DISKS" ] && ! jq -e '.force_local == true' /etc/dufs.json >/dev/null 2>&1; then
            /etc/init.d/dufs stop >/dev/null 2>&1 || true
        fi
    elif { [ -z "$MOUNTED_DISKS" ] || [ "$samba_user_enabled" -eq 0 ]; } && pgrep smbd >/dev/null 2>&1; then
        # Enforce zero idle smbd footprint even if S98samba4 started after initial S97maxnet_storage scan
        update_samba_shares
    fi

    cat << JSON > "${STATUS_FILE}.tmp.$$"
{
  "updated_at": $(date +%s),
  "total_drives": $([ -n "$CURR_DISKS" ] && echo "$CURR_DISKS" | wc -w || echo 0),
  "drives": $DISKS_JSON
}
JSON
    mv -f "${STATUS_FILE}.tmp.$$" "$STATUS_FILE"

    sleep 10
done
