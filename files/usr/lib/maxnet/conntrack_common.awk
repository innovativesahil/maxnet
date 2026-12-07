# Shared BusyBox AWK helpers for dual-stack IPv4/IPv6 neighbor, bridge port, and conntrack accounting.

function esc_json(s) {
  gsub(/\\/, "\\\\", s);
  gsub(/"/, "\\\"", s);
  gsub(/[\r\n\t]/, " ", s);
  return s;
}

function clean_tsv_name(s) {
  gsub(/[ \t\r\n"\\]+/, "_", s);
  if (s == "") s = "Device";
  return s;
}

function norm_ip(raw,   s, idx, left_s, right_s, lp, rp, hp, nl, nr, nh, zc, i, h, out) {
  s = tolower(raw);
  sub(/^ +/, "", s);
  sub(/ +$/, "", s);
  sub(/%.*$/, "", s);
  if (s == "") return "";
  if (s ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/) return s;
  if (index(s, ":") == 0) return s;

  idx = index(s, "::");
  if (idx > 0) {
    left_s = substr(s, 1, idx - 1);
    right_s = substr(s, idx + 2);
    nl = (left_s == "") ? 0 : split(left_s, lp, ":");
    nr = (right_s == "") ? 0 : split(right_s, rp, ":");
    zc = 8 - nl - nr;
    if (zc < 0) return s;
    out = "";
    for (i = 1; i <= nl; i++) {
      h = lp[i];
      out = out (out == "" ? "" : ":") substr("0000" h, length(h) + 1, 4);
    }
    for (i = 1; i <= zc; i++) {
      out = out (out == "" ? "" : ":") "0000";
    }
    for (i = 1; i <= nr; i++) {
      h = rp[i];
      out = out (out == "" ? "" : ":") substr("0000" h, length(h) + 1, 4);
    }
    return out;
  }

  nh = split(s, hp, ":");
  if (nh != 8) return s;
  out = "";
  for (i = 1; i <= 8; i++) {
    h = hp[i];
    out = out (out == "" ? "" : ":") substr("0000" h, length(h) + 1, 4);
  }
  return out;
}

function is_ignored_ip(nip) {
  if (nip == "" || nip ~ /^127\./ || nip ~ /\.255$/ || nip == "255.255.255.255" || nip ~ /^2(2[4-9]|3[0-9])\./) return 1;
  if (nip ~ /^fe80:/ || nip ~ /^ff[0-9a-f][0-9a-f]:/ || nip == "0000:0000:0000:0000:0000:0000:0000:0001" || nip == "0000:0000:0000:0000:0000:0000:0000:0000") return 1;
  return 0;
}

function is_unicast_mac(m,   parts, c2) {
  m = tolower(m);
  if (m == "" || m == "00:00:00:00:00:00" || m == "ff:ff:ff:ff:ff:ff") return 0;
  if (split(m, parts, ":") != 6) return 0;
  c2 = tolower(substr(parts[1], 2, 1));
  if (c2 == "1" || c2 == "3" || c2 == "5" || c2 == "7" || c2 == "9" || c2 == "b" || c2 == "d" || c2 == "f") return 0;
  return 1;
}

function load_self_ips(self_ips, lan_ip,   line, p, nip) {
  delete self_ips;
  self_ips["127.0.0.1"] = 1;
  self_ips["0000:0000:0000:0000:0000:0000:0000:0001"] = 1;
  if (lan_ip != "") self_ips[norm_ip(lan_ip)] = 1;
  while (("ip -o addr show 2>/dev/null" | getline line) > 0) {
    split(line, p, " ");
    if ((p[3] == "inet" || p[3] == "inet6") && p[4] != "") {
      sub(/\/.*/, "", p[4]);
      nip = norm_ip(p[4]);
      if (nip != "") self_ips[nip] = 1;
    }
  }
  close("ip -o addr show 2>/dev/null");
}

function init_bridge_ports(port_map_str, port_labels, port_wifi,   items, n, i, kv, lv, pno, lbl) {
  delete port_labels;
  delete port_wifi;
  n = split(port_map_str, items, " ");
  for (i = 1; i <= n; i++) {
    if (split(items[i], kv, "=") == 2 && split(kv[2], lv, ":") == 2) {
      pno = kv[1];
      lbl = lv[1];
      gsub(/_/, " ", lbl);
      port_labels[pno] = lbl;
      port_wifi[pno] = lv[2] + 0;
    }
  }
}

function parse_conntrack_flow(line, ip_to_mac, self_ips, out,   n, f, i, o_src, o_dst, sp, dp, b1, b2, bc, val) {
  out["mac"] = "";
  out["tx"] = 0;
  out["rx"] = 0;
  out["fk"] = "";
  n = split(line, f, " ");
  o_src = ""; o_dst = ""; sp = ""; dp = "";
  b1 = 0; b2 = 0; bc = 0;
  for (i = 1; i <= n; i++) {
    if (f[i] ~ /^src=/ && o_src == "") o_src = norm_ip(substr(f[i], 5));
    else if (f[i] ~ /^dst=/ && o_dst == "") o_dst = norm_ip(substr(f[i], 5));
    else if (f[i] ~ /^sport=/ && sp == "") sp = substr(f[i], 7);
    else if (f[i] ~ /^dport=/ && dp == "") dp = substr(f[i], 7);
    else if (f[i] ~ /^bytes=/) {
      bc++;
      val = substr(f[i], 7) + 0;
      if (bc == 1) b1 = val;
      else if (bc == 2) b2 = val;
    }
  }
  if ((b1 <= 0 && b2 <= 0) || o_src == "" || o_dst == "") return 0;
  if ((o_src in self_ips) || (o_dst in self_ips)) return 0;
  if (is_ignored_ip(o_src) || is_ignored_ip(o_dst)) return 0;

  if ((o_src in ip_to_mac) && !(o_dst in ip_to_mac)) {
    out["mac"] = ip_to_mac[o_src];
    out["tx"] = b1;
    out["rx"] = b2;
    out["fk"] = o_src "|" sp "|" o_dst "|" dp;
    return 1;
  }
  if (!(o_src in ip_to_mac) && (o_dst in ip_to_mac)) {
    out["mac"] = ip_to_mac[o_dst];
    out["rx"] = b1;
    out["tx"] = b2;
    out["fk"] = o_src "|" sp "|" o_dst "|" dp;
    return 1;
  }
  return 0;
}
