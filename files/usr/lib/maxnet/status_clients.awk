# Generates /cgi-bin/status clients JSON array using conntrack_common.awk helpers.

function get_vendor(m,   p, c2) {
  if (m in mesh_peer_name) return "OpenWrt";
  if (m in vendor) return vendor[m];
  p = substr(m, 1, 8);
  if (p == "00:11:32") return "Synology Incorporated";
  if (p == "b0:b2:1c") return "Espressif Inc.";
  if (p == "f8:59:71") return "Intel Corporate";
  c2 = tolower(substr(m, 2, 1));
  if (c2 == "2" || c2 == "6" || c2 == "a" || c2 == "e") return "Private / Randomized MAC";
  return "Standard Network Device";
}

function ip6_rank(addr,   lo) {
  lo = tolower(addr);
  if (lo == "" || lo ~ /^ff/ || lo == "::") return 0;
  if (lo ~ /^[23][0-9a-f]*:/) return 3;
  if (lo ~ /^(fc|fd)[0-9a-f]*:/) return 2;
  if (lo ~ /^fe80:/) return 1;
  return 1;
}

function add_client_ipv6(m, raw_ip, is_live_state,   rk, existing_rk, key, out, n, i, parts, best, best_rk, cur_rk) {
  rk = ip6_rank(raw_ip);
  if (rk == 0) return;
  key = m SUBSEP raw_ip;
  if (!(key in seen_ip6)) {
    seen_ip6[key] = rk;
    ip6_count[m]++;
    ip6_items[m, ip6_count[m]] = raw_ip;
    ip6_ranks[m, ip6_count[m]] = rk + (is_live_state ? 10 : 0);
  } else if (is_live_state) {
    # Upgrade state priority if REACHABLE/DELAY observed later
    n = ip6_count[m];
    for (i = 1; i <= n; i++) {
      if (ip6_items[m, i] == raw_ip && ip6_ranks[m, i] < 10) ip6_ranks[m, i] += 10;
    }
  }
  existing_rk = (m in ipv6_rk) ? ipv6_rk[m] : 0;
  # Rank prefers: Public Global (30/23) > ULA (20/12) > Link-local (10/1), plus live REACHABLE bonus +1 when same scope
  rk_eff = rk * 10 + (is_live_state ? 1 : 0);
  if (!(m in ipv6) || rk_eff > existing_rk) {
    ipv6[m] = raw_ip;
    ipv6_rk[m] = rk_eff;
  }
}

function format_ip6_list_json(m,   cnt, i, rk_pass, out, sep) {
  cnt = (m in ip6_count) ? ip6_count[m] : 0;
  if (cnt <= 0) return "[]";
  out = "[";
  sep = "";
  for (rk_pass = 3; rk_pass >= 1; rk_pass--) {
    for (i = 1; i <= cnt; i++) {
      if ((ip6_ranks[m, i] % 10) == rk_pass) {
        out = out sep "\"" esc_json(ip6_items[m, i]) "\"";
        sep = ",";
      }
    }
  }
  out = out "]";
  return out;
}

BEGIN {
  if (lan_ip == "") lan_ip = "192.168.100.1";
  if (router_mac == "") router_mac = "00:00:00:00:00:00";
  if (router_host == "") router_host = "OpenWrt GATEWAY (Host)";

  init_bridge_ports(br_port_map, port_labels, port_wifi);
  load_self_ips(self_ips, lan_ip);

  while ((getline line < "/tmp/dhcp.leases") > 0) {
    split(line, p, " ");
    m = tolower(p[2]);
    nip = norm_ip(p[3]);
    if (m != "" && m != "00:00:00:00:00:00") {
      lease_ip[m] = p[3];
      if (nip != "" && !(nip in self_ips)) ip_to_mac[nip] = m;
      all_macs[m] = 1;
      mac_ip[m] = p[3];
      mac_prio[m] = 20;
      if (p[4] != "" && p[4] != "*") name[m] = p[4];
    }
  }
  close("/tmp/dhcp.leases");

  while ((getline line < "/etc/hosts") > 0) {
    if (line ~ /^[0-9]/) {
      split(line, hp, " ");
      if (hp[2] != "" && !(hp[1] in self_ips)) ip_name[hp[1]] = hp[2];
    }
  }
  close("/etc/hosts");

  while ((getline line < "/tmp/hosts/mesh.hosts") > 0) {
    if (line ~ /^[0-9]/) {
      split(line, hp, " ");
      if (hp[2] != "" && !(hp[1] in self_ips)) ip_name[hp[1]] = (hp[3] != "" ? hp[3] : hp[2]);
    }
  }
  close("/tmp/hosts/mesh.hosts");

  while ((getline lline < "/tmp/lan_names.tsv") > 0) {
    nl = split(lline, lp, "\t");
    lm = tolower(lp[1]);
    lip = lp[2];
    lname = lp[3];
    lmdns = (nl >= 4) ? lp[4] : "";
    lnb = (nl >= 5) ? lp[5] : "";
    lcaps = (nl >= 7) ? lp[7] : "";
    lnip = norm_ip(lip);
    if (lip != "" && !is_ignored_ip(lnip) && !(lnip in self_ips)) {
      if (lname != "" && !(lip in ip_name)) ip_name[lip] = lname;
      if (lmdns != "") ip_mdns[lip] = lmdns;
      if (lnb != "") netbios_name[lip] = lnb;
      if (lcaps != "") {
        ip_caps[lip] = lcaps;
        if (lm != "") mac_caps[lm] = lcaps;
      }
      if (is_unicast_mac(lm) && lip ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/) {
        ip_to_mac[lnip] = lm;
        if (!(lm in mac_prio) || 15 > mac_prio[lm]) {
          mac_ip[lm] = lip;
          mac_prio[lm] = 15;
        }
      }
    }
    if (lm != "" && lname != "" && !(lm in hist_name)) hist_name[lm] = lname;
  }
  close("/tmp/lan_names.tsv");

  while ((getline bline < "/etc/blocked_clients.json") > 0) {
    if (bline ~ /"ip":/ || bline ~ /"mac":/) {
      nb = split(bline, bp, "\"");
      for (bi = 1; bi <= nb; bi++) {
        if (bp[bi] == "ip" && bp[bi+2] != "") is_blk[bp[bi+2]] = 1;
        if (bp[bi] == "mac" && bp[bi+2] != "") is_blk[tolower(bp[bi+2])] = 1;
      }
    }
  }
  close("/etc/blocked_clients.json");

  while ((getline nbline < "/tmp/netbios_cache.json") > 0) {
    if (nbline ~ /": "/) {
      split(nbline, nbp, "\"");
      if (nbp[2] != "" && nbp[4] != "") netbios_name[nbp[2]] = nbp[4];
    }
  }
  close("/tmp/netbios_cache.json");

  # Optional remote Mesh Node hostnames, wireless stations & downstream wired ports gathered by status CGI
  while ((getline rline < "/tmp/maxnet_status_mesh_peers.tsv") > 0) {
    n_rp = split(rline, rp, "\t");
    rm = tolower(rp[1]);
    if (rm != "" && rm != router_mac) {
      if (rp[2] != "") mesh_peer_ip[rm] = rp[2];
      if (rp[3] != "") mesh_peer_name[rm] = rp[3];
      mesh_peer_online[rm] = (rp[4] == "1") ? 1 : 0;
      if (rp[5] != "") mesh_peer_mode[rm] = rp[5];
    }
  }
  close("/tmp/maxnet_status_mesh_peers.tsv");

  while ((getline rcline < "/tmp/maxnet_status_mesh_stas.tsv") > 0) {
    n_rs = split(rcline, rs, "\t");
    rcm = tolower(rs[1]);
    gsub(/[^0-9a-f:]/, "", rcm);
    if (rcm != "") {
      remote_wifi_sta[rcm] = 1;
      if (rs[2] != "") remote_ap_id[rcm] = tolower(rs[2]);
      if (rs[3] != "") remote_ap_name[rcm] = rs[3];
      if (rs[4] != "") remote_ap_ip[rcm] = rs[4];
      if (rs[5] != "") remote_ap_mode[rcm] = rs[5];
      if (rs[6] != "" && !(rcm in wifi_band)) wifi_band[rcm] = rs[6];
      if (rs[7] != "" && !(rcm in wifi_sig)) wifi_sig[rcm] = rs[7] " dBm";
      if (rs[8] != "" && !(rcm in wifi_rate)) wifi_rate[rcm] = rs[8];
      is_wifi_dev[rcm] = 1;
      all_macs[rcm] = 1;
    }
  }
  close("/tmp/maxnet_status_mesh_stas.tsv");

  while ((getline rwline < "/tmp/maxnet_status_mesh_wired.tsv") > 0) {
    n_rw = split(rwline, rw, "\t");
    rwm = tolower(rw[1]);
    gsub(/[^0-9a-f:]/, "", rwm);
    if (rwm != "" && !(rwm in remote_wifi_sta) && !(rwm in mesh_peer_name)) {
      remote_wired_sta[rwm] = 1;
      if (rw[2] != "") remote_wired_ap_id[rwm] = tolower(rw[2]);
      if (rw[3] != "") remote_wired_ap_name[rwm] = rw[3];
      if (rw[4] != "") remote_wired_ap_ip[rwm] = rw[4];
      if (rw[5] != "") remote_wired_ap_mode[rwm] = rw[5];
      remote_wired_port[rwm] = (rw[6] != "") ? rw[6] : "LAN";
      all_macs[rwm] = 1;
    }
  }
  close("/tmp/maxnet_status_mesh_wired.tsv");

  # Pre-load saved history names before printing live clients
  hist_file = "/tmp/device_history_30d.json";
  if ((getline test_h < hist_file) <= 0) {
    close(hist_file);
    hist_file = "/etc/device_history_30d.json";
    if ((getline test_h < hist_file) <= 0) {
      close(hist_file);
      hist_file = "/etc/device_history_15d.json";
    }
  }
  close(hist_file);
  while ((getline hline < hist_file) > 0) {
    if (hline ~ /"mac":/ && hline ~ /"ip":/) {
      hmac = ""; hip = ""; hname = ""; hlast = 0;
      nh = split(hline, hp, "\"");
      for (k = 1; k <= nh; k++) {
        if (hp[k] == "mac") hmac = tolower(hp[k+2]);
        if (hp[k] == "ip") hip = hp[k+2];
        if (hp[k] == "name") hname = hp[k+2];
      }
      if (match(hline, /"last_seen":[ ]*[0-9]+/)) {
        tmp_ls = substr(hline, RSTART, RLENGTH);
        sub(/.*:[ ]*/, "", tmp_ls);
        hlast = tmp_ls + 0;
      }
      if (hmac != "") {
        hist_ip[hmac] = hip;
        if (hlast > 0) hist_last_seen[hmac] = hlast;
        if (hname != "" && hname != "Device" && hname != "Network Client") hist_name[hmac] = hname;
      }
    }
  }
  close(hist_file);

  while ((getline wline < "/tmp/wifi_stations.tsv") > 0) {
    split(wline, wp, " ");
    w_mac = tolower(wp[1]);
    if (w_mac != "") {
      wifi_sta[w_mac] = wp[2];
      wifi_sig[w_mac] = wp[3] " " wp[4];
      wifi_rate[w_mac] = wp[5] " " wp[6];
      port[w_mac] = "WiFi";
      is_wifi_dev[w_mac] = 1;
      is_on_bridge[w_mac] = 1;
      is_reach[w_mac] = 1;
      all_macs[w_mac] = 1;
    }
  }
  close("/tmp/wifi_stations.tsv");

  while (("/usr/sbin/brctl showmacs br-lan 2>/dev/null" | getline line) > 0) {
    split(line, p, " ");
    if (p[3] == "no") {
      m = tolower(p[2]);
      if (!is_unicast_mac(m)) continue;
      pno = p[1];
      if (!(m in is_wifi_dev)) {
        if (pno in port_labels) {
          port[m] = port_labels[pno];
          if (port_wifi[pno] == 1) {
            is_wifi_dev[m] = 1;
          } else {
            local_wired_mac[m] = 1;
          }
        } else if (pno == "1" || pno == "2" || pno == "3" || pno == "4") {
          port[m] = "LAN " pno;
          local_wired_mac[m] = 1;
        } else {
          port[m] = "WiFi";
          is_wifi_dev[m] = 1;
        }
      }
      is_on_bridge[m] = 1;
    }
  }
  close("/usr/sbin/brctl showmacs br-lan 2>/dev/null");

  tsv_f = "/tmp/traffic_totals.tsv";
  if ((getline < tsv_f) < 0) tsv_f = "/etc/traffic_totals.tsv";
  close(tsv_f);
  while ((getline line < tsv_f) > 0) {
    if (line ~ /^#/ || length(line) < 5) continue;
    split(line, p, " ");
    m = tolower(p[1]);
    rx[m] = p[3] + 0;
    tx[m] = p[4] + 0;
    if (p[5] != "" && p[5] != "Device" && !(m in name)) hist_name[m] = p[5];
  }
  close(tsv_f);

  while (("/sbin/ip -6 neigh show dev br-lan 2>/dev/null" | getline line) > 0) {
    if (line ~ /lladdr/ && line !~ /FAILED/ && line !~ /INCOMPLETE/) {
      n6 = split(line, p6, " ");
      ip6_raw = p6[1];
      ip6_norm = norm_ip(ip6_raw);
      is_v6_live = (line ~ /REACHABLE|DELAY|PERMANENT/) ? 1 : 0;
      for (k = 1; k < n6; k++) {
        if (p6[k] == "lladdr") {
          m = tolower(p6[k+1]);
          if (is_unicast_mac(m)) {
            if (!(ip6_norm in self_ips)) {
              add_client_ipv6(m, ip6_raw, is_v6_live);
            }
            if (!is_ignored_ip(ip6_norm) && !(ip6_norm in self_ips)) {
              ip_to_mac[ip6_norm] = m;
              all_macs[m] = 1;
            }
            if (is_v6_live) is_reach[m] = 1;
          }
          break;
        }
      }
    }
  }
  close("/sbin/ip -6 neigh show dev br-lan 2>/dev/null");

  while (("/sbin/ip -4 neigh show 2>/dev/null" | getline nline) > 0) {
    n4 = split(nline, np, " ");
    nip = np[1];
    n4_norm = norm_ip(nip);
    if (is_ignored_ip(n4_norm)) continue;
    is_brlan = (nline ~ /dev br-lan/) ? 1 : 0;
    if (nline ~ /FAILED/ || nline ~ /INCOMPLETE/) {
      if (is_brlan) failed_ip[nip] = 1;
      continue;
    }
    for (i = 1; i < n4; i++) {
      if (np[i] == "lladdr") {
        nmac = tolower(np[i+1]);
        if (is_unicast_mac(nmac) && nip ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && !(n4_norm in self_ips)) {
          if (is_brlan) all_macs[nmac] = 1;
          ip_to_mac[n4_norm] = nmac;
          prio = is_brlan ? 5 : 4;
          if (nline ~ /REACHABLE/ || nline ~ /DELAY/ || nline ~ /PERMANENT/) {
            if (is_brlan) is_reach[nmac] = 1;
            prio = (nmac in lease_ip && nip == lease_ip[nmac]) ? 100 : (is_brlan ? 50 : 28);
          } else if (nline ~ /STALE/) {
            prio = (nmac in lease_ip && nip == lease_ip[nmac]) ? 35 : (is_brlan ? 25 : 12);
          } else if (nmac in lease_ip && nip == lease_ip[nmac]) {
            prio = 30;
          }
          if (!(nmac in mac_prio) || prio >= mac_prio[nmac]) {
            mac_ip[nmac] = nip;
            mac_prio[nmac] = prio;
          }
        }
        break;
      }
    }
  }
  close("/sbin/ip -4 neigh show 2>/dev/null");

  while ((getline line < "/proc/net/arp") > 0) {
    if (line ~ /^IP/) continue;
    split(line, p, " ");
    if (p[3] == "0x2" && is_unicast_mac(p[4])) {
      m = tolower(p[4]);
      c_ip = p[1];
      c_norm = norm_ip(c_ip);
      if (c_ip ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && !is_ignored_ip(c_norm) && !(c_norm in self_ips)) {
        if (p[6] == "br-lan") all_macs[m] = 1;
        if (!(c_norm in ip_to_mac)) ip_to_mac[c_norm] = m;
        prio = (p[6] == "br-lan") ? ((m in lease_ip && c_ip == lease_ip[m]) ? 40 : 18) : 14;
        if (!(m in mac_prio) || prio >= mac_prio[m]) {
          mac_ip[m] = c_ip;
          mac_prio[m] = prio;
        }
      }
    }
  }
  close("/proc/net/arp");

  # Dual-stack IPv4 + IPv6 live conntrack fallback (used when trafficd hasn't tallied yet)
  while ((getline line < "/proc/net/nf_conntrack") > 0) {
    if (!parse_conntrack_flow(line, ip_to_mac, self_ips, fflow)) continue;
    cmac = fflow["mac"];
    con_tx[cmac] += fflow["tx"];
    con_rx[cmac] += fflow["rx"];
  }
  close("/proc/net/nf_conntrack");

  self_name = (op_mode == "router") ? "OpenWrt GATEWAY (Host)" : (router_host " (Node)");
  self_ip6 = (router_ip6 != "") ? router_ip6 : ((op_mode == "router") ? "fd00::1" : "");
  printf "[{\"ip\":\"%s\",\"ipv6\":\"%s\",\"mac\":\"%s\",\"name\":\"%s\",\"port\":\"LOCAL (Router)\",\"vendor\":\"OpenWrt\",\"dns_name\":\"%s.lan\",\"domain\":\"lan\",\"mdns\":\"%s.local\",\"netbios\":\"%s\",\"llmnr\":\"%s\",\"rx_mb\":\"0.00\",\"tx_mb\":\"0.00\",\"total_mb\":\"0.00\",\"rx_bytes\":0,\"tx_bytes\":0,\"total_bytes\":0,\"is_self\":true,\"connected\":true,\"blocked\":false,\"last_seen\":0,\"cap_web\":true,\"cap_mdns\":true,\"cap_upnp\":false,\"cap_ping\":true}",
    esc_json(lan_ip), esc_json(self_ip6), esc_json(router_mac), esc_json(self_name), esc_json(tolower(router_host)), esc_json(tolower(router_host)), esc_json(toupper(router_host)), esc_json(toupper(router_host));

  for (mac in all_macs) {
    if (mac == router_mac || !is_unicast_mac(mac)) continue;
    if (op_mode == "repeater" && !(mac in wifi_sta) && !(mac in local_wired_mac)) continue;
    ip = (mac in mac_ip) ? mac_ip[mac] : "";
    if (ip == "" && (mac in lease_ip)) ip = lease_ip[mac];
    if (ip == "" && (mac in mesh_peer_ip)) ip = mesh_peer_ip[mac];
    if (ip == "" && (mac in hist_ip) && hist_ip[mac] ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/) ip = hist_ip[mac];
    if (ip == "" && (mac in ipv6) && !(ipv6[mac] ~ /^fe80:/)) ip = ipv6[mac];
    if (ip == "" || ip == lan_ip || is_ignored_ip(norm_ip(ip)) || (norm_ip(ip) in self_ips)) continue;

    h = (mac in name) ? name[mac] : ((mac in mesh_peer_name) ? mesh_peer_name[mac] : ((ip in ip_name) ? ip_name[ip] : ((ip in netbios_name) ? netbios_name[ip] : ((ip in ip_mdns) ? ip_mdns[ip] : ((mac in hist_name) ? hist_name[mac] : "Device")))));
    pt = (mac in port) ? port[mac] : "WiFi";
    c_ap_id = ""; c_ap_name = ""; c_ap_ip = ""; c_ap_mode = "";
    c_mesh_wifi = 0; c_mesh_wired = 0;
    if (mac in remote_wifi_sta) {
      c_mesh_wifi = 1;
      c_ap_id = remote_ap_id[mac];
      c_ap_name = remote_ap_name[mac];
      c_ap_ip = remote_ap_ip[mac];
      c_ap_mode = remote_ap_mode[mac];
      pt = (c_ap_name != "") ? ("Mesh WiFi (" c_ap_name ")") : "Mesh WiFi";
      is_wifi_dev[mac] = 1;
    } else if (mac in remote_wired_sta) {
      c_mesh_wired = 1;
      c_ap_id = remote_wired_ap_id[mac];
      c_ap_name = remote_wired_ap_name[mac];
      c_ap_ip = remote_wired_ap_ip[mac];
      c_ap_mode = remote_wired_ap_mode[mac];
      pt = (c_ap_name != "") ? (c_ap_name " (" remote_wired_port[mac] ")") : remote_wired_port[mac];
      delete is_wifi_dev[mac];
    } else if (pt == "LAN Switch" || !(mac in port)) {
      pt = "WiFi";
      is_wifi_dev[mac] = 1;
    }
    c_is_wifi = ((mac in is_wifi_dev) || (pt == "WiFi") || (c_mesh_wifi == 1)) ? 1 : 0;
    c_conn_type = c_is_wifi ? "WiFi" : "Ethernet";

    if (mac in mesh_peer_online) {
      is_live = mesh_peer_online[mac] ? 1 : 0;
    } else if (c_is_wifi) {
      is_live = ((mac in wifi_sta) || (mac in remote_wifi_sta) || (mac in is_reach)) ? 1 : 0;
    } else {
      is_live = ((mac in is_on_bridge) || (mac in is_reach) || (mac in remote_wired_sta)) ? 1 : 0;
      if ((ip in failed_ip) && !(mac in is_on_bridge) && !(mac in remote_wired_sta)) is_live = 0;
    }
    conn_str = is_live ? "true" : "false";

    c_ip6 = (mac in ipv6) ? ipv6[mac] : "";
    c_ip6_list = format_ip6_list_json(mac);
    c_rx = (mac in rx) ? rx[mac] : 0;
    c_tx = (mac in tx) ? tx[mac] : 0;
    if (c_rx == 0 && c_tx == 0 && ((mac in con_rx) || (mac in con_tx))) {
      c_rx = con_rx[mac] + 0;
      c_tx = con_tx[mac] + 0;
    }
    c_tot = c_rx + c_tx;
    rx_mb = sprintf("%.2f", c_rx / 1048576);
    tx_mb = sprintf("%.2f", c_tx / 1048576);
    tot_mb = sprintf("%.2f", c_tot / 1048576);
    blk = ((mac in is_blk) || (ip in is_blk)) ? "true" : "false";

    v_nm = get_vendor(mac);
    d_nm = (h != "" && h != "Device") ? tolower(h) ".lan" : "";
    m_nm = (ip in ip_mdns && ip_mdns[ip] != "") ? ip_mdns[ip] : ((h != "" && h != "Device") ? tolower(h) ".local" : "");
    ll_nm = (h != "" && h != "Device") ? toupper(h) : "";
    nb_nm = (ip in netbios_name && netbios_name[ip] != "") ? netbios_name[ip] : ll_nm;
    c_last = (mac in hist_last_seen) ? hist_last_seen[mac] : 0;
    c_caps = (ip in ip_caps && ip_caps[ip] != "") ? ip_caps[ip] : ((mac in mac_caps) ? mac_caps[mac] : "");
    cap_w = (index(c_caps, "W") > 0) ? "true" : "false";
    cap_b = (index(c_caps, "B") > 0 || (ip in ip_mdns && ip_mdns[ip] != "")) ? "true" : "false";
    cap_u = (index(c_caps, "U") > 0) ? "true" : "false";
    cap_p = (index(c_caps, "P") > 0) ? "true" : "false";

    printf ",{\"ip\":\"%s\",\"ipv6\":\"%s\",\"ipv6_list\":%s,\"mac\":\"%s\",\"name\":\"%s\",\"port\":\"%s\",\"vendor\":\"%s\",\"dns_name\":\"%s\",\"domain\":\"lan\",\"mdns\":\"%s\",\"netbios\":\"%s\",\"llmnr\":\"%s\",\"rx_mb\":\"%s\",\"tx_mb\":\"%s\",\"total_mb\":\"%s\",\"rx_bytes\":%.0f,\"tx_bytes\":%.0f,\"total_bytes\":%.0f,\"connected\":%s,\"blocked\":%s,\"conn_type\":\"%s\",\"is_wifi\":%s,\"ap_id\":\"%s\",\"ap_name\":\"%s\",\"ap_ip\":\"%s\",\"ap_mode\":\"%s\",\"mesh_wifi\":%s,\"mesh_wired\":%s,\"last_seen\":%.0f,\"cap_web\":%s,\"cap_mdns\":%s,\"cap_upnp\":%s,\"cap_ping\":%s,\"link_speed\":\"%s\"}",
      esc_json(ip), esc_json(c_ip6), c_ip6_list, esc_json(mac), esc_json(h), esc_json(pt), esc_json(v_nm), esc_json(d_nm), esc_json(m_nm), esc_json(nb_nm), esc_json(ll_nm), rx_mb, tx_mb, tot_mb, c_rx, c_tx, c_tot, conn_str, blk, c_conn_type, (c_is_wifi ? "true" : "false"), esc_json(c_ap_id), esc_json(c_ap_name), esc_json(c_ap_ip), esc_json(c_ap_mode), (c_mesh_wifi ? "true" : "false"), (c_mesh_wired ? "true" : "false"), c_last, cap_w, cap_b, cap_u, cap_p, ((c_is_wifi && (mac in wifi_rate) && int(wifi_rate[mac] + 0) > 0) ? int(wifi_rate[mac] + 0) " Mbps" : "");
  }

  if (op_mode == "router" || op_mode == "wisp") {
    for (hmac in hist_ip) {
      hip = hist_ip[hmac];
      hname = (hmac in hist_name) ? hist_name[hmac] : "Device";
      if (hmac != "" && is_unicast_mac(hmac) && !(hmac in all_macs) && hip != "" && hip != lan_ip && hmac != router_mac && !is_ignored_ip(norm_ip(hip)) && !(norm_ip(hip) in self_ips)) {
        all_macs[hmac] = 1;
        blk = ((hmac in is_blk) || (hip in is_blk)) ? "true" : "false";
        pt = (hmac in port) ? port[hmac] : "LAN";
        h_rx = (hmac in rx) ? rx[hmac] : 0;
        h_tx = (hmac in tx) ? tx[hmac] : 0;
        h_tot = h_rx + h_tx;
        rx_mb = sprintf("%.2f", h_rx / 1048576);
        tx_mb = sprintf("%.2f", h_tx / 1048576);
        tot_mb = sprintf("%.2f", h_tot / 1048576);
        v_nm = get_vendor(hmac);
        d_nm = (hname != "" && hname != "Device") ? tolower(hname) ".lan" : "";
        m_nm = (hip in ip_mdns && ip_mdns[hip] != "") ? ip_mdns[hip] : ((hname != "" && hname != "Device") ? tolower(hname) ".local" : "");
        ll_nm = (hname != "" && hname != "Device") ? toupper(hname) : "";
        nb_nm = (hip in netbios_name && netbios_name[hip] != "") ? netbios_name[hip] : ll_nm;
        c_last = (hmac in hist_last_seen) ? hist_last_seen[hmac] : 0;
        c_caps = (hip in ip_caps && ip_caps[hip] != "") ? ip_caps[hip] : ((hmac in mac_caps) ? mac_caps[hmac] : "");
        cap_w = (index(c_caps, "W") > 0) ? "true" : "false";
        cap_b = (index(c_caps, "B") > 0 || (hip in ip_mdns && ip_mdns[hip] != "")) ? "true" : "false";
        cap_u = (index(c_caps, "U") > 0) ? "true" : "false";
        cap_p = "false";
        printf ",{\"ip\":\"%s\",\"ipv6\":\"\",\"ipv6_list\":[],\"mac\":\"%s\",\"name\":\"%s\",\"port\":\"%s\",\"vendor\":\"%s\",\"dns_name\":\"%s\",\"domain\":\"lan\",\"mdns\":\"%s\",\"netbios\":\"%s\",\"llmnr\":\"%s\",\"rx_mb\":\"%s\",\"tx_mb\":\"%s\",\"total_mb\":\"%s\",\"rx_bytes\":%.0f,\"tx_bytes\":%.0f,\"total_bytes\":%.0f,\"connected\":false,\"blocked\":%s,\"status\":\"disconnected\",\"last_seen\":%.0f,\"cap_web\":%s,\"cap_mdns\":%s,\"cap_upnp\":%s,\"cap_ping\":%s}",
          esc_json(hip), esc_json(hmac), esc_json(hname), esc_json(pt), esc_json(v_nm), esc_json(d_nm), esc_json(m_nm), esc_json(nb_nm), esc_json(ll_nm), rx_mb, tx_mb, tot_mb, h_rx, h_tx, h_tot, blk, c_last, cap_w, cap_b, cap_u, cap_p;
      }
    }
  }

  while ((getline bline < "/etc/blocked_clients.json") > 0) {
    if (bline ~ /"ip":/ || bline ~ /"mac":/) {
      bip = ""; bmac = ""; bname = "Blocked Device";
      nb = split(bline, bp, "\"");
      for (k = 1; k <= nb; k++) {
        if (bp[k] == "ip") bip = bp[k+2];
        if (bp[k] == "mac") bmac = tolower(bp[k+2]);
        if (bp[k] == "name") bname = bp[k+2];
      }
      if (bmac != "" && !(bmac in all_macs) && bmac != router_mac) {
        all_macs[bmac] = 1;
        v_nm = get_vendor(bmac);
        d_nm = (bname != "" && bname != "Device" && bname != "Blocked Device") ? tolower(bname) ".lan" : "";
        m_nm = (bip in ip_mdns && ip_mdns[bip] != "") ? ip_mdns[bip] : ((bname != "" && bname != "Device" && bname != "Blocked Device") ? tolower(bname) ".local" : "");
        ll_nm = (bname != "" && bname != "Device" && bname != "Blocked Device") ? toupper(bname) : "";
        nb_nm = (bip in netbios_name && netbios_name[bip] != "") ? netbios_name[bip] : ll_nm;
        c_last = (bmac in hist_last_seen) ? hist_last_seen[bmac] : 0;
        printf ",{\"ip\":\"%s\",\"ipv6\":\"\",\"ipv6_list\":[],\"mac\":\"%s\",\"name\":\"%s\",\"port\":\"LAN\",\"vendor\":\"%s\",\"dns_name\":\"%s\",\"domain\":\"lan\",\"mdns\":\"%s\",\"netbios\":\"%s\",\"llmnr\":\"%s\",\"rx_mb\":\"0.00\",\"tx_mb\":\"0.00\",\"total_mb\":\"0.00\",\"rx_bytes\":0,\"tx_bytes\":0,\"total_bytes\":0,\"connected\":false,\"blocked\":true,\"status\":\"blocked\",\"last_seen\":%.0f,\"cap_web\":false,\"cap_mdns\":false,\"cap_upnp\":false,\"cap_ping\":false}",
          esc_json(bip), esc_json(bmac), esc_json(bname), esc_json(v_nm), esc_json(d_nm), esc_json(m_nm), esc_json(nb_nm), esc_json(ll_nm), c_last;
      }
    }
  }
  close("/etc/blocked_clients.json");

  printf "]";
}
