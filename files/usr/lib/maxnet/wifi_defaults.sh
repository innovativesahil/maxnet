#!/bin/sh
# Shared MAXNET Wi-Fi radio and default SSID initializer.
# Configures only radios whose default interface is unconfigured or still 'OpenWrt'.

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

    local is_mtk=0 changed=0 radio band iface cur_ssid cur_cc cur_ht cur_he160 cur_base rpath phy_name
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
        uci set "wireless.${iface}.multicast_to_unicast=1" 2>/dev/null || true
        [ -z "$(uci -q get "wireless.${iface}.isolate")" ] && uci set "wireless.${iface}.isolate=0" 2>/dev/null || true
        uci set "wireless.${iface}.disassoc_low_ack=1" 2>/dev/null || true

        if [ "$band" = "2g" ]; then
            local cur_ht2 cur_p2 phy2
            cur_ht2=$(uci -q get "wireless.${radio}.htmode")
            if [ -z "$cur_ht2" ] || [ "$cur_ht2" = "HT20" ]; then
                cur_p2=$(uci -q get "wireless.${radio}.path" 2>/dev/null || true)
                phy2=""
                [ -n "$cur_p2" ] && [ -r /etc/board.json ] && phy2=$(jq -r --arg p "$cur_p2" '.wlan // {} | to_entries[] | select(.value.path == $p or .value.info.bands["2G"] != null) | .key' /etc/board.json 2>/dev/null | head -n 1)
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
                [ -n "$rpath" ] && [ -r /etc/board.json ] && phy_name=$(jq -r --arg p "$rpath" '.wlan // {} | to_entries[] | select(.value.path == $p or .value.info.bands["5G"] != null) | .key' /etc/board.json 2>/dev/null | head -n 1)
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
            uci set "wireless.${radio}.he_mu_beamformer=1" 2>/dev/null || true
            local cur_ch5 cur_txp5
            cur_ch5=$(uci -q get "wireless.${radio}.channel")
            cur_txp5=$(uci -q get "wireless.${radio}.txpower")
            if [ -z "$cur_ch5" ] || [ "$cur_ch5" = "auto" ]; then
                cur_ch5="149"
                uci set "wireless.${radio}.channel=149" 2>/dev/null || true
                changed=1
            fi
            case "$cur_ch5" in
                149|153|157|161|165)
                    if [ -z "$cur_txp5" ] || [ "$cur_txp5" = "23" ]; then
                        uci set "wireless.${radio}.txpower=30" 2>/dev/null || true
                        changed=1
                    fi
                    ;;
            esac
        fi

        if [ -z "$cur_ssid" ] || [ "$cur_ssid" = "OpenWrt" ]; then
            if [ "$band" = "5g" ]; then
                uci set "wireless.${iface}.ssid=MAXNET-5G" 2>/dev/null || true
            else
                uci set "wireless.${iface}.ssid=MAXNET" 2>/dev/null || true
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
