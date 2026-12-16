#!/bin/sh
# ==============================================================================
# MAXNET UNIVERSAL OPENWRT PACKAGE & SERVICE DISCOVERY ENGINE
# Dynamically inspects APK / OPKG metadata, /etc/init.d, procd/ubus, UCI/config,
# and netifd VPN interfaces using /etc/maxnet_pkg_registry.json capabilities.
# Compatible with BusyBox ash, BusyBox awk, jq, ubus, apk, and opkg.
# ==============================================================================

PKG_REGISTRY_MAIN="/etc/maxnet_pkg_registry.json"
PKG_REGISTRY_LOCAL="/etc/maxnet_pkg_registry.local.json"
PKG_DISCOVER_CACHE="/tmp/maxnet_pkg_discovery.cache.json"

detect_pkg_manager() {
    if command -v apk >/dev/null 2>&1 && [ -f /lib/apk/db/installed ]; then
        echo "apk"
    elif command -v opkg >/dev/null 2>&1 && [ -f /usr/lib/opkg/status ]; then
        echo "opkg"
    elif command -v apk >/dev/null 2>&1; then
        echo "apk"
    elif command -v opkg >/dev/null 2>&1; then
        echo "opkg"
    else
        echo "none"
    fi
}

pkg_repo_cache_ready() {
    mgr="$1"
    if [ "$mgr" = "apk" ]; then
        for f in /var/cache/apk/APKINDEX.* /var/cache/apk/*.adb /etc/apk/cache/APKINDEX.* /etc/apk/cache/*.adb; do
            [ -s "$f" ] && return 0
        done
        return 1
    elif [ "$mgr" = "opkg" ]; then
        for f in /var/opkg-lists/* /tmp/opkg-lists/*; do
            [ -s "$f" ] && return 0
        done
        return 1
    fi
    return 1
}

pkg_repo_update() {
    mgr="${1:-$(detect_pkg_manager)}"
    if [ "$mgr" = "apk" ]; then
        timeout 90 apk update 2>&1
        return $?
    elif [ "$mgr" = "opkg" ]; then
        timeout 90 opkg update 2>&1
        return $?
    fi
    echo "No supported package manager found."
    return 1
}

# Build merged registry JSON (main + optional /etc/maxnet_pkg_registry.local.json)
load_pkg_registry_json() {
    local main_json="{}" local_json="{}"
    if [ -r "$PKG_REGISTRY_MAIN" ] && jq -e 'type == "object"' "$PKG_REGISTRY_MAIN" >/dev/null 2>&1; then
        main_json=$(cat "$PKG_REGISTRY_MAIN" 2>/dev/null)
    fi
    if [ -r "$PKG_REGISTRY_LOCAL" ] && jq -e 'type == "object"' "$PKG_REGISTRY_LOCAL" >/dev/null 2>&1; then
        local_json=$(cat "$PKG_REGISTRY_LOCAL" 2>/dev/null)
    fi
    jq -cn --argjson m "$main_json" --argjson l "$local_json" '
        {
          native_managed: ((($m.native_managed // []) + ($l.native_managed // [])) | unique),
          core_system_services: ((($m.core_system_services // []) + ($l.core_system_services // [])) | unique),
          packages: (($m.packages // {}) * ($l.packages // {}))
        }
    ' 2>/dev/null || echo '{"native_managed":[],"core_system_services":[],"packages":{}}'
}

is_init_enabled() {
    local sname="$1" rc tail
    [ -n "$sname" ] || return 1
    for rc in /etc/rc.d/S[0-9]*"$sname"; do
        [ -e "$rc" ] || continue
        tail="${rc##*/S}"
        while case "$tail" in [0-9]*) tail="${tail#?}" ;; *) false ;; esac; do :; done
        [ "$tail" = "$sname" ] && return 0
    done
    return 1
}

is_init_running() {
    local svc="$1" ubus_out="${2:-}" pid_f p comm
    [ -n "$svc" ] || return 1
    if [ -n "$ubus_out" ] || command -v ubus >/dev/null 2>&1; then
        [ -z "$ubus_out" ] && ubus_out=$(ubus -t 2 call service list 2>/dev/null || echo "{}")
        if printf '%s' "$ubus_out" | jq -e --arg s "$svc" '(.[$s].instances // {}) | to_entries | any(.value.running == true)' >/dev/null 2>&1; then
            return 0
        fi
    fi
    for pid_f in "/var/run/${svc}.pid" "/var/run/${svc}/${svc}.pid"; do
        if [ -r "$pid_f" ]; then
            IFS= read -r p < "$pid_f" 2>/dev/null || p=""
            case "$p" in ''|*[!0-9]*) p="" ;; esac
            [ -n "$p" ] && [ -d "/proc/$p" ] && return 0
        fi
    done
    for comm in /proc/[0-9]*/comm; do
        [ -r "$comm" ] || continue
        IFS= read -r p < "$comm" 2>/dev/null || p=""
        [ "$p" = "$svc" ] && return 0
    done
    return 1
}

collect_storage_json() {
    local target="/" root_vals tmp_vals
    [ -d /overlay ] && target="/overlay"
    root_vals=$(df -Pk "$target" 2>/dev/null | awk 'NR==2 { tot=$2+0; used=$3+0; avail=$4+0; pct=(tot>0 ? int((used*100)/tot + 0.5) : 0); printf "%d %d %d %d", tot, used, avail, pct; exit } END { if (NR < 2) printf "0 0 0 0" }')
    tmp_vals=$(df -Pk /tmp 2>/dev/null | awk 'NR==2 { tot=$2+0; used=$3+0; avail=$4+0; pct=(tot>0 ? int((used*100)/tot + 0.5) : 0); printf "%d %d %d %d", tot, used, avail, pct; exit } END { if (NR < 2) printf "0 0 0 0" }')
    set -- $root_vals $tmp_vals
    printf '{"mount":"%s","total_kb":%d,"used_kb":%d,"avail_kb":%d,"used_pct":%d,"tmp_total_kb":%d,"tmp_used_kb":%d,"tmp_avail_kb":%d,"tmp_used_pct":%d}\n' \
        "$target" "${1:-0}" "${2:-0}" "${3:-0}" "${4:-0}" "${5:-0}" "${6:-0}" "${7:-0}" "${8:-0}"
}

collect_system_metrics_json() {
    local prev_file="/tmp/maxnet_sys_cpu_prev" cpu_pct="0.0" load_avg="" tmp_pct="0"
    local _ u n s id io iq sq st _rest tot=0 idle=0 prev_tot=0 prev_idle=0 prev_pct="0.0" dtot didle
    read -r _ u n s id io iq sq st _rest < /proc/stat 2>/dev/null || true
    tot=$(( ${u:-0} + ${n:-0} + ${s:-0} + ${id:-0} + ${io:-0} + ${iq:-0} + ${sq:-0} + ${st:-0} ))
    idle=$(( ${id:-0} + ${io:-0} ))
    if [ -r "$prev_file" ]; then
        read -r prev_tot prev_idle prev_pct < "$prev_file" 2>/dev/null || true
    fi
    dtot=$((tot - ${prev_tot:-0}))
    didle=$((idle - ${prev_idle:-0}))
    if [ "${prev_tot:-0}" -gt 0 ] && [ "$dtot" -ge 30 ]; then
        cpu_pct=$(awk -v dt="$dtot" -v di="$didle" 'BEGIN { p=(dt>0 ? 100.0*(dt-di)/dt : 0); if(p<0)p=0; if(p>100)p=100; printf "%.1f", p }')
        printf '%s %s %s\n' "$tot" "$idle" "$cpu_pct" > "${prev_file}.tmp.$$" 2>/dev/null && mv -f "${prev_file}.tmp.$$" "$prev_file" 2>/dev/null || rm -f "${prev_file}.tmp.$$"
    elif [ "${prev_tot:-0}" -gt 0 ] && [ "$dtot" -ge 0 ]; then
        cpu_pct="${prev_pct:-0.0}"
    else
        cpu_pct=$(awk -v dt="$tot" -v di="$idle" 'BEGIN { p=(dt>0 ? 100.0*(dt-di)/dt : 0); if(p<0)p=0; if(p>100)p=100; printf "%.1f", p }')
        printf '%s %s %s\n' "$tot" "$idle" "$cpu_pct" > "${prev_file}.tmp.$$" 2>/dev/null && mv -f "${prev_file}.tmp.$$" "$prev_file" 2>/dev/null || rm -f "${prev_file}.tmp.$$"
    fi
    load_avg=$(awk '{printf "%s %s %s", $1, $2, $3}' /proc/loadavg 2>/dev/null || echo "0.00 0.00 0.00")
    tmp_pct=$(df -Pk /tmp 2>/dev/null | awk 'NR==2 { tot=$2+0; used=$3+0; printf "%d", (tot>0 ? int((used*100)/tot + 0.5) : 0); exit } END { if (NR < 2) printf "0" }')
    awk -v cp="$cpu_pct" -v la="$load_avg" -v tp="${tmp_pct:-0}" '
        /^MemTotal:/ { mt=$2+0 }
        /^MemFree:/ { mf=$2+0 }
        /^MemAvailable:/ { ma=$2+0 }
        /^SwapTotal:/ { st=$2+0 }
        /^SwapFree:/ { sf=$2+0 }
        END {
            if (ma == 0) ma = mf;
            mu = (mt > ma ? mt - ma : 0);
            su = (st > sf ? st - sf : 0);
            mp = (mt > 0 ? int((mu * 100) / mt + 0.5) : 0);
            zp = (st > 0 ? int((su * 100) / st + 0.5) : 0);
            printf "{\"cpu_pct\":%s,\"load_avg\":\"%s\",\"mem_total_kb\":%d,\"mem_avail_kb\":%d,\"mem_used_kb\":%d,\"mem_used_pct\":%d,\"swap_total_kb\":%d,\"swap_used_kb\":%d,\"zram_used_pct\":%d,\"tmp_used_pct\":%d}\n",
                (cp+0), la, mt, ma, mu, mp, st, su, zp, (tp+0)
        }' /proc/meminfo 2>/dev/null || echo '{"cpu_pct":0,"load_avg":"0.00 0.00 0.00","mem_total_kb":0,"mem_avail_kb":0,"mem_used_kb":0,"mem_used_pct":0,"swap_total_kb":0,"swap_used_kb":0,"zram_used_pct":0,"tmp_used_pct":0}'
}

is_protected_service() {
    svc="$1"
    reg_json="${2:-}"
    [ -z "$reg_json" ] && reg_json=$(load_pkg_registry_json)
    echo "$svc" | grep -Eq '^[a-zA-Z0-9._-]+$' || return 0
    [ "$svc" = "." ] || [ "$svc" = ".." ] && return 0
    if printf '%s' "$reg_json" | jq -e --arg s "$svc" '(.core_system_services // []) | index($s) != null' >/dev/null 2>&1; then
        return 0
    fi
    return 1
}

# Parse /lib/apk/db/installed OR /usr/lib/opkg/status + .list into normalized JSON array
# Output item schema per installed package:
# {name, version, origin, section, description, size_bytes, init_scripts:[], binaries:[], uci_configs:[], config_files:[], netifd_protos:[]}
collect_installed_pkg_metadata_json() {
    mgr="${1:-$(detect_pkg_manager)}"
    if [ "$mgr" = "apk" ] && [ -r /lib/apk/db/installed ]; then
        awk '
        function jesc(s) {
            gsub(/\\/, "\\\\\\\\", s)
            gsub(/"/, "\\\\\"", s)
            gsub(/\r/, "", s)
            gsub(/\t/, " ", s)
            gsub(/\n/, " ", s)
            return s
        }
        function emit_pkg(    out, i, sep) {
            if (pkg == "") return
            if (item_count > 0) printf ",\n"
            item_count++
            printf "{\"name\":\"%s\",\"version\":\"%s\",\"origin\":\"%s\",\"section\":\"%s\",\"description\":\"%s\",\"size_bytes\":%d",
                jesc(pkg), jesc(ver), jesc(orig), jesc(sect), jesc(desc), (isize + 0)

            printf ",\"init_scripts\":["
            sep = ""
            for (i = 1; i <= n_init; i++) { printf "%s\"%s\"", sep, jesc(inits[i]); sep = "," }
            printf "]"

            printf ",\"binaries\":["
            sep = ""
            for (i = 1; i <= n_bin; i++) { printf "%s\"%s\"", sep, jesc(bins[i]); sep = "," }
            printf "]"

            printf ",\"uci_configs\":["
            sep = ""
            for (i = 1; i <= n_uci; i++) { printf "%s\"%s\"", sep, jesc(ucis[i]); sep = "," }
            printf "]"

            printf ",\"config_files\":["
            sep = ""
            for (i = 1; i <= n_cfg; i++) { printf "%s\"%s\"", sep, jesc(cfgs[i]); sep = "," }
            printf "]"

            printf ",\"netifd_protos\":["
            sep = ""
            for (i = 1; i <= n_proto; i++) { printf "%s\"%s\"", sep, jesc(protos[i]); sep = "," }
            printf "]}"
        }
        function reset_pkg() {
            pkg = ""; ver = ""; orig = ""; sect = ""; desc = ""; isize = 0; cur_dir = ""
            n_init = 0; n_bin = 0; n_uci = 0; n_cfg = 0; n_proto = 0
            delete seen_init; delete seen_bin; delete seen_uci; delete seen_cfg; delete seen_proto
        }
        BEGIN {
            item_count = 0
            reset_pkg()
            print "["
        }
        /^[[:space:]]*$/ {
            emit_pkg()
            reset_pkg()
            next
        }
        /^P:/ { pkg = substr($0, 3); next }
        /^V:/ { ver = substr($0, 3); next }
        /^T:/ { desc = substr($0, 3); next }
        /^o:/ { orig = substr($0, 3); next }
        /^I:/ { isize = substr($0, 3) + 0; next }
        /^g:/ {
            line = substr($0, 3)
            if (match(line, /openwrt:section=[^ ]+/)) {
                sect = substr(line, RSTART + 16, RLENGTH - 16)
            }
            next
        }
        /^F:/ { cur_dir = substr($0, 3); next }
        /^R:/ {
            file = substr($0, 3)
            if (file == "") next
            full = (cur_dir != "" ? "/" cur_dir "/" file : "/" file)
            if (cur_dir == "etc/init.d" && file !~ /\./) {
                if (!(file in seen_init)) { seen_init[file] = 1; inits[++n_init] = file }
            } else if ((cur_dir == "usr/bin" || cur_dir == "usr/sbin" || cur_dir == "bin" || cur_dir == "sbin")) {
                if (!(full in seen_bin)) { seen_bin[full] = 1; bins[++n_bin] = full }
            } else if (cur_dir == "etc/config") {
                if (!(file in seen_uci)) { seen_uci[file] = 1; ucis[++n_uci] = file }
            } else if (cur_dir ~ /^lib\/netifd\/proto/ && file ~ /\.sh$/) {
                p = file
                sub(/\.sh$/, "", p)
                if (!(p in seen_proto)) { seen_proto[p] = 1; protos[++n_proto] = p }
            } else if (cur_dir ~ /^etc\// && cur_dir !~ /^etc\/(init\.d|rc\.d|hotplug\.d|uci-defaults|capabilities|apk|opkg)/) {
                if (file ~ /\.(conf|json|yaml|yml|toml|ini|cfg|ovpn)$/ || cur_dir != "etc") {
                    if (n_cfg < 12 && !(full in seen_cfg)) { seen_cfg[full] = 1; cfgs[++n_cfg] = full }
                }
            }
            next
        }
        END {
            emit_pkg()
            print "\n]"
        }
        ' /lib/apk/db/installed 2>/dev/null
        return 0
    fi

    if [ "$mgr" = "opkg" ] && [ -r /usr/lib/opkg/status ]; then
        awk '
        function jesc(s) {
            gsub(/\\/, "\\\\\\\\", s)
            gsub(/"/, "\\\\\"", s)
            gsub(/\r/, "", s)
            gsub(/\t/, " ", s)
            gsub(/\n/, " ", s)
            return s
        }
        function inspect_list(p,    lf, line, bn, dn, pr) {
            n_init = 0; n_bin = 0; n_uci = 0; n_cfg = 0; n_proto = 0
            delete seen_init; delete seen_bin; delete seen_uci; delete seen_cfg; delete seen_proto
            lf = "/usr/lib/opkg/info/" p ".list"
            while ((getline line < lf) > 0) {
                if (line ~ /^\/etc\/init\.d\/[^\/]+$/) {
                    bn = line; sub(/^.*\//, "", bn)
                    if (bn != "" && bn !~ /\./ && !(bn in seen_init)) { seen_init[bn] = 1; inits[++n_init] = bn }
                } else if (line ~ /^\/(usr\/)?(bin|sbin)\/[^\/]+$/) {
                    if (!(line in seen_bin)) { seen_bin[line] = 1; bins[++n_bin] = line }
                } else if (line ~ /^\/etc\/config\/[^\/]+$/) {
                    bn = line; sub(/^.*\//, "", bn)
                    if (bn != "" && !(bn in seen_uci)) { seen_uci[bn] = 1; ucis[++n_uci] = bn }
                } else if (line ~ /^\/lib\/netifd\/proto\/[^\/]+\.sh$/) {
                    pr = line; sub(/^.*\//, "", pr); sub(/\.sh$/, "", pr)
                    if (pr != "" && !(pr in seen_proto)) { seen_proto[pr] = 1; protos[++n_proto] = pr }
                } else if (line ~ /^\/etc\/.+\.(conf|json|yaml|yml|toml|ini|cfg|ovpn)$/) {
                    if (n_cfg < 12 && !(line in seen_cfg)) { seen_cfg[line] = 1; cfgs[++n_cfg] = line }
                }
            }
            close(lf)
        }
        function emit_pkg(    i, sep) {
            if (pkg == "" || status !~ /installed/) return
            inspect_list(pkg)
            if (item_count > 0) printf ",\n"
            item_count++
            printf "{\"name\":\"%s\",\"version\":\"%s\",\"origin\":\"\",\"section\":\"%s\",\"description\":\"%s\",\"size_bytes\":%d",
                jesc(pkg), jesc(ver), jesc(sect), jesc(desc), (isize + 0)
            printf ",\"init_scripts\":["
            sep = ""; for (i = 1; i <= n_init; i++) { printf "%s\"%s\"", sep, jesc(inits[i]); sep = "," }
            printf "],\"binaries\":["
            sep = ""; for (i = 1; i <= n_bin; i++) { printf "%s\"%s\"", sep, jesc(bins[i]); sep = "," }
            printf "],\"uci_configs\":["
            sep = ""; for (i = 1; i <= n_uci; i++) { printf "%s\"%s\"", sep, jesc(ucis[i]); sep = "," }
            printf "],\"config_files\":["
            sep = ""; for (i = 1; i <= n_cfg; i++) { printf "%s\"%s\"", sep, jesc(cfgs[i]); sep = "," }
            printf "],\"netifd_protos\":["
            sep = ""; for (i = 1; i <= n_proto; i++) { printf "%s\"%s\"", sep, jesc(protos[i]); sep = "," }
            printf "]}"
        }
        function reset_pkg() { pkg = ""; ver = ""; sect = ""; desc = ""; status = ""; isize = 0; in_desc = 0 }
        BEGIN { item_count = 0; reset_pkg(); print "[" }
        /^[[:space:]]*$/ { emit_pkg(); reset_pkg(); next }
        /^ / { if (in_desc) desc = desc " " substr($0, 2); next }
        { in_desc = 0 }
        /^Package:[ ]*/ { pkg = substr($0, index($0, ":") + 2); next }
        /^Version:[ ]*/ { ver = substr($0, index($0, ":") + 2); next }
        /^Section:[ ]*/ { sect = substr($0, index($0, ":") + 2); next }
        /^Status:[ ]*/ { status = substr($0, index($0, ":") + 2); next }
        /^Installed-Size:[ ]*/ { isize = substr($0, index($0, ":") + 2) + 0; next }
        /^Description:[ ]*/ { desc = substr($0, index($0, ":") + 2); in_desc = 1; next }
        END { emit_pkg(); print "\n]" }
        ' /usr/lib/opkg/status 2>/dev/null
        return 0
    fi

    echo "[]"
}

# Collect live runtime map:
# {ubus_services: <ubus service list>, enabled_inits: [...], existing_inits: [...], uci_configs: [...], vpn_ifaces: [...], uci_protos: [...], listen_ports: {pid: [ports]}}
collect_runtime_state_json() {
    local ubus_svcs="[]" enabled_inits="" existing_inits="" uci_cfgs="" vpn_ifaces="" uci_protos="" listen_ports="{}" running_bins="{}" bin_stats="{}" pid_stats="{}"

    if command -v ubus >/dev/null 2>&1; then
        ubus_svcs=$(ubus -t 2 call service list 2>/dev/null || echo "{}")
        printf '%s' "$ubus_svcs" | jq -e 'type == "object"' >/dev/null 2>&1 || ubus_svcs="{}"
    else
        ubus_svcs="{}"
    fi

    for s_path in /etc/init.d/*; do
        [ -f "$s_path" ] && [ -x "$s_path" ] || continue
        sname="${s_path##*/}"
        existing_inits="${existing_inits}${sname}
"
        if is_init_enabled "$sname"; then
            enabled_inits="${enabled_inits}${sname}
"
        fi
    done

    for c_path in /etc/config/*; do
        [ -f "$c_path" ] || continue
        cname="${c_path##*/}"
        uci_cfgs="${uci_cfgs}${cname}
"
    done

    # Check UCI global/main enabled='0' flags so UI can accurately distinguish disabled service configs
    uci_disabled_cfgs=""
    if command -v uci >/dev/null 2>&1; then
        for c_path in /etc/config/*; do
            [ -f "$c_path" ] || continue
            cname="${c_path##*/}"
            case "$cname" in network|wireless|firewall|dhcp|system|dropbear|uhttpd|fstab|luci|rpcd|ucitrack) continue ;; esac
            if grep -Eq "option[[:space:]]+enabled[[:space:]]+['\"]?0['\"]?" "$c_path" 2>/dev/null; then
                if ! grep -Eq "option[[:space:]]+enabled[[:space:]]+['\"]?1['\"]?" "$c_path" 2>/dev/null; then
                    uci_disabled_cfgs="${uci_disabled_cfgs}${cname}
"
                fi
            fi
        done
    fi

    # Active VPN / Tunnel netdevs (WireGuard wg*, OpenVPN tun*/tap*, ZeroTier zt*, sing-box/xray singtun*/utun*)
    vpn_ifaces=$(ip -o link show 2>/dev/null | awk -F': ' '{
        dev=$2; sub(/@.*/, "", dev)
        if (dev ~ /^(wg|tun|tap|zt|tailscale|singtun|utun|ppp|sstp|ipsec)/) {
            st = ($0 ~ /UP|LOWER_UP|UNKNOWN/) ? "up" : "down"
            print dev "\t" st
        }
    }')

    # Network UCI VPN interfaces (proto='wireguard', 'openconnect', 'sstp', 'vpnc', 'l2tp', etc.)
    if command -v uci >/dev/null 2>&1; then
        uci_protos=$(uci show network 2>/dev/null | awk -F"[.=']" '
            $3 == "proto" && ($5 ~ /^(wireguard|openconnect|sstp|vpnc|l2tp|pptp)$/) {
                print $2 "\t" $5
            }
        ')
    fi

    # Snapshot running processes with RSS (KB) and delta CPU% in a single lightweight pass
    local ps_dump="/tmp/maxnet_ps_dump.$$" proc_prev="/tmp/maxnet_proc_cpu_prev.tsv" proc_next="/tmp/maxnet_proc_cpu_prev.tsv.tmp.$$" proc_meta_json
    ps w 2>/dev/null > "$ps_dump" || : > "$ps_dump"
    proc_meta_json=$(awk -v prev_file="$proc_prev" -v next_file="$proc_next" -v ps_file="$ps_dump" '
        function jesc(s) {
            gsub(/\\/, "\\\\\\\\", s); gsub(/"/, "\\\\\"", s); gsub(/\r/, "", s); return s
        }
        BEGIN {
            prev_tot = 0
            mem_tot_kb = 0
            while ((getline mi_l < "/proc/meminfo") > 0) {
                if (mi_l ~ /^MemTotal:/) { split(mi_l, ma, /[ \t]+/); mem_tot_kb = ma[2] + 0; break }
            }
            close("/proc/meminfo")
            while ((getline line < prev_file) > 0) {
                split(line, pf, "\t")
                if (pf[1] == "SYS") { prev_tot = pf[2] + 0 }
                else if (pf[1] + 0 > 0) {
                    old_ticks[pf[1] + 0] = pf[2] + 0
                    old_pct[pf[1] + 0] = pf[3] + 0
                }
            }
            close(prev_file)

            tot_jiffies = 0
            if ((getline s0 < "/proc/stat") > 0) {
                split(s0, stf, /[ \t]+/)
                tot_jiffies = stf[2] + stf[3] + stf[4] + stf[5] + stf[6] + stf[7] + stf[8] + stf[9]
            }
            close("/proc/stat")

            while ((getline line < ps_file) > 0) {
                n = split(line, f, /[ \t]+/)
                idx = 1; while (idx <= n && f[idx] == "") idx++
                p = f[idx] + 0
                if (p <= 0) continue
                cmd = ""; bn = ""
                for (i = idx + 4; i <= n; i++) {
                    tok = f[i]
                    if (tok ~ /^\// || (i == idx + 4 && tok !~ /^\[/)) {
                        gsub(/[\{\}]/, "", tok)
                        tb = tok; sub(/^.*\//, "", tb)
                        if (cmd == "" && tb != "" && tb != "ash" && tb != "sh" && tb != "ps" && tb != "awk" && tb != "ujail") {
                            cmd = tok; bn = tb
                        } else if ((bn == "sh" || bn == "ash" || bn == "ujail") && tb != "" && tok ~ /^\//) {
                            cmd = tok; bn = tb
                        }
                    }
                }
                if (bn != "") { ps_cmd[p] = cmd; ps_bin[p] = bn }

                st_f = "/proc/" p "/status"
                got_st = 0
                while ((getline st_l < st_f) > 0) {
                    got_st = 1
                    if (st_l ~ /^Name:/) { split(st_l, a, /[ \t]+/); comm[p] = a[2] }
                    else if (st_l ~ /^VmRSS:/) { split(st_l, a, /[ \t]+/); rss[p] = a[2] + 0 }
                }
                close(st_f)
                if (!got_st) { delete ps_cmd[p]; delete ps_bin[p]; continue }

                stat_f = "/proc/" p "/stat"
                if ((getline sl < stat_f) > 0) {
                    sub(/.*\) /, "", sl)
                    split(sl, sf, " ")
                    ppid[p] = sf[2] + 0
                    ticks[p] = sf[12] + sf[13]
                    start_ticks[p] = sf[20] + 0
                    if (ppid[p] > 0) {
                        ch_list[ppid[p]] = (ch_list[ppid[p]] ? ch_list[ppid[p]] "," p : p)
                    }
                    seen_pid[p] = 1
                }
                close(stat_f)
            }
            close(ps_file)

            dtot = tot_jiffies - prev_tot
            use_prev_hold = (prev_tot > 0 && dtot >= 0 && dtot < 40) ? 1 : 0
            for (p in seen_pid) {
                if (!use_prev_hold) {
                    if (prev_tot > 0 && dtot >= 40 && (p in old_ticks)) {
                        dp = ticks[p] - old_ticks[p]
                        cp = (dp > 0 ? (dp * 100.0) / dtot : 0.0)
                        if (cp > 100.0) cp = 100.0
                    } else {
                        cp = (tot_jiffies > 0 && ticks[p] > 0 ? (ticks[p] * 100.0) / tot_jiffies : 0.0)
                    }
                } else {
                    cp = (p in old_pct ? old_pct[p] : 0.0)
                }
                pct[p] = cp
            }

            if (!use_prev_hold) {
                printf "SYS\t%d\t0\n", tot_jiffies > next_file
                for (p in seen_pid) printf "%d\t%d\t%.1f\n", p, ticks[p] + 0, pct[p] > next_file
                close(next_file)
            }

            for (p in seen_pid) {
                tr = rss[p] + 0; tc = pct[p] + 0.0
                if (p in ch_list) {
                    nc = split(ch_list[p], c1, ",")
                    for (i = 1; i <= nc; i++) {
                        cp1 = c1[i] + 0
                        tr += rss[cp1] + 0; tc += pct[cp1] + 0.0
                        if (cp1 in ch_list) {
                            nc2 = split(ch_list[cp1], c2, ",")
                            for (j = 1; j <= nc2; j++) {
                                cp2 = c2[j] + 0
                                tr += rss[cp2] + 0; tc += pct[cp2] + 0.0
                            }
                        }
                    }
                }
                tree_rss[p] = tr
                tree_pct[p] = (tc > 100.0 ? 100.0 : tc)
            }

            for (p in ps_bin) {
                bn = ps_bin[p]; cm = ps_cmd[p]
                if (bn == "" || bn == "ps" || bn == "awk" || bn == "grep") continue
                if (!(bn in bin_pid)) { bin_pid[bn] = p }
                bin_rss[bn] += rss[p] + 0
                bin_cpu[bn] += pct[p] + 0.0
                if ((start_ticks[p] + 0) > (bin_start[bn] + 0)) bin_start[bn] = start_ticks[p] + 0
                bin_cnt[bn]++
                if (cm != "") {
                    if (!(cm in bin_pid)) { bin_pid[cm] = p }
                    bin_rss[cm] += rss[p] + 0
                    bin_cpu[cm] += pct[p] + 0.0
                    if ((start_ticks[p] + 0) > (bin_start[cm] + 0)) bin_start[cm] = start_ticks[p] + 0
                    bin_cnt[cm]++
                }
            }

            printf "{\"running_bins\":{"
            sep = ""
            for (k in bin_pid) {
                printf "%s\"%s\":%d", sep, jesc(k), bin_pid[k]
                sep = ","
            }
            printf "},\"bin_stats\":{"
            sep = ""
            for (k in bin_pid) {
                c_val = (bin_cpu[k] > 100.0 ? 100.0 : bin_cpu[k])
                m_val = (mem_tot_kb > 0 ? ((bin_rss[k] + 0) * 100.0) / mem_tot_kb : 0.0)
                if (m_val > 100.0) m_val = 100.0
                printf "%s\"%s\":{\"pid\":%d,\"count\":%d,\"rss_kb\":%d,\"mem_pct\":%.1f,\"cpu_pct\":%.1f,\"start_ticks\":%.0f}", sep, jesc(k), bin_pid[k], bin_cnt[k], bin_rss[k] + 0, m_val, c_val, bin_start[k] + 0
                sep = ","
            }
            printf "},\"pid_stats\":{"
            sep = ""
            for (p in seen_pid) {
                if ((rss[p] + 0) > 0 || (tree_rss[p] + 0) > 0) {
                    pm = (mem_tot_kb > 0 ? ((rss[p] + 0) * 100.0) / mem_tot_kb : 0.0)
                    tm = (mem_tot_kb > 0 ? ((tree_rss[p] + 0) * 100.0) / mem_tot_kb : 0.0)
                    if (pm > 100.0) pm = 100.0
                    if (tm > 100.0) tm = 100.0
                    printf "%s\"%d\":{\"rss_kb\":%d,\"mem_pct\":%.1f,\"cpu_pct\":%.1f,\"tree_rss_kb\":%d,\"tree_mem_pct\":%.1f,\"tree_cpu_pct\":%.1f,\"start_ticks\":%.0f,\"name\":\"%s\"}",
                        sep, p, rss[p] + 0, pm, pct[p] + 0.0, tree_rss[p] + 0, tm, tree_pct[p] + 0.0, start_ticks[p] + 0, jesc(comm[p])
                    sep = ","
                }
            }
            printf "}}\n"
        }
    ' /dev/null 2>/dev/null || echo '{"running_bins":{},"bin_stats":{},"pid_stats":{}}')
    rm -f "$ps_dump" 2>/dev/null || true
    [ -s "$proc_next" ] && mv -f "$proc_next" "$proc_prev" 2>/dev/null || rm -f "$proc_next" 2>/dev/null || true
    printf '%s' "$proc_meta_json" | jq -e 'type == "object"' >/dev/null 2>&1 || proc_meta_json='{"running_bins":{},"bin_stats":{},"pid_stats":{}}'
    running_bins=$(printf '%s' "$proc_meta_json" | jq -c '.running_bins // {}' 2>/dev/null || echo "{}")
    bin_stats=$(printf '%s' "$proc_meta_json" | jq -c '.bin_stats // {}' 2>/dev/null || echo "{}")
    pid_stats=$(printf '%s' "$proc_meta_json" | jq -c '.pid_stats // {}' 2>/dev/null || echo "{}")

    # Listening TCP ports mapped both by PID string (avoids 15-char comm truncation) AND proc name
    listen_ports=$(netstat -tulnp 2>/dev/null | awk '
        $1 ~ /^tcp/ && $6 == "LISTEN" && $7 ~ /^[0-9]+\// {
            split($4, addr, ":"); port = addr[length(addr)] + 0
            split($7, pinfo, "/"); pid = pinfo[1] + 0; proc = pinfo[2]
            if (port > 0 && pid > 0) print pid "\t" proc "\t" port
        }
    ' | jq -Rn '
        [inputs | split("\t") | select(length >= 3) | {k1: .[0], k2: .[1], port: (.[2] | tonumber)}]
        | (map({k: .k1, p: .port}) + map({k: .k2, p: .port}))
        | group_by(.k)
        | map({key: .[0].k, value: ([.[].p] | unique)})
        | from_entries
    ' 2>/dev/null || echo "{}")
    printf '%s' "$listen_ports" | jq -e 'type == "object"' >/dev/null 2>&1 || listen_ports="{}"

    jq -cn \
        --argjson ubus "$ubus_svcs" \
        --arg existing "$existing_inits" \
        --arg enabled "$enabled_inits" \
        --arg uci_cfgs "$uci_cfgs" \
        --arg uci_disabled "$uci_disabled_cfgs" \
        --arg vpn_ifaces "$vpn_ifaces" \
        --arg uci_protos "$uci_protos" \
        --argjson running_bins "$running_bins" \
        --argjson bin_stats "$bin_stats" \
        --argjson pid_stats "$pid_stats" \
        --argjson listen_ports "$listen_ports" \
        '{
          ubus: $ubus,
          existing_inits: ($existing | split("\n") | map(select(length > 0))),
          enabled_inits: ($enabled | split("\n") | map(select(length > 0))),
          uci_configs: ($uci_cfgs | split("\n") | map(select(length > 0))),
          uci_disabled_configs: ($uci_disabled | split("\n") | map(select(length > 0))),
          vpn_ifaces: ($vpn_ifaces | split("\n") | map(select(length > 0) | split("\t") | {name: .[0], up: (.[1] == "up")})),
          uci_protos: ($uci_protos | split("\n") | map(select(length > 0) | split("\t") | {iface: .[0], proto: .[1]})),
          running_bins: $running_bins,
          bin_stats: $bin_stats,
          pid_stats: $pid_stats,
          listen_ports: $listen_ports
        }' 2>/dev/null
}

# Lightweight real-time stats endpoint (~25ms) for live CPU/RAM polling without reparsing packages
collect_live_stats_json() {
    local rt_json stor_json sys_json
    stor_json=$(collect_storage_json)
    sys_json=$(collect_system_metrics_json)
    rt_json=$(collect_runtime_state_json)
    jq -cn \
        --argjson storage "$stor_json" \
        --argjson system "$sys_json" \
        --argjson rt "$rt_json" \
        '{
          status: "ok",
          storage: $storage,
          system: $system,
          ubus: ($rt.ubus // {}),
          bin_stats: ($rt.bin_stats // {}),
          pid_stats: ($rt.pid_stats // {}),
          vpn_ifaces: ($rt.vpn_ifaces // []),
          listen_ports: ($rt.listen_ports // {})
        }' 2>/dev/null
}

# Full discovery engine returning:
# { status, pkg_manager, repo_cached, installed_count, integrations:[...], services:[...], vpns:[...], summary:{...} }
discover_packages_json() {
    local mgr repo_cached pkgs_file reg_file rt_file stor_json sys_json
    mgr=$(detect_pkg_manager)
    repo_cached=false
    pkg_repo_cache_ready "$mgr" && repo_cached=true

    stor_json=$(collect_storage_json)
    sys_json=$(collect_system_metrics_json)

    pkgs_file="/tmp/maxnet_pkg_meta.$$.json"
    reg_file="/tmp/maxnet_pkg_reg.$$.json"
    rt_file="/tmp/maxnet_pkg_rt.$$.json"

    load_pkg_registry_json > "$reg_file" 2>/dev/null || echo '{}' > "$reg_file"
    [ -s "$reg_file" ] || echo '{}' > "$reg_file"

    collect_installed_pkg_metadata_json "$mgr" > "$pkgs_file" 2>/dev/null || echo '[]' > "$pkgs_file"
    [ -s "$pkgs_file" ] || echo '[]' > "$pkgs_file"

    collect_runtime_state_json > "$rt_file" 2>/dev/null || true
    [ -s "$rt_file" ] || printf '%s\n' '{"ubus":{},"existing_inits":[],"enabled_inits":[],"uci_configs":[],"vpn_ifaces":[],"uci_protos":[],"running_bins":{},"bin_stats":{},"pid_stats":{},"listen_ports":{}}' > "$rt_file"

    jq -cn \
        --arg mgr "$mgr" \
        --argjson repo_cached "$repo_cached" \
        --argjson storage "$stor_json" \
        --argjson system "$sys_json" \
        --slurpfile pkgs_arr "$pkgs_file" \
        --slurpfile reg_arr "$reg_file" \
        --slurpfile rt_arr "$rt_file" \
        '
        ($pkgs_arr[0] // []) as $pkgs |
        ($reg_arr[0] // {}) as $reg |
        ($rt_arr[0] // {}) as $rt |
        def is_native_pkg($p):
            (($reg.native_managed // []) | index($p.name)) != null;

        def is_core_svc($s):
            ($s != null) and (($reg.core_system_services // []) | index($s)) != null;

        def has_any($hay; $needles):
            ($hay | ascii_downcase) as $h |
            any($needles[]; . as $n | ($h | contains($n)));

        def is_unsupported_pkg($p; $r):
            if $r != null then false
            elif (($p.init_scripts | length) > 0) or (($p.netifd_protos | length) > 0) then false
            elif (($p.name | startswith("kmod-"))
                  or ($p.name | startswith("lib"))
                  or ($p.name | startswith("luci-i18n-"))
                  or ($p.name | startswith("luci-lib-"))
                  or (["base-files","kernel","libc","libgcc","libstdcpp","terminfo","zoneinfo"] | index($p.name) != null)) then true
            elif (($p.binaries | length) == 0) and (($p.uci_configs | length) == 0) and (($p.config_files | length) == 0) then true
            else false
            end;

        def infer_category($p; $r; $init_svc; $unsupported):
            if $r != null and ($r.category // "") != "" then $r.category
            elif $unsupported then "library"
            elif (($p.netifd_protos | any(has_any(.; ["wireguard","openconnect","sstp","vpnc","l2tp","pptp"])))
                  or has_any($p.name; ["vpn","wireguard","zerotier","cloudflared","sing-box","xray","shadowsocks","v2ray","tinc","ipsec","strongswan","openconnect","tailscale","frpc"])
                  or ($p.name == "tor")
                  or has_any(($p.section // ""); ["vpn","tunnel"])
                  or has_any(($p.description // ""); ["wireguard","openvpn","zerotier","cloudflare tunnel","ipsec tunnel","vpn client","vpn server","vpn daemon","vpn tunnel","virtual private network"])) then "vpn"
            elif $init_svc != "" then "service"
            elif (has_any(($p.section // ""); ["net","routing","admin"]) or ($p.binaries | any(contains("/sbin/")))) then "network"
            else "tool"
            end;

        def pick_web_port($ports; $reg_port):
            ([80,443,3000,8000,8080,8081,8443,8888,9000,9090,9091]) as $http_ports |
            if ($reg_port > 0 and (($ports | index($reg_port)) != null)) then $reg_port
            elif ($reg_port > 0) then $reg_port
            else (($ports | map(select(. as $pt | ($http_ports | index($pt)) != null)) | .[0]) // 0)
            end;

        def build_item($p):
            ($reg.packages[$p.name] // null) as $raw_r |
            (if $raw_r != null and ($raw_r.merge_into // "") != "" then
                (($reg.packages | to_entries | map(select(.value.id == $raw_r.merge_into)) | .[0].value) // $raw_r)
             else $raw_r end) as $r |
            (is_native_pkg($p)) as $native_pkg |
            ((($p.init_scripts | map(select(($rt.existing_inits | index(.)) != null)) | .[0]) // "") as $detected_init |
             (if ($r != null and ($r.init_script // "") != "" and (($rt.existing_inits | index($r.init_script)) != null)) then $r.init_script else $detected_init end)) as $init_svc |
            (is_core_svc($init_svc)) as $core_svc |
            (($native_pkg or $core_svc) and ($r == null)) as $native_flag |
            (if $native_pkg then true else ($core_svc and ($r == null)) end) as $is_native |
            (is_unsupported_pkg($p; $r)) as $unsupported |
            (infer_category($p; $r; $init_svc; $unsupported)) as $category |
            (if ($r != null and ($r.id // "") != "") then $r.id
             elif $init_svc != "" then $init_svc
             else $p.name end) as $canon_id |
            (if ($r != null and ($r.name // "") != "") then $r.name else $p.name end) as $display_name |
            (if ($r != null and ($r.uci_package // "") != "") then $r.uci_package
             else ($p.uci_configs[0] // "") end) as $uci_pkg |
            ((if $init_svc != "" then ($rt.ubus[$init_svc] // null) else null end)) as $ubus_entry |
            (($ubus_entry != null) and (($ubus_entry.instances // {}) | to_entries | any(.value.running == true))) as $ubus_running |
            ((if $ubus_running then (($ubus_entry.instances // {}) | to_entries | map(select(.value.running == true) | .value.pid) | .[0] // 0) else 0 end)) as $ubus_pid |
            ((if ($ubus_pid == 0 and $init_svc != "" and ($core_svc | not) and ($is_native | not)) then
                (($p.binaries | map($rt.running_bins[.] // 0) | map(select(. > 0)) | .[0]) // ($rt.running_bins[$init_svc] // 0) // 0)
              else 0 end)) as $proc_pid |
            ((if $ubus_pid > 0 then $ubus_pid else $proc_pid end)) as $pid |
            (($r != null and ($r.vpn_proto // "") != "" and (($rt.uci_protos | any(.proto == $r.vpn_proto))))
             or ($p.netifd_protos | any(. as $pr | ($rt.uci_protos | any(.proto == $pr))))) as $proto_configured |
            ((if ($r != null and ($r.vpn_interface_prefix // "") != "") then
                ($rt.vpn_ifaces | map(select(.name | startswith($r.vpn_interface_prefix))))
              elif $category == "vpn" then
                ($rt.vpn_ifaces | map(select((.name | ascii_downcase) | contains($canon_id | ascii_downcase))))
              else [] end)) as $matched_ifaces |
            (($matched_ifaces | any(.up == true))) as $vpn_iface_up |
            (($ubus_running or ($proc_pid > 0) or $vpn_iface_up)) as $running |
            (($init_svc != "" and (($rt.enabled_inits | index($init_svc)) != null)) or $proto_configured) as $enabled |
            ((($p.uci_configs | any(. as $u | ($rt.uci_configs | index($u)) != null))
              or ($uci_pkg != "" and (($rt.uci_configs | index($uci_pkg)) != null))
              or (($p.config_files | length) > 0)
              or ($r != null and (($r.config_files // []) | length > 0))
              or $proto_configured)) as $configured |
            (($init_svc != "" and ($core_svc | not) and ($is_native | not))) as $manageable |
            ($uci_pkg != "" and (($rt.uci_disabled_configs // [] | index($uci_pkg)) != null)) as $uci_disabled |
            ((if $pid > 0 then ($rt.listen_ports[($pid | tostring)] // []) else [] end) + ($rt.listen_ports[$init_svc] // []) + ($rt.listen_ports[$p.name] // [])) as $cand_ports |
            pick_web_port($cand_ports; ($r.default_port // 0)) as $web_port |
            (
              ([$init_svc, $p.name] + ($p.binaries // []))
              | map($rt.bin_stats[.] // null)
              | map(select(. != null))
              | .[0]
            ) as $bstat |
            (if $pid > 0 then ($rt.pid_stats[($pid | tostring)] // null) else null end) as $pstat |
            (
              if ($bstat != null and $pstat != null) then
                (if ($pstat.tree_rss_kb // 0) >= ($bstat.rss_kb // 0) then $pstat.tree_rss_kb else $bstat.rss_kb end)
              elif ($pstat != null) then ($pstat.tree_rss_kb // $pstat.rss_kb // 0)
              elif ($bstat != null) then ($bstat.rss_kb // 0)
              else 0 end
            ) as $rss_kb |
            (
              if ($bstat != null and $pstat != null) then
                (if ($pstat.tree_cpu_pct // 0) >= ($bstat.cpu_pct // 0) then $pstat.tree_cpu_pct else $bstat.cpu_pct end)
              elif ($pstat != null) then ($pstat.tree_cpu_pct // $pstat.cpu_pct // 0)
              elif ($bstat != null) then ($bstat.cpu_pct // 0)
              else 0 end
            ) as $cpu_pct |
            (
              if ($bstat != null and $pstat != null) then
                (if ($pstat.tree_rss_kb // 0) >= ($bstat.rss_kb // 0) then ($pstat.tree_mem_pct // 0) else ($bstat.mem_pct // 0) end)
              elif ($pstat != null) then ($pstat.tree_mem_pct // $pstat.mem_pct // 0)
              elif ($bstat != null) then ($bstat.mem_pct // 0)
              elif (($system.mem_total_kb // 0) > 0 and $rss_kb > 0) then (((($rss_kb * 1000) / $system.mem_total_kb) | round) / 10)
              else 0 end
            ) as $mem_pct |
            (if $pstat != null then ($pstat.start_ticks // 0) elif $bstat != null then ($bstat.start_ticks // 0) else 0 end) as $start_ticks |
            (if $is_native then "native"
             elif $unsupported then "unsupported"
             elif $running then "running"
             elif $enabled then "enabled"
             elif $configured then "configured"
             else "installed" end) as $lifecycle |
            (
              ((if $manageable then ["service_control"] else [] end)) +
              ((if $web_port > 0 then ["web_ui"] else [] end)) +
              ((if $category == "vpn" then ["vpn_tunnel"] else [] end)) +
              ((if ($p.netifd_protos | length) > 0 or ($r != null and ($r.vpn_proto // "") != "") then ["vpn_proto"] else [] end)) +
              ((if $uci_pkg != "" then ["config_uci"] else [] end)) +
              ((if ($p.binaries | length) > 0 then ["cli_tool"] else [] end)) +
              (($r.capabilities // []))
            | unique) as $caps |
            {
              id: $canon_id,
              package: $p.name,
              packages: [$p.name],
              name: $display_name,
              version: $p.version,
              section: $p.section,
              origin: $p.origin,
              description: $p.description,
              size_bytes: ($p.size_bytes // 0),
              category: $category,
              lifecycle_state: $lifecycle,
              installed: true,
              configured: $configured,
              enabled: $enabled,
              uci_disabled: $uci_disabled,
              running: $running,
              manageable: $manageable,
              unsupported: $unsupported,
              native: $is_native,
              init_script: $init_svc,
              uci_package: $uci_pkg,
              binaries: $p.binaries,
              config_files: ((($p.config_files // []) + (if $uci_pkg != "" then ["/etc/config/" + $uci_pkg] else [] end) + (($r.config_files // []))) | unique),
              netifd_protos: $p.netifd_protos,
              vpn_interfaces: ($matched_ifaces | map(.name)),
              pid: $pid,
              rss_kb: $rss_kb,
              mem_pct: $mem_pct,
              cpu_pct: $cpu_pct,
              start_ticks: $start_ticks,
              proc_bins: (([$init_svc, $p.name] + ($p.binaries // [])) | map(select(. != "" and . != null)) | unique),
              web_ui_port: $web_port,
              web_ui_path: ($r.web_ui_path // "/"),
              capabilities: $caps,
              registered: ($r != null)
            };

        ($pkgs | map(build_item(.))) as $raw_items |

        # Deduplicate companion packages sharing canonical id (e.g. transmission-daemon + transmission-web)
        ($raw_items
          | group_by(.id)
          | map(
              (map(select(.manageable or .registered)) | .[0]) // .[0] as $primary |
              $primary + {
                packages: (map(.packages[]) | unique),
                binaries: (map(.binaries[]) | unique),
                config_files: (map(.config_files[]) | unique),
                netifd_protos: (map(.netifd_protos[]) | unique),
                vpn_interfaces: (map(.vpn_interfaces[]) | unique),
                capabilities: (map(.capabilities[]) | unique),
                proc_bins: (map(.proc_bins[]) | unique),
                size_bytes: ([.[].size_bytes // 0] | add // 0),
                rss_kb: ([.[].rss_kb // 0] | max // 0),
                mem_pct: ([.[].mem_pct // 0] | max // 0),
                cpu_pct: ([.[].cpu_pct // 0] | max // 0),
                start_ticks: ([.[].start_ticks // 0] | max // 0),
                running: any(.running),
                enabled: any(.enabled),
                uci_disabled: any(.uci_disabled),
                configured: any(.configured),
                manageable: any(.manageable),
                native: any(.native),
                unsupported: all(.unsupported),
                web_ui_port: (map(.web_ui_port) | max // 0)
              } | . + {
                lifecycle_state: (
                  if .native then "native"
                  elif .unsupported then "unsupported"
                  elif .running then "running"
                  elif .enabled then "enabled"
                  elif .configured then "configured"
                  else "installed" end
                )
              }
            )
          | sort_by((if .running then 0 elif .enabled then 1 elif .manageable then 2 else 3 end), .name)
        ) as $deduped |

        # Native/built-in active router services with real live CPU%, RAM RSS & friendly descriptions
        ({
          "maxnet_wsd": { name: "MAXNET WebUI & Proxy", cat: "system", page: "", bins: ["maxnet_wsd"], desc: "Main dashboard web server, real-time telemetry and USB/ADB proxy" },
          "dufs": { name: "Personal Cloud (DuFS)", cat: "storage", page: "acc-smb-storage", bins: ["dufs"], desc: "Web file browser, upload/delete manager and share links (:5000)" },
          "samba4": { name: "Samba 4 File Share", cat: "storage", page: "acc-smb-storage", bins: ["smbd", "nmbd"], desc: "Windows, Mac & Android SMB local network folder sharing" },
          "wsdd2": { name: "Windows Share Discovery", cat: "storage", page: "acc-smb-storage", bins: ["wsdd2"], desc: "Makes router SMB shared drives auto-appear in Windows Explorer" },
          "maxnet_storage": { name: "USB Storage Manager", cat: "storage", page: "acc-smb-storage", bins: ["maxnet_storage_manager.sh"], desc: "Auto-mounts USB pendrives and SSD/HDD drives with safe eject" },
          "tailscale": { name: "Tailscale VPN & Funnel", cat: "vpn", page: "acc-tailscale", bins: ["tailscaled"], desc: "Zero-config remote mesh VPN and public HTTPS Funnel gateway" },
          "dnsmasq": { name: "DNS & DHCP Server", cat: "network", page: "acc-network", bins: ["dnsmasq"], desc: "Assigns IPv4 addresses to LAN/Wi-Fi devices and resolves domains" },
          "odhcpd": { name: "IPv6 & Prefix Relay", cat: "network", page: "acc-network", bins: ["odhcpd"], desc: "Distributes public IPv6 prefixes and router advertisements on LAN" },
          "uhttpd": { name: "Router CGI Web Server", cat: "system", page: "", bins: ["uhttpd"], desc: "Executes internal router settings & diagnostic CGI endpoints" },
          "dropbear": { name: "SSH Secure Shell", cat: "system", page: "acc-security", bins: ["dropbear"], desc: "Encrypted terminal remote login service (port 22)" },
          "ttyd": { name: "Web Root Terminal", cat: "system", page: "acc-terminal-cli", bins: ["ttyd"], desc: "In-browser interactive root command console" },
          "wpad": { name: "Wi-Fi Radio Manager (WPAD)", cat: "network", page: "acc-wifi", bins: ["hostapd", "wpa_supplicant", "wpad"], desc: "Runs 2.4 GHz / 5 GHz Wi-Fi APs, WPA3 security and repeater STA" },
          "relayd": { name: "Repeater Bridge (relayd)", cat: "network", page: "acc-opmode", bins: ["relayd"], desc: "Forwards LAN/ARP traffic transparently in Wireless Repeater mode" },
          "sqm": { name: "SQM Bufferbloat QoS", cat: "network", page: "acc-gaming", bins: ["sqm"], desc: "Smart packet queueing for low gaming ping and smooth video calls" },
          "multilinkd": { name: "Multi-WAN Failover", cat: "network", page: "acc-usb-wan", bins: ["multilinkd.sh"], desc: "Monitors and switches between Ethernet, Wi-Fi and USB WAN links" },
          "usb_tether_watchdog": { name: "USB 5G Tether Watchdog", cat: "network", page: "acc-usb-wan", bins: ["usb_tether_watchdog.sh"], desc: "Keeps Android USB RNDIS/NCM cellular internet stable and fast" },
          "maxnet_devices": { name: "USB & ADB Device Manager", cat: "system", page: "acc-adb-device", bins: ["maxnet_device_daemon.sh"], desc: "Manages connected USB phones, virtual 10.200.0.x IPs and ADB LAN" },
          "maxnet_health_watchdog": { name: "System Health Watchdog", cat: "system", page: "acc-logs", bins: ["maxnet_health_watchdog.sh"], desc: "Auto-recovers core router daemons, OOM limits and repeater IPv6" },
          "maxnet_alert_monitor": { name: "Alert & Webhook Monitor", cat: "system", page: "acc-notifications", bins: ["maxnet_alert_monitor.sh"], desc: "Monitors router events for WebUI alerts and Telegram/Discord bots" },
          "phone_telemetry": { name: "5G Phone Telemetry", cat: "system", page: "acc-adb-device", bins: ["phone_telemetry_poller.sh"], desc: "Fetches phone battery, temperature, carrier and 5G signal via ADB" },
          "pppoe-server": { name: "PPPoE Broadband Server", cat: "network", page: "acc-pppoe", bins: ["pppoe-server"], desc: "Local ISP-style PPPoE server for downstream wired clients" },
          "avahi-daemon": { name: "mDNS (.local) Discovery", cat: "network", page: "acc-network", bins: ["avahi-daemon"], desc: "Broadcasts local router hostname for .local resolution" },
          "cron": { name: "Scheduled Tasks (Cron)", cat: "system", page: "", bins: ["crond"], desc: "Runs scheduled reboots and automated background jobs" },
          "led_internet_monitor": { name: "Front LED Status Monitor", cat: "system", page: "", bins: ["led_internet_monitor.sh"], desc: "Controls front router indicator LEDs from internet connectivity" }
        }) as $builtin_map |

        ($builtin_map | to_entries | map(
          .key as $svc_id |
          .value as $meta |
          select(($rt.existing_inits | index($svc_id)) != null) |
          ($rt.ubus[$svc_id] // null) as $ub |
          (($ub != null) and (($ub.instances // {}) | to_entries | any(.value.running == true))) as $ub_run |
          (if $ub_run then (($ub.instances // {}) | to_entries | map(select(.value.running == true) | .value.pid) | .[0] // 0) else 0 end) as $ub_pid |
          ($meta.bins | map($rt.bin_stats[.] // null) | map(select(. != null)) | .[0] // null) as $bs |
          (if $ub_pid > 0 then ($rt.pid_stats[($ub_pid | tostring)] // null) else null end) as $ps |
          (if $ub_pid > 0 then $ub_pid elif ($bs != null) then ($bs.pid // 0) else 0 end) as $bpid |
          (($ub_run or ($bs != null))) as $brun |
          (($rt.enabled_inits | index($svc_id)) != null) as $ben |
          (if ($ps != null and $bs != null) then (if ($ps.tree_rss_kb // 0) >= ($bs.rss_kb // 0) then $ps.tree_rss_kb else $bs.rss_kb end)
           elif ($ps != null) then ($ps.tree_rss_kb // $ps.rss_kb // 0)
           elif ($bs != null) then ($bs.rss_kb // 0)
           else 0 end) as $brss |
          (if ($ps != null and $bs != null) then (if ($ps.tree_cpu_pct // 0) >= ($bs.cpu_pct // 0) then $ps.tree_cpu_pct else $bs.cpu_pct end)
           elif ($ps != null) then ($ps.tree_cpu_pct // $ps.cpu_pct // 0)
           elif ($bs != null) then ($bs.cpu_pct // 0)
           else 0 end) as $bcpu |
          (if ($ps != null and $bs != null) then (if ($ps.tree_rss_kb // 0) >= ($bs.rss_kb // 0) then ($ps.tree_mem_pct // 0) else ($bs.mem_pct // 0) end)
           elif ($ps != null) then ($ps.tree_mem_pct // $ps.mem_pct // 0)
           elif ($bs != null) then ($bs.mem_pct // 0)
           elif (($system.mem_total_kb // 0) > 0 and $brss > 0) then (((($brss * 1000) / $system.mem_total_kb) | round) / 10)
           else 0 end) as $bmem |
          (if $ps != null then ($ps.start_ticks // 0) elif $bs != null then ($bs.start_ticks // 0) else 0 end) as $bstart |
          ((if $bpid > 0 then ($rt.listen_ports[($bpid | tostring)] // []) else [] end) + ($rt.listen_ports[$svc_id] // []) + ($meta.bins | map($rt.listen_ports[.] // []) | add // []) | unique) as $bports |
          {
            id: ("builtin_" + $svc_id),
            package: $svc_id,
            name: $meta.name,
            description: $meta.desc,
            category: $meta.cat,
            settings_page: $meta.page,
            init_script: $svc_id,
            proc_bins: $meta.bins,
            pid: $bpid,
            running: $brun,
            enabled: $ben,
            rss_kb: $brss,
            mem_pct: $bmem,
            cpu_pct: $bcpu,
            start_ticks: $bstart,
            ports: $bports,
            builtin: true,
            native: true,
            manageable: false,
            lifecycle_state: (if $brun then "running" elif $ben then "enabled" else "stopped" end)
          }
        ) | sort_by((if .running then 0 else 1 end), -(.rss_kb // 0), .name)) as $builtin_services |

        # Non-native, non-unsupported third-party integrations eligible for Services / VPN / Tools views
        ($deduped | map(select((.native | not) and (.unsupported | not)))) as $integrations |
        ($integrations | map(select(.category == "vpn"))) as $vpns |
        ($integrations | map(select(.category != "vpn" and (.manageable or .category == "service")))) as $services |
        ($integrations | map(select(.category != "vpn" and ((.manageable or .category == "service") | not)))) as $tools |

        {
          status: "ok",
          pkg_manager: $mgr,
          repo_cached: $repo_cached,
          storage: $storage,
          system: $system,
          total_installed: ($pkgs | length),
          integrations: $integrations,
          services: $services,
          vpns: $vpns,
          tools: $tools,
          builtin_services: $builtin_services,
          all_metadata: ($raw_items | map({
            package: .package,
            id: .id,
            version: .version,
            origin: .origin,
            section: .section,
            description: .description,
            size_bytes: (.size_bytes // 0),
            category: .category,
            lifecycle_state: .lifecycle_state,
            manageable: .manageable,
            native: .native,
            unsupported: .unsupported,
            init_script: .init_script,
            pid: (.pid // 0),
            rss_kb: (.rss_kb // 0),
            mem_pct: (.mem_pct // 0),
            cpu_pct: (.cpu_pct // 0),
            start_ticks: (.start_ticks // 0),
            running: .running,
            enabled: .enabled,
            configured: .configured
          })),
          summary: {
            total_installed: ($pkgs | length),
            integrations_count: ($integrations | length),
            services_count: ($services | length),
            vpn_count: ($vpns | length),
            tools_count: ($tools | length),
            running_count: ($integrations | map(select(.running)) | length),
            enabled_count: ($integrations | map(select(.enabled)) | length),
            builtin_running_count: ($builtin_services | map(select(.running)) | length),
            builtin_total_count: ($builtin_services | length)
          }
        }
        ' 2>/dev/null
    rm -f "$pkgs_file" "$reg_file" "$rt_file"
}

# Safe service controller for discovered non-core third-party init scripts
control_discovered_service() {
    svc="$1"
    op="$2"

    case "$svc" in
        ""|.*|*/*|*[!a-zA-Z0-9._-]*)
            echo '{"status":"error","message":"Invalid service identifier."}'
            return 1
            ;;
    esac

    case "$op" in
        start|stop|restart|reload|enable|disable|status) ;;
        *)
            echo '{"status":"error","message":"Unsupported service action."}'
            return 1
            ;;
    esac

    reg_json=$(load_pkg_registry_json)
    if is_protected_service "$svc" "$reg_json"; then
        echo '{"status":"error","message":"Core system and native MAXNET services are protected here."}'
        return 1
    fi

    if [ ! -f "/etc/init.d/$svc" ] || [ ! -x "/etc/init.d/$svc" ]; then
        echo "{\"status\":\"error\",\"message\":\"Service '$svc' does not expose an executable init script.\"}"
        return 1
    fi

    if [ "$op" = "status" ]; then
        is_en=false; is_init_enabled "$svc" && is_en=true
        ubus_out=$(ubus -t 2 call service list 2>/dev/null || echo "{}")
        is_run=false; is_init_running "$svc" "$ubus_out" && is_run=true
        pid=$(printf '%s' "$ubus_out" | jq -r --arg s "$svc" '.[$s].instances // {} | to_entries | map(select(.value.running == true) | .value.pid) | .[0] // 0' 2>/dev/null || echo 0)
        jq -cn --arg svc "$svc" --argjson en "$is_en" --argjson run "$is_run" --argjson pid "${pid:-0}" '{status:"ok",service:$svc,enabled:$en,running:$run,pid:$pid}'
        return 0
    fi

    OUT=$(timeout 15 /etc/init.d/"$svc" "$op" </dev/null 9>&- 2>&1)
    RET=$?
    # Give procd/daemon a brief moment to register/stop instances
    [ "$op" = "start" ] || [ "$op" = "restart" ] || [ "$op" = "stop" ] && sleep 1

    is_en=false; is_init_enabled "$svc" && is_en=true
    ubus_out=$(ubus -t 2 call service list 2>/dev/null || echo "{}")
    is_run=false; is_init_running "$svc" "$ubus_out" && is_run=true
    pid=$(printf '%s' "$ubus_out" | jq -r --arg s "$svc" '.[$s].instances // {} | to_entries | map(select(.value.running == true) | .value.pid) | .[0] // 0' 2>/dev/null || echo 0)

    if [ "$RET" -eq 0 ]; then
        msg="Service $svc $op completed."
        if { [ "$op" = "start" ] || [ "$op" = "restart" ]; } && [ "$is_run" = "false" ] && [ -r "/etc/config/$svc" ] && grep -Eq "option[[:space:]]+enabled[[:space:]]+['\"]?0['\"]?" "/etc/config/$svc" 2>/dev/null; then
            msg="Service $svc init ran, but /etc/config/$svc has option enabled '0'."
        fi
        jq -cn --arg svc "$svc" --arg op "$op" --arg out "$OUT" --arg msg "$msg" --argjson en "$is_en" --argjson run "$is_run" --argjson pid "${pid:-0}" \
            '{status:"ok",service:$svc,action:$op,enabled:$en,running:$run,pid:$pid,message:$msg,output:$out}'
        return 0
    else
        jq -cn --arg svc "$svc" --arg op "$op" --arg out "$OUT" --argjson en "$is_en" --argjson run "$is_run" \
            '{status:"error",service:$svc,action:$op,enabled:$en,running:$run,message:("Service " + $svc + " " + $op + " failed."),output:$out}'
        return 1
    fi
}
