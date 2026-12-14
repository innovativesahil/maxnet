package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestParseRelaydPacketTableAndCmdline(t *testing.T) {
	sample := `sk               RefCnt Type Proto  Iface R Rmem   User   Inode
000000006ac631ad 3      3    0806   23    1 0      0      351890
00000000279ac847 3      3    0800   23    1 0      0      351904
00000000d8516356 3      3    0806   25    1 0      0      351949
000000005cb8ccb7 3      3    0800   25    1 0      0      351956
`
	if !parseRelaydPacketTable(sample, 23, 25) {
		t.Fatalf("expected healthy relayd socket table for sta=23 br=25")
	}
	if parseRelaydPacketTable(sample, 24, 25) {
		t.Fatalf("expected stale sta ifindex=24 to be detected")
	}
	if parseRelaydPacketTable(sample, 23, 26) {
		t.Fatalf("expected stale br ifindex=26 to be detected")
	}

	cmd := "/usr/sbin/relayd\x00-I\x00br-lan\x00-I\x00phy1-sta0\x00-L\x0010.0.0.228\x00-t\x00120\x00-p\x005\x00-T\x0016800\x00-B\x00-D\x00"
	if !checkRelaydCmdline(cmd, "br-lan", "phy1-sta0", "10.0.0.228") {
		t.Fatalf("expected relayd cmdline match")
	}
	if checkRelaydCmdline(cmd, "br-lan", "phy0-sta0", "10.0.0.228") {
		t.Fatalf("expected sta mismatch in cmdline check")
	}
	if checkRelaydCmdline(cmd, "br-lan", "phy1-sta0", "10.0.0.229") {
		t.Fatalf("expected IP mismatch in cmdline check")
	}
}

func TestParseBOOTPFrameAndTrackClient(t *testing.T) {
	mac := net.HardwareAddr{0x96, 0x28, 0x3c, 0x82, 0xe7, 0xbc}
	pkt := make([]byte, 14+20+8+244)
	binary.BigEndian.PutUint16(pkt[12:14], ethTypeIPv4)
	pkt[14] = 0x45
	pkt[14+9] = 17
	// UDP 68 -> 67 (BOOTREQUEST)
	binary.BigEndian.PutUint16(pkt[34:36], 68)
	binary.BigEndian.PutUint16(pkt[36:38], 67)
	bp := pkt[42:]
	bp[0] = bootpOpRequest
	bp[1] = 1
	bp[2] = 6
	binary.BigEndian.PutUint32(bp[4:8], 0xdeadbeef)
	copy(bp[28:34], mac)
	copy(bp[236:240], []byte{99, 130, 83, 99})

	parsed, ok := parseBOOTPFrame(pkt)
	if !ok || parsed.Op != bootpOpRequest || parsed.XID != 0xdeadbeef {
		t.Fatalf("unexpected parseBOOTPFrame result: ok=%v parsed=%+v", ok, parsed)
	}

	m := newIPv4RepeaterManager()
	m.recordClientRequest(parsed.XID, parsed.Chaddr)

	// Switch to BOOTREPLY (67 -> 68)
	binary.BigEndian.PutUint16(pkt[34:36], 67)
	binary.BigEndian.PutUint16(pkt[36:38], 68)
	bp[0] = bootpOpReply
	reply, ok := parseBOOTPFrame(pkt)
	if !ok || reply.Op != bootpOpReply || !m.matchesTrackedClient(reply.XID, reply.Chaddr) {
		t.Fatalf("expected tracked client match for BOOTREPLY")
	}

	var other [6]byte
	copy(other[:], []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01})
	if m.matchesTrackedClient(reply.XID, other) {
		t.Fatalf("unexpected match for untracked MAC")
	}
}

func TestBPFJumpBounds(t *testing.T) {
	for _, f := range [][]bpfInsn{bpfBRRequestFilter(), bpfSTAReplyFilter()} {
		n := len(f)
		for i, insn := range f {
			if (insn.Code & 0x07) == 0x05 { // BPF_JMP
				if i+1+int(insn.Jt) >= n || i+1+int(insn.Jf) >= n {
					t.Fatalf("BPF jump out of bounds at %d: %+v (len=%d)", i, insn, n)
				}
			}
		}
	}
}

func TestDropbearSocketHealthAndHex(t *testing.T) {
	if got := ipv4ToProcHex("192.168.254.1"); got != "01FEA8C0" {
		t.Fatalf("unexpected ipv4ToProcHex(192.168.254.1) = %q", got)
	}
	if got := ipv4ToProcHex("172.16.5.1"); got != "010510AC" {
		t.Fatalf("unexpected ipv4ToProcHex(172.16.5.1) = %q", got)
	}

	staleRepeaterTCP := "  sl  local_address rem_address   st\n   0: 01FEA8C0:0016 00000000:0000 0A 0\n"
	if isDropbearSocketHealthy("repeater", 22, "", staleRepeaterTCP, "") {
		t.Fatalf("expected repeater bound only to 192.168.254.1:22 to fail health check")
	}
	wildTCP := "  sl  local_address rem_address   st\n   0: 00000000:0016 00000000:0000 0A 0\n"
	if !isDropbearSocketHealthy("repeater", 22, "", wildTCP, "") {
		t.Fatalf("expected wildcard 0.0.0.0:22 to pass repeater health check")
	}

	customPortRouterTCP := "  sl  local_address rem_address   st\n   0: 010510AC:08AE 00000000:0000 0A 0\n"
	if !isDropbearSocketHealthy("router", 2222, ipv4ToProcHex("172.16.5.1"), customPortRouterTCP, "") {
		t.Fatalf("expected router listening on custom LAN 172.16.5.1:2222 to pass")
	}
	if isDropbearSocketHealthy("router", 2222, ipv4ToProcHex("10.0.0.1"), customPortRouterTCP, "") {
		t.Fatalf("expected router after IP change to 10.0.0.1 to detect old bind IP")
	}
}

func TestUpstreamChannelParsing(t *testing.T) {
	infoOut := "Interface phy1-sta0\n\tifindex 22\n\twdev 0x100000003\n\tchannel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz\n"
	if ch := parseIWInfoChannel(infoOut); ch != 36 {
		t.Fatalf("expected channel 36, got %d", ch)
	}

	scanOut := `BSS aa:bb:cc:dd:ee:01(on phy1-sta0)
	freq: 5745
	signal: -74.00 dBm
	SSID: OtherNet
	DS Parameter set: channel 149
BSS 94:32:51:71:89:3f(on phy1-sta0)
	freq: 5180
	signal: -62.00 dBm
	SSID: Upstream-WiFi
	* primary channel: 36
`
	ch, _ := parseIWScanBestBSSForSSID(scanOut, "Upstream-WiFi", "")
	if ch != 36 {
		t.Fatalf("expected best BSS channel 36 for Upstream-WiFi, got %d", ch)
	}
}

func TestGatewayRouteAndNeighborParse(t *testing.T) {
	routeOut := "default via 10.0.50.1 dev phy1-sta0 proto static metric 20\n"
	if gw := parseDefaultGatewayForIface(routeOut, "phy1-sta0"); gw != "10.0.50.1" {
		t.Fatalf("expected gateway 10.0.50.1, got %q", gw)
	}
	if !hasReachableNeighEntry("10.0.50.1 lladdr 94:32:51:71:89:3c REACHABLE\n") {
		t.Fatalf("expected REACHABLE neighbor entry to pass")
	}
	if hasReachableNeighEntry("10.0.0.1 FAILED\n") || hasReachableNeighEntry("10.0.0.1 INCOMPLETE\n") || hasReachableNeighEntry("10.0.0.1 lladdr 94:32:51:71:89:3c STALE\n") {
		t.Fatalf("expected FAILED/INCOMPLETE/STALE neighbor entry to return false")
	}
}

func TestRepeaterIPv6Helpers(t *testing.T) {
	addrOut := `17: phy1-sta0: <BROADCAST,MULTICAST,UP,LOWER_UP>
    inet6 fd00::fcb0:deff:fe49:aa83/64 scope global dynamic noprefixroute
    inet6 2409:40c1:6436:7df:fcb0:deff:fe49:aa83/64 scope global dynamic noprefixroute
`
	if got := parseGlobalIPv6Prefix(addrOut); got != "2409:40c1:6436:7df::/64" {
		t.Fatalf("expected global prefix 2409:40c1:6436:7df::/64, got %q", got)
	}
	ulaOnly := `    inet6 fd00::1234/64 scope global dynamic`
	if got := parseGlobalIPv6Prefix(ulaOnly); got != "" {
		t.Fatalf("expected ULA-only output to return empty global prefix, got %q", got)
	}
	if !hasIPv6DefaultRoute("default from 2409:40c1::/64 via fe80::1 dev phy1-sta0 metric 384\n") {
		t.Fatalf("expected valid IPv6 default route with via to pass")
	}
	if hasIPv6DefaultRoute("fd00::/64 dev phy1-sta0 proto kernel metric 256\n") {
		t.Fatalf("expected non-default route output to return false")
	}
}

func TestRelaydTablePoisonDetection(t *testing.T) {
	cases := []struct {
		name     string
		routeOut string
		wantGW   string
		sta      string
		poisoned bool
	}{
		{
			name:     "no default route in relayd table",
			routeOut: "",
			wantGW:   "10.0.0.1",
			sta:      "phy1-sta0",
			poisoned: false,
		},
		{
			name:     "matching upstream gateway on sta iface",
			routeOut: "default via 10.0.0.1 dev phy1-sta0 src 10.0.0.228\n",
			wantGW:   "10.0.0.1",
			sta:      "phy1-sta0",
			poisoned: false,
		},
		{
			name:     "hijacked by random LAN host IP",
			routeOut: "default via 10.0.0.5 dev phy1-sta0 src 10.0.0.228\n",
			wantGW:   "10.0.0.1",
			sta:      "phy1-sta0",
			poisoned: true,
		},
		{
			name:     "hijacked onto wrong bridge interface",
			routeOut: "default via 10.0.0.1 dev br-lan src 10.0.0.228\n",
			wantGW:   "10.0.0.1",
			sta:      "phy1-sta0",
			poisoned: true,
		},
	}
	for _, tc := range cases {
		if got := isRelaydTableDefaultPoisoned(tc.routeOut, tc.wantGW, tc.sta); got != tc.poisoned {
			t.Errorf("%s: got poisoned=%v, want %v", tc.name, got, tc.poisoned)
		}
	}
}
