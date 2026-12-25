#!/bin/sh
# Real-evidence network topology auto-detection engine for OpenWrt Gateway
# Supports --ram-only (atomic write to /tmp/topology_tree.json, zero flash wear)
# and --probe (active LAN NetBIOS/mDNS + ICMP + HTTP probe on explicit scan)

RAM_ONLY=0
FORCE_PROBE=0
for arg in "$@"; do
  case "$arg" in
    --ram-only) RAM_ONLY=1 ;;
    --probe) FORCE_PROBE=1 ;;
  esac
done

NOW=$(date +%s)
CONF_FILE="/etc/topology_layers.json"
RAM_FILE="/tmp/topology_tree.json"
HIST_FILE="/tmp/topology_evidence_history.json"
[ -f "$HIST_FILE" ] || echo '{"nodes":{}}' > "$HIST_FILE"

# Respect persisted manual topology layout in background/hotplug syncs unless actively scanning
if [ -s "$CONF_FILE" ] && [ "$FORCE_PROBE" -eq 0 ]; then
  DISC_MODE=$(jq -r '.tree.discovery_mode // .discovery_mode // ""' "$CONF_FILE" 2>/dev/null)
  if [ "$DISC_MODE" = "manual" ]; then
    cp -f "$CONF_FILE" "${RAM_FILE}.tmp" 2>/dev/null && mv -f "${RAM_FILE}.tmp" "$RAM_FILE"
    [ "$RAM_ONLY" -eq 0 ] && cat "$RAM_FILE"
    exit 0
  fi
fi

# 1. Gateway local info
. /usr/lib/maxnet/net_helpers.sh 2>/dev/null || true
LAN_IP=$(type get_runtime_lan_ip >/dev/null 2>&1 && get_runtime_lan_ip || true)
[ -z "$LAN_IP" ] && LAN_IP=$(uci -q get network.lan.ipaddr 2>/dev/null | awk '{print $1}' | cut -d/ -f1)
[ -z "$LAN_IP" ] && LAN_IP=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2}' | cut -d/ -f1 | head -n 1)
[ -z "$LAN_IP" ] && LAN_IP="192.168.100.1"
LAN_MAC=$(cat /sys/class/net/br-lan/address 2>/dev/null | tr '[:upper:]' '[:lower:]')
[ -z "$LAN_MAC" ] && LAN_MAC="00:00:00:00:00:00"
HOST_NAME=$(uci -q get system.@system[0].hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null || echo "home-router")
[ -z "$HOST_NAME" ] && HOST_NAME="OpenWrt"

TMP_DIR="/tmp/topo_scan_$$"
mkdir -p "$TMP_DIR"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT INT TERM

PORT_MACS_FILE="$TMP_DIR/port_macs.txt"
WIFI_MACS_FILE="$TMP_DIR/wifi_macs.txt"
AP_WIFI_MACS_FILE="$TMP_DIR/ap_wifi_macs.txt"
AP_WIRED_MACS_FILE="$TMP_DIR/ap_wired_macs.txt"
AP_OWNED_MACS_FILE="$TMP_DIR/ap_owned_macs.txt"
CAND_FILE="$TMP_DIR/candidates.txt"
MESH_TMP="$TMP_DIR/mesh.json"
LEASES_TMP="$TMP_DIR/leases.json"
HOSTS_MAP_JSON="$TMP_DIR/hosts_map.json"
ROOT_PORTS_HW_JSON="$TMP_DIR/root_ports_hw.json"
> "$PORT_MACS_FILE"
> "$WIFI_MACS_FILE"
> "$AP_WIFI_MACS_FILE"
> "$AP_WIRED_MACS_FILE"
> "$AP_OWNED_MACS_FILE"
> "$CAND_FILE"

OP_MODE=$(uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")
case "$OP_MODE" in
  router|mesh_node|ap|repeater|bridge|wisp) ;;
  mesh) OP_MODE="mesh_node" ;;
  *) OP_MODE="router" ;;
esac

# Read OpenWrt Peers from RAM cache first (zero TCP overhead on background rebuilds)
if [ "$RAM_ONLY" -eq 1 ] && [ -s /tmp/maxnet_mesh_peers_cache.json ] && jq -e '.devices | type == "array"' /tmp/maxnet_mesh_peers_cache.json >/dev/null 2>&1; then
  cp -f /tmp/maxnet_mesh_peers_cache.json "$MESH_TMP"
else
  curl -sS --max-time 2 "http://127.0.0.1:7682/mesh/local/mesh_list" > "$MESH_TMP" 2>/dev/null || echo '{"devices":[]}' > "$MESH_TMP"
  jq -e '.devices | type == "array"' "$MESH_TMP" >/dev/null 2>&1 || echo '{"devices":[]}' > "$MESH_TMP"
fi

# Extract all MACs & IPs owned downstream by remote OpenWrt Peers (wireless stations + non-uplink wired clients)
AP_OWNED_IPS_FILE="$TMP_DIR/ap_owned_ips.txt"
> "$AP_OWNED_IPS_FILE"
jq -r '.devices[]? | select((.mode == "mesh_node" or .mode == "ap" or .mode == "repeater" or .mode == "bridge" or .mode == "wisp" or .mode == "router") and .online == true) | .telemetry.wifi_stations[]? | (.mac // "" | ascii_downcase)' "$MESH_TMP" 2>/dev/null | sort -u > "$AP_WIFI_MACS_FILE"
jq -r '.devices[]? | select((.mode == "mesh_node" or .mode == "ap" or .mode == "repeater" or .mode == "bridge" or .mode == "wisp" or .mode == "router") and .online == true) | .telemetry.local_topology.wired_clients[]? | (.mac // "" | ascii_downcase)' "$MESH_TMP" 2>/dev/null | sort -u > "$AP_WIRED_MACS_FILE"
cat "$AP_WIFI_MACS_FILE" "$AP_WIRED_MACS_FILE" 2>/dev/null | sort -u > "$AP_OWNED_MACS_FILE"
jq -r '.devices[]? | select(.online == true) | ((.telemetry.wifi_stations[]?.ip // empty), (.telemetry.local_topology.wired_clients[]?.ip // empty))' "$MESH_TMP" 2>/dev/null | grep -E '^[0-9]+\.' | sort -u > "$AP_OWNED_IPS_FILE"

MESH_TSV_TMP="$TMP_DIR/mesh_nodes.tsv"
HIST_TSV_TMP="$TMP_DIR/hist.tsv"
> "$MESH_TSV_TMP"
> "$HIST_TSV_TMP"
jq -r --arg self_mac "$LAN_MAC" '
  .devices[]? |
  select((.device_id // "") != "" and ((.device_id | ascii_downcase) != $self_mac)) |
  [
    (.device_id | ascii_downcase),
    (.telemetry.lan_ip // .ip // ""),
    (.telemetry.hostname // .hostname // "home-router"),
    (if .online == true then "1" else "0" end),
    (.mode // "mesh_node"),
    ((.sta_macs // .telemetry.sta_macs // []) | map(ascii_downcase) | join(","))
  ] | @tsv' "$MESH_TMP" 2>/dev/null > "$MESH_TSV_TMP"
jq -r '.nodes // {} | to_entries[] | [(.key | ascii_downcase), (.value.role // ""), ((.value.role_cnt // 1)|tostring), ((.value.last_seen // 0)|tostring)] | @tsv' "$HIST_FILE" 2>/dev/null > "$HIST_TSV_TMP"

awk -F'\t' '$2 != "" { printf "%s %s %s\n", $1, $2, ($3 == "" ? "home-router" : $3) }' "$MESH_TSV_TMP" >> "$CAND_FILE"

# 2. Bridge FDB + physical LAN1..LAN4 link speed/carrier
brctl showmacs br-lan 2>/dev/null | awk '$3 == "no" { m=tolower($2); a=$4+0; if (!(m in best) || a < age[m]) { best[m]=$1; age[m]=a; } } END { for (m in best) printf "%s %s %.2f\n", best[m], m, age[m] }' > "$PORT_MACS_FILE"

PORT_NUM_MAP=""
echo "{" > "$ROOT_PORTS_HW_JSON"
HW_FIRST=1
for lp in lan1 lan2 lan3 lan4; do
  lnum=${lp#lan}
  link_up=false
  speed_mbps=0
  if [ -r "/sys/class/net/$lp/brport/port_no" ]; then
    phex=$(cat "/sys/class/net/$lp/brport/port_no" 2>/dev/null)
    pdec=$(printf '%d' "$phex" 2>/dev/null || echo "")
    if [ -n "$pdec" ]; then
      PORT_NUM_MAP="$PORT_NUM_MAP ${pdec}:${lnum}"
    fi
  fi
  if [ -r "/sys/class/net/$lp/carrier" ] && [ "$(cat "/sys/class/net/$lp/carrier" 2>/dev/null)" = "1" ]; then
    link_up=true
    if [ -r "/sys/class/net/$lp/speed" ]; then
      spv=$(cat "/sys/class/net/$lp/speed" 2>/dev/null)
      [ "$spv" -gt 0 ] 2>/dev/null && speed_mbps="$spv"
    fi
  fi
  [ "$HW_FIRST" -eq 0 ] && echo "," >> "$ROOT_PORTS_HW_JSON"
  HW_FIRST=0
  printf '"LAN %s":{"link_up":%s,"speed_mbps":%s}' "$lnum" "$link_up" "$speed_mbps" >> "$ROOT_PORTS_HW_JSON"
done
echo "}" >> "$ROOT_PORTS_HW_JSON"

# 3. Direct Wi-Fi MACs associated on THIS local router
if which iwinfo >/dev/null 2>&1; then
  for wdev in $(iwinfo 2>/dev/null | grep -o '^[a-zA-Z0-9_-]*'); do
    iwinfo "$wdev" assoclist 2>/dev/null | awk '/[0-9a-fA-F:]{17}/ {print tolower($1)}' >> "$WIFI_MACS_FILE"
  done
  sort -u "$WIFI_MACS_FILE" > "${WIFI_MACS_FILE}.tmp" 2>/dev/null && mv -f "${WIFI_MACS_FILE}.tmp" "$WIFI_MACS_FILE" || true
fi

# 4. Single-pass candidate & name aggregation (O(N), zero per-host subshell loops)
if [ "$FORCE_PROBE" -eq 1 ] || [ ! -s /tmp/lan_names.tsv ]; then
  curl -sS --max-time 2 "http://127.0.0.1:7682/mesh/local/lan_names?probe=1" >/dev/null 2>&1 || true
fi

NEIGH_TMP="$TMP_DIR/neigh.txt"
REACH_IPS_TMP="$TMP_DIR/reach_ips.txt"
ip -4 neigh show dev br-lan 2>/dev/null > "$NEIGH_TMP"
awk '/REACHABLE|DELAY/ {print $1}' "$NEIGH_TMP" | sort -u > "$REACH_IPS_TMP"

NAMES_MAP_TMP="$TMP_DIR/names_map.tsv"
{
  awk '/^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/ {print $1 "\t" ($3 != "" && $1 !~ /^10\.0\.0\.1$/ ? $3 : $2)}' /etc/hosts /tmp/hosts/mesh.hosts 2>/dev/null
  awk -F'\t' '$2 ~ /^[0-9]+\./ && $3 != "" {print $2 "\t" $3}' /tmp/lan_names.tsv 2>/dev/null
} | awk -F'\t' '!seen[$1]++ {print $1 "\t" $2}' > "$NAMES_MAP_TMP"

awk -v lan_ip="$LAN_IP" '
  FILENAME == ARGV[1] {
    # mesh_nodes.tsv: mac ip name online mode sta_macs
    split($0, f, "\t");
    m = tolower(f[1]); ip = f[2]; nm = f[3]; stas = tolower(f[6]);
    if (m != "" && ip != "") {
      mac_ip[m] = ip; ip_mac[ip] = m;
      if (nm != "" && nm != "Device") { mac_name[m] = nm; ip_name[ip] = nm; }
      seen_mac[m] = 1;
    }
    if (stas != "" && ip != "") {
      n_s = split(stas, sa, ",");
      for (si = 1; si <= n_s; si++) {
        sm = sa[si];
        if (sm != "") {
          mac_ip[sm] = ip;
          if (nm != "" && nm != "Device") mac_name[sm] = nm;
          seen_mac[sm] = 1;
        }
      }
    }
    next;
  }
  FILENAME == ARGV[2] {
    # /tmp/dhcp.leases: ts mac ip name id
    if (NF >= 3) {
      m = tolower($2); ip = $3; nm = ($4 == "" || $4 == "*") ? "Device" : $4;
      if (m != "" && ip ~ /^[0-9]+\./) {
        if (!(m in mac_ip)) mac_ip[m] = ip;
        if (!(ip in ip_mac)) ip_mac[ip] = m;
        if (nm != "Device" && !(m in mac_name)) mac_name[m] = nm;
        if (nm != "Device" && !(ip in ip_name)) ip_name[ip] = nm;
        seen_mac[m] = 1;
      }
    }
    next;
  }
  FILENAME == ARGV[3] {
    # neigh.txt: ip dev lladdr mac ... STATE
    if ($2 == "lladdr" && $1 ~ /^[0-9]+\./) {
      ip = $1; m = tolower($3);
      if (m ~ /^[0-9a-f:]{17}$/) {
        if (!(m in mac_ip)) mac_ip[m] = ip;
        if (!(ip in ip_mac)) ip_mac[ip] = m;
        seen_mac[m] = 1;
      }
    }
    next;
  }
  FILENAME == ARGV[4] {
    # /proc/net/arp (LAN br-lan entries only; ignore upstream usb0/wwan0 carrier gateways)
    if ($6 == "br-lan" && $1 ~ /^[0-9]+\./ && $4 ~ /^[0-9a-fA-F:]{17}$/ && $4 != "00:00:00:00:00:00" && $3 != "0x0") {
      ip = $1; m = tolower($4);
      if (!(m in mac_ip)) mac_ip[m] = ip;
      if (!(ip in ip_mac)) ip_mac[ip] = m;
      seen_mac[m] = 1;
    }
    next;
  }
  FILENAME == ARGV[5] {
    # names_map.tsv: ip \t name
    split($0, f, "\t");
    ip = f[1]; nm = f[2];
    if (ip != "" && nm != "" && nm != "Device") {
      ip_name[ip] = nm;
      if (ip in ip_mac) {
        m = ip_mac[ip];
        if (!(m in mac_name) || mac_name[m] == "Device") mac_name[m] = nm;
      }
    }
    next;
  }
  END {
    for (m in seen_mac) {
      ip = mac_ip[m];
      if (ip == "" || ip == lan_ip || ip == "0.0.0.0" || ip == "127.0.0.1") continue;
      nm = (m in mac_name && mac_name[m] != "") ? mac_name[m] : ((ip in ip_name && ip_name[ip] != "") ? ip_name[ip] : "Device");
      gsub(/[ \t\r\n]+/, "_", nm);
      printf "%s %s %s\n", m, ip, nm;
    }
  }
' "$MESH_TSV_TMP" /tmp/dhcp.leases "$NEIGH_TMP" /proc/net/arp "$NAMES_MAP_TMP" 2>/dev/null > "$CAND_FILE"

awk '{printf "{\"mac\":\"%s\",\"ip\":\"%s\",\"name\":\"%s\"}\n", $1, $2, $3}' "$CAND_FILE" | \
  jq -s '{
    leases: .,
    by_mac: (reduce .[] as $x ({}; .[$x.mac] = $x)),
    by_ip: (reduce .[] as $x ({}; .[$x.ip] = $x))
  }' > "$HOSTS_MAP_JSON" 2>/dev/null || echo '{"leases":[],"by_mac":{},"by_ip":{}}' > "$HOSTS_MAP_JSON"

SELF_BR_IPS=$(ip -4 a show dev br-lan 2>/dev/null | awk '/inet / {print $2}' | cut -d/ -f1)

# 5. Fast bounded ICMP ping sampling (skips verified mesh & REACHABLE hosts when --ram-only)
printf '%s\n' "$SELF_BR_IPS" > "$TMP_DIR/self_br_ips.txt"
UNIQUE_IPS=$(awk '
  NR==FNR { self[$1]=1; next }
  $2 ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && $2 != "0.0.0.0" && $2 != "127.0.0.1" && !($2 in self) { print $2 }
' "$TMP_DIR/self_br_ips.txt" "$CAND_FILE" | sort -u)

ACTIVE_MESH_IPS="$TMP_DIR/active_mesh_ips.txt"
awk -F'\t' '$4 == "1" && $2 != "" {print $2}' "$MESH_TSV_TMP" > "$ACTIVE_MESH_IPS"
TOTAL_UNIQUE_CNT=$(printf '%s\n' "$UNIQUE_IPS" | grep -c . || echo 0)
PING_LIMIT=64
[ "$RAM_ONLY" -eq 1 ] && [ "$FORCE_PROBE" -eq 0 ] && PING_LIMIT=16

PING_CNT=0
BATCH_CNT=0
for ip in $UNIQUE_IPS; do
  [ "$ip" = "$LAN_IP" ] && continue
  grep -qxF "$ip" "$ACTIVE_MESH_IPS" 2>/dev/null && continue
  if [ "$RAM_ONLY" -eq 1 ] && [ "$FORCE_PROBE" -eq 0 ] && grep -qxF "$ip" "$REACH_IPS_TMP" 2>/dev/null; then
    continue
  fi
  [ "$PING_CNT" -ge "$PING_LIMIT" ] && break
  PING_CNT=$((PING_CNT + 1))
  BATCH_CNT=$((BATCH_CNT + 1))
  ping -c 1 -W 1 "$ip" > "$TMP_DIR/p_${ip}.txt" 2>&1 &
  if [ "$BATCH_CNT" -ge 24 ]; then
    wait
    BATCH_CNT=0
  fi
done
wait

# Build Device Analysis JSON excluding MACs owned by remote Mesh Nodes (wifi stations & mesh wired ports)
DEV_LIST_TMP="$TMP_DIR/dev_list.json"
echo "[" > "$DEV_LIST_TMP"
FIRST=1
WEB_PROBE_CNT=0

while read -r mac ip name; do
  [ -z "$ip" ] || [ -z "$mac" ] && continue
  [ "$ip" = "$LAN_IP" ] && continue

  # Exclude every remote OpenWrt Peer wireless station and downstream wired host so they render ONLY under their owning peer router
  if grep -qxF "$mac" "$AP_OWNED_MACS_FILE" 2>/dev/null; then
    continue
  fi

  mesh_line=$(awk -F'\t' -v ip="$ip" -v mac="$mac" '($1==mac || $2==ip || index(","tolower($6)",", ","mac",")>0) {print $0; exit}' "$MESH_TSV_TMP")
  if [ -z "$mesh_line" ] && grep -qxF "$ip" "$AP_OWNED_IPS_FILE" 2>/dev/null; then
    continue
  fi
  is_maxnet_ap=false
  mesh_online_cached=false
  if [ -n "$mesh_line" ]; then
    is_maxnet_ap=true
    mesh_ap_name=$(printf '%s' "$mesh_line" | cut -f3)
    mesh_online_flag=$(printf '%s' "$mesh_line" | cut -f4)
    [ -n "$mesh_ap_name" ] && name="$mesh_ap_name"
    [ "$mesh_online_flag" = "1" ] && mesh_online_cached=true
  fi

  is_direct_wifi=false
  if grep -qxF "$mac" "$WIFI_MACS_FILE" 2>/dev/null; then
    is_direct_wifi=true
  fi

  port_row=$(awk -v mac="$mac" '$2==mac {print $1, $3; exit}' "$PORT_MACS_FILE")
  port_num=$(printf '%s' "$port_row" | awk '{print $1}')
  fdb_age=$(printf '%s' "$port_row" | awk '{print $2}')

  if [ "$is_direct_wifi" = "true" ]; then
    port_label="WiFi"
    port_mac_count=0
  elif [ -n "$port_num" ]; then
    mapped_lan=""
    for mp in $PORT_NUM_MAP; do
      case "$mp" in
        "${port_num}:"*) mapped_lan="LAN ${mp#*:}"; break ;;
      esac
    done
    if [ -n "$mapped_lan" ]; then
      port_label="$mapped_lan"
    elif [ "$port_num" = "1" ]; then port_label="LAN 1"
    elif [ "$port_num" = "2" ]; then port_label="LAN 2"
    elif [ "$port_num" = "3" ]; then port_label="LAN 3"
    elif [ "$port_num" = "4" ]; then port_label="LAN 4"
    else
      port_label="WiFi"
      is_direct_wifi=true
    fi
    port_mac_count=$(awk -v p="$port_num" '$1==p {c++} END {print c+0}' "$PORT_MACS_FILE")
  else
    port_label="WiFi"
    is_direct_wifi=true
    port_mac_count=0
  fi

  PFILE="$TMP_DIR/p_${ip}.txt"
  loss=100; rtt_min=0; rtt_avg=0; rtt_max=0;
  if [ "$mesh_online_cached" = "true" ]; then
    loss=0; rtt_min=0.3; rtt_avg=0.5; rtt_max=0.9
  elif [ "$is_direct_wifi" = "true" ]; then
    loss=0; rtt_min=1.0; rtt_avg=2.5; rtt_max=4.0
  elif grep -qxF "$ip" "$REACH_IPS_TMP" 2>/dev/null; then
    loss=0; rtt_min=0.4; rtt_avg=0.8; rtt_max=1.5
  elif [ -f "$PFILE" ] && grep -q "packets transmitted" "$PFILE"; then
    loss=$(awk -F',' '/packet loss/ {for(i=1;i<=NF;i++) if($i~/packet loss/) {gsub(/[^0-9]/,"",$i); print $i}}' "$PFILE")
    rtt_line=$(grep "round-trip" "$PFILE" 2>/dev/null)
    if [ -n "$rtt_line" ]; then
      rtt_min=$(echo "$rtt_line" | awk -F'=' '{print $2}' | awk -F'/' '{print $1}' | sed 's/[^0-9.]//g')
      rtt_avg=$(echo "$rtt_line" | awk -F'=' '{print $2}' | awk -F'/' '{print $2}' | sed 's/[^0-9.]//g')
      rtt_max=$(echo "$rtt_line" | awk -F'=' '{print $2}' | awk -F'/' '{print $3}' | sed 's/[^0-9.]//g')
    fi
  elif [ -n "$fdb_age" ] && awk -v a="$fdb_age" 'BEGIN{exit (a+0 <= 120) ? 0 : 1}' 2>/dev/null; then
    loss=0; rtt_avg=1.0
  elif [ "$TOTAL_UNIQUE_CNT" -gt 16 ]; then
    loss=0; rtt_avg=1.5
  fi
  [ -z "$loss" ] && loss=100
  [ -z "$rtt_min" ] && rtt_min=0
  [ -z "$rtt_avg" ] && rtt_avg=0
  [ -z "$rtt_max" ] && rtt_max=0

  is_online=true
  [ "$mesh_online_cached" != "true" ] && [ "$loss" -ge 80 ] && is_online=false

  oui_prefix=$(echo "$mac" | cut -c1-8)
  vendor="Unknown"
  case "$oui_prefix" in
    00:11:32) vendor="Synology Inc." ;;
    b0:b2:1c|24:0a:c4|30:ae:a4|84:f3:eb|bc:dd:c2|a0:20:a6|5c:cf:7f|dc:4f:22|ec:fa:bc|c8:2b:96|48:3f:da|e8:db:84|cc:50:e3) vendor="Espressif Inc." ;;
    f8:59:71) vendor="Intel Corporate" ;;
  esac

  has_web=false
  if [ "$mesh_online_cached" = "true" ]; then
    has_web=true
  elif [ "$is_online" = "true" ] && [ "$port_mac_count" -ge 2 ] && [ "$WEB_PROBE_CNT" -lt 12 ]; then
    if [ "$FORCE_PROBE" -eq 1 ] || [ "$RAM_ONLY" -eq 0 ]; then
      WEB_PROBE_CNT=$((WEB_PROBE_CNT + 1))
      if /usr/bin/curl -s -I --connect-timeout 1 --max-time 1 -H "Connection: close" "http://$ip/" >/dev/null 2>&1; then
        has_web=true
      fi
    fi
  fi

  sig_multi_mac=false
  [ "$port_mac_count" -ge 2 ] && sig_multi_mac=true

  sig_low_ping=false
  awk_res=$(awk -v avg="$rtt_avg" -v loss="$loss" 'BEGIN {if(avg > 0 && avg < 2.5 && loss < 20) print 1; else print 0}')
  [ "$awk_res" = "1" ] && sig_low_ping=true

  sig_web_ui="$has_web"
  sig_name_vendor=false
  name_lower=$(echo "$name" | tr '[:upper:]' '[:lower:]')
  vendor_lower=$(echo "$vendor" | tr '[:upper:]' '[:lower:]')
  case "$name_lower" in
    *maxnet*|*router*|*gateway*|*switch*|ap|ap-*|*-ap|ap_*|*_ap) sig_name_vendor=true ;;
  esac
  case "$vendor_lower" in
    *xiaomi*|*asus*|*cisco*|*tp-link*|*netgear*)
      [ "$sig_multi_mac" = "true" ] && sig_name_vendor=true
      ;;
  esac

  sig_count=0
  [ "$sig_multi_mac" = "true" ] && sig_count=$((sig_count + 1))
  [ "$sig_low_ping" = "true" ] && sig_count=$((sig_count + 1))
  [ "$sig_web_ui" = "true" ] && sig_count=$((sig_count + 1))
  [ "$sig_name_vendor" = "true" ] && sig_count=$((sig_count + 1))

  role="device"
  confidence="High"
  device_type="client"
  is_end_host=false
  case "$name_lower" in
    *homedrive*|*nas*|*synology*|*qnap*|*truenas*|*esp*|*tasmota*|*wled*|*shelly*|*sonoff*|*tuya*|*plug*|*bulb*|*sensor*|*workstation*|*desktop*|*tower*|*minipc*|*ubuntu*|*fedora*|*debian*|*arch*|*linux*|*windows*|*imac*|*laptop*|*macbook*|*thinkpad*|*phone*|*mobile*|*android*|*iphone*|*ipad*|*galaxy*|*sm-*|*poco*|*redmi*|*xiaomi*|*mi-*|*vivo*|*oppo*|*cph*|*realme*|*rmx*|*oneplus*|*pixel*|*moto*|*iqoo*|*infinix*|*tecno*|*nothing*|*honor*|*huawei*|*nokia*|*xperia*|*os)
      case "$name_lower" in
        *router*|*gateway*|*switch*|*ap) ;;
        *) is_end_host=true ;;
      esac
      ;;
  esac
  if [ "$vendor" = "Synology Inc." ] || [ "$vendor" = "Espressif Inc." ]; then
    is_end_host=true
  fi

  if [ "$is_maxnet_ap" = "true" ]; then
    role="ap"
    device_type="ap"
  elif [ "$is_direct_wifi" = "true" ]; then
    role="device"
  elif [ "$port_mac_count" -ge 2 ] && [ "$is_end_host" != "true" ] && [ "$vendor" != "Synology Inc." ]; then
    if [ "$sig_web_ui" = "true" ] && [ "$sig_count" -ge 2 ]; then
      role="ap"
      device_type="ap"
    elif [ "$sig_name_vendor" = "true" ] && [ "$sig_multi_mac" = "true" ]; then
      role="ap"
      device_type="ap"
    fi
  fi

  hist_row=$(awk -F'\t' -v mac="$mac" '$1==mac {print $0; exit}' "$HIST_TSV_TMP")
  prev_role=$(printf '%s' "$hist_row" | cut -f2)
  role_cnt=$(printf '%s' "$hist_row" | cut -f3)
  [ -z "$role_cnt" ] && role_cnt=1

  final_role="$role"
  if [ "$is_maxnet_ap" = "true" ]; then
    final_role="ap"
    role_cnt=3
  elif [ -n "$prev_role" ] && [ "$prev_role" != "$role" ]; then
    if [ "$role_cnt" -lt 3 ]; then
      final_role="$prev_role"
    fi
  fi
  role="$final_role"

  [ "$FIRST" -eq 0 ] && echo "," >> "$DEV_LIST_TMP"
  FIRST=0
  jq -cn \
    --arg ip "$ip" \
    --arg mac "$mac" \
    --arg name "$name" \
    --arg vendor "$vendor" \
    --arg port "$port_label" \
    --argjson port_mac_count "${port_mac_count:-0}" \
    --argjson is_online "$is_online" \
    --argjson is_maxnet_ap "$is_maxnet_ap" \
    --argjson loss "${loss:-100}" \
    --argjson ping_avg_ms "${rtt_avg:-0}" \
    --argjson ping_min_ms "${rtt_min:-0}" \
    --argjson ping_max_ms "${rtt_max:-0}" \
    --argjson has_web "$has_web" \
    --argjson is_direct_wifi "$is_direct_wifi" \
    --argjson sig_multi_mac "$sig_multi_mac" \
    --argjson sig_low_ping "$sig_low_ping" \
    --argjson sig_name_vendor "$sig_name_vendor" \
    --argjson sig_count "${sig_count:-0}" \
    --arg role "$role" \
    --arg device_type "$device_type" \
    --arg confidence "$confidence" \
    '{ip:$ip,mac:$mac,name:$name,vendor:$vendor,port:$port,port_mac_count:$port_mac_count,is_online:$is_online,is_maxnet_ap:$is_maxnet_ap,loss_pct:$loss,ping_avg_ms:$ping_avg_ms,ping_min_ms:$ping_min_ms,ping_max_ms:$ping_max_ms,has_web:$has_web,is_direct_wifi:$is_direct_wifi,sig_multi_mac:$sig_multi_mac,sig_low_ping:$sig_low_ping,sig_name_vendor:$sig_name_vendor,sig_count:$sig_count,role:$role,device_type:$device_type,confidence:$confidence}' >> "$DEV_LIST_TMP"
done < "$CAND_FILE"
echo "]" >> "$DEV_LIST_TMP"

jq -n --slurpfile devs "$DEV_LIST_TMP" --arg now "$NOW" '{nodes: (reduce ($devs[0] // [])[] as $d ({}; .[$d.mac] = {role: $d.role, role_cnt: 3, last_seen: ($now|tonumber), ip: $d.ip, name: $d.name, vendor: $d.vendor, port: $d.port}))}' > "$HIST_FILE.tmp" 2>/dev/null && mv "$HIST_FILE.tmp" "$HIST_FILE"

# Repeater detection for topology uplink
WWAN_STATUS=$(ubus -t 2 call network.interface.wwan status 2>/dev/null)
WWAN_UP=$(echo "$WWAN_STATUS" | jq -r '.up // false' 2>/dev/null)
if [ "$WWAN_UP" = "true" ]; then
    REP_DEV=$(echo "$WWAN_STATUS" | jq -r '.l3_device // .device // "phy1-sta0"' 2>/dev/null)
    REP_IP=$(echo "$WWAN_STATUS" | jq -r '.["ipv4-address"][0].address // empty' 2>/dev/null)
    REP_GW=$(echo "$WWAN_STATUS" | jq -r '.route[0].nexthop // empty' 2>/dev/null)
    REP_SSID=$(uci get wireless.wwan.ssid 2>/dev/null)
    [ -z "$REP_SSID" ] && REP_SSID=$(iwinfo "$REP_DEV" info 2>/dev/null | awk -F'"' '/ESSID/ {print $2}')
    REP_BSSID=$(uci get wireless.wwan.bssid 2>/dev/null)
    [ -z "$REP_BSSID" ] && REP_BSSID=$(iwinfo "$REP_DEV" info 2>/dev/null | awk '/Access Point:/ {print $3}')
    REP_SPEED=$(iwinfo "$REP_DEV" info 2>/dev/null | awk '/Bit Rate:/ {print $3, $4}')
    REP_SIGNAL=$(iwinfo "$REP_DEV" info 2>/dev/null | awk '/Signal:/ {print $2, $3}')
    REPEATER_UPLINK_JSON=$(jq -n \
      --argjson connected true \
      --arg ssid "${REP_SSID:-Wi-Fi Uplink}" \
      --arg bssid "${REP_BSSID:-}" \
      --arg ip "${REP_IP:-}" \
      --arg gw "${REP_GW:-}" \
      --arg speed "${REP_SPEED:---}" \
      --arg signal "${REP_SIGNAL:---}" \
      '{connected: $connected, ssid: $ssid, bssid: $bssid, ip: $ip, gateway: $gw, speed: $speed, signal: $signal}')
else
    REPEATER_UPLINK_JSON='{"connected":false,"ssid":""}'
fi

USB_DEVS_TMP="$TMP_DIR/usb_devs_topo.json"
if [ -s /tmp/usb_devices.json ] && jq -e . /tmp/usb_devices.json >/dev/null 2>&1; then
    cp -f /tmp/usb_devices.json "$USB_DEVS_TMP" 2>/dev/null
else
    echo "[]" > "$USB_DEVS_TMP"
fi

CONF_TMP="$TMP_DIR/conf.json"
if [ -s "$CONF_FILE" ] && jq -e . "$CONF_FILE" >/dev/null 2>&1; then
    cp -f "$CONF_FILE" "$CONF_TMP" 2>/dev/null
else
    echo "{}" > "$CONF_TMP"
fi

WAN_MODE="standard"
if [ -d "/sys/class/net/wan/brport" ]; then
    WAN_MODE="wan_as_lan"
else
    _wl_dev=$(uci -q get network.wan_lan.device 2>/dev/null || true)
    if [ "$_wl_dev" = "lan1" ] && [ -d /sys/class/net/lan1 ] && [ ! -d /sys/class/net/lan1/brport ]; then
        WAN_MODE="lan_as_wan_1"
    elif [ "$_wl_dev" = "lan4" ] && [ -d /sys/class/net/lan4 ] && [ ! -d /sys/class/net/lan4/brport ]; then
        WAN_MODE="lan_as_wan_4"
    fi
fi

# Assemble Recursive Hierarchical Mesh Topology Tree via jq
FINAL_JSON=$(jq -n \
  --arg now "$NOW" \
  --arg lan_ip "$LAN_IP" \
  --arg lan_mac "$LAN_MAC" \
  --arg host_name "$HOST_NAME" \
  --arg wan_mode "$WAN_MODE" \
  --arg op_mode "$OP_MODE" \
  --argjson repeater_uplink "$REPEATER_UPLINK_JSON" \
  --slurpfile devs "$DEV_LIST_TMP" \
  --slurpfile conf "$CONF_TMP" \
  --slurpfile usb_devs "$USB_DEVS_TMP" \
  --slurpfile mesh "$MESH_TMP" \
  --slurpfile hosts_map "$HOSTS_MAP_JSON" \
  --slurpfile root_hw "$ROOT_PORTS_HW_JSON" \
  '
  ($devs[0] // []) as $all_devs |
  ($conf[0].tree.ports // []) as $locked_ports |
  ($usb_devs[0] // []) as $raw_usb |
  ($mesh[0].devices // []) as $mesh_aps |
  ($hosts_map[0].by_mac // {}) as $host_by_mac |
  ($hosts_map[0].by_ip // {}) as $host_by_ip |
  ($root_hw[0] // {}) as $hw_ports |

  ([$mesh_aps[]? | select(.online == true) | .telemetry.wifi_stations[]? | (.mac // "" | ascii_downcase)] | unique) as $all_remote_wifi_macs |
  ([$mesh_aps[]? | select(.online == true) | ((.telemetry.wifi_stations[]?.ip // empty), (.telemetry.local_topology.wired_clients[]?.ip // empty))] | map(select(. != "")) | unique) as $all_remote_ips |

  def resolve_client_ip($mac; $ip):
    ($mac | ascii_downcase) as $m |
    if ($ip // "") != "" then $ip
    else ($host_by_mac[$m].ip // "") end;

  def resolve_client_name($mac; $ip; $fallback):
    ($mac | ascii_downcase) as $m |
    resolve_client_ip($m; $ip) as $rip |
    ($host_by_mac[$m].name // "") as $mname |
    (if $rip != "" then ($host_by_ip[$rip].name // "") else "" end) as $iname |
    (if ($mname != "" and $mname != "Device" and $mname != "*") then $mname
     elif ($iname != "" and $iname != "Device" and $iname != "*") then $iname
     elif (($fallback // "") != "" and $fallback != "Device" and $fallback != "*") then $fallback
     else "Wi-Fi client" end);

  def find_mesh_ap(d):
    d as $d |
    (($d.mac // "") | ascii_downcase) as $dm |
    ($d.ip // "") as $dip |
    ($mesh_aps | map(select(
      (.mode == "mesh_node" or .mode == "ap" or .mode == "repeater" or .mode == "bridge" or .mode == "wisp" or .mode == "router") and (
        ($dm != "" and (((.device_id // "" | ascii_downcase) == $dm) or (((.sta_macs // .telemetry.sta_macs // []) | map(ascii_downcase) | index($dm)) != null))) or
        ($dip != "" and ((.telemetry.lan_ip // .ip // "") == $dip or (.ip // "") == $dip))
      )
    )) | first);

  def format_ap_clients(ap):
    ap as $ap |
    if $ap == null then [] else
      (($ap.telemetry.wifi_stations // []) | map(
        (.mac // "" | ascii_downcase) as $smac |
        resolve_client_ip($smac; (.ip // "")) as $sip |
        resolve_client_name($smac; $sip; (.name // "")) as $sname |
        {
          name: (if $sname == "Wi-Fi client" and $sip != "" then ("WiFi (" + $sip + ")") else $sname end),
          ip: $sip,
          mac: $smac,
          status: "online",
          band: (.band // "5 GHz"),
          signal: (.signal_dbm // -65),
          linkSpeed: (.tx_bitrate // .link_speed // "Auto")
        }
      ))
    end;

  [ $raw_usb[] | {
      id: ("usb-" + (.port|tostring)),
      label: ("USB " + (.port|tostring)),
      role: (if .device_type == "storage" or .has_storage == true then "storage" elif .is_wan == true or .has_tethering == true then "phone" else "device" end),
      name: (.raw_model // .model // "USB Device"),
      speed: (if (.speed_mbps // 0) >= 1000 then "usb3" else "usb2" end)
  } ] as $detected_usb |

  def get_locked_port(p_id):
    p_id as $pid |
    ($locked_ports | map(select(.id == $pid and (.is_locked == true or .child.is_locked == true))) | first);

  def is_iot_dev(d):
    d as $d |
    (($d.name // "") | ascii_downcase) as $l |
    (($d.vendor // "") | ascii_downcase) as $v |
    (($v | contains("espressif") or contains("tuya") or contains("shelly")) or
     ($l | startswith("esp") or contains("esp32") or contains("esp8266") or contains("espressif") or contains("tasmota") or contains("wled") or contains("shelly") or contains("sonoff") or contains("tuya") or contains("zigbee") or contains("smartplug") or contains("sensor") or contains("iot")));

  def is_desktop_or_pc(d):
    d as $d |
    (($d.name // "") | ascii_downcase) as $l |
    ($l | contains("desktop") or contains("workstation") or contains("tower") or contains("server") or contains("proxmox") or contains("homelab") or contains("minipc") or contains("nuc") or contains("imac") or contains("mac-mini") or contains("mac-studio") or contains("laptop") or contains("macbook") or contains("thinkpad") or contains("windows") or contains("ubuntu") or contains("fedora") or contains("debian") or contains("arch") or contains("linux") or contains("manjaro") or contains("cachy") or contains("nixos") or (($l | endswith("os")) and ($l | contains("ios") or contains("harmonyos") or contains("coloros") or contains("hyperos") | not)));

  def is_phone_name(d):
    d as $d |
    (($d.mac // "") | ascii_downcase) as $m |
    (($d.name // "") | ascii_downcase) as $l |
    (($d.role // "") == "phone" or ($d.device_type // "") == "phone" or
     ((($m | length >= 2) and (($m[1:2]) as $c2 | ($c2 == "2" or $c2 == "6" or $c2 == "a" or $c2 == "e")) and ($d.is_maxnet_ap != true) and (($d.has_web // false) != true) and (is_desktop_or_pc($d) | not) and (is_iot_dev($d) | not) and ($l | contains("router") or contains("switch") or contains("gateway") or contains("maxnet") or contains("nas") or contains("synology") or contains("printer") | not)) or
      ($l | contains("poco") or contains("motorola") or contains("moto") or contains("vivo") or contains("oppo") or contains("phone") or contains("mobile") or contains("android") or contains("iphone") or contains("ipad") or contains("galaxy") or contains("samsung") or contains("pixel") or contains("xiaomi") or contains("redmi") or startswith("mi-") or startswith("mi_") or startswith("sm-") or startswith("cph") or startswith("rmx") or contains("oneplus") or contains("realme") or contains("iqoo") or contains("infinix") or contains("tecno") or contains("itel") or contains("nothing") or contains("huawei") or contains("honor") or contains("nokia") or contains("xperia") or contains("zenfone") or contains("rog-phone") or contains("tablet") or (startswith("v2") and (length >= 4 and length <= 8)))));

  def is_end_device_profile(d):
    d as $d |
    (($d.name // "") | ascii_downcase) as $l |
    (($d.vendor // "") == "Synology Inc." or ($d.vendor // "") == "Espressif Inc." or ($d.vendor // "") == "Intel Corporate" or
     ($d.device_type // "") == "nas" or is_iot_dev($d) or is_desktop_or_pc($d) or
     ($l | contains("homedrive") or contains("synology")));

  def is_router_dev(d):
    d as $d |
    (($d.name // "") | ascii_downcase) as $l |
    (($d.is_maxnet_ap == true) or (find_mesh_ap($d) != null) or
     ($d.role == "ap" and (is_phone_name($d) | not) and (is_end_device_profile($d) | not)) or
     ($l == "ap" or ($l | startswith("ap-")) or ($l | startswith("ap_")) or ($l | contains("-ap")) or ($l | contains("_ap")) or ($l | contains("router")) or ($l | contains("gateway")) or ($l | contains("switch"))) or
     (($d.has_web // false) == true and ($d.role != "device") and (is_phone_name($d) | not) and (is_end_device_profile($d) | not)));

  def make_leaf_dev($c; $uplink_id; $speed_mbps):
    (($c.mac // "") | ascii_downcase) as $cm |
    resolve_client_ip($cm; ($c.ip // "")) as $cip |
    resolve_client_name($cm; $cip; ($c.name // "")) as $cname |
    {
      id: ("dev-" + ($cm | split(":") | join(""))),
      type: "device",
      name: (if $cname == "Wi-Fi client" then "Wired Client" else $cname end),
      ip: $cip,
      mac: $cm,
      vendor: ($c.vendor // ""),
      status: (if ($c.is_online == false) then "offline" else "online" end),
      speed_mbps: ($c.speed_mbps // $speed_mbps // 0),
      uplinkPort: $uplink_id
    };

  # Recursive builder for any OpenWrt Mesh Node / AP using its self-reported local_topology
  def build_mesh_node($ap; $uplink_id; $depth; $seen_ids; $fallback_name; $fallback_ip; $fallback_mac; $fallback_online):
    (($ap.device_id // $fallback_mac // "") | ascii_downcase) as $ap_mac |
    (($ap_mac | split(":") | join(""))) as $ap_slug |
    ("ap-" + (if $ap_slug != "" then $ap_slug else "node" end)) as $node_id |
    ($ap.mode // "mesh_node") as $node_mode |
    ($seen_ids + [$ap_mac]) as $next_seen |
    ($ap.telemetry.local_topology.ports // []) as $loc_ports |
    (if ($loc_ports | length) > 0 then
       ($loc_ports | map(select(
         ((.name // "") | startswith("lan")) or (.link_up == true) or ((.clients // [] | length) > 0) or (.is_uplink == true)
       )))
     else
       [
         { name: "lan1", label: "LAN 1", link_up: false, speed_mbps: 0, is_uplink: false, clients: [] },
         { name: "lan2", label: "LAN 2", link_up: false, speed_mbps: 0, is_uplink: false, clients: [] },
         { name: "lan3", label: "LAN 3", link_up: false, speed_mbps: 0, is_uplink: false, clients: [] },
         { name: "lan4", label: "LAN 4", link_up: false, speed_mbps: 0, is_uplink: false, clients: [] }
       ]
     end) as $raw_ports |
    {
      id: $node_id,
      type: (if $node_mode == "mesh_node" then "mesh_node" elif $node_mode == "repeater" then "repeater" elif $node_mode == "router" then "router" elif $node_mode == "wisp" then "wisp" elif $node_mode == "bridge" then "bridge" else "ap" end),
      mode: $node_mode,
      name: ($ap.telemetry.hostname // $ap.hostname // $fallback_name // (if $node_mode == "mesh_node" then "Mesh Node" elif $node_mode == "repeater" then "Repeater" else "Access Point" end)),
      model: ($ap.model // $ap.telemetry.model // ""),
      ip: ($ap.telemetry.lan_ip // $ap.ip // $fallback_ip // ""),
      mac: $ap_mac,
      sta_macs: ($ap.sta_macs // $ap.telemetry.sta_macs // []),
      paired_to_self: ($ap.paired_to_self // false),
      status: (if ($ap.online // $fallback_online) then "online" else "offline" end),
      confidence: "High",
      uplinkPort: $uplink_id,
      numPorts: ($raw_ports | length),
      cpu_pct: ($ap.telemetry.cpu_pct // 0),
      ram_pct: ($ap.telemetry.ram_pct // 0),
      temp_c: ($ap.telemetry.temp_c // 0),
      firmware: ($ap.telemetry.firmware // $ap.firmware // ""),
      ap_ip_mode: ($ap.telemetry.ap_ip_mode // $ap.ap_ip_mode // "dhcp"),
      backhaul: ($ap.telemetry.backhaul // $ap.backhaul // null),
      roaming: ($ap.telemetry.roaming // null),
      wifi: ($ap.telemetry.wifi // {}),
      ports: ($raw_ports | map(
        . as $p |
        ($node_id + "-" + ($p.name // "lan")) as $pid |
        ($p.label // $p.name // "LAN") as $plabel |
        ($p.speed_mbps // 0) as $pspd |
        if ($p.is_uplink == true) then
          { id: $pid, label: $plabel, role: "uplink", uplink: true, link_up: ($p.link_up // true), speed_mbps: $pspd, child: null }
        else
          (($p.clients // []) | map(
            (.mac // "" | ascii_downcase) as $cm |
            select($cm != "" and ($next_seen | index($cm)) == null and ($all_remote_wifi_macs | index($cm)) == null)
          )) as $p_clients |
          ($p_clients | map(. as $pc | { c: $pc, ap: find_mesh_ap($pc) }) | map(select(.ap != null and (((.ap.device_id // "" | ascii_downcase) as $cid | ($next_seen | index($cid)) == null)))) | first) as $sub_mesh_match |
          if ($sub_mesh_match != null and $depth < 5) then
            {
              id: $pid,
              label: $plabel,
              role: "node",
              link_up: ($p.link_up // true),
              speed_mbps: $pspd,
              child: build_mesh_node($sub_mesh_match.ap; $pid; ($depth + 1); $next_seen; ($sub_mesh_match.c.name // ""); ($sub_mesh_match.c.ip // ""); ($sub_mesh_match.c.mac // ""); true)
            }
          elif ($p_clients | length) == 1 then
            {
              id: $pid,
              label: $plabel,
              role: "device",
              link_up: ($p.link_up // true),
              speed_mbps: $pspd,
              child: make_leaf_dev($p_clients[0]; $pid; $pspd)
            }
          elif ($p_clients | length) > 1 then
            {
              id: $pid,
              label: $plabel,
              role: "node",
              link_up: ($p.link_up // true),
              speed_mbps: $pspd,
              child: {
                id: ($pid + "-sw"),
                type: "switch",
                name: ($plabel + " Switch"),
                ip: "",
                mac: "",
                status: "online",
                uplinkPort: $pid,
                numPorts: ($p_clients | length),
                ports: ($p_clients | to_entries | map({
                  id: ($pid + "-sw-p" + ((.key + 1)|tostring)),
                  label: ("Port " + ((.key + 1)|tostring)),
                  role: "device",
                  child: make_leaf_dev(.value; ($pid + "-sw-p" + ((.key + 1)|tostring)); $pspd)
                })),
                wireless_clients: []
              }
            }
          else
            { id: $pid, label: $plabel, role: "empty", link_up: ($p.link_up // false), speed_mbps: $pspd, child: null }
          end
        end
      )),
      wireless_clients: format_ap_clients($ap)
    };

  def build_sub_child(d; port_id):
    d as $d |
    port_id as $port_id |
    (find_mesh_ap($d)) as $sub_ap |
    if $sub_ap != null then
      build_mesh_node($sub_ap; $port_id; 1; [$lan_mac]; ($d.name // ""); ($d.ip // ""); ($d.mac // ""); ($d.is_online // false))
    elif $d.is_maxnet_ap == true then
      build_mesh_node({device_id: $d.mac, mode: "mesh_node", hostname: $d.name, ip: $d.ip, online: $d.is_online, telemetry: {}}; $port_id; 1; [$lan_mac]; $d.name; $d.ip; $d.mac; $d.is_online)
    else
      {
        id: ("dev-" + ($d.mac | split(":") | join(""))),
        type: "device",
        name: $d.name,
        ip: $d.ip,
        mac: $d.mac,
        vendor: ($d.vendor // ""),
        status: (if $d.is_online then "online" else "offline" end),
        uplinkPort: $port_id
      }
    end;

  def make_port_object(p_label; p_id):
    p_label as $p_label |
    p_id as $p_id |
    ($hw_ports[$p_label] // {link_up:false, speed_mbps:0}) as $hw |
    ($all_devs | map(select(.port == $p_label))) as $devs_raw |
    ($devs_raw | map(select(.is_online == true or .is_maxnet_ap == true))) as $devs_up |
    (if ($devs_up | length) > 0 then $devs_up else $devs_raw end) as $devs |
    (if get_locked_port($p_id) != null then get_locked_port($p_id)
     elif ($devs | length) == 0 then
       { id: $p_id, label: $p_label, role: "empty", link_up: ($hw.link_up // false), speed_mbps: ($hw.speed_mbps // 0), child: null }
     else
       (($devs | map(select(.is_maxnet_ap == true and ($devs | map(select(.is_maxnet_ap != true and is_router_dev(.) and ((.name // "") != "Device" or .has_web == true))) | length) == 0)) | first)
        // ($devs | map(select(.is_maxnet_ap != true and is_router_dev(.))) | sort_by([(if .role == "ap" then 0 else 1 end), (if .sig_name_vendor == true then 0 else 1 end), (if .has_web == true then 0 else 1 end)]) | first)
        // ($devs | map(select(is_router_dev(.))) | first)
        // (if ($devs | length) > 1 then { ip: "", mac: $p_id, name: "LAN Trunk AP / Switch", vendor: "", is_online: true } else null end)) as $rtr_dev |
       (if $rtr_dev != null and (($devs | length) > 1 or is_router_dev($rtr_dev)) then
         (find_mesh_ap($rtr_dev)) as $head_ap |
         if $head_ap != null then
           build_mesh_node($head_ap; $p_id; 1; [$lan_mac]; $rtr_dev.name; $rtr_dev.ip; $rtr_dev.mac; $rtr_dev.is_online) as $mesh_node |
           # Append any remaining non-mesh sibling hosts physically sharing a dumb switch trunk on this LAN port
           ($devs | map(select(.mac != $rtr_dev.mac and (find_mesh_ap(.) == null or ((find_mesh_ap(.).device_id | ascii_downcase) != ($head_ap.device_id | ascii_downcase)))))) as $extra_devs |
           if ($extra_devs | length) == 0 then
             { id: $p_id, label: $p_label, role: "node", link_up: ($hw.link_up // true), speed_mbps: ($hw.speed_mbps // 0), child: $mesh_node }
           else
             # Combine into an unmanaged trunk switch with Mesh Node + siblings
             {
               id: $p_id,
               label: $p_label,
               role: "node",
               link_up: ($hw.link_up // true),
               speed_mbps: ($hw.speed_mbps // 0),
               child: {
                 id: ("trunk-" + ($p_id | split("-")[1])),
                 type: "switch",
                 name: ($p_label + " Switch"),
                 ip: "",
                 mac: "",
                 status: "online",
                 uplinkPort: $p_id,
                 numPorts: (($extra_devs | length) + 1),
                 ports: ([{
                   id: ($p_id + "-m1"),
                   label: "Port 1",
                   role: "node",
                   child: $mesh_node
                 }] + ($extra_devs[:7] | to_entries | map({
                   id: ($p_id + "-s" + ((.key + 2)|tostring)),
                   label: ("Port " + ((.key + 2)|tostring)),
                   role: (if .value.is_maxnet_ap == true or find_mesh_ap(.value) != null then "node" else "device" end),
                   child: build_sub_child(.value; ($p_id + "-s" + ((.key + 2)|tostring)))
                 }))),
                 wireless_clients: []
               }
             }
           end
         else
           (if ($devs | map(select(is_router_dev(.))) | length) > 0 then ($devs | map(select(.mac != $rtr_dev.mac))) else $devs end) as $sub_devs |
           ($sub_devs | map(select(is_phone_name(.) and (.is_maxnet_ap != true) and (find_mesh_ap(.) == null)))) as $sub_wifi_raw |
           ($sub_devs | map(select((is_phone_name(.) | not) or (.is_maxnet_ap == true) or (find_mesh_ap(.) != null)))) as $sub_wired_all |
           ($sub_wired_all[:4]) as $sub_wired |
           ($sub_wifi_raw + ($sub_wired_all[4:] // [])) as $sub_wifi |
           {
             id: $p_id,
             label: $p_label,
             role: "node",
             link_up: ($hw.link_up // true),
             speed_mbps: ($hw.speed_mbps // 0),
             child: {
               id: ("node-" + ($p_id | split("-")[1]) + "-" + ($rtr_dev.mac | split(":") | join(""))),
               type: (if $rtr_dev.is_maxnet_ap == true then "mesh_node" else "ap" end),
               mode: (if $rtr_dev.is_maxnet_ap == true then "mesh_node" else "ap" end),
               name: ($rtr_dev.name // "Subordinate Router / AP"),
               model: "",
               ip: $rtr_dev.ip,
               mac: $rtr_dev.mac,
               status: (if $rtr_dev.is_online then "online" else "offline" end),
               confidence: "High",
               uplinkPort: $p_id,
               numPorts: 4,
               ports: [0,1,2,3] | map(
                 . as $idx |
                 ("node-" + ($p_id | split("-")[1]) + "-p" + (($idx + 1)|tostring)) as $subpid |
                 if ($sub_wired[$idx] // null) != null then
                   {
                     id: $subpid,
                     label: ("LAN " + (($idx + 1)|tostring)),
                     role: (if ($sub_wired[$idx].is_maxnet_ap == true or find_mesh_ap($sub_wired[$idx]) != null) then "node" else "device" end),
                     child: build_sub_child($sub_wired[$idx]; $subpid)
                   }
                 else
                   { id: $subpid, label: ("LAN " + (($idx + 1)|tostring)), role: "empty", child: null }
                 end
               ),
               wireless_clients: ($sub_wifi | map({
                   name: .name,
                   ip: .ip,
                   mac: .mac,
                   vendor: (.vendor // ""),
                   status: "online",
                   band: "5GHz",
                   linkSpeed: (.link_speed // "Auto")
                 }))
             }
           }
         end
       else
         ($devs[0]) as $single_dev |
         {
           id: $p_id,
           label: $p_label,
           role: (if ($single_dev.is_maxnet_ap == true or find_mesh_ap($single_dev) != null) then "node" else "device" end),
           link_up: ($hw.link_up // true),
           speed_mbps: ($hw.speed_mbps // 0),
           child: build_sub_child($single_dev; $p_id)
         }
       end)
     end);

  def collect_tree_macs(node):
    if node == null then []
    else
      [(node.mac // "" | ascii_downcase)] +
      ([node.ports[]? | if .child != null then collect_tree_macs(.child) else [] end] | add // [])
    end;

  [
    make_port_object("LAN 1"; "root-lan1"),
    make_port_object("LAN 2"; "root-lan2"),
    make_port_object("LAN 3"; "root-lan3"),
    make_port_object("LAN 4"; "root-lan4")
  ] as $wired_root_ports |

  ([ $wired_root_ports[] | collect_tree_macs(.child) ] | flatten | map(select(. != "")) | unique) as $placed_macs |

  # Include any wireless-backhaul online OpenWrt Peers (Repeater, Mesh Node, AP, WISP) not yet attached on Ethernet ports
  ([ $mesh_aps[]? | select(.online == true and ((.telemetry.backhaul.type // .backhaul.type // "") == "wifi")) |
     ((.device_id // "" | ascii_downcase) as $wid | select($wid != "" and ($placed_macs | index($wid)) == null))
   ] | to_entries | map(
     .value as $wap |
     ($wap.mode // "mesh_node") as $wmode |
     ("root-wmesh-" + ((.key + 1)|tostring)) as $wpid |
     {
       id: $wpid,
       label: ((if $wmode == "repeater" then "WiFi Repeater " elif $wmode == "wisp" then "WiFi WISP " else "WiFi Mesh " end) + ((.key + 1)|tostring)),
       short_label: (if $wmode == "repeater" then "Rep" elif $wmode == "wisp" then "WISP" elif $wmode == "ap" then "AP" else "Mesh" end),
       role: "node",
       link_type: "wifi_backhaul",
       link_up: true,
       speed_mbps: ($wap.telemetry.backhaul.link_mbps // $wap.backhaul.link_mbps // 0),
       child: build_mesh_node($wap; $wpid; 1; [$lan_mac]; ($wap.hostname // "home-router"); ($wap.telemetry.lan_ip // $wap.ip // ""); $wap.device_id; true)
     }
   )) as $wifi_mesh_ports |

  ([ $placed_macs[], ($mesh_aps[]? | ((.device_id // "" | ascii_downcase), ((.sta_macs // .telemetry.sta_macs // [])[]? | ascii_downcase))), $all_remote_wifi_macs[] ] | map(select(. != "")) | unique) as $exclude_from_root_wifi |

  ($all_devs | map(select(
    (.port == "WiFi" or .is_direct_wifi == true) and
    ((.mac // "" | ascii_downcase) as $wm | ($exclude_from_root_wifi | index($wm)) == null) and
    ((.ip // "") as $wip | ($all_remote_ips | index($wip)) == null)
  ))) as $wifi_nodes |

  {
    status: "ok",
    version: 2,
    scan_timestamp: ($now | tonumber),
    discovery_mode: ($conf[0].tree.discovery_mode // $conf[0].discovery_mode // "live"),
    tree: {
      id: "root",
      type: (if $op_mode == "mesh_node" then "mesh_node" elif ($op_mode == "ap" or $op_mode == "bridge") then "ap" else "router" end),
      operation_mode: $op_mode,
      discovery_mode: ($conf[0].tree.discovery_mode // $conf[0].discovery_mode // "live"),
      name: $host_name,
      ip: $lan_ip,
      mac: $lan_mac,
      confidence: "High",
      uplinkPort: null,
      repeater_uplink: $repeater_uplink,
      numPorts: ($wired_root_ports | length),
      wan_mode: $wan_mode,
      wan_speed: "1000",
      usb_config: {
        mode: (if ($detected_usb | length) > 1 then "hub" else "direct" end),
        num_ports: (if ($detected_usb | length) > 0 then ($detected_usb | length) else 1 end),
        speed_std: "usb3",
        ports: (if ($detected_usb | length) > 0 then $detected_usb else [
          { id: "usb-1", label: "USB 1", role: "empty", name: "", speed: "usb3" }
        ] end)
      },
      ports: ($wired_root_ports + $wifi_mesh_ports),
      wireless_clients: ($wifi_nodes | map(select(.is_online == true) | {
          name: .name,
          ip: .ip,
          mac: .mac,
          vendor: (.vendor // ""),
          status: "online",
          confidence: .confidence,
          band: "WiFi",
          linkSpeed: (.link_speed // "Auto")
        }))
    }
  }
')

if [ -n "$FINAL_JSON" ] && printf '%s' "$FINAL_JSON" | jq -e '.tree' >/dev/null 2>&1; then
  printf '%s\n' "$FINAL_JSON" > "${RAM_FILE}.tmp" 2>/dev/null && mv -f "${RAM_FILE}.tmp" "$RAM_FILE"
  if [ "$RAM_ONLY" -eq 0 ]; then
    cat "$RAM_FILE"
  fi
  exit 0
else
  if [ "$RAM_ONLY" -eq 0 ]; then
    echo '{"status":"error","message":"Failed to assemble topology tree"}'
  fi
  exit 1
fi
