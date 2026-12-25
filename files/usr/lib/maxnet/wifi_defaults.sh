#!/bin/sh
# Shared OpenWrt Wi-Fi radio and default SSID initializer.
# Configures only radios whose default interface is unconfigured or still 'OpenWrt'.

# Pick a regulatory-valid, non-DFS primary channel with minimum cached interference across ANY router/region.
pick_clean_non_dfs_channel() {
    local phy_name="$1" band="$2" cands="11 6 1" def_ch="11" scan_if="" dump=""
    if [ "$band" = "5g" ]; then
        cands="36 40 44 48 149 153 157 161 165"
        def_ch="36"
    fi
    if [ -n "$phy_name" ] && command -v iw >/dev/null 2>&1; then
        scan_if=$(iw dev 2>/dev/null | awk -v p="$phy_name" '
            $1 == "phy#" { cur = "phy" substr($0, index($0,"#")+1) }
            cur == p && $1 == "Interface" { print $2; exit }
        ')
        [ -n "$scan_if" ] && dump=$(iw dev "$scan_if" scan dump 2>/dev/null || true)
        local ch_info chosen
        ch_info=$(iw phy "$phy_name" channels 2>/dev/null || true)
        chosen=$(printf '%s\n' "$ch_info" | awk -v cands="$cands" -v dump_str="$dump" -v band="$band" '
            BEGIN {
                nc = split(cands, clist, " ")
                for (i = 1; i <= nc; i++) want[clist[i]] = i
                if (dump_str != "") {
                    nd = split(dump_str, dlines, "\n")
                    for (j = 1; j <= nd; j++) {
                        if (dlines[j] ~ /^\t*\*? ?primary channel: [0-9]+/) {
                            ch = dlines[j]; sub(/.*primary channel: /, "", ch); sub(/[^0-9].*/, "", ch)
                            if (band == "5g") {
                                b = (ch >= 36 && ch <= 48) ? "b36" : ((ch >= 149 && ch <= 165) ? "b149" : ch)
                                busy[b]++
                            } else {
                                busy[ch]++
                            }
                        }
                    }
                }
                cur_ch = 0; cur_ok = 0; cur_pwr = 0
            }
            /\* [0-9]+(\.[0-9]+)? MHz \[[0-9]+\]/ {
                if (cur_ch in want && cur_ok) {
                    b = (band == "5g") ? ((cur_ch >= 36 && cur_ch <= 48) ? "b36" : "b149") : cur_ch
                    cnt = busy[b] + 0
                    score = (cnt * 1000) - (cur_pwr * 10) + want[cur_ch]
                    if (best_ch == "" || score < best_score) {
                        best_score = score; best_ch = cur_ch; best_pwr = cur_pwr
                    }
                }
                cur_ch = $0; sub(/.*\[/, "", cur_ch); sub(/\].*/, "", cur_ch)
                cur_ok = ($0 !~ /[Dd]isabled/)
                cur_pwr = 0
                next
            }
            cur_ch in want {
                low = tolower($0)
                if (low ~ /no ir|radar detection|disabled/) cur_ok = 0
                if (low ~ /maximum tx power:[[:space:]]*[0-9]+/) {
                    pstr = low; sub(/.*maximum tx power:[[:space:]]*/, "", pstr); sub(/[^0-9.].*/, "", pstr)
                    cur_pwr = pstr + 0
                } else if (match(low, /\([0-9]+(\.[0-9]+)? dbm\)/)) {
                    ps = substr(low, RSTART + 1, RLENGTH - 6); cur_pwr = ps + 0
                }
            }
            END {
                if (cur_ch in want && cur_ok) {
                    b = (band == "5g") ? ((cur_ch >= 36 && cur_ch <= 48) ? "b36" : "b149") : cur_ch
                    cnt = busy[b] + 0
                    score = (cnt * 1000) - (cur_pwr * 10) + want[cur_ch]
                    if (best_ch == "" || score < best_score) best_ch = cur_ch
                }
                if (best_ch != "") print best_ch
            }
        ')
        [ -n "$chosen" ] && { printf '%s' "$chosen"; return 0; }
    fi
    printf '%s' "$def_ch"
}

apply_maxnet_wifi_defaults() {
    local do_reload="$1"
    local lock_dir="/tmp/.maxnet_wifi_defaults.lock"
    local wait_i=0
    while ! mkdir "$lock_dir" 2>/dev/null; do
        wait_i=$((wait_i + 1))
        [ "$wait_i" -ge 30 ] && return 0
        sleep 1
    done

    [ -s /etc/config/wireless ] || /sbin/wifi config 2>/dev/null || true
    if [ ! -s /etc/config/wireless ]; then
        rmdir "$lock_dir" 2>/dev/null || true
        return 0
    fi

    local is_mtk=0 changed=0 radio band iface cur_ssid cur_cc cur_ht cur_he160 cur_base rpath phy_name cur_mode
    cur_mode=$(uci -q get maxnet_mesh.local.mode || echo "router")
    grep -qiE 'mediatek|filogic' /proc/device-tree/compatible /tmp/sysinfo/board_name 2>/dev/null && is_mtk=1

    for radio in $(uci -q show wireless | sed -n 's/^wireless\.\(radio[0-9]*\)=wifi-device$/\1/p'); do
        band=$(uci -q get "wireless.${radio}.band")
        iface="default_${radio}"
        uci -q get "wireless.${iface}" >/dev/null 2>&1 || continue

        cur_ssid=$(uci -q get "wireless.${iface}.ssid")
        cur_cc=$(uci -q get "wireless.${radio}.country")

        if [ -z "$cur_cc" ] || [ "$cur_cc" = "00" ]; then
            uci set "wireless.${radio}.country=US" 2>/dev/null || true
            changed=1
        fi
        if [ "$(uci -q get "wireless.${radio}.noscan")" != "1" ]; then
            uci set "wireless.${radio}.noscan=1" 2>/dev/null || true
            changed=1
        fi
        uci set "wireless.${radio}.legacy_rates=0" 2>/dev/null || true
        # Keep multicast_to_unicast=0 so OpenWrt does not enable ap_isolate=1 or rewrite ff:ff:ff:ff:ff:ff
        # broadcasts to STA unicast MACs, which drops relayd downstream DHCPv4 replies.
        if [ "$(uci -q get "wireless.${iface}.multicast_to_unicast")" != "0" ]; then
            uci set "wireless.${iface}.multicast_to_unicast=0" 2>/dev/null || true
            changed=1
        fi
        [ -z "$(uci -q get "wireless.${iface}.isolate")" ] && uci set "wireless.${iface}.isolate=0" 2>/dev/null || true
        if [ "$cur_mode" != "repeater" ]; then
            uci set "wireless.${iface}.disassoc_low_ack=1" 2>/dev/null || true
        fi

        if [ "$band" = "2g" ]; then
            local cur_ht2 cur_ch2 cur_p2 phy2
            cur_ht2=$(uci -q get "wireless.${radio}.htmode")
            cur_ch2=$(uci -q get "wireless.${radio}.channel")
            cur_p2=$(uci -q get "wireless.${radio}.path" 2>/dev/null || true)
            phy2=""
            [ -n "$cur_p2" ] && [ -r /etc/board.json ] && phy2=$(jq -r --arg p "$cur_p2" '.wlan // {} | to_entries[] | select(.value.path == $p) | .key' /etc/board.json 2>/dev/null | head -n 1)
            [ -n "$phy2" ] || { [ -r /etc/board.json ] && phy2=$(jq -r '.wlan // {} | to_entries[] | select(.value.info.bands["2G"] != null) | .key' /etc/board.json 2>/dev/null | head -n 1); }
            if [ -z "$phy2" ] && command -v iw >/dev/null 2>&1; then
                for wpath in /sys/class/ieee80211/phy*; do
                    [ -d "$wpath" ] || continue
                    if iw phy "$(basename "$wpath")" info 2>/dev/null | grep -qE "2412(\.0)? MHz|2462(\.0)? MHz"; then
                        phy2=$(basename "$wpath")
                        break
                    fi
                done
            fi
            if [ -z "$cur_ch2" ] || [ "$cur_ch2" = "auto" ]; then
                uci set "wireless.${radio}.channel=$(pick_clean_non_dfs_channel "$phy2" "2g")" 2>/dev/null || true
                changed=1
            fi
            if [ -z "$cur_ht2" ] || [ "$cur_ht2" = "HT20" ]; then
                if [ -n "$phy2" ] && iw phy "$phy2" info 2>/dev/null | grep -q 'HE Iftypes'; then
                    uci set "wireless.${radio}.htmode=HE20" 2>/dev/null || true
                    changed=1
                fi
            fi
        fi

        if [ "$band" = "5g" ]; then
            cur_ht=$(uci -q get "wireless.${radio}.htmode")
            cur_he160=$(uci -q get "wireless.${radio}.he160_enabled")
            cur_base=$(uci -q get "wireless.${radio}.base_htmode")

            if [ -z "$cur_ht" ] || [ "$cur_ht" = "HE20" ] || [ "$cur_ht" = "HT20" ]; then
                cur_ht="HE80"
                uci set "wireless.${radio}.htmode=HE80" 2>/dev/null || true
                changed=1
            fi

            # Backward-compatible migration: preserve existing HE160/VHT160 configs, default OFF on new/80MHz radios
            if [ -z "$cur_he160" ]; then
                case "$cur_ht" in
                    HE160|VHT160)
                        uci set "wireless.${radio}.he160_enabled=1" 2>/dev/null || true
                        uci set "wireless.${radio}.he160_confirmed=1" 2>/dev/null || true
                        [ -z "$cur_base" ] && uci set "wireless.${radio}.base_htmode=$([ "$cur_ht" = "VHT160" ] && echo VHT80 || echo HE80)" 2>/dev/null || true
                        ;;
                    *)
                        uci set "wireless.${radio}.he160_enabled=0" 2>/dev/null || true
                        [ -z "$cur_base" ] && uci set "wireless.${radio}.base_htmode=${cur_ht:-HE80}" 2>/dev/null || true
                        ;;
                esac
                changed=1
            elif [ -z "$cur_base" ]; then
                case "$cur_ht" in
                    HE160) uci set "wireless.${radio}.base_htmode=HE80" 2>/dev/null || true ;;
                    VHT160) uci set "wireless.${radio}.base_htmode=VHT80" 2>/dev/null || true ;;
                    *) uci set "wireless.${radio}.base_htmode=${cur_ht}" 2>/dev/null || true ;;
                esac
                changed=1
            fi

            if [ "$is_mtk" -eq 1 ]; then
                rpath=$(uci -q get "wireless.${radio}.path" 2>/dev/null || true)
                phy_name=""
                [ -n "$rpath" ] && [ -r /etc/board.json ] && phy_name=$(jq -r --arg p "$rpath" '.wlan // {} | to_entries[] | select(.value.path == $p) | .key' /etc/board.json 2>/dev/null | head -n 1)
                [ -n "$phy_name" ] || { [ -r /etc/board.json ] && phy_name=$(jq -r '.wlan // {} | to_entries[] | select(.value.info.bands["5G"] != null) | .key' /etc/board.json 2>/dev/null | head -n 1); }
                if [ -z "$phy_name" ]; then
                    for wpath in /sys/class/ieee80211/phy*; do
                        [ -d "$wpath" ] || continue
                        if iw phy "$(basename "$wpath")" info 2>/dev/null | grep -qE "5180(\.0)? MHz|Band 2:"; then
                            phy_name=$(basename "$wpath")
                            break
                        fi
                    done
                fi
                if [ -n "$phy_name" ] && iw phy "$phy_name" info 2>/dev/null | grep -q 'RADAR_BACKGROUND'; then
                    uci set "wireless.${radio}.background_radar=1" 2>/dev/null || true
                elif [ "$(uci -q get "wireless.${radio}.background_radar")" = "1" ]; then
                    uci delete "wireless.${radio}.background_radar" 2>/dev/null || true
                fi
            fi
            uci set "wireless.${radio}.he_su_beamformer=1" 2>/dev/null || true
            if [ "$cur_mode" != "repeater" ]; then
                uci set "wireless.${radio}.he_mu_beamformer=1" 2>/dev/null || true
            fi
            local cur_ch5 cur_txp5 phy5
            phy5="${phy_name:-}"
            if [ -z "$phy5" ]; then
                rpath=$(uci -q get "wireless.${radio}.path" 2>/dev/null || true)
                [ -n "$rpath" ] && [ -r /etc/board.json ] && phy5=$(jq -r --arg p "$rpath" '.wlan // {} | to_entries[] | select(.value.path == $p) | .key' /etc/board.json 2>/dev/null | head -n 1)
                [ -n "$phy5" ] || { [ -r /etc/board.json ] && phy5=$(jq -r '.wlan // {} | to_entries[] | select(.value.info.bands["5G"] != null) | .key' /etc/board.json 2>/dev/null | head -n 1); }
                if [ -z "$phy5" ] && command -v iw >/dev/null 2>&1; then
                    for wpath in /sys/class/ieee80211/phy*; do
                        [ -d "$wpath" ] || continue
                        if iw phy "$(basename "$wpath")" info 2>/dev/null | grep -qE "5180(\.0)? MHz|Band 2:"; then
                            phy5=$(basename "$wpath")
                            break
                        fi
                    done
                fi
            fi
            cur_ch5=$(uci -q get "wireless.${radio}.channel")
            cur_txp5=$(uci -q get "wireless.${radio}.txpower")
            if [ -z "$cur_ch5" ] || [ "$cur_ch5" = "auto" ]; then
                cur_ch5=$(pick_clean_non_dfs_channel "$phy5" "5g")
                uci set "wireless.${radio}.channel=${cur_ch5}" 2>/dev/null || true
                changed=1
            fi
            case "$cur_ch5" in
                36|40|44|48|149|153|157|161|165)
                    if [ -z "$cur_txp5" ] || [ "$cur_txp5" = "23" ]; then
                        uci set "wireless.${radio}.txpower=30" 2>/dev/null || true
                        changed=1
                    fi
                    ;;
            esac
        fi

        if [ -z "$cur_ssid" ] || [ "$cur_ssid" = "OpenWrt" ]; then
            if [ "$band" = "5g" ]; then
                uci set "wireless.${iface}.ssid=OpenWrt-5G" 2>/dev/null || true
            else
                uci set "wireless.${iface}.ssid=OpenWrt" 2>/dev/null || true
            fi
            uci set "wireless.${iface}.encryption=none" 2>/dev/null || true
            uci delete "wireless.${iface}.key" 2>/dev/null || true
            uci set "wireless.${iface}.disabled=0" 2>/dev/null || true
            uci delete "wireless.${radio}.disabled" 2>/dev/null || true
            changed=1
        fi
    done

    uci commit wireless 2>/dev/null || true
    rmdir "$lock_dir" 2>/dev/null || true

    if [ "$do_reload" = "reload" ] && [ "$changed" -eq 1 ]; then
        /sbin/wifi reload 2>/dev/null || true
    fi
    return 0
}
