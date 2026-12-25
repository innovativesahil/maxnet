package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	packetHost     = 0
	ethTypeIPv4    = 0x0800
	bootpMagic0    = 99
	bootpMagic1    = 130
	bootpMagic2    = 83
	bootpMagic3    = 99
	bootpOpRequest = 1
	bootpOpReply   = 2
	dhcpClientTTL  = 90 * time.Second
	maxDHCPClients = 256
	soAttachFilter = 26
	repairCooldown = 8 * time.Second
)

type bpfInsn struct {
	Code uint16
	Jt   uint8
	Jf   uint8
	K    uint32
}

type sockFprog struct {
	Len    uint16
	Pad    [6]byte
	Filter *bpfInsn
}

type trackedDHCPClient struct {
	xid      uint32
	chaddr   [6]byte
	lastSeen time.Time
}

type ipv4RepeaterManager struct {
	mu                  sync.Mutex
	clients             map[string]trackedDHCPClient // key: lowercase chaddr string
	lastRepairAt        time.Time
	lastDropbearCheckAt time.Time
	lastUpstreamCheckAt time.Time
	lastChanScanAt      time.Time
	staDownSince        time.Time
	lastGwCheckAt       time.Time
	lastGwRenewAt       time.Time
	gwFailCount         int
	lastV6CheckAt       time.Time
	lastWwan6KickAt     time.Time
	lastStaV6Prefix     string
	lastDropbearSig     string
	lastDropbearPort    int
	lastHealthyRelayPID int
	lastRuleCheckAt     time.Time

	activeKey string
	staIfName string
	staIfIdx  int
	staMAC    net.HardwareAddr
	brIfIdx   int
	brMAC     net.HardwareAddr
	brFD      int
	staFD     int
	stopCh    chan struct{}
	wg        sync.WaitGroup
}

func startIPv4RepeaterManager() {
	time.Sleep(2 * time.Second)
	m := newIPv4RepeaterManager()
	m.runLoop()
}

func newIPv4RepeaterManager() *ipv4RepeaterManager {
	return &ipv4RepeaterManager{
		clients: make(map[string]trackedDHCPClient),
		brFD:    -1,
		staFD:   -1,
	}
}

func (m *ipv4RepeaterManager) runLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	m.tick()
	for range ticker.C {
		m.tick()
	}
}

func htons(v uint16) uint16 {
	return (v << 8) | (v >> 8)
}

func bpfBRRequestFilter() []bpfInsn {
	return []bpfInsn{
		{Code: 0x30, Jt: 0, Jf: 0, K: 23},     // ld.b [23] (IP proto)
		{Code: 0x15, Jt: 0, Jf: 6, K: 17},     // jeq #17 (UDP) -> drop[8]
		{Code: 0x28, Jt: 0, Jf: 0, K: 20},     // ld.h [20] (frag)
		{Code: 0x45, Jt: 4, Jf: 0, K: 0x1fff}, // jset #0x1fff -> drop[8]
		{Code: 0xb1, Jt: 0, Jf: 0, K: 14},     // ldx 4*([14]&0xf)
		{Code: 0x48, Jt: 0, Jf: 0, K: 16},     // ld.h [x+16] (udp dport)
		{Code: 0x15, Jt: 0, Jf: 1, K: 67},     // jeq #67 -> drop[8]
		{Code: 0x06, Jt: 0, Jf: 0, K: 0xffff}, // accept
		{Code: 0x06, Jt: 0, Jf: 0, K: 0},      // drop
	}
}

func bpfSTAReplyFilter() []bpfInsn {
	return []bpfInsn{
		{Code: 0x30, Jt: 0, Jf: 0, K: 23},     // ld.b [23] (IP proto)
		{Code: 0x15, Jt: 0, Jf: 8, K: 17},     // jeq #17 (UDP) -> drop[10]
		{Code: 0x28, Jt: 0, Jf: 0, K: 20},     // ld.h [20] (frag)
		{Code: 0x45, Jt: 6, Jf: 0, K: 0x1fff}, // jset #0x1fff -> drop[10]
		{Code: 0xb1, Jt: 0, Jf: 0, K: 14},     // ldx 4*([14]&0xf)
		{Code: 0x48, Jt: 0, Jf: 0, K: 14},     // ld.h [x+14] (udp sport)
		{Code: 0x15, Jt: 0, Jf: 3, K: 67},     // jeq #67 -> drop[10]
		{Code: 0x48, Jt: 0, Jf: 0, K: 16},     // ld.h [x+16] (udp dport)
		{Code: 0x15, Jt: 0, Jf: 1, K: 68},     // jeq #68 -> drop[10]
		{Code: 0x06, Jt: 0, Jf: 0, K: 0xffff}, // accept
		{Code: 0x06, Jt: 0, Jf: 0, K: 0},      // drop
	}
}

func attachBPFFilter(fd int, insns []bpfInsn) error {
	if len(insns) == 0 {
		return nil
	}
	prog := sockFprog{
		Len:    uint16(len(insns)),
		Filter: &insns[0],
	}
	_, _, errno := syscall.Syscall6(
		syscall.SYS_SETSOCKOPT,
		uintptr(fd),
		uintptr(syscall.SOL_SOCKET),
		uintptr(soAttachFilter),
		uintptr(unsafe.Pointer(&prog)),
		unsafe.Sizeof(prog),
		0,
	)
	if errno != 0 {
		return errno
	}
	return nil
}

func openRawIPv4Socket(ifIndex int, filter []bpfInsn) (int, error) {
	proto := int(htons(ethTypeIPv4))
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW, proto)
	if err != nil {
		return -1, err
	}
	_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 2, Usec: 0})
	if err := attachBPFFilter(fd, filter); err != nil {
		_ = syscall.Close(fd)
		return -1, err
	}
	sa := &syscall.SockaddrLinklayer{
		Protocol: htons(ethTypeIPv4),
		Ifindex:  ifIndex,
	}
	if err := syscall.Bind(fd, sa); err != nil {
		_ = syscall.Close(fd)
		return -1, err
	}
	return fd, nil
}

type parsedBOOTPPacket struct {
	Op     uint8
	XID    uint32
	Chaddr [6]byte
	Sport  uint16
	Dport  uint16
}

func parseBOOTPFrame(frame []byte) (parsedBOOTPPacket, bool) {
	var out parsedBOOTPPacket
	if len(frame) < 14+20+8+240 {
		return out, false
	}
	if binary.BigEndian.Uint16(frame[12:14]) != ethTypeIPv4 {
		return out, false
	}
	if (frame[14] >> 4) != 4 {
		return out, false
	}
	ihl := int(frame[14]&0x0f) * 4
	if ihl < 20 || len(frame) < 14+ihl+8+240 {
		return out, false
	}
	if frame[14+9] != 17 {
		return out, false
	}
	udp := frame[14+ihl:]
	out.Sport = binary.BigEndian.Uint16(udp[0:2])
	out.Dport = binary.BigEndian.Uint16(udp[2:4])
	bp := udp[8:]
	if len(bp) < 240 {
		return out, false
	}
	if bp[1] != 1 || bp[2] != 6 {
		return out, false
	}
	if bp[236] != bootpMagic0 || bp[237] != bootpMagic1 || bp[238] != bootpMagic2 || bp[239] != bootpMagic3 {
		return out, false
	}
	out.Op = bp[0]
	out.XID = binary.BigEndian.Uint32(bp[4:8])
	copy(out.Chaddr[:], bp[28:34])
	return out, true
}

func ifacePrimaryIPv4(ifi net.Interface) string {
	addrs, err := ifi.Addrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP != nil {
			if ip4 := ipn.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
				return ip4.String()
			}
		}
	}
	return ""
}

func parseRelaydPacketTable(raw string, staIdx, brIdx int) bool {
	if staIdx <= 0 || brIdx <= 0 {
		return false
	}
	staStr := strconv.Itoa(staIdx)
	brStr := strconv.Itoa(brIdx)
	var sip, sarp, bip, barp bool
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		proto := strings.ToLower(fields[3])
		ifx := fields[4]
		if proto == "0800" && ifx == staStr {
			sip = true
		} else if proto == "0806" && ifx == staStr {
			sarp = true
		} else if proto == "0800" && ifx == brStr {
			bip = true
		} else if proto == "0806" && ifx == brStr {
			barp = true
		}
	}
	return sip && sarp && bip && barp
}

func checkRelaydCmdline(cmdline, brIf, staIf, ip string) bool {
	args := strings.Split(strings.TrimRight(cmdline, "\x00"), "\x00")
	hasBr := false
	hasSta := false
	hasIP := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-I" && i+1 < len(args) {
			if args[i+1] == brIf {
				hasBr = true
			} else if args[i+1] == staIf {
				hasSta = true
			}
			i++
		} else if arg == "-I"+brIf {
			hasBr = true
		} else if arg == "-I"+staIf {
			hasSta = true
		} else if arg == "-L" && i+1 < len(args) {
			if args[i+1] == ip {
				hasIP = true
			}
			i++
		} else if arg == "-L"+ip {
			hasIP = true
		}
	}
	return hasBr && hasSta && hasIP
}

func findHealthyRelaydPID(brIf string, brIdx int, staIf string, staIdx int, wIP string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(ent.Name())
		if err != nil || pid <= 1 {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "relayd" {
			continue
		}
		cmd, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "cmdline"))
		if err != nil || !checkRelaydCmdline(string(cmd), brIf, staIf, wIP) {
			continue
		}
		pkt, err := os.ReadFile(filepath.Join("/proc", ent.Name(), "net/packet"))
		if err != nil || !parseRelaydPacketTable(string(pkt), staIdx, brIdx) {
			continue
		}
		return pid
	}
	return 0
}

func hasRelaydIPRules() bool {
	out, err := exec.Command("ip", "-4", "rule", "show").Output()
	if err != nil {
		return false
	}
	s := string(out)
	return strings.Contains(s, "lookup 16800") &&
		strings.Contains(s, "lookup 16801") &&
		strings.Contains(s, "lookup 16802")
}

func (m *ipv4RepeaterManager) enforceRepeaterSysctls(staName string) {
	ensureSysctlVal("/proc/sys/net/ipv4/conf/all/rp_filter", "0")
	ensureSysctlVal("/proc/sys/net/ipv4/conf/br-lan/rp_filter", "0")
	ensureSysctlVal("/proc/sys/net/ipv4/conf/br-lan/proxy_arp", "0")
	ensureSysctlVal("/proc/sys/net/ipv4/conf/all/send_redirects", "0")
	ensureSysctlVal("/proc/sys/net/ipv4/conf/br-lan/send_redirects", "0")
	if staName != "" {
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv4/conf", staName, "rp_filter"), "0")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv4/conf", staName, "send_redirects"), "0")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_dad"), "0")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "dad_transmits"), "0")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "disable_ipv6"), "0")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_ra"), "2")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_ra_defrtr"), "1")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_ra_pinfo"), "1")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_ra_rt_info_max_plen"), "64")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "router_solicitations"), "3")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "force_tllao"), "1")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "ndisc_notify"), "1")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "proxy_ndp"), "1")
		ensureSysctlVal(filepath.Join("/proc/sys/net/ipv6/conf", staName, "accept_untracked_na"), "1")
	}
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/disable_ipv6", "0")
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/accept_dad", "0")
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/proxy_ndp", "1")
	ensureSysctlVal("/proc/sys/net/ipv6/conf/br-lan/accept_untracked_na", "1")
	ensureSysctlVal("/sys/class/net/br-lan/bridge/multicast_snooping", "0")
	if matches, err := filepath.Glob("/sys/class/net/br-lan/brif/*"); err == nil {
		for _, p := range matches {
			base := filepath.Base(p)
			if strings.HasPrefix(base, "phy") || strings.HasPrefix(base, "wlan") || strings.HasPrefix(base, "wl") {
				ensureSysctlVal(filepath.Join(p, "multicast_to_unicast"), "0")
				ensureSysctlVal(filepath.Join(p, "hairpin_mode"), "0")
			}
		}
	}
}

func (m *ipv4RepeaterManager) stopListeners() {
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	if m.brFD >= 0 {
		_ = syscall.Close(m.brFD)
		m.brFD = -1
	}
	if m.staFD >= 0 {
		_ = syscall.Close(m.staFD)
		m.staFD = -1
	}
	m.wg.Wait()
	m.activeKey = ""
}

func (m *ipv4RepeaterManager) ensureListeners(brIf net.Interface, staIf net.Interface, wIP string) {
	key := fmt.Sprintf("%s:%d:%d:%s", staIf.Name, staIf.Index, brIf.Index, wIP)
	if m.activeKey == key && m.brFD >= 0 && m.staFD >= 0 {
		return
	}
	m.stopListeners()

	brFD, err := openRawIPv4Socket(brIf.Index, bpfBRRequestFilter())
	if err != nil {
		return
	}
	staFD, err := openRawIPv4Socket(staIf.Index, bpfSTAReplyFilter())
	if err != nil {
		_ = syscall.Close(brFD)
		return
	}

	m.activeKey = key
	m.staIfName = staIf.Name
	m.staIfIdx = staIf.Index
	m.staMAC = append([]byte(nil), staIf.HardwareAddr...)
	m.brIfIdx = brIf.Index
	m.brMAC = append([]byte(nil), brIf.HardwareAddr...)
	m.brFD = brFD
	m.staFD = staFD
	stopCh := make(chan struct{})
	m.stopCh = stopCh

	m.wg.Add(2)
	go func() {
		defer m.wg.Done()
		m.sniffDownstreamRequests(brFD, m.staMAC, stopCh)
	}()
	go func() {
		defer m.wg.Done()
		m.rescueUpstreamUnicastReplies(staFD, brFD, brIf.Index, m.brMAC, m.staMAC, stopCh)
	}()
}

func (m *ipv4RepeaterManager) recordClientRequest(xid uint32, chaddr [6]byte) {
	macStr := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		chaddr[0], chaddr[1], chaddr[2], chaddr[3], chaddr[4], chaddr[5])
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.clients) >= maxDHCPClients {
		for k, v := range m.clients {
			if now.Sub(v.lastSeen) > dhcpClientTTL {
				delete(m.clients, k)
			}
		}
		if len(m.clients) >= maxDHCPClients {
			m.clients = make(map[string]trackedDHCPClient)
		}
	}
	m.clients[macStr] = trackedDHCPClient{xid: xid, chaddr: chaddr, lastSeen: now}
}

func (m *ipv4RepeaterManager) matchesTrackedClient(xid uint32, chaddr [6]byte) bool {
	macStr := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x",
		chaddr[0], chaddr[1], chaddr[2], chaddr[3], chaddr[4], chaddr[5])
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.clients[macStr]
	if !ok {
		return false
	}
	if now.Sub(c.lastSeen) > dhcpClientTTL {
		delete(m.clients, macStr)
		return false
	}
	if xid != 0 {
		return c.xid == xid
	}
	return true
}

func (m *ipv4RepeaterManager) sniffDownstreamRequests(brFD int, staMAC net.HardwareAddr, stopCh chan struct{}) {
	buf := make([]byte, 2048)
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		n, _, err := syscall.Recvfrom(brFD, buf, 0)
		select {
		case <-stopCh:
			return
		default:
		}
		if err != nil {
			if err == syscall.EAGAIN || err == syscall.EWOULDBLOCK || err == syscall.EINTR {
				continue
			}
			return
		}
		bp, ok := parseBOOTPFrame(buf[:n])
		if !ok || bp.Op != bootpOpRequest || bp.Dport != 67 {
			continue
		}
		if len(staMAC) == 6 && bytes.Equal(bp.Chaddr[:], staMAC) {
			continue
		}
		m.recordClientRequest(bp.XID, bp.Chaddr)
	}
}

func (m *ipv4RepeaterManager) rescueUpstreamUnicastReplies(staFD, brFD, brIdx int, brMAC, staMAC net.HardwareAddr, stopCh chan struct{}) {
	buf := make([]byte, 2048)
	outSA := &syscall.SockaddrLinklayer{
		Protocol: htons(ethTypeIPv4),
		Ifindex:  brIdx,
	}
	for {
		select {
		case <-stopCh:
			return
		default:
		}
		n, from, err := syscall.Recvfrom(staFD, buf, 0)
		select {
		case <-stopCh:
			return
		default:
		}
		if err != nil {
			if err == syscall.EAGAIN || err == syscall.EWOULDBLOCK || err == syscall.EINTR {
				continue
			}
			return
		}
		sll, ok := from.(*syscall.SockaddrLinklayer)
		// Only rescue PACKET_HOST unicast replies dropped by relayd's PACKET_RECV_TYPE filter
		if !ok || sll.Pkttype != packetHost {
			continue
		}
		bp, ok := parseBOOTPFrame(buf[:n])
		if !ok || bp.Op != bootpOpReply || bp.Sport != 67 || bp.Dport != 68 {
			continue
		}
		if len(staMAC) == 6 && bytes.Equal(bp.Chaddr[:], staMAC) {
			continue
		}
		if !m.matchesTrackedClient(bp.XID, bp.Chaddr) {
			continue
		}
		out := make([]byte, n)
		copy(out, buf[:n])
		copy(out[0:6], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
		if len(brMAC) == 6 {
			copy(out[6:12], brMAC)
		}
		_ = syscall.Sendto(brFD, out, 0, outSA)
	}
}

func ipv4ToProcHex(ipStr string) string {
	ip := net.ParseIP(strings.TrimSpace(ipStr)).To4()
	if ip == nil {
		return ""
	}
	return fmt.Sprintf("%02X%02X%02X%02X", ip[3], ip[2], ip[1], ip[0])
}

func getActiveSSHPort() int {
	for _, key := range []string{"dropbear.main.Port", "dropbear.@dropbear[0].Port"} {
		if out, err := exec.Command("uci", "-q", "get", key).Output(); err == nil {
			if p, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && p >= 1 && p <= 65535 {
				return p
			}
		}
	}
	return 22
}

func isDropbearSocketHealthy(mode string, sshPort int, brHexIP string, procTCP, procTCP6 string) bool {
	portHex := fmt.Sprintf("%04X", sshPort)
	wantSuffix := ":" + portHex
	v4Matches := false
	for _, line := range strings.Split(procTCP, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[3] != "0A" || !strings.HasSuffix(fields[1], wantSuffix) {
			continue
		}
		addr := strings.TrimSuffix(fields[1], wantSuffix)
		if addr == "00000000" {
			return true
		}
		if mode != "repeater" && (brHexIP == "" || addr == brHexIP) {
			v4Matches = true
			break
		}
	}
	if v4Matches {
		return true
	}
	for _, line := range strings.Split(procTCP6, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[3] != "0A" || !strings.HasSuffix(fields[1], wantSuffix) {
			continue
		}
		addr := strings.TrimSuffix(fields[1], wantSuffix)
		if addr == "00000000000000000000000000000000" {
			return true
		}
		if mode != "repeater" && brHexIP == "" && addr != "00000000000000000000000000000001" {
			return true
		}
	}
	return false
}

func isAnyDropbearListening(sshPort int, procTCP, procTCP6 string) bool {
	wantSuffix := fmt.Sprintf(":%04X", sshPort)
	for _, raw := range []string{procTCP, procTCP6} {
		for _, line := range strings.Split(raw, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 4 && fields[3] == "0A" && strings.HasSuffix(fields[1], wantSuffix) {
				return true
			}
		}
	}
	return false
}

func parseIWInfoChannel(infoOut string) int {
	for _, line := range strings.Split(infoOut, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "channel ") {
			fields := strings.Fields(trim)
			if len(fields) >= 2 {
				if ch, err := strconv.Atoi(fields[1]); err == nil && ch > 0 {
					return ch
				}
			}
		}
	}
	return 0
}

func parseIWScanBestBSSForSSID(scanOut, targetSSID, targetBSSID string) (int, int) {
	if targetSSID == "" {
		return 0, 0
	}
	bestRSSI := -9999
	bestCh := 0
	curBSSID := ""
	curSSID := ""
	curRSSI := -999
	curCh := 0
	curFreq := 0
	flush := func() {
		if curSSID != targetSSID {
			return
		}
		ch := curCh
		if ch <= 0 && curFreq > 0 {
			if curFreq >= 2412 && curFreq <= 2472 {
				ch = (curFreq - 2407) / 5
			} else if curFreq == 2484 {
				ch = 14
			} else if curFreq >= 5180 && curFreq <= 5885 {
				ch = (curFreq - 5000) / 5
			}
		}
		if ch <= 0 {
			return
		}
		score := curRSSI
		if targetBSSID != "" && strings.EqualFold(curBSSID, targetBSSID) {
			score += 40
		}
		if score > bestRSSI {
			bestRSSI = score
			bestCh = ch
		}
	}
	for _, rawLine := range strings.Split(scanOut, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "BSS ") {
			flush()
			fields := strings.Fields(line)
			curBSSID = ""
			if len(fields) >= 2 {
				curBSSID = strings.SplitN(fields[1], "(", 2)[0]
			}
			curSSID = ""
			curRSSI = -999
			curCh = 0
			curFreq = 0
			continue
		}
		if strings.HasPrefix(line, "SSID:") {
			curSSID = strings.TrimSpace(strings.TrimPrefix(line, "SSID:"))
		} else if strings.HasPrefix(line, "freq:") {
			fields := strings.Fields(strings.TrimPrefix(line, "freq:"))
			if len(fields) >= 1 {
				if f, err := strconv.Atoi(strings.SplitN(fields[0], ".", 2)[0]); err == nil {
					curFreq = f
				}
			}
		} else if strings.HasPrefix(line, "signal:") {
			fields := strings.Fields(strings.TrimPrefix(line, "signal:"))
			if len(fields) >= 1 {
				if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
					curRSSI = int(v)
				}
			}
		} else if strings.HasPrefix(line, "DS Parameter set: channel ") {
			if ch, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "DS Parameter set: channel "))); err == nil {
				curCh = ch
			}
		} else if strings.HasPrefix(line, "* primary channel:") {
			if ch, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "* primary channel:"))); err == nil {
				curCh = ch
			}
		}
	}
	flush()
	return bestCh, bestRSSI
}

func (m *ipv4RepeaterManager) ensureDropbearReachable(mode string) {
	if time.Since(m.lastDropbearCheckAt) < 15*time.Second {
		return
	}
	m.lastDropbearCheckAt = time.Now()

	sshEnabled := true
	if raw, err := os.ReadFile("/etc/maxnet_security.json"); err == nil {
		var sec struct {
			SSHEnable *bool `json:"ssh_enable"`
		}
		if json.Unmarshal(raw, &sec) == nil && sec.SSHEnable != nil {
			sshEnabled = *sec.SSHEnable
		}
	}

	var dbMod, secMod int64
	if st, err := os.Stat("/etc/config/dropbear"); err == nil {
		dbMod = st.ModTime().UnixNano()
	}
	if st, err := os.Stat("/etc/maxnet_security.json"); err == nil {
		secMod = st.ModTime().UnixNano()
	}
	curSig := fmt.Sprintf("%s|%t|%d|%d", mode, sshEnabled, dbMod, secMod)

	rawTCPBytes, _ := os.ReadFile("/proc/net/tcp")
	rawTCP6Bytes, _ := os.ReadFile("/proc/net/tcp6")
	procTCP := string(rawTCPBytes)
	procTCP6 := string(rawTCP6Bytes)

	if m.lastDropbearSig == curSig && m.lastDropbearPort > 0 {
		brHex := ""
		if mode != "repeater" {
			if brIf, err := net.InterfaceByName("br-lan"); err == nil {
				if ip := ifacePrimaryIPv4(*brIf); ip != "" {
					brHex = ipv4ToProcHex(ip)
				}
			}
		}
		if !sshEnabled {
			if !isAnyDropbearListening(m.lastDropbearPort, procTCP, procTCP6) {
				return
			}
		} else if isDropbearSocketHealthy(mode, m.lastDropbearPort, brHex, procTCP, procTCP6) {
			return
		}
	}

	sshPort := getActiveSSHPort()
	m.lastDropbearPort = sshPort
	m.lastDropbearSig = curSig

	out, _ := exec.Command("uci", "-q", "show", "dropbear").Output()
	var secs []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, "=dropbear") && strings.HasPrefix(line, "dropbear.") {
			sec := strings.TrimSuffix(strings.TrimPrefix(line, "dropbear."), "=dropbear")
			if sec != "" {
				secs = append(secs, sec)
			}
		}
	}

	changed := false
	if !sshEnabled {
		for _, sec := range secs {
			if val, err := exec.Command("uci", "-q", "get", "dropbear."+sec+".enable").Output(); err == nil && strings.TrimSpace(string(val)) != "0" {
				_ = exec.Command("uci", "-q", "set", "dropbear."+sec+".enable=0").Run()
				changed = true
			}
		}
		if changed {
			_ = exec.Command("uci", "-q", "commit", "dropbear").Run()
		}
		if isAnyDropbearListening(sshPort, procTCP, procTCP6) {
			_ = exec.Command("/etc/init.d/dropbear", "stop").Run()
			_ = exec.Command("killall", "dropbear").Run()
		}
		return
	}

	if len(secs) == 0 {
		_ = exec.Command("uci", "-q", "set", "dropbear.main=dropbear").Run()
		_ = exec.Command("uci", "-q", "set", "dropbear.main.PasswordAuth=on").Run()
		_ = exec.Command("uci", "-q", "set", "dropbear.main.RootPasswordAuth=on").Run()
		_ = exec.Command("uci", "-q", "set", fmt.Sprintf("dropbear.main.Port=%d", sshPort)).Run()
		secs = []string{"main"}
		changed = true
	}

	brHexIP := ""
	if mode != "repeater" {
		if brIf, err := net.InterfaceByName("br-lan"); err == nil {
			if ip := ifacePrimaryIPv4(*brIf); ip != "" {
				brHexIP = ipv4ToProcHex(ip)
			}
		}
	}

	for _, sec := range secs {
		if val, err := exec.Command("uci", "-q", "get", "dropbear."+sec+".enable").Output(); err != nil || strings.TrimSpace(string(val)) == "0" {
			_ = exec.Command("uci", "-q", "set", "dropbear."+sec+".enable=1").Run()
			changed = true
		}
		if mode == "repeater" {
			if val, err := exec.Command("uci", "-q", "get", "dropbear."+sec+".Interface").Output(); err == nil && strings.TrimSpace(string(val)) != "" {
				_ = exec.Command("uci", "-q", "delete", "dropbear."+sec+".Interface").Run()
				changed = true
			}
			if val, err := exec.Command("uci", "-q", "get", "dropbear."+sec+".DirectInterface").Output(); err == nil && strings.TrimSpace(string(val)) != "" {
				_ = exec.Command("uci", "-q", "delete", "dropbear."+sec+".DirectInterface").Run()
				changed = true
			}
		} else {
			if val, err := exec.Command("uci", "-q", "get", "dropbear."+sec+".Interface").Output(); err != nil || strings.TrimSpace(string(val)) != "lan" {
				_ = exec.Command("uci", "-q", "set", "dropbear."+sec+".Interface=lan").Run()
				changed = true
			}
		}
	}

	needRestart := !isDropbearSocketHealthy(mode, sshPort, brHexIP, procTCP, procTCP6)
	if changed {
		_ = exec.Command("uci", "-q", "commit", "dropbear").Run()
		needRestart = true
	}
	if needRestart {
		_ = exec.Command("/etc/init.d/dropbear", "restart").Run()
	}
}

func resolvePhyForRadio(radio string) string {
	if out, err := exec.Command("iwinfo", "nl80211", "phyname", radio).Output(); err == nil {
		p := strings.TrimSpace(string(out))
		if strings.HasPrefix(p, "phy") {
			return strings.TrimPrefix(p, "phy")
		}
	}
	return strings.TrimPrefix(radio, "radio")
}

func findAPForRadio(radio string) string {
	phyNum := resolvePhyForRadio(radio)
	out, err := exec.Command("iw", "dev").Output()
	if err != nil {
		return ""
	}
	curPhy := ""
	curIface := ""
	for _, line := range strings.Split(string(out), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "phy#") {
			curPhy = strings.TrimPrefix(trim, "phy#")
		} else if strings.HasPrefix(trim, "Interface ") {
			curIface = strings.Fields(trim)[1]
		} else if strings.HasPrefix(trim, "type AP") && curPhy == phyNum && curIface != "" {
			return curIface
		}
	}
	return ""
}

func (m *ipv4RepeaterManager) ensureRepeaterUpstreamChannel() {
	if time.Since(m.lastUpstreamCheckAt) < 15*time.Second {
		return
	}
	m.lastUpstreamCheckAt = time.Now()

	if uciGet("wireless.wwan.disabled") == "1" {
		m.staDownSince = time.Time{}
		return
	}
	wwanSSID := uciGet("wireless.wwan.ssid")
	wwanDev := uciGet("wireless.wwan.device")
	wwanBSSID := uciGet("wireless.wwan.bssid")
	if wwanSSID == "" || wwanDev == "" {
		return
	}
	if _, err := os.Stat("/tmp/.maxnet_wwan_hotplug.lock"); err == nil {
		return
	}
	if _, err := os.Stat("/tmp/.maxnet_repeater_sync.lock"); err == nil {
		return
	}

	stas := findRepeaterSTAIfaces()
	wantPhyPrefix := "phy" + resolvePhyForRadio(wwanDev) + "-"
	var staName string
	for _, s := range stas {
		if strings.Contains(s.Name, wantPhyPrefix) {
			staName = s.Name
			break
		}
	}
	if staName == "" && len(stas) > 0 {
		staName = stas[0].Name
	}
	if staName == "" {
		return
	}

	linkOut, _ := exec.Command("iw", "dev", staName, "link").Output()
	if strings.Contains(string(linkOut), "Connected to ") {
		m.staDownSince = time.Time{}
		// Never run periodic iw scan when connected; ensure power_save off and AP sibling matches STA channel
		if psOut, err := exec.Command("iw", "dev", staName, "get", "power_save").Output(); err == nil {
			if strings.Contains(strings.ToLower(string(psOut)), ": on") {
				_ = exec.Command("iw", "dev", staName, "set", "power_save", "off").Run()
			}
		}
		if staInfo, err := exec.Command("iw", "dev", staName, "info").Output(); err == nil {
			liveCh := parseIWInfoChannel(string(staInfo))
			if liveCh > 0 {
				chStr := strconv.Itoa(liveCh)
				needReload := false
				if curUCICh := uciGet("wireless." + wwanDev + ".channel"); curUCICh != chStr {
					_ = exec.Command("uci", "-q", "set", "wireless."+wwanDev+".channel="+chStr).Run()
					_ = exec.Command("uci", "-q", "commit", "wireless").Run()
				}
				if apName := findAPForRadio(wwanDev); apName != "" {
					if apInfo, err := exec.Command("iw", "dev", apName, "info").Output(); err == nil {
						if apCh := parseIWInfoChannel(string(apInfo)); apCh > 0 && apCh != liveCh {
							needReload = true
						}
					}
				}
				if needReload {
					_ = exec.Command("/bin/sh", "-c", `. /usr/lib/maxnet/wifi_reg_caps.sh 2>/dev/null && reconcile_apsta_radio_width >/dev/null 2>&1 || /sbin/wifi reload "$1"`, "_", wwanDev).Run()
				}
			}
		}
		return
	}

	if _, err := os.Stat("/tmp/maxnet_wifi_connect_pending"); err == nil {
		return
	}

	// Only scan when STA has been disconnected >= 12s, throttled every 25s
	if m.staDownSince.IsZero() {
		m.staDownSince = time.Now()
		return
	}
	if time.Since(m.staDownSince) < 12*time.Second || time.Since(m.lastChanScanAt) < 25*time.Second {
		return
	}
	m.lastChanScanAt = time.Now()

	scanOut, scanErr := exec.Command("iw", "dev", staName, "scan").Output()
	if (scanErr != nil || len(scanOut) == 0) && findAPForRadio(wwanDev) != "" {
		apName := findAPForRadio(wwanDev)
		_ = exec.Command("ip", "link", "set", apName, "down").Run()
		time.Sleep(300 * time.Millisecond)
		scanOut, _ = exec.Command("iw", "dev", staName, "scan").Output()
		_ = exec.Command("ip", "link", "set", apName, "up").Run()
	}
	newCh, _ := parseIWScanBestBSSForSSID(string(scanOut), wwanSSID, wwanBSSID)
	if newCh <= 0 {
		return
	}
	chStr := strconv.Itoa(newCh)
	if curUCICh := uciGet("wireless." + wwanDev + ".channel"); curUCICh != chStr {
		_ = exec.Command("uci", "-q", "set", "wireless."+wwanDev+".channel="+chStr).Run()
		_ = exec.Command("uci", "-q", "commit", "wireless").Run()
		_ = exec.Command("/sbin/wifi", "reload", wwanDev).Run()
		_ = exec.Command("/bin/sh", "-c", ". /usr/lib/maxnet/wifi_reg_caps.sh 2>/dev/null && schedule_5g_post_apply_verify >/dev/null 2>&1 || true").Run()
	}
}

func parseDefaultGatewayForIface(routeOut, ifName string) string {
	for _, line := range strings.Split(routeOut, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "default" {
			continue
		}
		via := ""
		dev := ""
		for i := 1; i+1 < len(fields); i++ {
			if fields[i] == "via" {
				via = fields[i+1]
			} else if fields[i] == "dev" {
				dev = fields[i+1]
			}
		}
		if via != "" && (dev == "" || dev == ifName) {
			return via
		}
	}
	return ""
}

func hasReachableNeighEntry(neighOut string) bool {
	for _, line := range strings.Split(neighOut, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		last := strings.ToUpper(fields[len(fields)-1])
		hasLL := false
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "lladdr" && strings.Contains(fields[i+1], ":") {
				hasLL = true
				break
			}
		}
		if hasLL && last == "REACHABLE" {
			return true
		}
	}
	return false
}

func isRelaydTableDefaultPoisoned(routeOut, wantGW, staName string) bool {
	if wantGW == "" || staName == "" {
		return false
	}
	for _, line := range strings.Split(routeOut, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "default" {
			continue
		}
		via := ""
		dev := ""
		for i := 1; i+1 < len(fields); i++ {
			if fields[i] == "via" {
				via = fields[i+1]
			} else if fields[i] == "dev" {
				dev = fields[i+1]
			}
		}
		if via != wantGW || (dev != "" && dev != staName) {
			return true
		}
	}
	return false
}

func scrubPoisonedRelaydDefaultRoutes(wantGW, staName, wIP string) {
	if wantGW == "" || staName == "" {
		return
	}
	scrubbedBrLan := false
	for _, tbl := range []string{"16800", "16801", "16802"} {
		out, err := exec.Command("ip", "-4", "route", "show", "default", "table", tbl).Output()
		if err == nil && isRelaydTableDefaultPoisoned(string(out), wantGW, staName) {
			_ = exec.Command("ip", "-4", "route", "del", "default", "table", tbl).Run()
		}
		gwOut, err := exec.Command("ip", "-4", "route", "show", wantGW, "table", tbl).Output()
		if err == nil && strings.Contains(string(gwOut), "dev br-lan") {
			scrubbedBrLan = true
			if tbl == "16800" && wIP != "" {
				_ = exec.Command("ip", "-4", "route", "replace", wantGW, "dev", staName, "scope", "link", "src", wIP, "table", tbl).Run()
			} else {
				_ = exec.Command("ip", "-4", "route", "replace", wantGW, "dev", staName, "scope", "link", "table", tbl).Run()
			}
		}
	}
	if scrubbedBrLan {
		_ = exec.Command("ip", "-4", "neigh", "del", wantGW, "dev", "br-lan").Run()
	}
}

func (m *ipv4RepeaterManager) ensureRepeaterGatewayReachable(staName, wIP string) {
	if time.Since(m.lastGwCheckAt) < 10*time.Second || time.Since(m.lastGwRenewAt) < 30*time.Second {
		return
	}
	m.lastGwCheckAt = time.Now()

	routeOut, err := exec.Command("ip", "-4", "route", "show", "default", "dev", staName).Output()
	if err != nil {
		return
	}
	gw := parseDefaultGatewayForIface(string(routeOut), staName)
	if gw == "" {
		m.gwFailCount = 0
		return
	}
	// Never let relayd hijack table 16800/16801/16802 gateway or default routes to br-lan or another LAN host.
	scrubPoisonedRelaydDefaultRoutes(gw, staName, wIP)
	linkOut, _ := exec.Command("iw", "dev", staName, "link").Output()
	if !strings.Contains(string(linkOut), "Connected to ") {
		m.gwFailCount = 0
		return
	}
	if err := exec.Command("ping", "-c", "1", "-W", "1", "-I", staName, gw).Run(); err == nil {
		m.gwFailCount = 0
		return
	}
	// If ICMP was blocked by upstream firewall, confirm whether L2 ARP still resolves gateway MAC.
	if neighOut, err := exec.Command("ip", "-4", "neigh", "show", "to", gw, "dev", staName).Output(); err == nil && hasReachableNeighEntry(string(neighOut)) {
		m.gwFailCount = 0
		return
	}

	m.gwFailCount++
	if m.gwFailCount < 3 {
		return
	}
	m.gwFailCount = 0
	m.lastGwRenewAt = time.Now()

	pidFile := "/var/run/udhcpc-" + staName + ".pid"
	if rawPID, err := os.ReadFile(pidFile); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID))); err == nil && pid > 1 {
			_ = syscall.Kill(pid, syscall.SIGUSR2) // release stale lease
			time.Sleep(400 * time.Millisecond)
			_ = syscall.Kill(pid, syscall.SIGUSR1) // force fresh DHCP DISCOVER on new upstream subnet
			return
		}
	}
	_ = exec.Command("/sbin/ifup", "wwan").Run()
}

func parseGlobalIPv6Prefix(addrOut string) string {
	for _, line := range strings.Split(addrOut, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "inet6 ") || !strings.Contains(line, "scope global") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		ipOnly := strings.SplitN(fields[1], "/", 2)[0]
		ip := net.ParseIP(ipOnly)
		if ip == nil {
			continue
		}
		ip16 := ip.To16()
		if ip16 == nil || ip.To4() != nil {
			continue
		}
		// Match global unicast 2000::/3 prefixes (first byte 0x20..0x3f)
		if (ip16[0] & 0xe0) != 0x20 {
			continue
		}
		masked := ip16.Mask(net.CIDRMask(64, 128))
		return masked.String() + "/64"
	}
	return ""
}

func hasIPv6DefaultRoute(routeOut string) bool {
	for _, line := range strings.Split(routeOut, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "default ") && strings.Contains(line, " via ") {
			return true
		}
	}
	return false
}

func (m *ipv4RepeaterManager) ensureRepeaterIPv6Healthy(staName string) {
	if staName == "" || time.Since(m.lastV6CheckAt) < 6*time.Second {
		return
	}
	m.lastV6CheckAt = time.Now()

	if uciGet("wireless.wwan.disabled") == "1" {
		m.lastStaV6Prefix = ""
		return
	}
	if _, err := os.Stat("/tmp/.maxnet_wwan_hotplug.lock"); err == nil {
		return
	}
	if _, err := os.Stat("/tmp/.maxnet_repeater_sync.lock"); err == nil {
		return
	}

	addrOut, err := exec.Command("ip", "-6", "addr", "show", "dev", staName, "scope", "global").Output()
	if err != nil {
		return
	}
	routeOut, _ := exec.Command("ip", "-6", "route", "show", "dev", staName).Output()
	curPfx := parseGlobalIPv6Prefix(string(addrOut))
	hasDef := hasIPv6DefaultRoute(string(routeOut))

	if curPfx == "" && m.lastStaV6Prefix != "" {
		m.lastStaV6Prefix = ""
	}
	if curPfx != "" && curPfx != m.lastStaV6Prefix {
		m.lastStaV6Prefix = curPfx
		_ = os.WriteFile("/tmp/maxnet_wwan_v6_prefix", []byte(curPfx), 0644)
		optCmd := exec.Command("/bin/sh", "/etc/hotplug.d/iface/35-repeater-opt", "--force")
		optCmd.Env = append(os.Environ(), "INTERFACE=wwan6", "ACTION=ifupdate", "DEVICE="+staName)
		_ = optCmd.Run()
		_ = exec.Command("/etc/init.d/odhcpd", "restart").Run()
		_ = exec.Command("ip", "-6", "neigh", "flush", "dev", "br-lan", "nud", "failed").Run()
		return
	}

	if (curPfx == "" || !hasDef) && time.Since(m.lastWwan6KickAt) >= 60*time.Second {
		linkOut, _ := exec.Command("iw", "dev", staName, "link").Output()
		if !strings.Contains(string(linkOut), "Connected to ") {
			return
		}
		m.lastWwan6KickAt = time.Now()
		_ = exec.Command("/sbin/ifup", "wwan6").Run()
		if err := exec.Command("pgrep", "-x", "odhcpd").Run(); err != nil {
			_ = exec.Command("/etc/init.d/odhcpd", "restart").Run()
		}
	}
}

func (m *ipv4RepeaterManager) tick() {
	mode := readMeshMode()
	m.ensureDropbearReachable(mode)
	if mode != "repeater" {
		m.stopListeners()
		return
	}
	m.ensureRepeaterUpstreamChannel()

	brIf, err := net.InterfaceByName("br-lan")
	if err != nil || (brIf.Flags&net.FlagUp) == 0 || len(brIf.HardwareAddr) != 6 {
		return
	}

	stas := findRepeaterSTAIfaces()
	var activeSta net.Interface
	var wIP string
	for _, s := range stas {
		if (s.Flags&net.FlagUp) != 0 && activeSta.Name == "" {
			activeSta = s
		}
		if ip := ifacePrimaryIPv4(s); ip != "" {
			activeSta = s
			wIP = ip
			break
		}
	}
	if activeSta.Name != "" {
		m.enforceRepeaterSysctls(activeSta.Name)
		m.ensureRepeaterIPv6Healthy(activeSta.Name)
	}
	if wIP == "" {
		m.stopListeners()
		return
	}

	m.ensureRepeaterGatewayReachable(activeSta.Name, wIP)
	m.ensureListeners(*brIf, activeSta, wIP)

	if pid := findHealthyRelaydPID("br-lan", brIf.Index, activeSta.Name, activeSta.Index, wIP); pid > 0 {
		if m.lastHealthyRelayPID == pid && time.Since(m.lastRuleCheckAt) < 15*time.Second {
			return
		}
		if hasRelaydIPRules() {
			m.lastHealthyRelayPID = pid
			m.lastRuleCheckAt = time.Now()
			return
		}
	}
	m.lastHealthyRelayPID = 0

	// Skip while hotplug sync is already mid-transition or within cooldown
	if _, err := os.Stat("/tmp/.maxnet_wwan_hotplug.lock"); err == nil {
		return
	}
	if _, err := os.Stat("/tmp/.maxnet_repeater_sync.lock"); err == nil {
		return
	}
	if time.Since(m.lastRepairAt) < repairCooldown {
		return
	}
	m.lastRepairAt = time.Now()
	cmd := exec.Command("/bin/sh", "/etc/hotplug.d/iface/40-maxnet-wwan")
	cmd.Env = append(os.Environ(), "ACTION=ifup", "INTERFACE=wwan", "DEVICE="+activeSta.Name, "OpenWrt_SKIP_WSD_RESTART=1")
	_ = cmd.Run()
}
