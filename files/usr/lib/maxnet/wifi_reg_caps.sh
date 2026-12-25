#!/bin/sh
# OpenWrt Modular 5 GHz Regulatory & Driver Capability Engine
# Evaluates real hardware (iw phy / iwinfo / board.json), installed kernel
# regulatory.db (via regdb_inspect.uc), self-managed firmware regdomains
# (ath11k), DFS/CAC state (ubus hostapd), and bounded anti-loop fallback.

: "${OpenWrt_REGDB_PATH:=/lib/firmware/regulatory.db}"
: "${OpenWrt_REGDB_INSPECT:=/usr/lib/maxnet/regdb_inspect.uc}"
: "${OpenWrt_BOARD_JSON:=/etc/board.json}"
: "${OpenWrt_SYSFS_IEEE:=/sys/class/ieee80211}"
: "${OpenWrt_BOARD_NAME_FILE:=/tmp/sysinfo/board_name}"
: "${OpenWrt_DIAG_FILE:=/tmp/maxnet_wifi5_diag.json}"
: "${OpenWrt_FALLBACK_STATE_FILE:=/tmp/maxnet_wifi5_fallback_state.json}"
: "${OpenWrt_FALLBACK_LOCK_FILE:=/tmp/maxnet_he160_fallback.last}"
: "${OpenWrt_VERIFY_PID_FILE:=/var/run/maxnet_wifi_verify.pid}"

maxnet_iw() {
	if [ -n "${OpenWrt_IW_BIN:-}" ]; then
		"$OpenWrt_IW_BIN" "$@"
	else
		iw "$@"
	fi
}

maxnet_iwinfo() {
	if [ -n "${OpenWrt_IWINFO_BIN:-}" ]; then
		"$OpenWrt_IWINFO_BIN" "$@"
	elif command -v iwinfo >/dev/null 2>&1; then
		iwinfo "$@"
	fi
}

maxnet_ubus() {
	if [ -n "${OpenWrt_UBUS_BIN:-}" ]; then
		"$OpenWrt_UBUS_BIN" "$@"
	elif command -v ubus >/dev/null 2>&1; then
		ubus "$@"
	fi
}

maxnet_uci() {
	if [ -n "${OpenWrt_UCI_BIN:-}" ]; then
		"$OpenWrt_UCI_BIN" "$@"
	else
		uci "$@"
	fi
}

maxnet_ucode() {
	if [ -n "${OpenWrt_UCODE_BIN:-}" ]; then
		"$OpenWrt_UCODE_BIN" "$@"
	else
		ucode "$@"
	fi
}

maxnet_wifi_reload() {
	if [ -n "${OpenWrt_WIFI_BIN:-}" ]; then
		"$OpenWrt_WIFI_BIN" reload
	else
		/sbin/wifi reload
	fi
}

sanitize_int() {
	case "${1:-}" in
		''|*[!0-9]*) printf '%s' "${2:-0}" ;;
		*) printf '%s' "$1" ;;
	esac
}

sanitize_base_htmode() {
	local ht="$1" fallback="${2:-HE80}"
	case "$ht" in
		HE80|HE40|HE20|VHT80|VHT40|VHT20|HT40|HT20) printf '%s' "$ht" ;;
		HE160) printf 'HE80' ;;
		VHT160) printf 'VHT80' ;;
		*) printf '%s' "$fallback" ;;
	esac
}

htmode_to_width_mhz() {
	case "$1" in
		*160*) printf '160' ;;
		*80*) printf '80' ;;
		*40*) printf '40' ;;
		*20*) printf '20' ;;
		*) printf '0' ;;
	esac
}

# True (0) when 160 MHz on target channel/country requires DFS radar detection according to caps JSON.
caps_160_block_needs_dfs() {
	local caps_json="$1" ch="${2:-auto}" block_id="" val=""
	[ -n "$caps_json" ] || return 0
	case "$ch" in
		36|40|44|48|52|56|60|64) block_id="36-64" ;;
		100|104|108|112|116|120|124|128) block_id="100-128" ;;
		149|153|157|161|165|169|173|177) block_id="149-177" ;;
	esac
	if [ -n "$block_id" ]; then
		val=$(printf '%s' "$caps_json" | jq -r --arg id "$block_id" '(.blocks_160 // [] | map(select(.id == $id)) | .[0].dfs_required) | if . == false then "false" elif . == true then "true" else "" end' 2>/dev/null || true)
		if [ -n "$val" ]; then
			[ "$val" = "true" ]
			return $?
		fi
	fi
	val=$(printf '%s' "$caps_json" | jq -r 'if .dfs_required_for_160 == false then "false" else "true" end' 2>/dev/null || echo "true")
	[ "$val" = "true" ]
}

# True (0) when shared AP+STA radio without RADAR_BACKGROUND would enter 60s AP DFS CAC at 160 MHz,
# which halts co-located STA TX/ACKs and triggers upstream DISASSOC_LOW_ACK loops.
apsta_160_dfs_unsafe() {
	local caps_json="$1" ch="${2:-auto}" r5g="${R5G_DEV:-}" ap_sec="" dis="" rdis=""
	if [ -z "$r5g" ]; then
		resolve_5g_radio >/dev/null 2>&1 || true
		r5g="${R5G_DEV:-radio1}"
	fi
	[ "$(maxnet_uci -q get "wireless.${r5g}.disabled" 2>/dev/null || echo "0")" = "1" ] && return 1
	ap_sec=$(maxnet_uci -q show wireless 2>/dev/null | sed -n "s/^wireless\.\([^.=]*\)\.device='${r5g}'$/\1/p" | while read -r s; do
		[ "$(maxnet_uci -q get "wireless.${s}.mode" 2>/dev/null || echo ap)" != "sta" ] && { echo "$s"; break; }
	done)
	[ -n "$ap_sec" ] || ap_sec="default_${r5g}"
	[ "$(maxnet_uci -q get "wireless.${ap_sec}.disabled" 2>/dev/null || echo "0")" = "1" ] && return 1
	[ "$(printf '%s' "$caps_json" | jq -r '.bg_radar_supported // false' 2>/dev/null || echo "false")" = "true" ] && return 1
	caps_160_block_needs_dfs "$caps_json" "$ch"
}

resolve_5g_radio() {
	R2G_DEV="radio0"
	R5G_DEV="radio1"
	local rsec rb rpath wpath pname board_path
	for rsec in $(maxnet_uci -q show wireless 2>/dev/null | sed -n 's/^wireless\.\(radio[0-9]*\)=wifi-device$/\1/p'); do
		rb=$(maxnet_uci -q get "wireless.${rsec}.band" 2>/dev/null || true)
		[ "$rb" = "5g" ] && R5G_DEV="$rsec"
		[ "$rb" = "2g" ] && R2G_DEV="$rsec"
	done

	PHY_5G=""
	IF_5G=""
	STA_IF_5G=""
	rpath=$(maxnet_uci -q get "wireless.${R5G_DEV}.path" 2>/dev/null || true)
	if [ -r "$OpenWrt_BOARD_JSON" ]; then
		if [ -n "$rpath" ]; then
			PHY_5G=$(jq -r --arg p "$rpath" '.wlan // {} | to_entries[] | select(.value.path == $p) | .key' "$OpenWrt_BOARD_JSON" 2>/dev/null | head -n 1)
		fi
		[ -n "$PHY_5G" ] || PHY_5G=$(jq -r '.wlan // {} | to_entries[] | select(.value.info.bands["5G"] != null) | .key' "$OpenWrt_BOARD_JSON" 2>/dev/null | head -n 1)
	fi

	if [ -z "$PHY_5G" ] || { [ -z "${OpenWrt_IW_BIN:-}" ] && [ ! -d "${OpenWrt_SYSFS_IEEE}/${PHY_5G}" ]; }; then
		PHY_5G=""
		if [ -n "${OpenWrt_IW_BIN:-}" ]; then
			for pname in phy0 phy1 phy2; do
				if maxnet_iw phy "$pname" info 2>/dev/null | grep -qE "5180(\.0)? MHz|Band 2:"; then
					PHY_5G="$pname"
					break
				fi
			done
		else
			for wpath in "${OpenWrt_SYSFS_IEEE}"/phy*; do
				[ -d "$wpath" ] || continue
				pname=$(basename "$wpath")
				if maxnet_iw phy "$pname" info 2>/dev/null | grep -qE "5180(\.0)? MHz|Band 2:"; then
					PHY_5G="$pname"
					break
				fi
			done
		fi
	fi

	PHY_5G_IDX="${PHY_5G#phy}"
	if [ -n "$PHY_5G" ]; then
		IF_5G=$(maxnet_iw dev 2>/dev/null | awk -v target="$PHY_5G" '
			/^phy#/ { cur="phy" substr($0,5) }
			/^[ \t]*Interface / { name=$2 }
			/^[ \t]*type / {
				if (cur == target) {
					if ($2 == "AP") { ap=name }
					else if (first == "" && $2 != "managed") { first=name }
				}
			}
			END { if (ap != "") print ap; else if (first != "") print first; else print "" }
		')
		if [ -z "$IF_5G" ]; then
			IF_5G=$(maxnet_iw dev 2>/dev/null | awk -v target="$PHY_5G" '
				/^phy#/ { cur="phy" substr($0,5) }
				/^[ \t]*Interface / {
					if (cur == target && $2 !~ /-sta[0-9]*$/) {
						if (first == "") first=$2
						if ($2 ~ /ap/) ap=$2
					}
				}
				END { print (ap != "" ? ap : first) }
			')
		fi
		STA_IF_5G=$(maxnet_iw dev 2>/dev/null | awk -v target="$PHY_5G" '
			/^phy#/ { cur="phy" substr($0,5); name="" }
			/^[ \t]*Interface / { name=$2 }
			/^[ \t]*type managed/ { if (cur == target && sta == "") sta=name }
			END { print sta }
		')
	fi
}

get_wifi_driver_profile() {
	resolve_5g_radio
	WIFI_DRIVER=""
	WIFI_PLATFORM="generic"
	BOARD_NAME=""
	BG_RADAR_HW=0

	if [ -r "$OpenWrt_BOARD_NAME_FILE" ]; then
		BOARD_NAME=$(tr -d '\r\n' < "$OpenWrt_BOARD_NAME_FILE" 2>/dev/null || true)
	fi
	if [ -z "$BOARD_NAME" ] && [ -r "$OpenWrt_BOARD_JSON" ]; then
		BOARD_NAME=$(jq -r '.model.id // .model.name // ""' "$OpenWrt_BOARD_JSON" 2>/dev/null || true)
	fi

	if [ -n "$PHY_5G" ] && [ -L "${OpenWrt_SYSFS_IEEE}/${PHY_5G}/device/driver" ]; then
		WIFI_DRIVER=$(basename "$(readlink -f "${OpenWrt_SYSFS_IEEE}/${PHY_5G}/device/driver" 2>/dev/null)" 2>/dev/null || true)
	fi

	local compat=""
	[ -r /proc/device-tree/compatible ] && compat=$(tr '\0' ' ' < /proc/device-tree/compatible 2>/dev/null || true)
	case "${WIFI_DRIVER}:${BOARD_NAME}:${compat}" in
		*mt7915*|*mt7996*|*mt76*|*jidu6801*|*jidu6601*|*jidu6401*|*jidu6701*|*jidu6101*|*jidu6j01*|*mediatek*|*filogic*)
			WIFI_PLATFORM="mediatek"
			[ -z "$WIFI_DRIVER" ] && WIFI_DRIVER="mt7915e"
			;;
		*ath11k*|*ath12k*|*qcn9074*|*jidu6911*|*jidu6811*|*jidu6611*|*jidu6411*|*jidu6111*|*ipq9574*|*ipq95*|*qcom*)
			WIFI_PLATFORM="qualcomm"
			[ -z "$WIFI_DRIVER" ] && WIFI_DRIVER="ath11k"
			;;
	esac

	if [ -n "$PHY_5G" ] && maxnet_iw phy "$PHY_5G" info 2>/dev/null | grep -q 'RADAR_BACKGROUND'; then
		BG_RADAR_HW=1
	fi
}

query_regdb_country_lines() {
	local cc="$1"
	if [ -r "$OpenWrt_REGDB_INSPECT" ] && [ -r "$OpenWrt_REGDB_PATH" ]; then
		local out
		out=$(maxnet_ucode "$OpenWrt_REGDB_INSPECT" "$cc" "$OpenWrt_REGDB_PATH" 2>/dev/null || true)
		if [ -n "$out" ]; then
			printf '%s\n' "$out" | jq -r '
				"REGDB\t" + ((.found // false) | tostring) + "\t" + (.dfs_region // "UNSET") + "\t" + (.country // ""),
				((.rules // [])[] | "RDBRULE\t" + (.start_mhz|tostring) + "\t" + (.end_mhz|tostring) + "\t" + (.max_bw_mhz|tostring) + "\t" + ((if .dfs then 1 else 0 end)|tostring) + "\t" + ((if .no_ir then 1 else 0 end)|tostring) + "\t" + ((if .auto_bw then 1 else 0 end)|tostring) + "\t" + ((if .no_ofdm then 1 else 0 end)|tostring))
			' 2>/dev/null || true
			return 0
		fi
	fi
	printf 'REGDB\tfalse\tUNSET\t%s\n' "$cc"
}

probe_5g_reg_caps() {
	local target_cc target_ch
	target_cc=$(printf '%s' "${1:-}" | tr '[:lower:]' '[:upper:]' | tr -cd 'A-Z0-9')
	target_ch="${2:-}"

	get_wifi_driver_profile
	[ -z "$target_cc" ] && target_cc=$(maxnet_uci -q get "wireless.${R5G_DEV}.country" 2>/dev/null | tr '[:lower:]' '[:upper:]' | tr -cd 'A-Z0-9')
	[ -z "$target_cc" ] && target_cc="US"

	local phy_idx="${PHY_5G_IDX:-1}"
	local hw_list="" board_modes=""
	[ -n "$IF_5G" ] && hw_list=$(maxnet_iwinfo "$IF_5G" htmodelist 2>/dev/null || true)
	if [ -z "$hw_list" ] && [ -n "$PHY_5G" ] && [ -r "$OpenWrt_BOARD_JSON" ]; then
		board_modes=$(jq -r --arg phy "$PHY_5G" '.wlan[$phy].info.bands["5G"].modes // [] | join(" ")' "$OpenWrt_BOARD_JSON" 2>/dev/null || true)
		hw_list="$board_modes"
	fi

	{
		printf '===META===\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
			"$target_cc" "${target_ch:-}" "$phy_idx" "$WIFI_DRIVER" "$WIFI_PLATFORM" "$BOARD_NAME" "$BG_RADAR_HW"
		printf '===HW===\n%s\n' "$hw_list"
		printf '===PHY===\n'
		[ -n "$PHY_5G" ] && maxnet_iw phy "$PHY_5G" info 2>/dev/null || true
		printf '===REG===\n'
		maxnet_iw reg get 2>/dev/null || true
		printf '===REGDB===\n'
		query_regdb_country_lines "$target_cc"
	} | awk '
		function add_csv(s, v) { return (s == "" ? "" v : s "," v) }
		function json_esc(s) {
			gsub(/\\/, "\\\\", s)
			gsub(/"/, "\\\"", s)
			gsub(/\t/, " ", s)
			gsub(/\r/, "", s)
			gsub(/\n/, " ", s)
			return "\"" s "\""
		}
		function ch_in_arr(arr, c) { return (c in arr) }
		BEGIN {
			sec = ""
			target_cc = "US"
			target_ch = ""
			phy_idx = "1"
			drv = ""
			plat = "generic"
			board = ""
			bg_radar = 0
			hw160 = 0
			hw_he = 0
			hw_vht = 0
			hw_dfs160 = 0
			global_cc = ""
			global_dfs = "UNSET"
			phy_cc = ""
			phy_dfs = "UNSET"
			self_managed = 0
			reg_blk = ""
			rdb_found = 0
			rdb_dfs = "UNSET"
			n_sys_phy = 0
			n_sys_glb = 0
			n_rdb = 0
		}
		/^===META===/ {
			split($0, m, "\t")
			target_cc = (m[2] != "" ? m[2] : "US")
			target_ch = m[3]
			phy_idx = (m[4] != "" ? m[4] : "1")
			drv = m[5]
			plat = (m[6] != "" ? m[6] : "generic")
			board = m[7]
			bg_radar = (m[8] == "1" ? 1 : 0)
			next
		}
		/^===HW===/ { sec = "HW"; next }
		/^===PHY===/ { sec = "PHY"; next }
		/^===REG===/ { sec = "REG"; next }
		/^===REGDB===/ { sec = "REGDB"; next }

		sec == "HW" {
			if ($0 ~ /HE160|VHT160/) hw160 = 1
			if ($0 ~ /HE[0-9]/) hw_he = 1
			if ($0 ~ /VHT[0-9]/) hw_vht = 1
			next
		}

		sec == "PHY" {
			if ($0 ~ /Supported Channel Width:.*160 MHz/) hw160 = 1
			if ($0 ~ /HE RX MCS and NSS set 160 MHz|HE TX MCS and NSS set 160 MHz|20MHz in 160\/80\+80MHz|80MHz in 160\/80\+80MHz/) { hw_he = 1; hw160 = 1 }
			if ($0 ~ /VHT Capabilities/) hw_vht = 1
			if ($0 ~ /HE Iftypes: AP/) hw_he = 1
			if ($0 ~ /radar detect widths:.*160 MHz/) hw_dfs160 = 1
			if ($0 ~ /RADAR_BACKGROUND/) bg_radar = 1
			if (match($0, /^[ \t]*\* 5[0-9]+(\.0)? MHz \[[0-9]+\]/)) {
				line = $0
				ch = line
				sub(/^.*\[/, "", ch)
				sub(/\].*$/, "", ch)
				ch = ch + 0
				phy_has[ch] = 1
				if (line ~ /\(disabled\)/) phy_dis[ch] = 1
				if (line ~ /\(no IR\)/) phy_noir[ch] = 1
				if (line ~ /\(radar detection\)/) phy_rad[ch] = 1
				if (line ~ /unavailable/) phy_unavail[ch] = 1
			}
			next
		}

		sec == "REG" {
			if ($0 ~ /^global/) { reg_blk = "G"; next }
			if ($0 ~ ("^phy#" phy_idx " \\(self-managed\\)")) { reg_blk = "P"; self_managed = 1; next }
			if ($0 ~ /^phy#[0-9]+/) { reg_blk = "O"; next }
			if ($0 ~ /^[ \t]*country /) {
				c = $0
				sub(/^[ \t]*country[ \t]+/, "", c)
				split(c, a, ":")
				cc_val = a[1]
				dfs_val = "UNSET"
				if ($0 ~ /DFS-FCC/) dfs_val = "FCC"
				else if ($0 ~ /DFS-ETSI/) dfs_val = "ETSI"
				else if ($0 ~ /DFS-JP/) dfs_val = "JP"
				if (reg_blk == "G") { global_cc = cc_val; global_dfs = dfs_val }
				else if (reg_blk == "P") { phy_cc = cc_val; phy_dfs = dfs_val }
				next
			}
			if ((reg_blk == "G" || reg_blk == "P") && match($0, /\(5[0-9][0-9][0-9](\.[0-9]+)? - 5[0-9][0-9][0-9](\.[0-9]+)? @ [0-9]+/)) {
				line = $0
				seg = substr(line, RSTART + 1, RLENGTH - 1)
				split(seg, fp, /[ \t]+/)
				s = int(fp[1] + 0); e = int(fp[3] + 0); bw = int(fp[5] + 0)
				is_dfs = (line ~ /DFS/) ? 1 : 0
				is_noir = (line ~ /NO-IR|NO-OFDM/) ? 1 : 0
				is_abw = (line ~ /AUTO-BW/) ? 1 : 0
				if (reg_blk == "P") {
					n_sys_phy++
					sp_s[n_sys_phy] = s; sp_e[n_sys_phy] = e; sp_bw[n_sys_phy] = bw
					sp_dfs[n_sys_phy] = is_dfs; sp_noir[n_sys_phy] = is_noir; sp_abw[n_sys_phy] = is_abw
				} else {
					n_sys_glb++
					sg_s[n_sys_glb] = s; sg_e[n_sys_glb] = e; sg_bw[n_sys_glb] = bw
					sg_dfs[n_sys_glb] = is_dfs; sg_noir[n_sys_glb] = is_noir; sg_abw[n_sys_glb] = is_abw
				}
			}
			next
		}

		sec == "REGDB" {
			split($0, r, "\t")
			if (r[1] == "REGDB") {
				rdb_found = (r[2] == "true" ? 1 : 0)
				rdb_dfs = (r[3] != "" ? r[3] : "UNSET")
			} else if (r[1] == "RDBRULE") {
				s = r[2] + 0; e = r[3] + 0; bw = r[4] + 0
				if (e >= 5000 && s <= 6000) {
					n_rdb++
					rd_s[n_rdb] = s; rd_e[n_rdb] = e; rd_bw[n_rdb] = bw
					rd_dfs[n_rdb] = r[5] + 0; rd_noir[n_rdb] = (r[6] + 0) || (r[8] + 0); rd_abw[n_rdb] = r[7] + 0
				}
			}
			next
		}

		function copy_rules_from_sys_phy() {
			n_act = n_sys_phy
			eff_dfs = phy_dfs
			for (i = 1; i <= n_act; i++) {
				ar_s[i] = sp_s[i]; ar_e[i] = sp_e[i]; ar_bw[i] = sp_bw[i]
				ar_dfs[i] = sp_dfs[i]; ar_noir[i] = sp_noir[i]; ar_abw[i] = sp_abw[i]
			}
		}
		function copy_rules_from_rdb() {
			n_act = n_rdb
			eff_dfs = rdb_dfs
			for (i = 1; i <= n_act; i++) {
				ar_s[i] = rd_s[i]; ar_e[i] = rd_e[i]; ar_bw[i] = rd_bw[i]
				ar_dfs[i] = rd_dfs[i]; ar_noir[i] = rd_noir[i]; ar_abw[i] = rd_abw[i]
			}
		}
		function copy_rules_from_sys_glb() {
			n_act = n_sys_glb
			eff_dfs = global_dfs
			for (i = 1; i <= n_act; i++) {
				ar_s[i] = sg_s[i]; ar_e[i] = sg_e[i]; ar_bw[i] = sg_bw[i]
				ar_dfs[i] = sg_dfs[i]; ar_noir[i] = sg_noir[i]; ar_abw[i] = sg_abw[i]
			}
		}

		function sort_active_rules() {
			for (i = 1; i <= n_act; i++) {
				for (j = i + 1; j <= n_act; j++) {
					if (ar_s[j] < ar_s[i] || (ar_s[j] == ar_s[i] && ar_e[j] < ar_e[i])) {
						t = ar_s[i]; ar_s[i] = ar_s[j]; ar_s[j] = t
						t = ar_e[i]; ar_e[i] = ar_e[j]; ar_e[j] = t
						t = ar_bw[i]; ar_bw[i] = ar_bw[j]; ar_bw[j] = t
						t = ar_dfs[i]; ar_dfs[i] = ar_dfs[j]; ar_dfs[j] = t
						t = ar_noir[i]; ar_noir[i] = ar_noir[j]; ar_noir[j] = t
						t = ar_abw[i]; ar_abw[i] = ar_abw[j]; ar_abw[j] = t
					}
				}
			}
		}

		# Build usable merged contiguous regulatory intervals excluding NO-IR and unsupported DFS
		function build_usable_spans() {
			n_span = 0
			for (i = 1; i <= n_act; i++) {
				if (ar_noir[i]) continue
				if (ar_dfs[i] && eff_dfs == "UNSET") continue
				s = ar_s[i]; e = ar_e[i]; bw = ar_bw[i]; ab = ar_abw[i]; df = ar_dfs[i]
				if (n_span > 0 && s <= spn_e[n_span] && spn_abw[n_span] && ab) {
					if (e > spn_e[n_span]) spn_e[n_span] = e
					if (df) spn_dfs[n_span] = 1
					if (bw > spn_rule_max[n_span]) spn_rule_max[n_span] = bw
					spn_merged[n_span] = 1
				} else {
					n_span++
					spn_s[n_span] = s
					spn_e[n_span] = e
					spn_maxbw[n_span] = bw
					spn_rule_max[n_span] = bw
					spn_abw[n_span] = ab
					spn_dfs[n_span] = df
					spn_merged[n_span] = 0
				}
			}
		}

		# Determine max rule bandwidth covering [lo..hi], optionally flagging if DFS needed
		function span_covers_width(lo, hi, req_bw,    si, maxb) {
			for (si = 1; si <= n_span; si++) {
				if (spn_s[si] <= lo && spn_e[si] >= hi) {
					if (spn_merged[si] && req_bw >= 160 && spn_rule_max[si] < 80) continue
					maxb = spn_merged[si] ? (spn_e[si] - spn_s[si]) : spn_maxbw[si]
					if (maxb >= req_bw) return si
				}
			}
			return 0
		}

		function chan_eval_20(c,    f, lo, hi, si, k, found_any) {
			if (!phy_has[c]) return 0
			if (use_live_phy && (phy_dis[c] || phy_noir[c] || phy_unavail[c])) return 0
			f = 5000 + 5 * c
			lo = f - 10; hi = f + 10
			si = span_covers_width(lo, hi, 20)
			if (si == 0) return 0
			ch_is_dfs[c] = 0
			for (k = 1; k <= n_act; k++) {
				if (!ar_noir[k] && !(ar_dfs[k] && eff_dfs == "UNSET") && ar_s[k] < hi && ar_e[k] > lo && ar_dfs[k]) {
					ch_is_dfs[c] = 1
				}
			}
			return 1
		}

		function eval_block(chans_str, lo_mhz, hi_mhz, label,    arr, n, idx, c, missing_hw, dis_cnt, dfs_cnt, si, why, f) {
			n = split(chans_str, arr, " ")
			missing_hw = 0; dis_cnt = 0; dfs_cnt = 0
			for (idx = 1; idx <= n; idx++) {
				c = arr[idx] + 0
				if (!phy_has[c]) { missing_hw++; continue }
				if (use_live_phy && (phy_dis[c] || phy_noir[c])) { dis_cnt++ }
				if (!chan_usable[c]) { dis_cnt++ }
				if (ch_is_dfs[c]) dfs_cnt++
			}
			if (missing_hw > 0) {
				blk_ok[label] = 0; blk_dfs[label] = (dfs_cnt > 0); blk_why[label] = "HW_MISSING_CHANNELS"; return 0
			}
			if (dis_cnt > 0) {
				blk_ok[label] = 0; blk_dfs[label] = (dfs_cnt > 0)
				blk_why[label] = (eff_dfs == "UNSET" && !rdb_found ? "COUNTRY_NOT_IN_REGDB" : (eff_dfs == "UNSET" ? "REG_DFS_UNSET" : "CHANNEL_UNAVAILABLE"))
				return 0
			}
			if (dfs_cnt > 0 && !hw_dfs160) {
				blk_ok[label] = 0; blk_dfs[label] = 1; blk_why[label] = "HW_NO_DFS_160"; return 0
			}
			si = span_covers_width(lo_mhz, hi_mhz, 160)
			if (si == 0) {
				blk_ok[label] = 0; blk_dfs[label] = (dfs_cnt > 0); blk_why[label] = "REG_BW_OR_AUTOBW_BLOCKED"; return 0
			}
			blk_ok[label] = 1
			blk_dfs[label] = (dfs_cnt > 0) ? 1 : 0
			blk_why[label] = "OK"
			for (idx = 1; idx <= n; idx++) {
				c = arr[idx] + 0
				ch160_map[c] = 1
			}
			return 1
		}

		END {
			active_cc = (self_managed && phy_cc != "") ? phy_cc : global_cc
			use_live_phy = (target_cc == active_cc && active_cc != "") ? 1 : 0

			if (self_managed && target_cc == phy_cc && n_sys_phy > 0) {
				reg_src = "self_managed_active"
				copy_rules_from_sys_phy()
				if (rdb_found && rdb_dfs == "UNSET") {
					eff_dfs = "UNSET"
				}
			} else if (rdb_found && n_rdb > 0) {
				reg_src = (target_cc == active_cc) ? "regdb_active" : "regdb_preview"
				copy_rules_from_rdb()
			} else if (target_cc == global_cc && n_sys_glb > 0) {
				reg_src = "kernel_global_fallback"
				copy_rules_from_sys_glb()
			} else {
				reg_src = "missing_country"
				n_act = 0
				eff_dfs = "UNSET"
			}

			sort_active_rules()
			build_usable_spans()

			valid_5g = "36 40 44 48 52 56 60 64 100 104 108 112 116 120 124 128 132 136 140 144 149 153 157 161 165 169 173 177"
			nv = split(valid_5g, all_ch, " ")
			ch_csv = ""; ch80_csv = ""; ch160_csv = ""; dfs_csv = ""
			supp80 = 0
			for (i = 1; i <= nv; i++) {
				c = all_ch[i] + 0
				if (chan_eval_20(c)) {
					chan_usable[c] = 1
					ch_csv = add_csv(ch_csv, c)
					if (ch_is_dfs[c]) dfs_csv = add_csv(dfs_csv, c)
					f = 5000 + 5 * c
					if (span_covers_width(f - 10, f + 10, 80) > 0) {
						supp80 = 1
						ch80_csv = add_csv(ch80_csv, c)
					}
				}
			}

			# Standard IEEE 80 MHz block check refinement: ensure all 4 channels in 80MHz group usable for ch80_csv
			b80[1] = "36 40 44 48"; b80[2] = "52 56 60 64"; b80[3] = "100 104 108 112"
			b80[4] = "116 120 124 128"; b80[5] = "132 136 140 144"; b80[6] = "149 153 157 161"; b80[7] = "165 169 173 177"
			b80_lo[1]=5170; b80_hi[1]=5250; b80_lo[2]=5250; b80_hi[2]=5330
			b80_lo[3]=5490; b80_hi[3]=5570; b80_lo[4]=5570; b80_hi[4]=5650
			b80_lo[5]=5650; b80_hi[5]=5730; b80_lo[6]=5735; b80_hi[6]=5815; b80_lo[7]=5815; b80_hi[7]=5895
			ch80_csv = ""; supp80 = 0
			for (bi = 1; bi <= 7; bi++) {
				nb = split(b80[bi], barr, " ")
				bok = 1
				for (k = 1; k <= nb; k++) { if (!chan_usable[barr[k]+0]) bok = 0 }
				if (bok && span_covers_width(b80_lo[bi], b80_hi[bi], 80) > 0) {
					supp80 = 1
					for (k = 1; k <= nb; k++) ch80_csv = add_csv(ch80_csv, barr[k])
				}
			}

			b1 = eval_block("36 40 44 48 52 56 60 64", 5170, 5330, "36-64")
			b2 = eval_block("100 104 108 112 116 120 124 128", 5490, 5650, "100-128")
			b3 = eval_block("149 153 157 161 165 169 173 177", 5735, 5895, "149-177")

			reg160 = (b1 || b2 || b3) ? 1 : 0
			supp160 = (hw160 && reg160) ? 1 : 0

			for (i = 1; i <= nv; i++) {
				c = all_ch[i] + 0
				if (ch160_map[c]) ch160_csv = add_csv(ch160_csv, c)
			}

			# Pick recommended 160 MHz primary channel (prefer non-DFS block if available, else 36 -> 100 -> 149)
			rec160 = 0
			if (supp160) {
				if (b1 && !blk_dfs["36-64"]) rec160 = 36
				else if (b2 && !blk_dfs["100-128"]) rec160 = 100
				else if (b3 && !blk_dfs["149-177"]) rec160 = 149
				else if (b1) rec160 = 36
				else if (b2) rec160 = 100
				else if (b3) rec160 = 149
			}

			dfs_req_160 = 0
			if (supp160) {
				non_dfs_blk = ((b1 && !blk_dfs["36-64"]) || (b2 && !blk_dfs["100-128"]) || (b3 && !blk_dfs["149-177"])) ? 1 : 0
				dfs_req_160 = non_dfs_blk ? 0 : 1
			}

			# Target channel validation for 160 MHz
			ch160_ok = 1
			reason_code = "OK"
			reason_msg = "HE160 is supported and permitted under the active regulatory domain."
			if (!hw160) {
				supp160 = 0; ch160_ok = 0
				reason_code = "HW_NO_160"
				reason_msg = "The 5 GHz wireless radio or driver does not advertise 160 MHz channel bandwidth support."
			} else if (reg_src == "missing_country") {
				supp160 = 0; ch160_ok = 0
				reason_code = "COUNTRY_NOT_IN_REGDB"
				reason_msg = "Country " target_cc " is missing from the installed regulatory database."
			} else if (!reg160) {
				supp160 = 0; ch160_ok = 0
				if (eff_dfs == "UNSET") {
					reason_code = "REG_DFS_UNSET"
					reason_msg = "Country " target_cc " has DFS-UNSET and no non-DFS contiguous 160 MHz spectrum in the installed regulatory database."
				} else {
					reason_code = "REG_NO_160_SUPPORT"
					reason_msg = "Regulatory rules for country " target_cc " do not permit a full contiguous 160 MHz block."
				}
			} else if (target_ch != "" && target_ch != "auto" && target_ch != "0") {
				tc = target_ch + 0
				if (!chan_usable[tc]) {
					ch160_ok = 0
					reason_code = "CHANNEL_NOT_PERMITTED"
					reason_msg = "Selected Channel " tc " is disabled or restricted under country " target_cc "."
				} else if (!ch160_map[tc]) {
					ch160_ok = 0
					reason_code = "CHANNEL_NOT_160_CAPABLE"
					reason_msg = "Selected Channel " tc " cannot form a permitted 160 MHz block under country " target_cc " on this radio. Use Auto or switch to a supported 160 MHz channel (" ch160_csv ")."
				} else {
					ch_dfs_needed = ch_is_dfs[tc]
					if ((tc <= 64 && blk_dfs["36-64"]) || (tc >= 100 && tc <= 128 && blk_dfs["100-128"]) || (tc >= 149 && blk_dfs["149-177"])) {
						reason_code = "OK_DFS_REQUIRED"
						reason_msg = "Channel " tc " at 160 MHz uses DFS radar detection under country " target_cc "."
					}
				}
			}

			# Compute base 20/40/80 modes
			if (hw_he) {
				base_modes = (supp80 ? "\"HE80\",\"HE40\",\"HE20\"" : "\"HE40\",\"HE20\"")
				max_perm = (supp160 ? "HE160" : (supp80 ? "HE80" : "HE40"))
			} else if (hw_vht) {
				base_modes = (supp80 ? "\"VHT80\",\"VHT40\",\"VHT20\"" : "\"VHT40\",\"VHT20\"")
				max_perm = (supp160 ? "VHT160" : (supp80 ? "VHT80" : "VHT40"))
			} else {
				base_modes = "\"HT40\",\"HT20\""
				max_perm = "HT40"
			}

			printf "{"
			printf "\"country\":%s,", json_esc(target_cc)
			printf "\"active_global_country\":%s,", json_esc(global_cc)
			printf "\"active_phy_country\":%s,", json_esc(phy_cc)
			printf "\"self_managed_reg\":%s,", (self_managed ? "true" : "false")
			printf "\"reg_source\":%s,", json_esc(reg_src)
			printf "\"dfs_region\":%s,", json_esc(eff_dfs)
			printf "\"driver\":%s,", json_esc(drv)
			printf "\"platform\":%s,", json_esc(plat)
			printf "\"board_name\":%s,", json_esc(board)
			printf "\"hw_vht\":%s,", (hw_vht ? "true" : "false")
			printf "\"hw_he\":%s,", (hw_he ? "true" : "false")
			printf "\"hw_supports_160\":%s,", (hw160 ? "true" : "false")
			printf "\"hw_dfs_160\":%s,", (hw_dfs160 ? "true" : "false")
			printf "\"bg_radar_supported\":%s,", (bg_radar ? "true" : "false")
			printf "\"reg_supports_160\":%s,", (reg160 ? "true" : "false")
			printf "\"supports_160\":%s,", (supp160 ? "true" : "false")
			printf "\"supports_80\":%s,", (supp80 ? "true" : "false")
			printf "\"channel_160_ok\":%s,", (ch160_ok ? "true" : "false")
			printf "\"recommended_160_channel\":%d,", rec160
			printf "\"dfs_required_for_160\":%s,", (dfs_req_160 ? "true" : "false")
			printf "\"max_permitted_htmode\":%s,", json_esc(max_perm)
			printf "\"supported_base_htmodes\":[%s],", base_modes
			printf "\"channels\":[%s],", ch_csv
			printf "\"channels_80\":[%s],", ch80_csv
			printf "\"channels_160\":[%s],", ch160_csv
			printf "\"dfs_channels\":[%s],", dfs_csv
			printf "\"blocks_160\":["
			printf "{\"id\":\"36-64\",\"center_freq_mhz\":5250,\"usable\":%s,\"dfs_required\":%s,\"reason\":%s},", (b1 ? "true" : "false"), (blk_dfs["36-64"] ? "true" : "false"), json_esc(blk_why["36-64"])
			printf "{\"id\":\"100-128\",\"center_freq_mhz\":5570,\"usable\":%s,\"dfs_required\":%s,\"reason\":%s},", (b2 ? "true" : "false"), (blk_dfs["100-128"] ? "true" : "false"), json_esc(blk_why["100-128"])
			printf "{\"id\":\"149-177\",\"center_freq_mhz\":5815,\"usable\":%s,\"dfs_required\":%s,\"reason\":%s}", (b3 ? "true" : "false"), (blk_dfs["149-177"] ? "true" : "false"), json_esc(blk_why["149-177"])
			printf "],"
			printf "\"reason_code\":%s,", json_esc(reason_code)
			printf "\"reason_message\":%s", json_esc(reason_msg)
			printf "}\n"
		}
	'
}

read_sta_5g_link_info() {
	resolve_5g_radio
	local wwan_dis link_ssid="" link_bssid="" link_freq="" link_ch="" link_width="" link_c1=""
	wwan_dis=$(maxnet_uci -q get wireless.wwan.disabled 2>/dev/null || echo "1")
	if [ "$wwan_dis" = "0" ] && [ -n "$STA_IF_5G" ]; then
		local st_info st_link
		st_info=$(maxnet_iw dev "$STA_IF_5G" info 2>/dev/null || true)
		link_ch=$(printf '%s\n' "$st_info" | awk '/^[ \t]*channel / {print $2; exit}')
		link_freq=$(printf '%s\n' "$st_info" | awk '/^[ \t]*channel / {gsub(/\(/,"",$3); print int($3+0); exit}')
		link_width=$(printf '%s\n' "$st_info" | awk -F'width: ' 'NF>1 {split($2,a,","); gsub(/[^0-9]/,"",a[1]); print a[1]; exit}')
		link_c1=$(printf '%s\n' "$st_info" | awk -F'center1: ' 'NF>1 {print int($2+0); exit}')
		if [ -z "$link_width" ] || [ "$link_width" = "0" ]; then
			link_width=$(maxnet_ubus -t 1 call "wpa_supplicant.${STA_IF_5G}" control '{"command":"STATUS"}' 2>/dev/null | jq -r '.result // ""' 2>/dev/null | awk -F= '/^channel_width=/ {gsub(/[^0-9]/,"",$2); print $2; exit}')
		fi
		st_link=$(maxnet_iw dev "$STA_IF_5G" link 2>/dev/null || true)
		link_bssid=$(printf '%s\n' "$st_link" | awk '/^Connected to / {print tolower($3); exit}')
		link_ssid=$(printf '%s\n' "$st_link" | awk -F'SSID: ' 'NF>1 {print $2; exit}')
	fi
	link_ch=$(sanitize_int "$link_ch" 0)
	link_freq=$(sanitize_int "$link_freq" 0)
	link_width=$(sanitize_int "$link_width" 0)
	link_c1=$(sanitize_int "$link_c1" 0)
	jq -cn \
		--arg sta_if "${STA_IF_5G:-}" \
		--arg wwan_disabled "${wwan_dis:-1}" \
		--arg ssid "${link_ssid:-}" \
		--arg bssid "${link_bssid:-}" \
		--argjson ch "$link_ch" \
		--argjson freq "$link_freq" \
		--argjson width "$link_width" \
		--argjson c1 "$link_c1" \
		'{sta_if:$sta_if,wwan_active:($wwan_disabled=="0" and $sta_if!=""),ssid:$ssid,bssid:$bssid,channel:$ch,freq_mhz:$freq,width_mhz:$width,center1_mhz:$c1}'
}

read_5g_runtime_diag() {
	get_wifi_driver_profile
	local cc ch ht base_ht he160_en he160_conf mode
	cc=$(maxnet_uci -q get "wireless.${R5G_DEV}.country" 2>/dev/null || echo "US")
	ch=$(maxnet_uci -q get "wireless.${R5G_DEV}.channel" 2>/dev/null || echo "auto")
	ht=$(maxnet_uci -q get "wireless.${R5G_DEV}.htmode" 2>/dev/null || echo "HE80")
	base_ht=$(maxnet_uci -q get "wireless.${R5G_DEV}.base_htmode" 2>/dev/null || true)
	he160_en=$(maxnet_uci -q get "wireless.${R5G_DEV}.he160_enabled" 2>/dev/null || true)
	he160_conf=$(maxnet_uci -q get "wireless.${R5G_DEV}.he160_confirmed" 2>/dev/null || echo "0")
	mode=$(maxnet_uci -q get maxnet_mesh.local.mode 2>/dev/null || echo "router")

	# Auto-migrate missing he160_enabled cleanly without overwriting pre-configured HE160
	if [ -z "$he160_en" ]; then
		case "$ht" in
			HE160|VHT160) he160_en="1"; he160_conf="1" ;;
			*) he160_en="0" ;;
		esac
	fi
	base_ht=$(sanitize_base_htmode "${base_ht:-$ht}" "HE80")

	local caps_json sta_json
	caps_json=$(probe_5g_reg_caps "$cc" "$ch")
	sta_json=$(read_sta_5g_link_info)

	local iw_info="" ap_status="" ap_ch="0" ap_freq="0" ap_w="0" ap_c1="0" ap_c2="0"
	local cac_active="false" cac_secs="0" cac_left="0" radar_nop=""
	if [ -n "$IF_5G" ]; then
		iw_info=$(maxnet_iw dev "$IF_5G" info 2>/dev/null || true)
		ap_ch=$(printf '%s\n' "$iw_info" | awk '/^[ \t]*channel / {print $2; exit}')
		ap_freq=$(printf '%s\n' "$iw_info" | awk '/^[ \t]*channel / {gsub(/\(/,"",$3); print int($3+0); exit}')
		ap_w=$(printf '%s\n' "$iw_info" | awk -F'width: ' 'NF>1 {split($2,a,","); gsub(/[^0-9]/,"",a[1]); print a[1]; exit}')
		ap_c1=$(printf '%s\n' "$iw_info" | awk -F'center1: ' 'NF>1 {print int($2+0); exit}')
		ap_c2=$(printf '%s\n' "$iw_info" | awk -F'center2: ' 'NF>1 {print int($2+0); exit}')
		local hjson hglob
		hjson=$(maxnet_ubus -t 2 call "hostapd.${IF_5G}" get_status 2>/dev/null || true)
		if [ -n "$hjson" ]; then
			ap_status=$(printf '%s' "$hjson" | jq -r '.status // ""' 2>/dev/null || true)
			cac_active=$(printf '%s' "$hjson" | jq -r '.dfs.cac_active // false' 2>/dev/null || echo "false")
			cac_secs=$(printf '%s' "$hjson" | jq -r '.dfs.cac_seconds // 0' 2>/dev/null || echo "0")
			cac_left=$(printf '%s' "$hjson" | jq -r '.dfs.cac_seconds_left // 0' 2>/dev/null || echo "0")
			if [ "${ap_ch:-0}" = "0" ]; then
				ap_ch=$(printf '%s' "$hjson" | jq -r '.channel // 0' 2>/dev/null || echo "0")
				ap_freq=$(printf '%s' "$hjson" | jq -r '.freq // 0' 2>/dev/null || echo "0")
			fi
		fi
		# hostapd.<iface> ubus object is absent while DFS-CAC is running; inspect global `hostapd status`
		if [ -z "$ap_status" ] || [ "$cac_active" != "true" ]; then
			hglob=$(maxnet_ubus -t 2 call hostapd status 2>/dev/null || true)
			if [ -n "$hglob" ]; then
				local g_state g_cac_sec g_cac_elap g_ch g_freq
				g_state=$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].state // ""' 2>/dev/null || true)
				[ -z "$ap_status" ] && [ -n "$g_state" ] && ap_status="$g_state"
				if [ "$g_state" = "DFS" ] || [ "$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac != null' 2>/dev/null || echo "false")" = "true" ]; then
					cac_active="true"
					g_cac_sec=$(sanitize_int "$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac.cac_seconds // 60' 2>/dev/null)" 60)
					g_cac_elap=$(sanitize_int "$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac.cac_elapsed // 0' 2>/dev/null)" 0)
					cac_secs="$g_cac_sec"
					cac_left=$((g_cac_sec - g_cac_elap))
					[ "$cac_left" -lt 0 ] && cac_left=0
					if [ "${ap_ch:-0}" = "0" ]; then
						g_ch=$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac.channel // 0' 2>/dev/null || echo "0")
						g_freq=$(printf '%s' "$hglob" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac.freq // 0' 2>/dev/null || echo "0")
						[ "${g_ch:-0}" -gt 0 ] 2>/dev/null && ap_ch="$g_ch"
						[ "${g_freq:-0}" -gt 0 ] 2>/dev/null && ap_freq="$g_freq"
					fi
				fi
			fi
		fi
	fi

	ap_ch=$(sanitize_int "$ap_ch" 0)
	ap_freq=$(sanitize_int "$ap_freq" 0)
	ap_w=$(sanitize_int "$ap_w" 0)
	ap_c1=$(sanitize_int "$ap_c1" 0)
	ap_c2=$(sanitize_int "$ap_c2" 0)
	cac_secs=$(sanitize_int "$cac_secs" 0)
	cac_left=$(sanitize_int "$cac_left" 0)
	case "$cac_active" in true|false) ;; *) cac_active="false" ;; esac

	# If AP interface is unavailable or AP width is 0 while STA is connected, inspect STA width as reference
	local sta_active sta_w sta_ch sta_c1 sta_freq
	sta_active=$(printf '%s' "$sta_json" | jq -r '.wwan_active' 2>/dev/null || echo "false")
	sta_w=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.width_mhz // 0' 2>/dev/null)" 0)
	sta_ch=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.channel // 0' 2>/dev/null)" 0)
	sta_c1=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.center1_mhz // 0' 2>/dev/null)" 0)
	sta_freq=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.freq_mhz // 0' 2>/dev/null)" 0)
	local ap_disabled
	ap_disabled=$(maxnet_uci -q get "wireless.default_${R5G_DEV}.disabled" 2>/dev/null || echo "0")
	if [ "${ap_w:-0}" = "0" ] && [ "$sta_active" = "true" ] && [ "${sta_w:-0}" != "0" ]; then
		ap_w="$sta_w"
		[ "${ap_ch:-0}" = "0" ] && ap_ch="$sta_ch"
		[ "${ap_freq:-0}" = "0" ] && ap_freq="$sta_freq"
		[ "${ap_c1:-0}" = "0" ] && ap_c1="$sta_c1"
	elif [ "${ap_c1:-0}" = "0" ] && [ "$sta_active" = "true" ] && [ "${sta_c1:-0}" != "0" ]; then
		ap_c1="$sta_c1"
	fi

	local fb_json='{}'
	[ -r "$OpenWrt_FALLBACK_STATE_FILE" ] && fb_json=$(cat "$OpenWrt_FALLBACK_STATE_FILE" 2>/dev/null || echo '{}')
	local fb_code fb_msg fb_req_ht
	fb_code=$(printf '%s' "$fb_json" | jq -r '.reason_code // ""' 2>/dev/null || true)
	fb_msg=$(printf '%s' "$fb_json" | jq -r '.reason_message // ""' 2>/dev/null || true)
	fb_req_ht=$(printf '%s' "$fb_json" | jq -r '.requested_htmode // ""' 2>/dev/null || true)

	local is_dfs_chan="false" dfs_status="Non-DFS (Active)"
	if [ "${ap_ch:-0}" -gt 0 ] && printf '%s' "$caps_json" | jq -e --argjson c "${ap_ch:-0}" '.dfs_channels | index($c) != null' >/dev/null 2>&1; then
		is_dfs_chan="true"
		if [ "$cac_active" = "true" ]; then
			dfs_status="DFS CAC in progress (${cac_left}s remaining)"
		elif [ "$ap_status" = "ENABLED" ]; then
			dfs_status="DFS cleared (Active)"
		else
			dfs_status="DFS channel (${ap_status:-initializing})"
		fi
	elif [ "$cac_active" = "true" ]; then
		is_dfs_chan="true"
		dfs_status="DFS CAC in progress (${cac_left}s remaining)"
	fi

	# Detect if driver marked channels radar-unavailable (NOP)
	radar_nop=$(maxnet_iw phy "$PHY_5G" info 2>/dev/null | awk '/\* 5[0-9]+.*unavailable/ { gsub(/^.*\[|\].*$/, "", $0); c=(c==""?$0:c","$0) } END { print c }' 2>/dev/null || true)
	if [ -n "$radar_nop" ] && [ "$ap_status" = "ENABLED" ] && [ "$ch" != "auto" ] && [ "${ap_ch:-0}" -gt 0 ] && [ "$ch" != "$ap_ch" ] && { [ "$mode" != "repeater" ] && [ "$mode" != "wisp" ]; }; then
		dfs_status="Radar detected (shifted to Ch $ap_ch)"
	fi

	local cfg_w_mhz actual_ht status_code="OK" status_msg=""
	cfg_w_mhz=$(htmode_to_width_mhz "$ht")
	[ "$he160_en" = "1" ] && [ "$cfg_w_mhz" -lt 160 ] && [ -n "$fb_req_ht" ] && cfg_w_mhz=160

	if [ "${ap_w:-0}" = "160" ]; then
		actual_ht=$([ "$ht" = "VHT160" ] && echo "VHT160" || echo "HE160")
	elif [ "${ap_w:-0}" -gt 0 ]; then
		local pfx="HE"
		case "$ht" in VHT*) pfx="VHT" ;; HT*) pfx="HT" ;; esac
		if [ "$pfx" = "HT" ] && [ "${ap_w:-0}" -ge 80 ]; then
			pfx="VHT"
		fi
		actual_ht="${pfx}${ap_w}"
	else
		actual_ht="Unavailable"
	fi

	if [ "$ap_disabled" = "1" ]; then
		status_code="RADIO_DISABLED"
		status_msg="5 GHz Wi-Fi AP interface is disabled."
	elif [ "$cac_active" = "true" ]; then
		status_code="DFS_CAC_ACTIVE"
		status_msg="DFS Channel Availability Check (CAC) in progress (${cac_left}s of ${cac_secs}s left). Operating bandwidth will update once CAC completes."
	elif [ "$sta_active" = "true" ] && [ "${sta_w:-0}" -ge 160 ] && [ "${ap_w:-0}" -gt 0 ] && [ "${ap_w:-0}" -lt 160 ]; then
		if [ "$fb_code" = "APSTA_DFS_CAC_GUARD" ] || [ "$he160_en" = "1" ]; then
			status_code="APSTA_BACKHAUL_160"
			status_msg="5 GHz backhaul STA linked at 160 MHz; local Repeater AP operates at ${ap_w} MHz to prevent shared-radio DFS CAC disconnects."
		else
			status_code="HE160_OFF"
			status_msg="5 GHz backhaul STA linked at 160 MHz; local Repeater AP operates at ${ap_w} MHz (${base_ht})."
		fi
	elif [ "$sta_active" = "true" ] && [ "$he160_en" = "1" ] && [ "${sta_w:-0}" -gt 0 ] && [ "${sta_w:-0}" -lt 160 ]; then
		status_code="UPSTREAM_CAPPED_80"
		status_msg="HE160 is enabled, but upstream 5 GHz AP operates at ${sta_w} MHz; shared AP+STA radio matches ${sta_w} MHz."
	elif [ -n "$fb_code" ] && [ "$ht" != "HE160" ] && [ "$ht" != "VHT160" ]; then
		status_code="$fb_code"
		status_msg="$fb_msg"
	elif [ "$he160_en" = "1" ] && { [ "$ht" = "HE160" ] || [ "$ht" = "VHT160" ]; } && [ "${ap_w:-0}" -gt 0 ] && [ "${ap_w:-0}" -lt 160 ]; then
		status_code="OPERATING_NARROWER"
		status_msg="Configured for 160 MHz, currently operating at ${ap_w} MHz."
	elif [ "$he160_en" = "0" ]; then
		local caps_supp caps_msg
		caps_supp=$(printf '%s' "$caps_json" | jq -r '.supports_160' 2>/dev/null || echo "false")
		caps_msg=$(printf '%s' "$caps_json" | jq -r '.reason_message // ""' 2>/dev/null || true)
		if [ "$caps_supp" != "true" ]; then
			status_code=$(printf '%s' "$caps_json" | jq -r '.reason_code // "REG_NO_160_SUPPORT"' 2>/dev/null || echo "REG_NO_160_SUPPORT")
			status_msg="$caps_msg"
		elif [ "$ch" != "auto" ] && [ "$(printf '%s' "$caps_json" | jq -r '.channel_160_ok' 2>/dev/null)" != "true" ]; then
			status_code=$(printf '%s' "$caps_json" | jq -r '.reason_code // "CHANNEL_NOT_160_CAPABLE"' 2>/dev/null || echo "CHANNEL_NOT_160_CAPABLE")
			status_msg="$caps_msg"
		else
			status_code="HE160_OFF"
			status_msg="Operating at ${base_ht} ($(htmode_to_width_mhz "$base_ht") MHz). HE160 toggle is OFF."
		fi
	else
		status_code="OK"
		status_msg="Operating cleanly at ${ap_w:-$cfg_w_mhz} MHz on Channel ${ap_ch:-$ch}."
	fi

	jq -cn \
		--argjson caps "$caps_json" \
		--argjson sta "$sta_json" \
		--arg mode "$mode" \
		--arg he160_en "$he160_en" \
		--arg he160_conf "$he160_conf" \
		--arg cfg_ht "$ht" \
		--arg base_ht "$base_ht" \
		--argjson cfg_w "$cfg_w_mhz" \
		--arg actual_ht "$actual_ht" \
		--argjson actual_w "${ap_w:-0}" \
		--arg cfg_ch "$ch" \
		--argjson pri_ch "${ap_ch:-0}" \
		--argjson freq "${ap_freq:-0}" \
		--argjson c1 "${ap_c1:-0}" \
		--argjson c2 "${ap_c2:-0}" \
		--arg ap_status "${ap_status:-UNKNOWN}" \
		--arg dfs_status "$dfs_status" \
		--argjson dfs_ch "$is_dfs_chan" \
		--argjson cac_active "$cac_active" \
		--argjson cac_secs "${cac_secs:-0}" \
		--argjson cac_left "${cac_left:-0}" \
		--arg radar_nop "$radar_nop" \
		--arg status_code "$status_code" \
		--arg status_msg "$status_msg" \
		--arg fb_msg "$fb_msg" \
		'{
			operation_mode: $mode,
			he160_enabled: ($he160_en == "1"),
			he160_confirmed: ($he160_conf == "1"),
			configured_htmode: $cfg_ht,
			base_htmode: $base_ht,
			configured_width_mhz: $cfg_w,
			actual_htmode: $actual_ht,
			actual_width_mhz: $actual_w,
			configured_channel: $cfg_ch,
			primary_channel: $pri_ch,
			frequency_mhz: $freq,
			center_freq1_mhz: $c1,
			center_freq2_mhz: $c2,
			country: $caps.country,
			reg_country: (if $caps.self_managed_reg and $caps.active_phy_country != "" then $caps.active_phy_country else $caps.active_global_country end),
			dfs_region: $caps.dfs_region,
			driver: $caps.driver,
			platform: $caps.platform,
			board_name: $caps.board_name,
			hostapd_status: $ap_status,
			dfs_status: $dfs_status,
			dfs_channel: $dfs_ch,
			dfs_cac_active: $cac_active,
			dfs_cac_seconds: $cac_secs,
			dfs_cac_left: $cac_left,
			radar_nop_channels: $radar_nop,
			bg_radar_supported: $caps.bg_radar_supported,
			he160_capable_hw: $caps.hw_supports_160,
			he160_permitted_reg: $caps.reg_supports_160,
			he160_supported: $caps.supports_160,
			channel_160_ok: $caps.channel_160_ok,
			apsta_shared: $sta.wwan_active,
			upstream_ssid: $sta.ssid,
			upstream_width_mhz: $sta.width_mhz,
			upstream_channel: $sta.channel,
			status_code: $status_code,
			fallback_reason: (if $fb_msg != "" then $fb_msg else $status_msg end),
			status_message: $status_msg
		}' 2>/dev/null
}

write_5g_diag_snapshot() {
	local tmp="${OpenWrt_DIAG_FILE}.tmp.$$"
	if read_5g_runtime_diag > "$tmp" 2>/dev/null && [ -s "$tmp" ]; then
		mv -f "$tmp" "$OpenWrt_DIAG_FILE" 2>/dev/null || true
	else
		rm -f "$tmp" 2>/dev/null || true
	fi
}

clear_5g_fallback_state() {
	rm -f "$OpenWrt_FALLBACK_STATE_FILE" "$OpenWrt_FALLBACK_LOCK_FILE" 2>/dev/null || true
}

save_5g_fallback_state() {
	local code="$1" msg="$2" req_ht="$3" fb_ht="$4" cc="$5" ch="$6"
	jq -cn \
		--arg reason_code "$code" \
		--arg reason_message "$msg" \
		--arg requested_htmode "$req_ht" \
		--arg fallback_htmode "$fb_ht" \
		--arg country "$cc" \
		--arg channel "$ch" \
		--argjson ts "$(date +%s 2>/dev/null || echo 0)" \
		'{reason_code:$reason_code,reason_message:$reason_message,requested_htmode:$requested_htmode,fallback_htmode:$fallback_htmode,country:$country,channel:$channel,timestamp:$ts}' > "${OpenWrt_FALLBACK_STATE_FILE}.tmp" 2>/dev/null && \
		mv -f "${OpenWrt_FALLBACK_STATE_FILE}.tmp" "$OpenWrt_FALLBACK_STATE_FILE" 2>/dev/null || true
}

verify_and_fallback_once() {
	get_wifi_driver_profile
	local wwan_dev wwan_dis cur_ssid is_apsta="false"
	ap_disabled=$(maxnet_uci -q get "wireless.default_${R5G_DEV}.disabled" 2>/dev/null || echo "0")
	cur_ht=$(maxnet_uci -q get "wireless.${R5G_DEV}.htmode" 2>/dev/null || echo "HE80")
	cur_base=$(maxnet_uci -q get "wireless.${R5G_DEV}.base_htmode" 2>/dev/null || true)
	cur_cc=$(maxnet_uci -q get "wireless.${R5G_DEV}.country" 2>/dev/null || echo "US")
	cur_ch=$(maxnet_uci -q get "wireless.${R5G_DEV}.channel" 2>/dev/null || echo "auto")
	cur_he160=$(maxnet_uci -q get "wireless.${R5G_DEV}.he160_enabled" 2>/dev/null || echo "0")
	wwan_dev=$(maxnet_uci -q get wireless.wwan.device 2>/dev/null || true)
	wwan_dis=$(maxnet_uci -q get wireless.wwan.disabled 2>/dev/null || echo "1")
	cur_ssid=$(maxnet_uci -q get wireless.wwan.ssid 2>/dev/null || true)
	[ "$wwan_dis" = "0" ] && [ -n "$cur_ssid" ] && [ "$wwan_dev" = "$R5G_DEV" ] && is_apsta="true"

	[ "$ap_disabled" = "1" ] && { write_5g_diag_snapshot; return 0; }
	case "$cur_ht" in
		HE160|VHT160) ;;
		*) write_5g_diag_snapshot; return 0 ;;
	esac

	local wait_s=0 max_wait="${OpenWrt_VERIFY_MAX_WAIT:-22}" diag_json cac_act cac_left st_ap act_w sta_act sta_w bg_rad
	[ -z "${OpenWrt_VERIFY_MAX_WAIT:-}" ] && [ "$is_apsta" = "true" ] && max_wait=14
	while [ "$wait_s" -lt "$max_wait" ]; do
		write_5g_diag_snapshot
		diag_json=$(cat "$OpenWrt_DIAG_FILE" 2>/dev/null || echo '{}')
		cac_act=$(printf '%s' "$diag_json" | jq -r '.dfs_cac_active // false' 2>/dev/null || echo "false")
		cac_left=$(printf '%s' "$diag_json" | jq -r '.dfs_cac_left // 0' 2>/dev/null || echo "0")
		st_ap=$(printf '%s' "$diag_json" | jq -r '.hostapd_status // ""' 2>/dev/null || true)
		act_w=$(printf '%s' "$diag_json" | jq -r '.actual_width_mhz // 0' 2>/dev/null || echo "0")
		sta_act=$(printf '%s' "$diag_json" | jq -r '.apsta_shared // false' 2>/dev/null || echo "false")
		sta_w=$(printf '%s' "$diag_json" | jq -r '.upstream_width_mhz // 0' 2>/dev/null || echo "0")
		bg_rad=$(printf '%s' "$diag_json" | jq -r '.bg_radar_supported // false' 2>/dev/null || echo "false")
		[ "$is_apsta" = "true" ] && sta_act="true"

		# On shared single-radio AP+STA without RADAR_BACKGROUND, 160 MHz AP DFS CAC halts STA TX and
		# causes an infinite DISASSOC_LOW_ACK loop. Break fast instead of extending wait to 60s-660s.
		if [ "$cac_act" = "true" ]; then
			if [ "$sta_act" = "true" ] && [ "$bg_rad" != "true" ]; then
				[ "$wait_s" -ge 6 ] && break
				sleep 2
				wait_s=$((wait_s + 2))
				continue
			fi
			local needed=$((wait_s + cac_left + 20))
			[ "$needed" -gt "$max_wait" ] && max_wait="$needed"
			[ "$max_wait" -gt 660 ] && max_wait=660
			sleep 3
			wait_s=$((wait_s + 3))
			continue
		fi

		if [ "$st_ap" = "ENABLED" ] && [ "${act_w:-0}" -eq 160 ]; then
			clear_5g_fallback_state
			write_5g_diag_snapshot
			return 0
		fi

		# Allow interface startup / upstream assoc up to settle threshold before declaring narrow mismatch
		if [ "$st_ap" = "ENABLED" ] && [ "${act_w:-0}" -gt 0 ] && [ "$act_w" -lt 160 ]; then
			if [ "$wait_s" -ge 10 ]; then
				break
			fi
		fi
		sleep 2
		wait_s=$((wait_s + 2))
	done

	write_5g_diag_snapshot
	diag_json=$(cat "$OpenWrt_DIAG_FILE" 2>/dev/null || echo '{}')
	st_ap=$(printf '%s' "$diag_json" | jq -r '.hostapd_status // ""' 2>/dev/null || true)
	act_w=$(printf '%s' "$diag_json" | jq -r '.actual_width_mhz // 0' 2>/dev/null || echo "0")
	cac_act=$(printf '%s' "$diag_json" | jq -r '.dfs_cac_active // false' 2>/dev/null || echo "false")
	sta_act=$(printf '%s' "$diag_json" | jq -r '.apsta_shared // false' 2>/dev/null || echo "false")
	sta_w=$(printf '%s' "$diag_json" | jq -r '.upstream_width_mhz // 0' 2>/dev/null || echo "0")
	bg_rad=$(printf '%s' "$diag_json" | jq -r '.bg_radar_supported // false' 2>/dev/null || echo "false")
	[ "$is_apsta" = "true" ] && sta_act="true"

	[ "$cac_act" = "true" ] && { [ "$sta_act" != "true" ] || [ "$bg_rad" = "true" ]; } && return 0
	[ "$st_ap" = "ENABLED" ] && [ "${act_w:-0}" -eq 160 ] && { clear_5g_fallback_state; write_5g_diag_snapshot; return 0; }

	local cfg_hash last_hash=""
	cfg_hash="${cur_cc}|${cur_ch}|${cur_ht}|${cur_he160}|${wwan_dis}|${cur_ssid}|${sta_w:-0}|${act_w:-0}"
	[ -r "$OpenWrt_FALLBACK_LOCK_FILE" ] && last_hash=$(cat "$OpenWrt_FALLBACK_LOCK_FILE" 2>/dev/null || true)
	if [ "$cfg_hash" = "$last_hash" ]; then
		logger -t maxnet_wifi "HE160 post-apply verify skipped repeat reload for $cfg_hash (status=$st_ap width=$act_w)" 2>/dev/null || true
		return 0
	fi
	printf '%s' "$cfg_hash" > "$OpenWrt_FALLBACK_LOCK_FILE" 2>/dev/null || true

	local safe_ht fb_code fb_msg new_he160="0" pfx="HE"
	case "$cur_ht" in VHT*) pfx="VHT" ;; esac
	safe_ht=$(sanitize_base_htmode "${cur_base:-$cur_ht}" "HE80")
	[ "$pfx" = "VHT" ] && [ "$safe_ht" = "HE80" ] && safe_ht="VHT80"

	local apsta_dfs_trig=0
	if [ "$sta_act" = "true" ] && [ "$bg_rad" != "true" ]; then
		if [ "$cac_act" = "true" ]; then
			apsta_dfs_trig=1
		elif [ "$st_ap" != "ENABLED" ] && apsta_160_dfs_unsafe "$(probe_5g_reg_caps "$cur_cc" "$cur_ch")" "$cur_ch"; then
			apsta_dfs_trig=1
		fi
	fi

	if [ "$apsta_dfs_trig" -eq 1 ]; then
		fb_code="APSTA_DFS_CAC_GUARD"
		fb_msg="5 GHz backhaul STA connects at 160 MHz; local Repeater AP switched to ${safe_ht} to prevent DFS CAC disconnects."
		new_he160="$cur_he160"
	elif [ "$sta_act" = "true" ] && [ "${sta_w:-0}" -gt 0 ] && [ "${sta_w:-0}" -lt 160 ]; then
		fb_code="UPSTREAM_CAPPED_${sta_w}"
		fb_msg="Upstream 5 GHz network operates at ${sta_w} MHz; shared AP+STA radio matched to ${pfx}${sta_w}."
		new_he160="1"
		[ "$sta_w" -eq 40 ] && safe_ht="${pfx}40"
		[ "$sta_w" -eq 20 ] && safe_ht="${pfx}20"
	else
		local caps_now
		caps_now=$(probe_5g_reg_caps "$cur_cc" "$cur_ch")
		if [ "$(printf '%s' "$caps_now" | jq -r '.supports_160')" != "true" ]; then
			fb_code=$(printf '%s' "$caps_now" | jq -r '.reason_code // "REG_NO_160_SUPPORT"')
			fb_msg=$(printf '%s' "$caps_now" | jq -r '.reason_message // "160 MHz not permitted under active regulatory domain."')
		elif [ "$cur_ch" != "auto" ] && [ "$(printf '%s' "$caps_now" | jq -r '.channel_160_ok')" != "true" ]; then
			fb_code=$(printf '%s' "$caps_now" | jq -r '.reason_code // "CHANNEL_NOT_160_CAPABLE"')
			fb_msg=$(printf '%s' "$caps_now" | jq -r '.reason_message // "Selected channel does not permit 160 MHz; fell back to 80 MHz."')
		else
			fb_code="DRIVER_REJECTED_HE160"
			fb_msg="Wireless driver or firmware settled at ${act_w:-0} MHz (status=${st_ap:-DISABLED}) under ${cur_cc} Channel ${cur_ch}; fell back safely to ${safe_ht}."
		fi
	fi

	save_5g_fallback_state "$fb_code" "$fb_msg" "$cur_ht" "$safe_ht" "$cur_cc" "$cur_ch"
	logger -t maxnet_wifi "$fb_msg" 2>/dev/null || true

	maxnet_uci set "wireless.${R5G_DEV}.htmode=${safe_ht}" 2>/dev/null || true
	maxnet_uci set "wireless.${R5G_DEV}.he160_enabled=${new_he160}" 2>/dev/null || true
	maxnet_uci commit wireless 2>/dev/null || true
	maxnet_wifi_reload >/dev/null 2>&1 || true
	sleep 2
	write_5g_diag_snapshot
}

schedule_5g_post_apply_verify() {
	if [ -r "$OpenWrt_VERIFY_PID_FILE" ]; then
		local old_pid
		old_pid=$(cat "$OpenWrt_VERIFY_PID_FILE" 2>/dev/null || true)
		[ -n "$old_pid" ] && kill "$old_pid" 2>/dev/null || true
	fi
	(
		for _fd in 3 4 5 6 7 8 9; do eval "exec ${_fd}>&-" 2>/dev/null || true; done
		sleep 4
		verify_and_fallback_once
		rm -f "$OpenWrt_VERIFY_PID_FILE" 2>/dev/null || true
	) </dev/null >/dev/null 2>&1 &
	echo "$!" > "$OpenWrt_VERIFY_PID_FILE" 2>/dev/null || true
}

# Reconcile shared 5 GHz AP+STA radio channel & bandwidth after wwan up/roam/reconnect
reconcile_apsta_radio_width() {
	get_wifi_driver_profile
	local wwan_dev wwan_dis cur_cc cur_ch cur_ht cur_base cur_he160
	wwan_dev=$(maxnet_uci -q get wireless.wwan.device 2>/dev/null || true)
	wwan_dis=$(maxnet_uci -q get wireless.wwan.disabled 2>/dev/null || echo "1")
	[ "$wwan_dis" = "0" ] || return 0
	[ "$wwan_dev" = "$R5G_DEV" ] || return 0
	[ -n "$STA_IF_5G" ] || return 0

	cur_cc=$(maxnet_uci -q get "wireless.${R5G_DEV}.country" 2>/dev/null || echo "US")
	cur_ch=$(maxnet_uci -q get "wireless.${R5G_DEV}.channel" 2>/dev/null || echo "auto")
	cur_ht=$(maxnet_uci -q get "wireless.${R5G_DEV}.htmode" 2>/dev/null || echo "HE80")
	cur_base=$(sanitize_base_htmode "$(maxnet_uci -q get "wireless.${R5G_DEV}.base_htmode" 2>/dev/null)" "HE80")
	cur_he160=$(maxnet_uci -q get "wireless.${R5G_DEV}.he160_enabled" 2>/dev/null || true)
	if [ -z "$cur_he160" ]; then
		case "$cur_ht" in HE160|VHT160) cur_he160="1" ;; *) cur_he160="0" ;; esac
	fi

	local sta_json sta_ch sta_w sta_bssid
	sta_json=$(read_sta_5g_link_info)
	sta_ch=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.channel // 0' 2>/dev/null)" 0)
	sta_w=$(sanitize_int "$(printf '%s' "$sta_json" | jq -r '.width_mhz // 0' 2>/dev/null)" 0)
	sta_bssid=$(printf '%s' "$sta_json" | jq -r '.bssid // ""' 2>/dev/null || true)
	[ "$sta_ch" -gt 0 ] || return 0

	# If iw dev reports <=20 temporarily right after assoc, inspect scan dump IE for real upstream BSS width
	if [ "$sta_w" -eq 0 ] && [ -n "$sta_bssid" ]; then
		local scan_ht
		scan_ht=$(maxnet_iw dev "$STA_IF_5G" scan dump 2>/dev/null | awk -v b="$sta_bssid" '
			/^BSS / { matched=(tolower($2) ~ ("^" b)); c1=0; c2=0 }
			matched && /VHT operation:/ { c1=0; c2=0 }
			matched && /\* center freq segment 1:/ { c1=int($NF) }
			matched && /\* center freq segment 2:/ {
				c2=int($NF)
				if (c1 > 0 && c2 > 0 && ((c2 - c1 == 8) || (c1 - c2 == 8))) w=160
			}
			matched && /channel width: 2/ { w=160 }
			matched && /channel width: 1/ && w==0 { w=80 }
			END { print (w+0) }
		' 2>/dev/null || echo 0)
		sta_w=$(sanitize_int "$scan_ht" 0)
	fi

	local caps_json target_ht="$cur_ht" pfx="HE"
	case "$cur_ht" in VHT*) pfx="VHT" ;; esac
	caps_json=$(probe_5g_reg_caps "$cur_cc" "$sta_ch")

	if [ "$sta_w" -ge 160 ]; then
		if [ "$cur_he160" = "1" ] && \
		   [ "$(printf '%s' "$caps_json" | jq -r '.supports_160')" = "true" ] && \
		   [ "$(printf '%s' "$caps_json" | jq -r '.channel_160_ok')" = "true" ] && \
		   ! apsta_160_dfs_unsafe "$caps_json" "$sta_ch"; then
			target_ht="${pfx}160"
			clear_5g_fallback_state
		else
			target_ht="${pfx}80"
			if [ "$cur_he160" = "1" ] && apsta_160_dfs_unsafe "$caps_json" "$sta_ch"; then
				save_5g_fallback_state "APSTA_DFS_CAC_GUARD" "5 GHz backhaul STA linked at 160 MHz; local Repeater AP operates at ${target_ht} to prevent shared-radio DFS CAC disconnects." "HE160" "$target_ht" "$cur_cc" "$sta_ch"
			elif [ "$cur_he160" = "1" ]; then
				local r_code r_msg
				r_code=$(printf '%s' "$caps_json" | jq -r '.reason_code // "REG_NO_160_SUPPORT"')
				r_msg=$(printf '%s' "$caps_json" | jq -r '.reason_message // "Upstream AP uses 160 MHz, but active regulatory rules/channel cap AP+STA to 80 MHz."')
				save_5g_fallback_state "$r_code" "$r_msg" "HE160" "$target_ht" "$cur_cc" "$sta_ch"
			fi
		fi
	elif [ "$sta_w" -eq 80 ]; then
		target_ht="${pfx}80"
		if [ "$cur_he160" = "1" ]; then
			save_5g_fallback_state "UPSTREAM_CAPPED_80" "Upstream 5 GHz network operates at 80 MHz; shared AP+STA radio matched to ${target_ht}." "HE160" "$target_ht" "$cur_cc" "$sta_ch"
		fi
	elif [ "$sta_w" -eq 40 ]; then
		target_ht="${pfx}40"
		[ "$cur_he160" = "1" ] && save_5g_fallback_state "UPSTREAM_CAPPED_40" "Upstream 5 GHz network operates at 40 MHz; shared AP+STA radio matched to ${target_ht}." "HE160" "$target_ht" "$cur_cc" "$sta_ch"
	elif [ "$sta_w" -eq 20 ]; then
		target_ht="${pfx}20"
		[ "$cur_he160" = "1" ] && save_5g_fallback_state "UPSTREAM_CAPPED_20" "Upstream 5 GHz network operates at 20 MHz; shared AP+STA radio matched to ${target_ht}." "HE160" "$target_ht" "$cur_cc" "$sta_ch"
	fi

	# Check live AP state to avoid tearing down active STA link with redundant wifi reloads
	local ap_status="" ap_ch="0" ap_w="0" ap_cac="false" need_reload=0 uci_changed=0
	if [ -n "$IF_5G" ]; then
		local ap_info hjson
		ap_info=$(maxnet_iw dev "$IF_5G" info 2>/dev/null || true)
		ap_ch=$(sanitize_int "$(printf '%s\n' "$ap_info" | awk '/^[ \t]*channel / {print $2; exit}')" 0)
		ap_w=$(sanitize_int "$(printf '%s\n' "$ap_info" | awk -F'width: ' 'NF>1 {split($2,a,","); gsub(/[^0-9]/,"",a[1]); print a[1]; exit}')" 0)
		hjson=$(maxnet_ubus -t 2 call "hostapd.${IF_5G}" get_status 2>/dev/null || true)
		ap_status=$(printf '%s' "$hjson" | jq -r '.status // ""' 2>/dev/null || true)
		ap_cac=$(printf '%s' "$hjson" | jq -r '.dfs.cac_active // false' 2>/dev/null || echo "false")
		if [ -z "$ap_status" ] || [ "$ap_cac" != "true" ]; then
			local hglob_r g_st_r
			hglob_r=$(maxnet_ubus -t 2 call hostapd status 2>/dev/null || true)
			if [ -n "$hglob_r" ]; then
				g_st_r=$(printf '%s' "$hglob_r" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].state // ""' 2>/dev/null || true)
				[ -z "$ap_status" ] && [ -n "$g_st_r" ] && ap_status="$g_st_r"
				if [ "$g_st_r" = "DFS" ] || [ "$(printf '%s' "$hglob_r" | jq -r --arg ifn "$IF_5G" '.interfaces[$ifn].cac != null' 2>/dev/null || echo "false")" = "true" ]; then
					ap_cac="true"
				fi
			fi
		fi
	fi

	[ "$cur_ch" != "$sta_ch" ] && uci_changed=1
	[ "$cur_ht" != "$target_ht" ] && uci_changed=1
	local target_w
	target_w=$(htmode_to_width_mhz "$target_ht")
	# Only reload if live AP radio is actually mismatched or disabled (not merely because UCI lagged behind channel_follow)
	if [ "$ap_cac" = "true" ]; then
		# If AP is stuck in DFS CAC at 160 MHz without RADAR_BACKGROUND, reload down to target_ht; otherwise let CAC finish
		if [ "$target_w" -lt 160 ] && { [ "$ap_w" -ge 160 ] || [ "$cur_ht" = "HE160" ] || [ "$cur_ht" = "VHT160" ]; }; then
			need_reload=1
		fi
	elif [ "$ap_status" = "DISABLED" ]; then
		need_reload=1
	elif [ "$ap_status" = "ENABLED" ] && [ "$ap_ch" -gt 0 ] && { [ "$ap_ch" != "$sta_ch" ] || { [ "$ap_w" -gt 0 ] && [ "$ap_w" != "$target_w" ]; }; }; then
		need_reload=1
	elif [ -z "$ap_status" ] && [ "$uci_changed" -eq 1 ]; then
		need_reload=1
	fi

	if [ "$uci_changed" -eq 0 ] && [ "$need_reload" -eq 0 ]; then
		write_5g_diag_snapshot
		return 0
	fi

	if [ "$uci_changed" -eq 1 ]; then
		maxnet_uci set "wireless.${R5G_DEV}.channel=${sta_ch}" 2>/dev/null || true
		maxnet_uci set "wireless.${R5G_DEV}.htmode=${target_ht}" 2>/dev/null || true
		[ -z "$(maxnet_uci -q get "wireless.${R5G_DEV}.base_htmode" 2>/dev/null)" ] && \
			maxnet_uci set "wireless.${R5G_DEV}.base_htmode=${cur_base}" 2>/dev/null || true
		maxnet_uci commit wireless 2>/dev/null || true
	fi

	if [ "$need_reload" -eq 0 ]; then
		logger -t maxnet_wifi "Synced AP+STA UCI (${R5G_DEV}) to channel=${sta_ch} htmode=${target_ht} without reloading active link (upstream=${sta_w}MHz)" 2>/dev/null || true
		write_5g_diag_snapshot
		return 0
	fi

	local stamp_file="/tmp/maxnet_apsta_sync.stamp"
	local sync_hash="${cur_cc}|${sta_ch}|${target_ht}|${cur_he160}"
	local now_ts prev_hash="" prev_ts="0"
	now_ts=$(date +%s 2>/dev/null || echo 0)
	if [ -r "$stamp_file" ]; then
		prev_hash=$(cut -d'|' -f1-4 "$stamp_file" 2>/dev/null || true)
		prev_ts=$(sanitize_int "$(awk -F'|' '{print $5}' "$stamp_file" 2>/dev/null)" 0)
	fi
	if [ "$sync_hash" = "$prev_hash" ] && [ $((now_ts - prev_ts)) -lt 30 ]; then
		write_5g_diag_snapshot
		return 0
	fi
	printf '%s|%s\n' "$sync_hash" "$now_ts" > "$stamp_file" 2>/dev/null || true
	logger -t maxnet_wifi "Reconciled AP+STA 5GHz radio (${R5G_DEV}) to channel=${sta_ch} htmode=${target_ht} (upstream=${sta_w}MHz)" 2>/dev/null || true
	maxnet_wifi_reload >/dev/null 2>&1 || true
	schedule_5g_post_apply_verify
}

# Revalidate 5 GHz radio configuration when leaving Repeater/WISP mode -> Router/AP/Mesh
reconcile_radio_after_mode_leave() {
	get_wifi_driver_profile
	local cur_cc cur_ch cur_ht cur_base cur_he160 target_ht
	cur_cc=$(maxnet_uci -q get "wireless.${R5G_DEV}.country" 2>/dev/null || echo "US")
	cur_ch=$(maxnet_uci -q get "wireless.${R5G_DEV}.channel" 2>/dev/null || echo "auto")
	cur_ht=$(maxnet_uci -q get "wireless.${R5G_DEV}.htmode" 2>/dev/null || echo "HE80")
	cur_base=$(sanitize_base_htmode "$(maxnet_uci -q get "wireless.${R5G_DEV}.base_htmode" 2>/dev/null)" "HE80")
	cur_he160=$(maxnet_uci -q get "wireless.${R5G_DEV}.he160_enabled" 2>/dev/null || echo "0")

	target_ht="$cur_base"
	if [ "$cur_he160" = "1" ]; then
		local caps_json
		caps_json=$(probe_5g_reg_caps "$cur_cc" "$cur_ch")
		if [ "$(printf '%s' "$caps_json" | jq -r '.supports_160')" = "true" ] && \
		   { [ "$cur_ch" = "auto" ] || [ "$(printf '%s' "$caps_json" | jq -r '.channel_160_ok')" = "true" ]; }; then
			target_ht=$([ "$cur_base" = "VHT80" ] && echo "VHT160" || echo "HE160")
			clear_5g_fallback_state
		else
			local r_code r_msg
			r_code=$(printf '%s' "$caps_json" | jq -r '.reason_code // "REG_NO_160_SUPPORT"')
			r_msg=$(printf '%s' "$caps_json" | jq -r '.reason_message // "160 MHz not supported under active regulatory/channel; kept base bandwidth."')
			save_5g_fallback_state "$r_code" "$r_msg" "HE160" "$cur_base" "$cur_cc" "$cur_ch"
		fi
	else
		clear_5g_fallback_state
	fi

	if [ "$cur_ht" != "$target_ht" ]; then
		maxnet_uci set "wireless.${R5G_DEV}.htmode=${target_ht}" 2>/dev/null || true
		maxnet_uci commit wireless 2>/dev/null || true
	fi
}

# CLI dispatcher when invoked directly
case "${1:-}" in
	probe)
		probe_5g_reg_caps "${2:-}" "${3:-}"
		;;
	diag)
		read_5g_runtime_diag
		;;
	verify)
		verify_and_fallback_once
		;;
	verify-bg)
		schedule_5g_post_apply_verify
		;;
	reconcile-apsta)
		reconcile_apsta_radio_width
		;;
	reconcile-leave)
		reconcile_radio_after_mode_leave
		;;
esac
