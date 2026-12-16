package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	icmpv6NeighborSolicitation  = 135
	icmpv6NeighborAdvertisement = 136
	ndpOptSourceLinkLayer       = 1
	ndpOptTargetLinkLayer       = 2
	ndpManagedRouteMetric       = "512"
)

type ipv6NeighEntry struct {
	IP    net.IP
	Dev   string
	MAC   string
	State string
}

type ipv6RouteEntry struct {
	Dst     string
	Dev     string
	Via     string
	Metric  string
	Unreach bool
}

func startIPv6NDPManager() {
	time.Sleep(2 * time.Second)
	m := newIPv6NDPManager()
	m.runLoop()
}

type ipv6NDPManager struct {
	lastAnnounceTime map[string]time.Time
	lastTargetsKey   map[string]string
	lastProbeTime    map[string]time.Time
}

func newIPv6NDPManager() *ipv6NDPManager {
	return &ipv6NDPManager{
		lastAnnounceTime: make(map[string]time.Time),
		lastTargetsKey:   make(map[string]string),
		lastProbeTime:    make(map[string]time.Time),
	}
}

func (m *ipv6NDPManager) runLoop() {
	ticker := time.NewTicker(6 * time.Second)
	defer ticker.Stop()

	m.tick()
	for range ticker.C {
		m.tick()
	}
}

func (m *ipv6NDPManager) tick() {
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/accept_untracked_na", "1")
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/proxy_ndp", "1")

	mode := readMeshMode()
	if mode == "repeater" {
		m.syncRepeater()
		return
	}
	m.syncMainRouterUSB()
}

func readMeshMode() string {
	data, err := os.ReadFile("/etc/config/maxnet_mesh")
	if err != nil {
		return "router"
	}
	inLocal := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "config ") {
			inLocal = strings.Contains(line, "'local'") || strings.Contains(line, `"local"`)
			continue
		}
		if inLocal && strings.HasPrefix(line, "option mode ") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "option mode "))
			val = strings.Trim(val, "'\"")
			if val != "" {
				return val
			}
		}
	}
	return "router"
}

func ensureSysctlVal(path, want string) {
	cur, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if strings.TrimSpace(string(cur)) == want {
		return
	}
	_ = os.WriteFile(path, []byte(want), 0644)
}

func isGlobalUnicastV6(ip net.IP) bool {
	ip16 := ip.To16()
	if ip16 == nil || ip.To4() != nil {
		return false
	}
	return (ip16[0] & 0xe0) == 0x20
}

func ipv6Prefix64(ip net.IP) string {
	ip16 := ip.To16()
	if ip16 == nil || ip.To4() != nil {
		return ""
	}
	masked := make(net.IP, net.IPv6len)
	copy(masked, ip16[:8])
	return masked.String() + "/64"
}

func solicitedNodeMulticast(target net.IP) net.IP {
	t := target.To16()
	if t == nil {
		return nil
	}
	dst := net.ParseIP("ff02::1:ff00:0").To16()
	dst[13] = t[13]
	dst[14] = t[14]
	dst[15] = t[15]
	return dst
}

func computeICMPv6Checksum(src, dst net.IP, pkt []byte) uint16 {
	s16 := src.To16()
	d16 := dst.To16()
	if s16 == nil || d16 == nil {
		return 0
	}
	var sum uint32
	addBytes := func(b []byte) {
		for i := 0; i+1 < len(b); i += 2 {
			sum += uint32(binary.BigEndian.Uint16(b[i : i+2]))
		}
		if len(b)%2 == 1 {
			sum += uint32(b[len(b)-1]) << 8
		}
	}
	addBytes(s16)
	addBytes(d16)
	var pseudoTail [8]byte
	binary.BigEndian.PutUint32(pseudoTail[0:4], uint32(len(pkt)))
	pseudoTail[7] = syscall.IPPROTO_ICMPV6
	addBytes(pseudoTail[:])
	addBytes(pkt)

	for (sum >> 16) != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func buildICMPv6NA(srcIP, dstIP, targetIP net.IP, mac net.HardwareAddr) []byte {
	t := targetIP.To16()
	if t == nil || len(mac) != 6 {
		return nil
	}
	pkt := make([]byte, 32)
	pkt[0] = icmpv6NeighborAdvertisement
	pkt[1] = 0
	// Override=1 (0x20000000) so upstream bridge/host refreshes target MAC mapping
	binary.BigEndian.PutUint32(pkt[4:8], 0x20000000)
	copy(pkt[8:24], t)
	pkt[24] = ndpOptTargetLinkLayer
	pkt[25] = 1
	copy(pkt[26:32], mac)
	csum := computeICMPv6Checksum(srcIP, dstIP, pkt)
	binary.BigEndian.PutUint16(pkt[2:4], csum)
	return pkt
}

func buildICMPv6NS(srcIP, dstIP, targetIP net.IP, mac net.HardwareAddr) []byte {
	t := targetIP.To16()
	if t == nil || len(mac) != 6 {
		return nil
	}
	pkt := make([]byte, 32)
	pkt[0] = icmpv6NeighborSolicitation
	pkt[1] = 0
	copy(pkt[8:24], t)
	pkt[24] = ndpOptSourceLinkLayer
	pkt[25] = 1
	copy(pkt[26:32], mac)
	csum := computeICMPv6Checksum(srcIP, dstIP, pkt)
	binary.BigEndian.PutUint16(pkt[2:4], csum)
	return pkt
}

func sendICMPv6Raw(ifaceName string, srcIP, dstIP net.IP, pkt []byte) error {
	if len(pkt) == 0 {
		return nil
	}
	ifi, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return err
	}
	s16 := srcIP.To16()
	d16 := dstIP.To16()
	if s16 == nil || d16 == nil {
		return fmt.Errorf("invalid ipv6 address")
	}
	fd, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_RAW, syscall.IPPROTO_ICMPV6)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	_ = syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_MULTICAST_HOPS, 255)
	_ = syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_UNICAST_HOPS, 255)
	_ = syscall.SetsockoptInt(fd, syscall.IPPROTO_IPV6, syscall.IPV6_MULTICAST_IF, ifi.Index)

	var srcSA syscall.SockaddrInet6
	copy(srcSA.Addr[:], s16)
	srcSA.ZoneId = uint32(ifi.Index)
	_ = syscall.Bind(fd, &srcSA)

	var dstSA syscall.SockaddrInet6
	copy(dstSA.Addr[:], d16)
	dstSA.ZoneId = uint32(ifi.Index)
	return syscall.Sendto(fd, pkt, 0, &dstSA)
}

func ifaceAddrsV6(ifi net.Interface) (linkLocal net.IP, globals []net.IP) {
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil, nil
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.To4() != nil {
			continue
		}
		if ipNet.IP.IsLinkLocalUnicast() && linkLocal == nil {
			linkLocal = ipNet.IP
		} else if isGlobalUnicastV6(ipNet.IP) {
			globals = append(globals, ipNet.IP)
		}
	}
	return linkLocal, globals
}

func parseIPv6NeighOutput(out string) []ipv6NeighEntry {
	var res []ipv6NeighEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		ip := net.ParseIP(fields[0])
		if ip == nil || ip.To4() != nil {
			continue
		}
		e := ipv6NeighEntry{IP: ip, State: fields[len(fields)-1]}
		for i := 1; i < len(fields); i++ {
			switch fields[i] {
			case "dev":
				if i+1 < len(fields) {
					e.Dev = fields[i+1]
					i++
				}
			case "lladdr":
				if i+1 < len(fields) {
					e.MAC = fields[i+1]
					i++
				}
			}
		}
		if e.Dev != "" {
			res = append(res, e)
		}
	}
	return res
}

func parseIPv6RouteOutput(out string) []ipv6RouteEntry {
	var res []ipv6RouteEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		e := ipv6RouteEntry{}
		idx := 0
		if fields[0] == "unreachable" || fields[0] == "prohibit" || fields[0] == "blackhole" {
			e.Unreach = fields[0] == "unreachable"
			idx = 1
		}
		if idx >= len(fields) {
			continue
		}
		e.Dst = fields[idx]
		for i := idx + 1; i < len(fields); i++ {
			switch fields[i] {
			case "dev":
				if i+1 < len(fields) {
					e.Dev = fields[i+1]
					i++
				}
			case "via":
				if i+1 < len(fields) {
					e.Via = fields[i+1]
					i++
				}
			case "metric":
				if i+1 < len(fields) {
					e.Metric = fields[i+1]
					i++
				}
			}
		}
		res = append(res, e)
	}
	return res
}

func readIPv6Neighs() []ipv6NeighEntry {
	out, err := exec.Command("ip", "-6", "neigh", "show").Output()
	if err != nil {
		return nil
	}
	return parseIPv6NeighOutput(string(out))
}

func readIPv6Routes() []ipv6RouteEntry {
	out, err := exec.Command("ip", "-6", "route", "show").Output()
	if err != nil {
		return nil
	}
	return parseIPv6RouteOutput(string(out))
}

func findRepeaterSTAIfaces() []net.Interface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var stas []net.Interface
	for _, ifi := range ifaces {
		if (ifi.Flags & net.FlagUp) == 0 {
			continue
		}
		if strings.Contains(ifi.Name, "-sta") || isManagedWirelessIface(ifi.Name) {
			stas = append(stas, ifi)
		}
	}
	return stas
}

func isManagedWirelessIface(name string) bool {
	if !strings.HasPrefix(name, "wlan") && !strings.HasPrefix(name, "phy") {
		return false
	}
	// nl80211 iftype 2 = station/managed
	data, err := os.ReadFile(filepath.Join("/sys/class/net", name, "iftype"))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(data)) == "2"
}

func (m *ipv6NDPManager) syncRepeater() {
	stas := findRepeaterSTAIfaces()
	if len(stas) == 0 {
		return
	}

	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/accept_dad", "0")
	ensureSysctlVal("/sys/class/net/br-lan/bridge/multicast_snooping", "0")

	routes := readIPv6Routes()
	neighs := readIPv6Neighs()
	allNodes := net.ParseIP("ff02::1")

	now := time.Now()
	for k, ts := range m.lastProbeTime {
		if now.Sub(ts) > 10*time.Minute {
			delete(m.lastProbeTime, k)
		}
	}

	for _, sta := range stas {
		var announceTargets []string
		var targetIPs []net.IP
		seenTarget := make(map[string]bool)

		base := filepath.Join("/proc/sys/net/ipv6/conf", sta.Name)
		ensureSysctlVal(filepath.Join(base, "disable_ipv6"), "0")
		ensureSysctlVal(filepath.Join(base, "accept_ra"), "2")
		ensureSysctlVal(filepath.Join(base, "accept_ra_defrtr"), "1")
		ensureSysctlVal(filepath.Join(base, "accept_ra_pinfo"), "1")
		ensureSysctlVal(filepath.Join(base, "accept_ra_rt_info_max_plen"), "64")
		ensureSysctlVal(filepath.Join(base, "force_tllao"), "1")
		ensureSysctlVal(filepath.Join(base, "ndisc_notify"), "1")
		ensureSysctlVal(filepath.Join(base, "proxy_ndp"), "1")
		ensureSysctlVal(filepath.Join(base, "accept_untracked_na"), "1")

		staLL, staGlobals := ifaceAddrsV6(sta)
		gwLL := findDefaultGWLinkLocal(routes, sta.Name)

		prefixSet := make(map[string]bool)
		for _, g := range staGlobals {
			if p := ipv6Prefix64(g); p != "" {
				prefixSet[p] = true
			}
			key := g.String()
			if !seenTarget[key] {
				seenTarget[key] = true
				targetIPs = append(targetIPs, g)
				announceTargets = append(announceTargets, key)
			}
		}

		for _, n := range neighs {
			if n.Dev == "br-lan" && isGlobalUnicastV6(n.IP) && n.State != "FAILED" {
				if p := ipv6Prefix64(n.IP); p != "" {
					prefixSet[p] = true
				}
				key := n.IP.String()
				if !seenTarget[key] {
					seenTarget[key] = true
					targetIPs = append(targetIPs, n.IP)
					announceTargets = append(announceTargets, key)
				}
			}
		}

		// Override odhcpd's unreachable /64 route on lo so repeater & clients can reach upstream subnet hosts
		if gwLL != "" {
			for pfx := range prefixSet {
				if !hasRouteViaDev(routes, pfx, gwLL, sta.Name) {
					_ = exec.Command("ip", "-6", "route", "replace", pfx, "via", gwLL, "dev", sta.Name, "metric", ndpManagedRouteMetric).Run()
				}
			}
		}

		if staLL != nil && len(sta.HardwareAddr) == 6 && len(targetIPs) > 0 {
			targetsKey := strings.Join(announceTargets, ",")
			lastTS := m.lastAnnounceTime[sta.Name]
			due := lastTS.IsZero() || time.Since(lastTS) >= 12*time.Second || targetsKey != m.lastTargetsKey[sta.Name]
			if due {
				for _, tip := range targetIPs {
					pkt := buildICMPv6NA(staLL, allNodes, tip, sta.HardwareAddr)
					_ = sendICMPv6Raw(sta.Name, staLL, allNodes, pkt)
				}
				if gwIP := net.ParseIP(gwLL); gwIP != nil {
					nsPkt := buildICMPv6NS(staLL, gwIP, gwIP, sta.HardwareAddr)
					_ = sendICMPv6Raw(sta.Name, staLL, gwIP, nsPkt)
				}
				m.lastAnnounceTime[sta.Name] = time.Now()
				m.lastTargetsKey[sta.Name] = targetsKey
			}
		}
	}
}

func findDefaultGWLinkLocal(routes []ipv6RouteEntry, dev string) string {
	for _, r := range routes {
		if r.Dst == "default" && r.Dev == dev && strings.HasPrefix(r.Via, "fe80:") && !r.Unreach {
			return r.Via
		}
	}
	return ""
}

func hasRouteViaDev(routes []ipv6RouteEntry, dst, via, dev string) bool {
	for _, r := range routes {
		if r.Dst == dst && r.Via == via && r.Dev == dev && !r.Unreach {
			return true
		}
	}
	return false
}

func (m *ipv6NDPManager) syncMainRouterUSB() {
	ifaces, err := net.Interfaces()
	if err != nil {
		return
	}

	usbPrefixes := make(map[string]string) // /64 -> dev
	usbLocalIPs := make(map[string]bool)
	for _, ifi := range ifaces {
		if (ifi.Flags&net.FlagUp) == 0 || !strings.HasPrefix(ifi.Name, "usb") {
			continue
		}
		_, globals := ifaceAddrsV6(ifi)
		for _, g := range globals {
			usbLocalIPs[g.String()] = true
			if p := ipv6Prefix64(g); p != "" {
				usbPrefixes[p] = ifi.Name
			}
		}
	}
	if len(usbPrefixes) == 0 {
		return
	}

	brLan, err := net.InterfaceByName("br-lan")
	if err != nil || len(brLan.HardwareAddr) != 6 {
		return
	}
	brLL, _ := ifaceAddrsV6(*brLan)

	neighs := readIPv6Neighs()
	routes := readIPv6Routes()

	routeByHost := make(map[string]string)
	for _, r := range routes {
		if strings.HasSuffix(r.Dst, "/128") && !r.Unreach && r.Dev == "br-lan" {
			host := strings.TrimSuffix(r.Dst, "/128")
			routeByHost[host] = r.Metric
		} else if !strings.Contains(r.Dst, "/") && net.ParseIP(r.Dst) != nil && !r.Unreach && r.Dev == "br-lan" {
			routeByHost[r.Dst] = r.Metric
		}
	}

	// 1) Heal INCOMPLETE/FAILED neighbors on usb* by probing br-lan with NS
	for _, n := range neighs {
		if !strings.HasPrefix(n.Dev, "usb") || !isGlobalUnicastV6(n.IP) {
			continue
		}
		if n.State != "FAILED" && n.State != "INCOMPLETE" {
			continue
		}
		key := n.IP.String()
		if usbLocalIPs[key] {
			continue
		}
		pfx := ipv6Prefix64(n.IP)
		if usbPrefixes[pfx] == "" {
			continue
		}
		if time.Since(m.lastProbeTime[key]) < 4*time.Second {
			continue
		}
		m.lastProbeTime[key] = time.Now()
		_ = exec.Command("ip", "-6", "neigh", "del", key, "dev", n.Dev).Run()
		if brLL != nil {
			solDst := solicitedNodeMulticast(n.IP)
			if solDst != nil {
				pkt := buildICMPv6NS(brLL, solDst, n.IP, brLan.HardwareAddr)
				_ = sendICMPv6Raw("br-lan", brLL, solDst, pkt)
			}
		}
	}

	// 2) Ensure active global neighbors learned on br-lan matching usb* /64 always have a /128 route
	activeBrHosts := make(map[string]bool)
	for _, n := range neighs {
		if n.Dev != "br-lan" || !isGlobalUnicastV6(n.IP) {
			continue
		}
		if n.State != "REACHABLE" && n.State != "STALE" && n.State != "DELAY" && n.State != "PROBE" {
			continue
		}
		key := n.IP.String()
		if usbLocalIPs[key] || usbPrefixes[ipv6Prefix64(n.IP)] == "" {
			continue
		}
		activeBrHosts[key] = true
		if _, hasRoute := routeByHost[key]; !hasRoute {
			_ = exec.Command("ip", "-6", "route", "replace", key+"/128", "dev", "br-lan", "metric", ndpManagedRouteMetric).Run()
		}
	}

	// 3) Prune our own managed metric-512 /128 routes when prefix changed or client disappeared
	for host, metric := range routeByHost {
		if metric != ndpManagedRouteMetric {
			continue
		}
		ip := net.ParseIP(host)
		if ip == nil {
			continue
		}
		if usbPrefixes[ipv6Prefix64(ip)] == "" || !activeBrHosts[host] {
			_ = exec.Command("ip", "-6", "route", "del", host+"/128", "dev", "br-lan", "metric", ndpManagedRouteMetric).Run()
		}
	}
}
