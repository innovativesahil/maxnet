package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	meshHostsFilePath    = "/tmp/hosts/mesh.hosts"
	netbiosCacheJSONPath = "/tmp/netbios_cache.json"
)

var (
	lanNamesTSVPath     = "/tmp/lan_names.tsv"
	lanNamesPersistPath = "/etc/lan_names_cache.tsv"
	dhcpLeasesPath      = "/tmp/dhcp.leases"
)

type lanNameRecord struct {
	MAC     string `json:"mac"`
	IP      string `json:"ip"`
	Name    string `json:"name"`
	MDNS    string `json:"mdns,omitempty"`
	NetBIOS string `json:"netbios,omitempty"`
	Service string `json:"service,omitempty"`
	Caps    string `json:"caps,omitempty"`
	Source  string `json:"source,omitempty"`
}

var (
	meshHostsTimerMu sync.Mutex
	meshHostsTimer   *time.Timer
	meshHostsSyncMu  sync.Mutex

	lanProbeMu       sync.Mutex
	lanLastProbeUnix atomic.Int64
)

func scheduleMeshHostsSync() {
	meshHostsTimerMu.Lock()
	defer meshHostsTimerMu.Unlock()
	if meshHostsTimer != nil {
		meshHostsTimer.Reset(150 * time.Millisecond)
		return
	}
	meshHostsTimer = time.AfterFunc(150*time.Millisecond, func() {
		syncMeshHostsFile()
	})
}

func cleanDNSLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimSuffix(raw, ".")
	for _, suf := range []string{".local", ".lan"} {
		if strings.HasSuffix(strings.ToLower(raw), suf) {
			raw = raw[:len(raw)-len(suf)]
			break
		}
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

func probeHTTPTitle(ip string, timeout time.Duration) string {
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DisableKeepAlives: true,
		},
	}
	resp, err := client.Get("http://" + ip + "/")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	buf, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := string(buf)
	low := strings.ToLower(body)
	start := strings.Index(low, "<title>")
	if start < 0 {
		return ""
	}
	start += 7
	end := strings.Index(low[start:], "</title>")
	if end <= 0 {
		return ""
	}
	title := cleanDisplayName(body[start : start+end])
	tl := strings.ToLower(title)
	if title == "" || tl == "404" || tl == "error" || tl == "index" || strings.HasPrefix(tl, "index of") || tl == "login" {
		return ""
	}
	return title
}

func cleanDisplayName(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.Trim(raw, "\x00\r\n\t ")
	if len(raw) > 64 {
		raw = strings.TrimSpace(raw[:64])
	}
	return raw
}

func syncMeshHostsFile() {
	meshHostsSyncMu.Lock()
	defer meshHostsSyncMu.Unlock()

	mode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
	var out strings.Builder
	if mode == "router" || mode == "wisp" {
		selfID := strings.ToLower(getLocalDeviceID())
		selfIP := getLocalLanIP()
		peers := loadMeshPeers()
		type entry struct {
			ip   string
			host string
		}
		var rows []entry
		peerCacheMu.RLock()
		for _, p := range peers {
			id := strings.ToLower(p.ApID)
			if id == "" || id == selfID {
				continue
			}
			c, ok := peerCache[id]
			if !ok || !c.Online {
				continue
			}
			ip := p.IP
			if c.Telemetry != nil {
				if lip, _ := c.Telemetry["lan_ip"].(string); lip != "" {
					ip = lip
				}
			}
			ip = strings.TrimSpace(ip)
			parsed := net.ParseIP(ip).To4()
			if parsed == nil || ip == selfIP || ip == "10.0.0.254" || ip == "192.168.100.254" {
				continue
			}
			host := p.Name
			if c.Telemetry != nil {
				if th, _ := c.Telemetry["hostname"].(string); th != "" {
					host = th
				}
			}
			label := cleanDNSLabel(host)
			if label == "" {
				continue
			}
			rows = append(rows, entry{ip: parsed.String(), host: label})
		}
		peerCacheMu.RUnlock()

		sort.Slice(rows, func(i, j int) bool {
			if rows[i].ip != rows[j].ip {
				return rows[i].ip < rows[j].ip
			}
			return rows[i].host < rows[j].host
		})
		seenHost := make(map[string]bool)
		for _, r := range rows {
			low := strings.ToLower(r.host)
			if low == "maxnet" || seenHost[low] {
				continue
			}
			seenHost[low] = true
			out.WriteString(r.ip)
			out.WriteByte(' ')
			out.WriteString(low)
			out.WriteString(".lan ")
			out.WriteString(r.host)
			out.WriteByte('\n')
		}
	}

	writeFileIfChangedAndHupDnsmasq(meshHostsFilePath, []byte(out.String()))
}

func writeFileIfChangedAndHupDnsmasq(path string, data []byte) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = exec.Command("killall", "-HUP", "dnsmasq").Run()
}

func writeFileIfChangedAtomic(path string, data []byte) bool {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return false
	}
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	return true
}

func syncAvahiHostname(host string) {
	h := cleanDNSLabel(host)
	if h == "" {
		return
	}
	data, err := os.ReadFile("/etc/avahi/avahi-daemon.conf")
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	var out []string
	inSrv := false
	sawHost := false
	sawAllow := false
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "[server]" {
			inSrv = true
			out = append(out, line)
			continue
		}
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			if inSrv {
				if !sawHost {
					out = append(out, "host-name="+h)
					sawHost = true
				}
				if !sawAllow {
					out = append(out, "allow-interfaces=br-lan")
					sawAllow = true
				}
			}
			inSrv = false
			out = append(out, line)
			continue
		}
		if inSrv && strings.HasPrefix(trim, "host-name=") {
			out = append(out, "host-name="+h)
			sawHost = true
			continue
		}
		if inSrv && (strings.HasPrefix(trim, "allow-interfaces=") || strings.HasPrefix(trim, "#allow-interfaces=")) {
			out = append(out, "allow-interfaces=br-lan")
			sawAllow = true
			continue
		}
		out = append(out, line)
	}
	if inSrv {
		if !sawHost {
			out = append(out, "host-name="+h)
		}
		if !sawAllow {
			out = append(out, "allow-interfaces=br-lan")
		}
	}
	_ = os.Remove("/etc/avahi/hosts")
	if writeFileIfChangedAtomic("/etc/avahi/avahi-daemon.conf", []byte(strings.Join(out, "\n"))) {
		go func() {
			_ = exec.Command("/etc/init.d/avahi-daemon", "restart").Run()
		}()
	}
}

func buildNetBIOSStatusQuery(txID uint16) []byte {
	pkt := make([]byte, 50)
	binary.BigEndian.PutUint16(pkt[0:2], txID)
	binary.BigEndian.PutUint16(pkt[4:6], 1) // QDCOUNT = 1
	pkt[12] = 32
	// First-level encode "*\x00..." -> "CK" + 30x 'A'
	pkt[13] = 'C'
	pkt[14] = 'K'
	for i := 15; i < 45; i++ {
		pkt[i] = 'A'
	}
	pkt[45] = 0
	binary.BigEndian.PutUint16(pkt[46:48], 0x0021) // NBSTAT
	binary.BigEndian.PutUint16(pkt[48:50], 0x0001) // IN
	return pkt
}

func parseNetBIOSNodeStatus(pkt []byte) string {
	if len(pkt) < 12 {
		return ""
	}
	qd := int(binary.BigEndian.Uint16(pkt[4:6]))
	an := int(binary.BigEndian.Uint16(pkt[6:8]))
	pos := 12
	skipName := func() bool {
		jumps := 0
		for pos < len(pkt) && jumps < 16 {
			l := int(pkt[pos])
			if l == 0 {
				pos++
				return true
			}
			if l&0xC0 == 0xC0 {
				if pos+1 >= len(pkt) {
					return false
				}
				pos += 2
				return true
			}
			pos += 1 + l
			jumps++
		}
		return false
	}
	for i := 0; i < qd; i++ {
		if !skipName() || pos+4 > len(pkt) {
			return ""
		}
		pos += 4
	}
	for i := 0; i < an; i++ {
		if !skipName() || pos+10 > len(pkt) {
			return ""
		}
		rtype := binary.BigEndian.Uint16(pkt[pos : pos+2])
		rdlen := int(binary.BigEndian.Uint16(pkt[pos+8 : pos+10]))
		pos += 10
		if pos+rdlen > len(pkt) {
			return ""
		}
		if rtype == 0x0021 && rdlen >= 1 {
			num := int(pkt[pos])
			off := pos + 1
			for n := 0; n < num && off+18 <= pos+rdlen; n++ {
				rawName := strings.TrimSpace(string(pkt[off : off+15]))
				suffix := pkt[off+15]
				flags := binary.BigEndian.Uint16(pkt[off+16 : off+18])
				off += 18
				isGroup := (flags & 0x8000) != 0
				if isGroup || rawName == "" || strings.Contains(rawName, "__MSBROWSE__") {
					continue
				}
				if suffix == 0x00 || suffix == 0x20 {
					clean := cleanDisplayName(rawName)
					if clean != "" {
						return clean
					}
				}
			}
		}
		pos += rdlen
	}
	return ""
}

func buildDNSQuery(txID uint16, name string, qtype uint16) []byte {
	var buf bytes.Buffer
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[0:2], txID)
	binary.BigEndian.PutUint16(hdr[4:6], 1)
	buf.Write(hdr)
	for _, part := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if part == "" || len(part) > 63 {
			continue
		}
		buf.WriteByte(byte(len(part)))
		buf.WriteString(part)
	}
	buf.WriteByte(0)
	tail := make([]byte, 4)
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], 1)
	buf.Write(tail)
	return buf.Bytes()
}

func readDNSNameAt(pkt []byte, offset int) (string, int, bool) {
	pos := offset
	endPos := -1
	var parts []string
	visited := 0
	for pos < len(pkt) && visited < 32 {
		visited++
		l := int(pkt[pos])
		if l == 0 {
			if endPos == -1 {
				endPos = pos + 1
			}
			return strings.Join(parts, "."), endPos, true
		}
		if l&0xC0 == 0xC0 {
			if pos+1 >= len(pkt) {
				return "", pos, false
			}
			if endPos == -1 {
				endPos = pos + 2
			}
			ptr := int(binary.BigEndian.Uint16(pkt[pos:pos+2]) & 0x3FFF)
			if ptr >= len(pkt) {
				return "", pos, false
			}
			pos = ptr
			continue
		}
		if l > 63 || pos+1+l > len(pkt) {
			return "", pos, false
		}
		parts = append(parts, string(pkt[pos+1:pos+1+l]))
		pos += 1 + l
	}
	return "", pos, false
}

func parseDNSResponseHost(pkt []byte) (fqdn string, instanceName string, ip4 string) {
	if len(pkt) < 12 {
		return "", "", ""
	}
	qd := int(binary.BigEndian.Uint16(pkt[4:6]))
	an := int(binary.BigEndian.Uint16(pkt[6:8]))
	ns := int(binary.BigEndian.Uint16(pkt[8:10]))
	ar := int(binary.BigEndian.Uint16(pkt[10:12]))
	pos := 12
	for i := 0; i < qd; i++ {
		_, next, ok := readDNSNameAt(pkt, pos)
		if !ok || next+4 > len(pkt) {
			return "", "", ""
		}
		pos = next + 4
	}
	totalRR := an + ns + ar
	for i := 0; i < totalRR && pos < len(pkt); i++ {
		owner, next, ok := readDNSNameAt(pkt, pos)
		if !ok || next+10 > len(pkt) {
			break
		}
		rtype := binary.BigEndian.Uint16(pkt[next : next+2])
		rdlen := int(binary.BigEndian.Uint16(pkt[next+8 : next+10]))
		rdata := next + 10
		if rdata+rdlen > len(pkt) {
			break
		}
		switch rtype {
		case 1: // A
			if rdlen == 4 {
				ip4 = net.IPv4(pkt[rdata], pkt[rdata+1], pkt[rdata+2], pkt[rdata+3]).String()
				if strings.HasSuffix(strings.ToLower(owner), ".local") && fqdn == "" {
					fqdn = owner
				}
			}
		case 12: // PTR
			if target, _, ok := readDNSNameAt(pkt, rdata); ok && target != "" {
				low := strings.ToLower(target)
				if strings.HasSuffix(low, "._http._tcp.local") || strings.HasSuffix(low, "._workstation._tcp.local") || strings.HasSuffix(low, "._smb._tcp.local") {
					idx := strings.Index(target, "._")
					if idx > 0 && instanceName == "" {
						cand := target[:idx]
						if bi := strings.Index(cand, " ["); bi > 0 {
							cand = cand[:bi]
						}
						instanceName = cleanDisplayName(cand)
					}
				} else if strings.HasSuffix(low, ".local") || fqdn == "" {
					fqdn = target
				}
			}
		case 33: // SRV
			if rdlen >= 6 {
				if target, _, ok := readDNSNameAt(pkt, rdata+6); ok && strings.HasSuffix(strings.ToLower(target), ".local") {
					fqdn = target
				}
			}
		}
		pos = rdata + rdlen
	}
	return fqdn, instanceName, ip4
}

func reverseARPA(ipStr string) string {
	ip := net.ParseIP(ipStr).To4()
	if ip == nil {
		return ""
	}
	return net.IPv4(ip[3], ip[2], ip[1], ip[0]).String() + ".in-addr.arpa"
}

func probeNetBIOSName(ip string, timeout time.Duration) string {
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(ip, "137"), timeout)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(buildNetBIOSStatusQuery(0xA519)); err != nil {
		return ""
	}
	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil || n < 12 {
		return ""
	}
	return parseNetBIOSNodeStatus(buf[:n])
}

func probeUnicastMDNS(ip string, timeout time.Duration) (mdnsName string, svcName string) {
	arpa := reverseARPA(ip)
	if arpa == "" {
		return "", ""
	}
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(ip, "5353"), timeout)
	if err != nil {
		return "", ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(buildDNSQuery(0x0001, arpa, 12)); err != nil {
		return "", ""
	}
	buf := make([]byte, 1500)
	n, err := conn.Read(buf)
	if err != nil || n < 12 {
		return "", ""
	}
	fqdn, inst, _ := parseDNSResponseHost(buf[:n])
	return fqdn, inst
}

func probeMulticastMDNS(ips []string, wait time.Duration) map[string]lanNameRecord {
	res := make(map[string]lanNameRecord)
	if len(ips) == 0 {
		return res
	}
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return res
	}
	defer pc.Close()
	mcastAddr := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

	// Browse common Bonjour, HTTP/WebDAV/SMB services and query reverse PTRs for unknown neighbors
	for _, svc := range []string{"_services._dns-sd._udp.local", "_http._tcp.local", "_workstation._tcp.local", "_smb._tcp.local"} {
		_, _ = pc.WriteTo(buildDNSQuery(0, svc, 12), mcastAddr)
	}
	maxPtr := len(ips)
	if maxPtr > 48 {
		maxPtr = 48
	}
	for i := 0; i < maxPtr; i++ {
		if arpa := reverseARPA(ips[i]); arpa != "" {
			_, _ = pc.WriteTo(buildDNSQuery(0, arpa, 12), mcastAddr)
		}
	}

	_ = pc.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 2048)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		ua, ok := addr.(*net.UDPAddr)
		if !ok || ua.IP == nil {
			continue
		}
		v4 := ua.IP.To4()
		if v4 == nil {
			continue
		}
		srcIP := v4.String()
		fqdn, inst, ansIP := parseDNSResponseHost(buf[:n])
		targetIP := ansIP
		if targetIP == "" {
			targetIP = srcIP
		}
		if targetIP == "" || (fqdn == "" && inst == "") {
			continue
		}
		rec := res[targetIP]
		rec.IP = targetIP
		if fqdn != "" {
			rec.MDNS = strings.TrimSuffix(fqdn, ".")
			if rec.Name == "" {
				rec.Name = cleanDNSLabel(fqdn)
			}
		}
		if inst != "" {
			rec.Service = inst
			if rec.Name == "" {
				rec.Name = inst
			}
		}
		res[targetIP] = rec
	}
	return res
}

func readARPNeighborMap(excludeIPs map[string]bool) map[string]string {
	out := make(map[string]string)
	data, err := os.ReadFile("/proc/net/arp")
	if err != nil {
		return out
	}
	for idx, line := range strings.Split(string(data), "\n") {
		if idx == 0 {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 6 || f[5] != "br-lan" || f[2] == "0x0" {
			continue
		}
		ip := f[0]
		mac := strings.ToLower(f[3])
		if excludeIPs[ip] || strings.HasPrefix(ip, "10.200.0.") || mac == "" || mac == "00:00:00:00:00:00" || net.ParseIP(ip).To4() == nil {
			continue
		}
		out[ip] = mac
	}
	return out
}

func readSelfBrLanIPs() map[string]bool {
	self := map[string]bool{"127.0.0.1": true, getLocalLanIP(): true}
	iface, err := net.InterfaceByName("br-lan")
	if err != nil {
		return self
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return self
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil {
				self[v4.String()] = true
			}
		}
	}
	return self
}

func readDHCPLeaseInfo(excludeIPs map[string]bool) (map[string]string, map[string]string) {
	macByIP := make(map[string]string)
	hostByIP := make(map[string]string)
	data, err := os.ReadFile(dhcpLeasesPath)
	if err != nil {
		return macByIP, hostByIP
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		mac := strings.ToLower(strings.TrimSpace(f[1]))
		ip := strings.TrimSpace(f[2])
		if excludeIPs[ip] || strings.HasPrefix(ip, "10.200.0.") || net.ParseIP(ip).To4() == nil {
			continue
		}
		if mac != "" && mac != "00:00:00:00:00:00" {
			macByIP[ip] = mac
		}
		if len(f) >= 4 {
			host := cleanDisplayName(f[3])
			if host != "" && host != "*" {
				hostByIP[ip] = host
			}
		}
	}
	return macByIP, hostByIP
}

func probeTCPWeb(ip string, timeout time.Duration) bool {
	if net.ParseIP(ip).To4() == nil {
		return false
	}
	ports := []string{"80", "443", "8080", "5000", "81", "8000", "8888", "8443"}
	var found atomic.Bool
	var wg sync.WaitGroup
	for _, p := range ports {
		wg.Add(1)
		go func(port string) {
			defer wg.Done()
			if found.Load() {
				return
			}
			conn, err := net.DialTimeout("tcp4", net.JoinHostPort(ip, port), timeout)
			if err == nil {
				_ = conn.Close()
				found.Store(true)
			}
		}(p)
	}
	wg.Wait()
	return found.Load()
}

func probePingReachable(ip string) bool {
	if net.ParseIP(ip) == nil || strings.HasPrefix(ip, "-") {
		return false
	}
	return exec.Command("ping", "-4", "-c", "1", "-W", "1", ip).Run() == nil
}

func probeMulticastSSDP(wait time.Duration) map[string]bool {
	res := make(map[string]bool)
	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return res
	}
	defer pc.Close()
	mcast := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	req := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: ssdp:all\r\n\r\n"
	_, _ = pc.WriteTo([]byte(req), mcast)
	_ = pc.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 2048)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		if n <= 0 {
			continue
		}
		ua, ok := addr.(*net.UDPAddr)
		if !ok || ua.IP == nil {
			continue
		}
		if v4 := ua.IP.To4(); v4 != nil {
			res[v4.String()] = true
		}
	}
	return res
}

func probeUnicastSSDP(ip string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("udp4", net.JoinHostPort(ip, "1900"), timeout)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	req := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: upnp:rootdevice\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		return false
	}
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	return err == nil && n > 0
}

func formatClientCaps(web, mdns, upnp, ping bool) string {
	var parts []string
	if web {
		parts = append(parts, "W")
	}
	if mdns {
		parts = append(parts, "B")
	}
	if upnp {
		parts = append(parts, "U")
	}
	if ping {
		parts = append(parts, "P")
	}
	return strings.Join(parts, ",")
}

func loadPersistedLANNamesList() []lanNameRecord {
	byIP := make(map[string]lanNameRecord)
	for _, p := range []string{lanNamesPersistPath, lanNamesTSVPath} {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
			if len(f) < 3 {
				continue
			}
			mac, ip, name := strings.ToLower(strings.TrimSpace(f[0])), strings.TrimSpace(f[1]), cleanDisplayName(f[2])
			if ip == "" {
				continue
			}
			rec := lanNameRecord{MAC: mac, IP: ip, Name: name}
			if len(f) > 3 {
				rec.MDNS = strings.TrimSpace(f[3])
			}
			if len(f) > 4 {
				rec.NetBIOS = strings.TrimSpace(f[4])
			}
			if len(f) > 5 {
				rec.Service = strings.TrimSpace(f[5])
			}
			if len(f) > 6 {
				rec.Caps = strings.TrimSpace(f[6])
			}
			if rec.Name == "" && rec.Caps == "" && rec.MDNS == "" && rec.NetBIOS == "" {
				continue
			}
			byIP[ip] = rec
		}
	}
	out := make([]lanNameRecord, 0, len(byIP))
	for _, rec := range byIP {
		out = append(out, rec)
	}
	return out
}

func loadPersistedLANNamesByIP() map[string]lanNameRecord {
	out := make(map[string]lanNameRecord)
	for _, rec := range loadPersistedLANNamesList() {
		if rec.IP != "" {
			out[rec.IP] = rec
		}
	}
	return out
}

func loadPersistedLANNames() map[string]lanNameRecord {
	out := make(map[string]lanNameRecord)
	for _, rec := range loadPersistedLANNamesList() {
		if rec.IP != "" {
			out[rec.IP] = rec
		}
		if rec.MAC != "" {
			out[rec.MAC] = rec
		}
	}
	return out
}

func refreshLANNames(forceProbe bool) []lanNameRecord {
	lanProbeMu.Lock()
	defer lanProbeMu.Unlock()

	now := time.Now().Unix()
	if !forceProbe && now-lanLastProbeUnix.Load() < 20 {
		if b, err := os.ReadFile(lanNamesTSVPath); err == nil && len(b) > 0 {
			return loadPersistedLANNamesList()
		}
	}

	selfIPs := readSelfBrLanIPs()
	arpMap := readARPNeighborMap(selfIPs)
	dhcpMACMap, dhcpHostMap := readDHCPLeaseInfo(selfIPs)
	// Key records strictly by IP so downstream repeater/bridge clients sharing a proxy ARP MAC never clobber each other
	records := loadPersistedLANNamesByIP()

	// Seed active/known Mesh nodes into LAN name records too
	peerCacheMu.RLock()
	for _, p := range loadMeshPeers() {
		id := strings.ToLower(p.ApID)
		ip := p.IP
		host := p.Name
		if c, ok := peerCache[id]; ok && c.Telemetry != nil {
			if lip, _ := c.Telemetry["lan_ip"].(string); lip != "" {
				ip = lip
			}
			if th, _ := c.Telemetry["hostname"].(string); th != "" {
				host = th
			}
		}
		if ip == "" || host == "" || selfIPs[ip] {
			continue
		}
		records[ip] = lanNameRecord{
			MAC:    id,
			IP:     ip,
			Name:   host,
			MDNS:   strings.ToLower(cleanDNSLabel(host)) + ".local",
			Source: "mesh",
		}
	}
	peerCacheMu.RUnlock()

	if forceProbe || now-lanLastProbeUnix.Load() >= 20 {
		lanLastProbeUnix.Store(now)
		ipSeen := make(map[string]bool)
		var ipList []string
		for ip := range arpMap {
			if !ipSeen[ip] {
				ipSeen[ip] = true
				ipList = append(ipList, ip)
			}
		}
		for ip := range dhcpMACMap {
			if !ipSeen[ip] {
				ipSeen[ip] = true
				ipList = append(ipList, ip)
			}
		}
		sort.Strings(ipList)
		if len(ipList) > 64 {
			ipList = ipList[:64]
		}

		var mu sync.Mutex
		probed := make(map[string]lanNameRecord)
		var mcastRes map[string]lanNameRecord
		var ssdpRes map[string]bool
		var wg sync.WaitGroup

		wg.Add(1)
		go func() {
			defer wg.Done()
			mcastRes = probeMulticastMDNS(ipList, 320*time.Millisecond)
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			ssdpRes = probeMulticastSSDP(350 * time.Millisecond)
		}()

		sem := make(chan struct{}, 16)
		for _, ip := range ipList {
			targetIP := ip
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				nb := probeNetBIOSName(targetIP, 260*time.Millisecond)
				mdnsFQDN, svc := probeUnicastMDNS(targetIP, 260*time.Millisecond)
				hasWeb := probeTCPWeb(targetIP, 180*time.Millisecond)
				hasPing := probePingReachable(targetIP)
				hasUPnP := probeUnicastSSDP(targetIP, 180*time.Millisecond)
				if nb == "" && mdnsFQDN == "" && svc == "" && hasWeb {
					if title := probeHTTPTitle(targetIP, 260*time.Millisecond); title != "" {
						svc = title
					}
				}
				mu.Lock()
				r := probed[targetIP]
				r.IP = targetIP
				r.NetBIOS = nb
				if mdnsFQDN != "" {
					r.MDNS = strings.TrimSuffix(mdnsFQDN, ".")
				}
				if svc != "" {
					r.Service = svc
				}
				r.Caps = formatClientCaps(hasWeb, mdnsFQDN != "", hasUPnP, hasPing)
				probed[targetIP] = r
				mu.Unlock()
			}()
		}
		wg.Wait()

		for _, ip := range ipList {
			rec := records[ip]
			mac := dhcpMACMap[ip]
			if mac == "" {
				mac = arpMap[ip]
			}
			if mac == "" {
				mac = rec.MAC
			}
			rec.MAC = mac
			rec.IP = ip
			var hasWeb, hasMDNS, hasUPnP, hasPing bool
			if rec.MDNS != "" {
				hasMDNS = true
			}
			if r, ok := probed[ip]; ok {
				if r.NetBIOS != "" {
					rec.NetBIOS = r.NetBIOS
				}
				if r.MDNS != "" {
					rec.MDNS = r.MDNS
					hasMDNS = true
				}
				if r.Service != "" {
					rec.Service = r.Service
				}
				if strings.Contains(r.Caps, "W") {
					hasWeb = true
				}
				if strings.Contains(r.Caps, "B") {
					hasMDNS = true
				}
				if strings.Contains(r.Caps, "U") {
					hasUPnP = true
				}
				if strings.Contains(r.Caps, "P") {
					hasPing = true
				}
			}
			if mr, ok := mcastRes[ip]; ok {
				if rec.MDNS == "" && mr.MDNS != "" {
					rec.MDNS = mr.MDNS
				}
				if rec.Service == "" && mr.Service != "" {
					rec.Service = mr.Service
				}
				if mr.MDNS != "" || mr.Service != "" {
					hasMDNS = true
				}
			}
			if ssdpRes[ip] {
				hasUPnP = true
			}
			rec.Caps = formatClientCaps(hasWeb, hasMDNS, hasUPnP, hasPing)
			// Pick best friendly name without overwriting valid DHCP/mesh names with blanks
			best := ""
			switch {
			case rec.Service != "" && (strings.Contains(strings.ToLower(rec.Service), "esp") || rec.MDNS != ""):
				if strings.HasPrefix(strings.ToLower(rec.Service), "esp") {
					best = rec.Service
				}
			}
			if best == "" && rec.MDNS != "" {
				c := cleanDNSLabel(rec.MDNS)
				if c != "" && !strings.EqualFold(c, "android") {
					best = c
				}
			}
			if best == "" && rec.NetBIOS != "" {
				best = rec.NetBIOS
			}
			if best == "" && rec.Service != "" {
				best = rec.Service
			}
			if best != "" {
				rec.Name = best
			} else if rec.Name == "" && dhcpHostMap[ip] != "" {
				rec.Name = dhcpHostMap[ip]
			}
			if rec.Name != "" || rec.Caps != "" {
				records[ip] = rec
			}
		}
	}

	// Build sorted slice & write runtime files
	var list []lanNameRecord
	nbMap := make(map[string]string)
	var tsv strings.Builder
	for _, r := range records {
		if r.IP == "" || (r.Name == "" && r.Caps == "") || selfIPs[r.IP] {
			continue
		}
		list = append(list, r)
		if r.Name != "" {
			nbMap[r.IP] = r.Name
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].IP != list[j].IP {
			return list[i].IP < list[j].IP
		}
		return list[i].MAC < list[j].MAC
	})
	if len(list) > 512 {
		list = list[:512]
	}
	for _, r := range list {
		tsv.WriteString(r.MAC)
		tsv.WriteByte('\t')
		tsv.WriteString(r.IP)
		tsv.WriteByte('\t')
		tsv.WriteString(r.Name)
		tsv.WriteByte('\t')
		tsv.WriteString(r.MDNS)
		tsv.WriteByte('\t')
		tsv.WriteString(r.NetBIOS)
		tsv.WriteByte('\t')
		tsv.WriteString(r.Service)
		tsv.WriteByte('\t')
		tsv.WriteString(r.Caps)
		tsv.WriteByte('\n')
	}

	if nbBytes, err := json.MarshalIndent(nbMap, "", "  "); err == nil {
		writeFileIfChangedAtomic(netbiosCacheJSONPath, append(nbBytes, '\n'))
	}
	tsvBytes := []byte(tsv.String())
	writeFileIfChangedAtomic(lanNamesTSVPath, tsvBytes)
	if len(tsvBytes) > 0 {
		writeFileIfChangedAtomic(lanNamesPersistPath, tsvBytes)
	}
	return list
}

func registerLANNameHandlers() {
	http.HandleFunc("/mesh/local/lan_names", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		probe := r.URL.Query().Get("probe") == "1"
		recs := refreshLANNames(probe)
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":  "ok",
			"count":   len(recs),
			"records": recs,
		})
	})

	go func() {
		time.Sleep(3 * time.Second)
		syncMeshHostsFile()
		refreshLANNames(true)
	}()
}
