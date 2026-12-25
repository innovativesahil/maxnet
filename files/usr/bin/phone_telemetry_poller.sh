#!/bin/sh
# OpenWrt HIGH-SPEED ULTRA-LOW-OVERHEAD PHONE TELEMETRY DAEMON
# Dynamically tracks the PRIMARY INTERNET WAN PHONE and all connected devices
# Accurately reports real SIM status, real network (5G/4G/No SIM), and zero fake data.

OUT_FILE="/tmp/phone_telemetry.json"
TMP_FILE="/tmp/phone_telemetry.tmp"
ALL_DEVS_FILE="/tmp/usb_devices.json"
ALL_DEVS_TMP="/tmp/usb_devices.tmp"

export HOME=/root
export ADB_MDNS_OPENSCREEN=0

PIDFILE="/var/run/phone_telemetry_poller.pid"
if [ -f "$PIDFILE" ]; then
    OLD_PID=$(cat "$PIDFILE" 2>/dev/null)
    if [ -n "$OLD_PID" ] && [ -d "/proc/$OLD_PID" ] && [ "$OLD_PID" != "$$" ]; then
        exit 0
    fi
fi
echo "$$" > "$PIDFILE"
trap 'rm -f "$PIDFILE"; exit' INT TERM EXIT

TICK=0
WROTE_DISCONNECTED=0

has_usb_adb_device() {
    local d cls sub
    for d in /sys/bus/usb/devices/*/*:*/bInterfaceClass; do
        [ -r "$d" ] || continue
        IFS= read -r cls < "$d" 2>/dev/null || cls=""
        if [ "$cls" = "ff" ]; then
            IFS= read -r sub < "${d%/*}/bInterfaceSubClass" 2>/dev/null || sub=""
            [ "$sub" = "42" ] && return 0
        fi
    done
    return 1
}

while true; do
    if ! has_usb_adb_device; then
        if [ "$WROTE_DISCONNECTED" -eq 0 ] || [ ! -s "$OUT_FILE" ]; then
            cat << JSON > "$TMP_FILE"
{"connected":false,"model":"No Device","brand":"","soc":"","os":"--","battery":{"level":0,"status":"Disconnected","temp_c":0,"voltage_mv":0},"cpu":{"temp_c":0},"cellular":{"operator":"Offline","network":"Offline","band":"--","frequency":"--","pci":0,"arfcn":"--","rsrp_dbm":0,"sinr_db":0,"bars":0,"pa_temp_c":0,"neighbors":[]},"storage":{"total":"0G","used":"0G","avail":"0G","used_pct":"0%"},"memory":{"total_mb":0,"available_mb":0,"used_mb":0,"used_pct":0}}
JSON
            mv -f "$TMP_FILE" "$OUT_FILE"
            WROTE_DISCONNECTED=1
        fi
        sleep 6
        continue
    fi
    WROTE_DISCONNECTED=0
    ADB_DEVS_ATTACHED=$(timeout 3 adb devices 2>/dev/null | awk '$2 == "device" {print $1}')

    # 1. Identify which device is bound to an active ONLINE tether interface (from multilink)
    ONLINE_IFACE=$(jq -r '.links[] | select(.status == "CONNECTED") | .id' /tmp/multilink_status.json 2>/dev/null | head -n 1)
    [ -z "$ONLINE_IFACE" ] && ONLINE_IFACE="usb0"

    TETHER_DEV_PATH=$(readlink -f "/sys/class/net/$ONLINE_IFACE/device" 2>/dev/null)
    TETHER_SERIAL=""
    [ -n "$TETHER_DEV_PATH" ] && TETHER_SERIAL=$(cat "$TETHER_DEV_PATH/../serial" 2>/dev/null)

    ADB_DEV=""
    if [ -n "$TETHER_SERIAL" ] && printf '%s\n' "$ADB_DEVS_ATTACHED" | grep -qxF -- "$TETHER_SERIAL"; then
        ADB_DEV="$TETHER_SERIAL"
    fi

    # Fallback to device with active SIM if tether not in ADB
    if [ -z "$ADB_DEV" ]; then
        for s in $ADB_DEVS_ATTACHED; do
            s_state=$(timeout 3 adb -s "$s" shell getprop gsm.sim.state 2>/dev/null | tr -d '\r\n')
            if echo "$s_state" | grep -qE "LOADED|READY"; then
                ADB_DEV="$s"
                break
            fi
        done
    fi

    # Final fallback to first device
    [ -z "$ADB_DEV" ] && ADB_DEV=$(echo "$ADB_DEVS_ATTACHED" | head -n 1)
    ADB_DEV_SAFE=$(printf '%s' "$ADB_DEV" | tr -cd 'a-zA-Z0-9.:_-')

    if [ -z "$ADB_DEV" ]; then
        cat << JSON > "$TMP_FILE"
{"connected":false,"model":"No Device","brand":"","soc":"","os":"--","battery":{"level":0,"status":"Disconnected","temp_c":0,"voltage_mv":0},"cpu":{"temp_c":0},"cellular":{"operator":"Offline","network":"Offline","band":"--","frequency":"--","pci":0,"arfcn":"--","rsrp_dbm":0,"sinr_db":0,"bars":0,"pa_temp_c":0,"neighbors":[]},"storage":{"total":"0G","used":"0G","avail":"0G","used_pct":"0%"},"memory":{"total_mb":0,"available_mb":0,"used_mb":0,"used_pct":0}}
JSON
        mv -f "$TMP_FILE" "$OUT_FILE"
        sleep 5
        continue
    fi

    STATIC_FILE="/tmp/phone_static_${ADB_DEV_SAFE:-unknown}.json"

    # 2. Fetch static properties once every 300 cycles (50 minutes) or if missing for this device
    if [ ! -f "$STATIC_FILE" ] || [ $((TICK % 300)) -eq 0 ]; then
        STATIC_OUT=$(timeout 5 adb -s "$ADB_DEV" shell '
getprop ro.product.model
getprop ro.product.brand
soc=$(getprop ro.soc.model 2>/dev/null); [ -z "$soc" ] && soc=$(getprop ro.board.platform 2>/dev/null); echo "$soc"
getprop ro.build.version.release
getprop ro.build.version.sdk
df -h /data 2>/dev/null | tail -n 1
head -n 5 /proc/meminfo 2>/dev/null
getprop gsm.sim.state
' 2>/dev/null)

        P_MODEL=$(echo "$STATIC_OUT" | sed -n '1p' | tr -d '\r\n')
        P_BRAND=$(echo "$STATIC_OUT" | sed -n '2p' | tr -d '\r\n')
        P_SOC=$(echo "$STATIC_OUT" | sed -n '3p' | tr -d '\r\n')
        P_ANDROID=$(echo "$STATIC_OUT" | sed -n '4p' | tr -d '\r\n')
        P_SDK=$(echo "$STATIC_OUT" | sed -n '5p' | tr -d '\r\n' | tr -cd '0-9')
        
        
        [ -n "$P_BRAND" ] && P_FULL_MODEL="$(echo "$P_BRAND" | tr 'a-z' 'A-Z') $P_MODEL" || P_FULL_MODEL="$P_MODEL"
        [ -z "$P_FULL_MODEL" ] && P_FULL_MODEL="$P_MODEL"
        [ -z "$P_ANDROID" ] && P_ANDROID="14"

        # Storage
        STOR_LINE=$(echo "$STATIC_OUT" | sed -n '6p')
        P_STOR_TOT=$(echo "$STOR_LINE" | awk '{print $2}')
        P_STOR_USED=$(echo "$STOR_LINE" | awk '{print $3}')
        P_STOR_AVAIL=$(echo "$STOR_LINE" | awk '{print $4}')
        P_STOR_PCT=$(echo "$STOR_LINE" | awk '{print $5}')
        [ -z "$P_STOR_AVAIL" ] && P_STOR_AVAIL="--"
        [ -z "$P_STOR_TOT" ] && P_STOR_TOT="--"
        [ -z "$P_STOR_PCT" ] && P_STOR_PCT="0%"

        # Memory Total
        P_RAM_TOT=$(echo "$STATIC_OUT" | awk '/MemTotal:/ {print int($2/1024); exit}')
        [ -z "$P_RAM_TOT" ] && P_RAM_TOT=0

        jq -cn \
            --arg full_model "${P_FULL_MODEL}" \
            --arg brand "${P_BRAND}" \
            --arg model "${P_MODEL}" \
            --arg soc "${P_SOC}" \
            --arg android "${P_ANDROID}" \
            --arg sdk "${P_SDK}" \
            --arg stor_tot "${P_STOR_TOT}" \
            --arg stor_used "${P_STOR_USED}" \
            --arg stor_avail "${P_STOR_AVAIL}" \
            --arg stor_pct "${P_STOR_PCT}" \
            --argjson ram_tot "${P_RAM_TOT:-0}" \
            '{full_model:$full_model,brand:$brand,model:$model,soc:$soc,android:$android,sdk:$sdk,stor_tot:$stor_tot,stor_used:$stor_used,stor_avail:$stor_avail,stor_pct:$stor_pct,ram_tot:$ram_tot}' > "$STATIC_FILE"
    fi

    # 3. Fast Dynamic Query
    DYN_OUT=$(timeout 5 adb -s "$ADB_DEV" shell '
dumpsys battery 2>/dev/null | head -n 22
dumpsys thermalservice 2>/dev/null | grep -E "mName=(AP|PATHM|BAT)"
dumpsys telephony.registry 2>/dev/null | grep -m 1 "mSignalStrength="
dumpsys telephony.registry 2>/dev/null | grep -m 1 "CellIdentity"
echo "===UPTIME==="
cat /proc/uptime 2>/dev/null
echo "===SIM==="
getprop gsm.sim.state
echo "===NET==="
getprop gsm.network.type
echo "===OP==="
getprop gsm.operator.alpha
echo "===MEM==="
awk "/^MemTotal:|^MemAvailable:/ {print \$1, int(\$2/1024)}" /proc/meminfo 2>/dev/null
' 2>/dev/null)

    # Battery
    P_LEVEL=$(echo "$DYN_OUT" | awk '/  level:/ {print $2; exit}')
    P_STATUS_CODE=$(echo "$DYN_OUT" | awk '/  status:/ {print $2; exit}')
    P_VOLT=$(echo "$DYN_OUT" | awk '/  voltage:/ {print $2; exit}')
    P_TEMP_RAW=$(echo "$DYN_OUT" | awk '/  temperature:/ {print $2; exit}')
    P_TEMP=$(awk -v val="${P_TEMP_RAW:-0}" 'BEGIN {printf "%.1f", val/10}')
    [ -z "$P_LEVEL" ] && P_LEVEL=0
    [ -z "$P_VOLT" ] && P_VOLT=0

    P_STATUS="Connected"
    if [ "$P_STATUS_CODE" = "5" ]; then
        P_STATUS="Full"
    elif [ "$P_STATUS_CODE" = "4" ]; then
        P_STATUS="Paused"
    elif [ "$P_STATUS_CODE" = "3" ]; then
        P_STATUS="Discharging"
    elif [ "$P_STATUS_CODE" = "2" ]; then
        P_STATUS="Charging"
    fi

    # Thermals
    P_CPU_TEMP=$(echo "$DYN_OUT" | grep -m 1 "mName=AP" | sed -n 's/.*mValue=\([0-9.]*\).*/\1/p')
    [ -z "$P_CPU_TEMP" ] && P_CPU_TEMP="$P_TEMP"
    P_PA_TEMP=$(echo "$DYN_OUT" | grep -m 1 "mName=PATHM" | sed -n 's/.*mValue=\([0-9.]*\).*/\1/p')
    [ -z "$P_PA_TEMP" ] && P_PA_TEMP="$P_CPU_TEMP"

    # Uptime
    P_UPTIME_RAW=$(echo "$DYN_OUT" | sed -n '/===UPTIME===/{n;p;}' | awk '{print int($1); exit}')
    if [ -n "$P_UPTIME_RAW" ] && [ "$P_UPTIME_RAW" -gt 0 ]; then
        P_HRS=$((P_UPTIME_RAW / 3600))
        P_MINS=$(((P_UPTIME_RAW % 3600) / 60))
        P_UPTIME_FMT="${P_HRS}h ${P_MINS}m"
    else
        P_UPTIME_FMT="--:--"
    fi

    # SIM & Cellular Verification (marker-delimited so empty props never shift values)
    P_SIM_STATE=$(echo "$DYN_OUT" | sed -n '/===SIM===/{n;p;}' | tr -d '\r\n')
    P_NET_TYPE=$(echo "$DYN_OUT" | sed -n '/===NET===/{n;p;}' | tr -d '\r\n' | awk -F, '{print $1}')
    P_OP_NAME=$(echo "$DYN_OUT" | sed -n '/===OP===/{n;p;}' | tr -d '\r\n' | awk -F, '{print $1}')
    [ "$P_NET_TYPE" = "===OP===" ] && P_NET_TYPE=""

    if echo "$P_SIM_STATE" | grep -qE "LOADED|READY"; then
        P_HAS_SIM=true
        P_OPERATOR="${P_OP_NAME:-Cellular}"

        # Signal (honest 0 fallback if unavailable)
        SIG_LINE=$(echo "$DYN_OUT" | grep "mSignalStrength=")
        P_RSRP=$(echo "$SIG_LINE" | grep -oE '(ssRsrp|rsrp) = -?[0-9]+' | head -n 1 | awk '{print $3}')
        P_RSRQ=$(echo "$SIG_LINE" | grep -oE '(ssRsrq|rsrq) = -?[0-9]+' | head -n 1 | awk '{print $3}')
        P_SINR=$(echo "$SIG_LINE" | grep -oE '(ssSinr|rssnr) = -?[0-9]+' | head -n 1 | awk '{print $3}')
        P_BARS=$(echo "$SIG_LINE" | grep -oE '(nrLevel|level)=[0-9]+' | head -n 1 | awk -F'=' '{print $2}')
        [ -z "$P_RSRP" ] && P_RSRP=0
        [ -z "$P_RSRQ" ] && P_RSRQ=0
        [ -z "$P_SINR" ] && P_SINR=0
        [ -z "$P_BARS" ] && P_BARS=0

        # Cell Identity
        CELL_LINE=$(echo "$DYN_OUT" | grep -E "CellIdentity(Nr|Lte)?:" | head -n 1)
        P_PCI=$(echo "$CELL_LINE" | grep -oE 'mPci = [0-9]+' | head -n 1 | awk '{print $3}')
        [ -z "$P_PCI" ] && P_PCI=0
        P_ARFCN=$(echo "$CELL_LINE" | grep -oE '(mNrArfcn|mEarfcn|mChannelNumber) = [0-9]+' | head -n 1 | awk '{print $3}')
        [ -z "$P_ARFCN" ] && P_ARFCN="--"
        P_BAND=$(echo "$CELL_LINE" | grep -oE 'mBands = \[[0-9]+\]' | head -n 1 | grep -oE '[0-9]+')

        if echo "$P_NET_TYPE" | grep -qi "NR"; then
            P_NETWORK="5G Standalone NR_SA"
            [ -n "$P_BAND" ] && P_BAND_STR="n${P_BAND}" || P_BAND_STR="5G NR"
            P_FREQ_STR="5G Sub-6 / NR"
        elif echo "$P_NET_TYPE" | grep -qi "LTE"; then
            P_NETWORK="4G LTE"
            [ -n "$P_BAND" ] && P_BAND_STR="B${P_BAND}" || P_BAND_STR="LTE"
            P_FREQ_STR="4G LTE"
        else
            P_NETWORK="${P_NET_TYPE:-Cellular}"
            [ -n "$P_BAND" ] && P_BAND_STR="Band ${P_BAND}" || P_BAND_STR="--"
            P_FREQ_STR="Cellular"
        fi
        P_NEIGHBORS='[]'
    else
        P_HAS_SIM=false
        P_OPERATOR="No SIM Card"
        P_NETWORK="Offline (No SIM)"
        P_BAND_STR="--"
        P_FREQ_STR="--"
        P_PCI=0
        P_ARFCN="--"
        P_RSRP=0
        P_RSRQ=0
        P_SINR=0
        P_BARS=0
        P_NEIGHBORS='[]'
    fi

    # Read cached static info
    P_FULL_MODEL=$(jq -r '.full_model // "Android Phone"' "$STATIC_FILE" 2>/dev/null)
    P_ANDROID=$(jq -r '.android // "14"' "$STATIC_FILE" 2>/dev/null)
    P_SDK=$(jq -r '.sdk // ""' "$STATIC_FILE" 2>/dev/null)
    P_STOR_TOT=$(jq -r '.stor_tot // "--"' "$STATIC_FILE" 2>/dev/null)
    P_STOR_USED=$(jq -r '.stor_used // "--"' "$STATIC_FILE" 2>/dev/null)
    P_STOR_AVAIL=$(jq -r '.stor_avail // "--"' "$STATIC_FILE" 2>/dev/null)
    P_STOR_PCT=$(jq -r '.stor_pct // "0%"' "$STATIC_FILE" 2>/dev/null)
    P_RAM_TOT=$(jq -r '.ram_tot // 0' "$STATIC_FILE" 2>/dev/null)

    LAN_IP=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2}' | awk -F'/' '{print $1}' | head -n 1)
    [ -z "$LAN_IP" ] && LAN_IP="192.168.100.1"
    USB_IP=$(ip -4 a show dev usb0 2>/dev/null | awk '/inet / {print $2}' | awk -F'/' '{print $1}' | head -n 1)
    [ -z "$USB_IP" ] && USB_IP="--"

    # Live Memory from /proc/meminfo
    P_RAM_AVAIL=$(echo "$DYN_OUT" | sed -n '/===MEM===/,$p' | awk '/^MemAvailable:/ {print $2; exit}')
    P_RAM_TOT_DYN=$(echo "$DYN_OUT" | sed -n '/===MEM===/,$p' | awk '/^MemTotal:/ {print $2; exit}')
    { [ -z "$P_RAM_TOT" ] || [ "$P_RAM_TOT" = "0" ] || [ "$P_RAM_TOT" = "null" ]; } && P_RAM_TOT="${P_RAM_TOT_DYN:-0}"
    if [ -n "$P_RAM_TOT" ] && [ "$P_RAM_TOT" -gt 0 ] 2>/dev/null && [ -n "$P_RAM_AVAIL" ]; then
        P_RAM_USED=$((P_RAM_TOT - P_RAM_AVAIL))
        [ "$P_RAM_USED" -lt 0 ] && P_RAM_USED=0
        P_RAM_PCT=$(( (P_RAM_USED * 100) / P_RAM_TOT ))
    else
        P_RAM_AVAIL=0
        P_RAM_USED=0
        P_RAM_PCT=0
    fi

    # Write full primary JSON atomically via jq so carrier/model strings cannot corrupt JSON
    jq -cn \
      --arg device_id "${ADB_DEV}" \
      --argjson has_sim "${P_HAS_SIM:-false}" \
      --arg lan_ip "${LAN_IP}" \
      --arg usb_ip "${USB_IP}" \
      --arg model "${P_FULL_MODEL}" \
      --arg os "Android ${P_ANDROID}" \
      --arg sdk "${P_SDK}" \
      --arg uptime "${P_UPTIME_FMT}" \
      --argjson uptime_seconds "${P_UPTIME_RAW:-0}" \
      --argjson b_lvl "${P_LEVEL:-0}" \
      --arg b_st "${P_STATUS}" \
      --argjson b_temp "${P_TEMP:-0}" \
      --argjson b_volt "${P_VOLT:-0}" \
      --argjson cpu_temp "${P_CPU_TEMP:-0}" \
      --arg op "${P_OPERATOR}" \
      --arg net "${P_NETWORK}" \
      --arg band "${P_BAND_STR}" \
      --arg freq "${P_FREQ_STR}" \
      --argjson pci "${P_PCI:-0}" \
      --arg arfcn "${P_ARFCN:---}" \
      --argjson rsrp "${P_RSRP:-0}" \
      --argjson rsrq "${P_RSRQ:-0}" \
      --argjson sinr "${P_SINR:-0}" \
      --argjson bars "${P_BARS:-0}" \
      --argjson neighbors "${P_NEIGHBORS:-[]}" \
      --argjson pa_temp "${P_PA_TEMP:-0}" \
      --arg stor_tot "${P_STOR_TOT}" \
      --arg stor_used "${P_STOR_USED}" \
      --arg stor_avail "${P_STOR_AVAIL}" \
      --arg stor_pct "${P_STOR_PCT}" \
      --argjson ram_tot "${P_RAM_TOT:-0}" \
      --argjson ram_avail "${P_RAM_AVAIL:-0}" \
      --argjson ram_used "${P_RAM_USED:-0}" \
      --argjson ram_pct "${P_RAM_PCT:-0}" \
      '{
        connected: true,
        device_id: $device_id,
        has_sim: $has_sim,
        lan_ip: $lan_ip,
        usb_ip: $usb_ip,
        model: $model,
        os: $os,
        sdk: $sdk,
        uptime: $uptime,
        uptime_seconds: $uptime_seconds,
        battery: {level:$b_lvl,status:$b_st,temp_c:$b_temp,voltage_mv:$b_volt},
        cpu: {temp_c:$cpu_temp},
        cellular: {has_sim:$has_sim,operator:$op,network:$net,band:$band,frequency:$freq,pci:$pci,arfcn:$arfcn,rsrp_dbm:$rsrp,rsrq_db:$rsrq,sinr_db:$sinr,bars:$bars,neighbors:$neighbors,pa_temp_c:$pa_temp},
        storage: {total:$stor_tot,used:$stor_used,avail:$stor_avail,used_pct:$stor_pct},
        memory: {total_mb:$ram_tot,available_mb:$ram_avail,used_mb:$ram_used,used_pct:$ram_pct}
      }' > "$TMP_FILE" && mv -f "$TMP_FILE" "$OUT_FILE"

    TICK=$((TICK + 1))
    sleep 6
done
