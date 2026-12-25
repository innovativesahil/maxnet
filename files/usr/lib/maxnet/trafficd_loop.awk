# Long-running traffic & 30-day device history accumulator for OpenWrt (runs with conntrack_common.awk).

BEGIN {
  persist_tsv = "/etc/traffic_totals.tsv";
  persist_json = "/etc/traffic_stats.json";
  lifetime_json = "/etc/traffic_lifetime.json";
  history_json = "/etc/device_history_30d.json";
  live_history_json = "/tmp/device_history_30d.json";
  live_tsv = "/tmp/traffic_totals.tsv";
  live_json = "/tmp/traffic_stats.json";
  reset_flag = "/tmp/trafficd_reset.flag";
  tick = 0;
  has_saved_wan = 0;
  retention_days = 30;

  if (lan_ip == "") lan_ip = "192.168.100.1";
  init_bridge_ports(br_port_map, port_labels, port_wifi);
  load_self_ips(self_ips, lan_ip);

  hw_conf = "/etc/maxnet_hardware.json";
  while ((getline hline < hw_conf) > 0) {
    if (match(hline, /"retention_days"[ \t]*:[ \t]*[0-9]+/)) {
      s = substr(hline, RSTART, RLENGTH);
      sub(/^[^:]*:[ \t]*/, "", s);
      if (s + 0 > 0) retention_days = s + 0;
    }
  }
  close(hw_conf);
  RETENTION_30D = retention_days * 86400;

  lifetime_rx = 0;
  lifetime_tx = 0;
  while ((getline line < lifetime_json) > 0) {
    if (match(line, /"lifetime_rx_bytes"[ \t]*:[ \t]*[0-9]+/)) {
      s = substr(line, RSTART, RLENGTH);
      sub(/^[^:]*:[ \t]*/, "", s);
      if (s + 0 > 0) lifetime_rx = s + 0;
    }
    if (match(line, /"lifetime_tx_bytes"[ \t]*:[ \t]*[0-9]+/)) {
      s = substr(line, RSTART, RLENGTH);
      sub(/^[^:]*:[ \t]*/, "", s);
      if (s + 0 > 0) lifetime_tx = s + 0;
    }
  }
  close(lifetime_json);

  tsv_seed = live_tsv;
  if ((getline < tsv_seed) < 0) tsv_seed = persist_tsv;
  close(tsv_seed);
  if ((getline < tsv_seed) > 0) {
    close(tsv_seed);
    while ((getline line < tsv_seed) > 0) {
      if (line ~ /^#/ || length(line) < 5) continue;
      split(line, parts, " ");
      id = tolower(parts[1]);
      if (parts[1] == "WAN") id = "WAN";
      saved_rx[id] = parts[3] + 0;
      saved_tx[id] = parts[4] + 0;
      if (parts[5] != "") saved_name[id] = parts[5];
    }
    close(tsv_seed);
  }

  if ("WAN" in saved_rx) {
    wan_base_rx = saved_rx["WAN"] + 0;
    wan_base_tx = saved_tx["WAN"] + 0;
    has_saved_wan = 1;
  } else {
    wan_base_rx = 0;
    wan_base_tx = 0;
  }

  last_raw_rx = 0;
  last_raw_tx = 0;
  last_wan_dev = "";
  last_flushed_tot = -1;
  initialized = 0;

  now = systime();
  for (m in saved_rx) {
    if (m != "WAN" && m != "") {
      dev_first_seen[m] = now - 86400;
      dev_last_seen[m] = now;
    }
  }

  # Prevent double-counting already-active conntrack flows when trafficd restarts mid-boot
  boot_flag = "/tmp/trafficd_boot_seeded";
  seed_only = 0;
  if ((getline bchk < boot_flag) >= 0) {
    close(boot_flag);
    seed_only = 1;
  } else {
    print now > boot_flag;
    close(boot_flag);
  }

  while (1) {
    tick++;
    now = systime();
    skip_delta = (tick == 1 && seed_only);

    # Honor explicit ledger reset triggered from hardware_gestures CGI
    if ((getline rline < reset_flag) >= 0) {
      close(reset_flag);
      system("rm -f /tmp/trafficd_reset.flag");
      for (m in saved_rx) {
        if (m != "WAN") delete saved_rx[m];
      }
      for (m in saved_tx) {
        if (m != "WAN") delete saved_tx[m];
      }
      delete saved_name;
      delete dev_first_seen;
      delete dev_last_seen;
      delete prev_flow_tx;
      delete prev_flow_rx;
      last_flushed_tot = -1;
      skip_delta = 1;
    }

    if (tick == 2 || tick == 6 || tick % 18 == 0) {
      cur_br_ip = "";
      while (("ip -4 a show dev br-lan 2>/dev/null" | getline lline) > 0) {
        if (split(lline, lp, " ") >= 2 && lp[1] == "inet") {
          cur_br_ip = lp[2];
          sub(/\/.*/, "", cur_br_ip);
          break;
        }
      }
      close("ip -4 a show dev br-lan 2>/dev/null");
      if (cur_br_ip != "") lan_ip = cur_br_ip;
      if ((". /usr/lib/maxnet/net_helpers.sh 2>/dev/null && get_bridge_port_map br-lan" | getline bpm) > 0) {
        if (bpm != "") init_bridge_ports(bpm, port_labels, port_wifi);
      }
      close(". /usr/lib/maxnet/net_helpers.sh 2>/dev/null && get_bridge_port_map br-lan");
      load_self_ips(self_ips, lan_ip);
    }

    # Discover Ethernet/Wi-Fi bridge port labels dynamically
    delete mac_port;
    while (("brctl showmacs br-lan 2>/dev/null" | getline line) > 0) {
      split(line, parts, " ");
      if (parts[3] == "no") {
        bm = tolower(parts[2]);
        pno = parts[1];
        if (pno in port_labels) mac_port[bm] = port_labels[pno];
        else if (pno == "1" || pno == "2" || pno == "3" || pno == "4") mac_port[bm] = "LAN " pno;
        else mac_port[bm] = "WiFi";
      }
    }
    close("brctl showmacs br-lan 2>/dev/null");

    # Build dual-stack IP (IPv4 + normalized IPv6) -> MAC mapping
    delete ip_to_mac;
    delete mac_to_ip;
    delete mac_to_ip6;
    delete mac_ip_prio;

    while ((getline line < "/tmp/dhcp.leases") > 0) {
      split(line, parts, " ");
      m = tolower(parts[2]);
      nip = norm_ip(parts[3]);
      h = parts[4];
      if (m != "" && m != "00:00:00:00:00:00") {
        if (nip != "" && !(nip in self_ips)) {
          ip_to_mac[nip] = m;
          mac_to_ip[m] = parts[3];
          mac_ip_prio[m] = 10;
        }
        if (h != "" && h != "*") mac_to_name[m] = h;
      }
    }
    close("/tmp/dhcp.leases");

    while ((getline line < "/proc/net/arp") > 0) {
      if (line ~ /^IP/) continue;
      split(line, parts, " ");
      if (parts[6] == "br-lan" && parts[4] != "00:00:00:00:00:00") {
        m = tolower(parts[4]);
        nip = norm_ip(parts[1]);
        if (nip != "" && !(nip in self_ips)) {
          ip_to_mac[nip] = m;
          if (!(m in mac_ip_prio) || mac_ip_prio[m] < 20) {
            mac_to_ip[m] = parts[1];
            mac_ip_prio[m] = 20;
          }
          if (!(m in dev_first_seen)) dev_first_seen[m] = now;
          dev_last_seen[m] = now;
        }
      }
    }
    close("/proc/net/arp");

    while (("/sbin/ip -4 neigh show dev br-lan 2>/dev/null" | getline line) > 0) {
      if (line ~ /FAILED/ || line ~ /INCOMPLETE/) continue;
      n4 = split(line, parts, " ");
      nip = norm_ip(parts[1]);
      for (i = 1; i < n4; i++) {
        if (parts[i] == "lladdr") {
          m = tolower(parts[i + 1]);
          if (m != "" && m != "00:00:00:00:00:00" && nip != "" && !(nip in self_ips)) {
            ip_to_mac[nip] = m;
            prio = (line ~ /REACHABLE|DELAY|PERMANENT/) ? 50 : 30;
            if (!(m in mac_ip_prio) || prio >= mac_ip_prio[m]) {
              mac_to_ip[m] = parts[1];
              mac_ip_prio[m] = prio;
            }
            if (!(m in dev_first_seen)) dev_first_seen[m] = now;
            if (line ~ /REACHABLE|DELAY|PERMANENT/) dev_last_seen[m] = now;
          }
          break;
        }
      }
    }
    close("/sbin/ip -4 neigh show dev br-lan 2>/dev/null");

    while (("/sbin/ip -6 neigh show dev br-lan 2>/dev/null" | getline line) > 0) {
      if (line ~ /FAILED/ || line ~ /INCOMPLETE/) continue;
      n6 = split(line, parts, " ");
      nip6 = norm_ip(parts[1]);
      if (is_ignored_ip(nip6) || (nip6 in self_ips)) continue;
      for (i = 1; i < n6; i++) {
        if (parts[i] == "lladdr") {
          m = tolower(parts[i + 1]);
          if (m != "" && m != "00:00:00:00:00:00") {
            ip_to_mac[nip6] = m;
            if (!(m in mac_to_ip6) || parts[1] ~ /^(fd|2)/) mac_to_ip6[m] = parts[1];
            if (!(m in dev_first_seen)) dev_first_seen[m] = now;
            if (line ~ /REACHABLE|DELAY|PERMANENT/) dev_last_seen[m] = now;
          }
          break;
        }
      }
    }
    close("/sbin/ip -6 neigh show dev br-lan 2>/dev/null");

    # Read raw interface bytes from active WAN device
    wan_dev = "";
    if (("ip route show default 2>/dev/null" | getline line) > 0) {
      n = split(line, parts, " ");
      for (i = 1; i <= n; i++) {
        if (parts[i] == "dev" && i < n) { wan_dev = parts[i + 1]; break; }
      }
    }
    close("ip route show default 2>/dev/null");
    if (wan_dev == "") wan_dev = "usb0";

    raw_rx = 0; raw_tx = 0;
    rx_path = "/sys/class/net/" wan_dev "/statistics/rx_bytes";
    tx_path = "/sys/class/net/" wan_dev "/statistics/tx_bytes";
    if ((getline line < rx_path) > 0) raw_rx = line + 0;
    close(rx_path);
    if ((getline line < tx_path) > 0) raw_tx = line + 0;
    close(tx_path);

    if (!initialized || wan_dev != last_wan_dev) {
      if (!initialized && !has_saved_wan) {
        wan_base_rx = raw_rx;
        wan_base_tx = raw_tx;
      }
      last_raw_rx = raw_rx;
      last_raw_tx = raw_tx;
      last_wan_dev = wan_dev;
      initialized = 1;
    } else {
      d_rx = (raw_rx >= last_raw_rx) ? (raw_rx - last_raw_rx) : raw_rx;
      d_tx = (raw_tx >= last_raw_tx) ? (raw_tx - last_raw_tx) : raw_tx;
      wan_base_rx += d_rx;
      wan_base_tx += d_tx;
      lifetime_rx += d_rx;
      lifetime_tx += d_tx;
      last_raw_rx = raw_rx;
      last_raw_tx = raw_tx;
    }

    # Track dual-stack IPv4 + IPv6 conntrack deltas per client MAC
    delete curr_flow_tx;
    delete curr_flow_rx;

    while ((getline line < "/proc/net/nf_conntrack") > 0) {
      if (!parse_conntrack_flow(line, ip_to_mac, self_ips, fflow)) continue;
      mac = fflow["mac"];
      fk = fflow["fk"];
      b1 = fflow["tx"];
      b2 = fflow["rx"];

      curr_flow_tx[fk] += b1;
      curr_flow_rx[fk] += b2;
    }
    close("/proc/net/nf_conntrack");

    if (!skip_delta) {
      for (fk in curr_flow_tx) {
        b1 = curr_flow_tx[fk];
        b2 = curr_flow_rx[fk];
        p_tx = (fk in prev_flow_tx) ? prev_flow_tx[fk] : 0;
        p_rx = (fk in prev_flow_rx) ? prev_flow_rx[fk] : 0;
        d_tx = (b1 >= p_tx) ? (b1 - p_tx) : b1;
        d_rx = (b2 >= p_rx) ? (b2 - p_rx) : b2;

        split(fk, fkp, "|");
        flow_ip = fkp[1];
        mac = (flow_ip in ip_to_mac) ? ip_to_mac[flow_ip] : "";
        if (mac == "" && (fkp[3] in ip_to_mac)) mac = ip_to_mac[fkp[3]];
        if (mac != "") {
          saved_tx[mac] += d_tx;
          saved_rx[mac] += d_rx;
          if (!(mac in dev_first_seen)) dev_first_seen[mac] = now;
          if (d_tx > 0 || d_rx > 0) dev_last_seen[mac] = now;
        }
      }
    }

    delete prev_flow_tx;
    delete prev_flow_rx;
    for (k in curr_flow_tx) {
      prev_flow_tx[k] = curr_flow_tx[k];
      prev_flow_rx[k] = curr_flow_rx[k];
    }

    # Write /tmp/traffic_stats.json & /tmp/traffic_totals.tsv atomically every tick
    tmp_json = "/tmp/traffic_stats.tmp";
    wan_rx_mb = sprintf("%.2f", wan_base_rx / 1048576);
    wan_tx_mb = sprintf("%.2f", wan_base_tx / 1048576);
    wan_tot_mb = sprintf("%.2f", (wan_base_rx + wan_base_tx) / 1048576);

    printf "{\n" > tmp_json;
    printf "  \"updated_at\": %.0f,\n", now >> tmp_json;
    printf "  \"wan\": {\"rx_bytes\": %.0f, \"tx_bytes\": %.0f, \"rx_mb\": \"%s\", \"tx_mb\": \"%s\", \"total_mb\": \"%s\"},\n",
      wan_base_rx, wan_base_tx, wan_rx_mb, wan_tx_mb, wan_tot_mb >> tmp_json;
    printf "  \"devices\": {\n" >> tmp_json;

    dev_bytes_sum = 0;
    first = 1;
    for (m in saved_rx) {
      if (m == "WAN" || m == "") continue;
      if ((m in dev_last_seen) && (now - dev_last_seen[m] > RETENTION_30D)) continue;

      tot_b = saved_rx[m] + saved_tx[m];
      dev_bytes_sum += tot_b;
      rx_mb = sprintf("%.2f", saved_rx[m] / 1048576);
      tx_mb = sprintf("%.2f", saved_tx[m] / 1048576);
      tot_mb = sprintf("%.2f", tot_b / 1048576);
      ip = (m in mac_to_ip) ? mac_to_ip[m] : ((m in mac_to_ip6) ? mac_to_ip6[m] : "");
      name = (m in mac_to_name) ? mac_to_name[m] : ((m in saved_name && saved_name[m] != "") ? saved_name[m] : "Device");

      if (!first) printf ",\n" >> tmp_json;
      first = 0;
      printf "    \"%s\": {\"ip\": \"%s\", \"mac\": \"%s\", \"name\": \"%s\", \"rx_bytes\": %.0f, \"tx_bytes\": %.0f, \"total_bytes\": %.0f, \"rx_mb\": \"%s\", \"tx_mb\": \"%s\", \"total_mb\": \"%s\"}",
        esc_json(m), esc_json(ip), esc_json(m), esc_json(name), saved_rx[m], saved_tx[m], tot_b, rx_mb, tx_mb, tot_mb >> tmp_json;
    }
    printf "\n  }\n}\n" >> tmp_json;
    close(tmp_json);
    system("mv -f /tmp/traffic_stats.tmp /tmp/traffic_stats.json");

    tmp_tsv = "/tmp/traffic_totals.tmp";
    printf "# MAC IP RX_BYTES TX_BYTES NAME\n" > tmp_tsv;
    printf "WAN %s %.0f %.0f Gateway\n", lan_ip, wan_base_rx, wan_base_tx >> tmp_tsv;
    for (m in saved_rx) {
      if (m == "WAN" || m == "") continue;
      if ((m in dev_last_seen) && (now - dev_last_seen[m] > RETENTION_30D)) continue;
      ip = (m in mac_to_ip) ? mac_to_ip[m] : ((m in mac_to_ip6) ? mac_to_ip6[m] : "");
      name = (m in mac_to_name) ? mac_to_name[m] : ((m in saved_name && saved_name[m] != "") ? saved_name[m] : "Device");
      printf "%s %s %.0f %.0f %s\n", m, ip, saved_rx[m], saved_tx[m], clean_tsv_name(name) >> tmp_tsv;
    }
    close(tmp_tsv);
    system("mv -f /tmp/traffic_totals.tmp /tmp/traffic_totals.tsv");

    # Update live RAM 30d history every ~30s (zero flash wear)
    if (tick == 1 || tick % 3 == 0) {
      tmp_hist = "/tmp/device_history_30d.tmp";
      printf "{\n  \"retention_days\": %.0f,\n  \"updated_at\": %.0f,\n  \"devices\": {\n", retention_days, now > tmp_hist;
      hfirst = 1;
      for (m in dev_last_seen) {
        if (m == "WAN" || m == "" || length(m) < 10) continue;
        if (now - dev_last_seen[m] > RETENTION_30D) continue;

        ip = (m in mac_to_ip) ? mac_to_ip[m] : ((m in mac_to_ip6) ? mac_to_ip6[m] : "");
        name = (m in mac_to_name) ? mac_to_name[m] : ((m in saved_name && saved_name[m] != "") ? saved_name[m] : "Device");
        port = (m in mac_port) ? mac_port[m] : "LAN";
        rx_15 = (m in saved_rx) ? saved_rx[m] : 0;
        tx_15 = (m in saved_tx) ? saved_tx[m] : 0;
        tot_15 = rx_15 + tx_15;

        if (!hfirst) printf ",\n" >> tmp_hist;
        hfirst = 0;
        printf "    \"%s\": {\"mac\": \"%s\", \"ip\": \"%s\", \"name\": \"%s\", \"port\": \"%s\", \"first_seen\": %.0f, \"last_seen\": %.0f, \"rx_bytes\": %.0f, \"tx_bytes\": %.0f, \"total_bytes\": %.0f, \"rx_mb\": \"%.2f\", \"tx_mb\": \"%.2f\", \"total_mb\": \"%.2f\"}",
          esc_json(m), esc_json(m), esc_json(ip), esc_json(name), esc_json(port), dev_first_seen[m], dev_last_seen[m], rx_15, tx_15, tot_15, (rx_15/1048576), (tx_15/1048576), (tot_15/1048576) >> tmp_hist;
      }
      printf "\n  }\n}\n" >> tmp_hist;
      close(tmp_hist);
      system("mv -f /tmp/device_history_30d.tmp /tmp/device_history_30d.json");
    }

    # Flush to persistent flash every ~5m only when WAN or client traffic counters changed
    cur_tot = lifetime_rx + lifetime_tx + dev_bytes_sum;
    if (tick % 30 == 0 && cur_tot != last_flushed_tot) {
      last_flushed_tot = cur_tot;
      tmp_lt = "/tmp/traffic_lifetime.tmp";
      lt_tot = lifetime_rx + lifetime_tx;
      printf "{\n" > tmp_lt;
      printf "  \"lifetime_rx_bytes\": %.0f,\n", lifetime_rx >> tmp_lt;
      printf "  \"lifetime_tx_bytes\": %.0f,\n", lifetime_tx >> tmp_lt;
      printf "  \"lifetime_total_bytes\": %.0f,\n", lt_tot >> tmp_lt;
      printf "  \"lifetime_rx_gb\": \"%.2f\",\n", (lifetime_rx / 1073741824) >> tmp_lt;
      printf "  \"lifetime_tx_gb\": \"%.2f\",\n", (lifetime_tx / 1073741824) >> tmp_lt;
      printf "  \"lifetime_total_gb\": \"%.2f\",\n", (lt_tot / 1073741824) >> tmp_lt;
      printf "  \"retention_days\": %.0f,\n", retention_days >> tmp_lt;
      printf "  \"last_updated\": %.0f\n", now >> tmp_lt;
      printf "}\n" >> tmp_lt;
      close(tmp_lt);
      system("mv -f /tmp/traffic_lifetime.tmp /etc/traffic_lifetime.json");
      system("cp -f /tmp/device_history_30d.json /etc/device_history_30d.json 2>/dev/null || true");
      system("cp -f /tmp/traffic_totals.tsv /etc/traffic_totals.tsv && cp -f /tmp/traffic_stats.json /etc/traffic_stats.json && sync");
    }

    system("sleep 10");
  }
}
END {
  system("cp -f /tmp/device_history_30d.json /etc/device_history_30d.json 2>/dev/null; cp -f /tmp/traffic_totals.tsv /etc/traffic_totals.tsv && cp -f /tmp/traffic_stats.json /etc/traffic_stats.json && sync");
}
