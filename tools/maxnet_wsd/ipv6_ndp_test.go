package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func TestIPv6Prefix64AndSolicitedNode(t *testing.T) {
	ip := net.ParseIP("2409:40c1:6436:7df:f8b0:deff:fe49:aa83")
	if got, want := ipv6Prefix64(ip), "2409:40c1:6436:7df::/64"; got != want {
		t.Fatalf("ipv6Prefix64 = %q, want %q", got, want)
	}
	if !isGlobalUnicastV6(ip) {
		t.Fatalf("expected global unicast for %s", ip)
	}
	if isGlobalUnicastV6(net.ParseIP("fe80::1")) {
		t.Fatalf("did not expect link-local to be global unicast")
	}
	sol := solicitedNodeMulticast(ip)
	if got, want := sol.String(), "ff02::1:ff49:aa83"; got != want {
		t.Fatalf("solicitedNodeMulticast = %q, want %q", got, want)
	}
}

func TestBuildICMPv6Packets(t *testing.T) {
	src := net.ParseIP("fe80::1")
	dst := net.ParseIP("ff02::1")
	target := net.ParseIP("2409:40c1:6436:7df::aa83")
	mac, _ := net.ParseMAC("fe:b0:de:49:aa:83")

	na := buildICMPv6NA(src, dst, target, mac)
	if len(na) != 32 {
		t.Fatalf("NA len = %d, want 32", len(na))
	}
	if na[0] != icmpv6NeighborAdvertisement || na[24] != ndpOptTargetLinkLayer || na[25] != 1 {
		t.Fatalf("unexpected NA header/option: type=%d opt=%d", na[0], na[24])
	}
	if binary.BigEndian.Uint32(na[4:8]) != 0x20000000 {
		t.Fatalf("unexpected NA flags: %x", na[4:8])
	}
	if binary.BigEndian.Uint16(na[2:4]) == 0 {
		t.Fatalf("NA checksum must be non-zero")
	}

	ns := buildICMPv6NS(src, solicitedNodeMulticast(target), target, mac)
	if len(ns) != 32 {
		t.Fatalf("NS len = %d, want 32", len(ns))
	}
	if ns[0] != icmpv6NeighborSolicitation || ns[24] != ndpOptSourceLinkLayer || ns[25] != 1 {
		t.Fatalf("unexpected NS header/option: type=%d opt=%d", ns[0], ns[24])
	}
}

func TestParseIPv6NeighAndRoutes(t *testing.T) {
	neighRaw := `
2409:40c1:6436:7df:f8b0:deff:fe49:aa83 dev usb0 FAILED
fe80::9632:51ff:fe71:893c dev phy1-sta0 lladdr 94:32:51:71:89:3c router STALE
2409:40c1:6436:7df::a40f dev br-lan lladdr a8:5f:e2:5c:a4:0f REACHABLE
`
	neighs := parseIPv6NeighOutput(neighRaw)
	if len(neighs) != 3 {
		t.Fatalf("got %d neigh entries, want 3", len(neighs))
	}
	if neighs[0].Dev != "usb0" || neighs[0].State != "FAILED" {
		t.Fatalf("unexpected neigh[0]: %+v", neighs[0])
	}
	if neighs[2].Dev != "br-lan" || neighs[2].State != "REACHABLE" {
		t.Fatalf("unexpected neigh[2]: %+v", neighs[2])
	}

	routeRaw := `
unreachable 2409:40c1:6436:7df::/64 dev lo proto static metric 2147483647 pref medium
2409:40c1:6436:7df::/64 via fe80::9632:51ff:fe71:893c dev phy1-sta0 metric 512 pref medium
default via fe80::9632:51ff:fe71:893c dev phy1-sta0 proto ra metric 1024 pref medium
`
	routes := parseIPv6RouteOutput(routeRaw)
	if len(routes) != 3 {
		t.Fatalf("got %d route entries, want 3", len(routes))
	}
	if !routes[0].Unreach || routes[0].Dst != "2409:40c1:6436:7df::/64" {
		t.Fatalf("unexpected route[0]: %+v", routes[0])
	}
	if !hasRouteViaDev(routes, "2409:40c1:6436:7df::/64", "fe80::9632:51ff:fe71:893c", "phy1-sta0") {
		t.Fatalf("expected hasRouteViaDev to match")
	}
	if findDefaultGWLinkLocal(routes, "phy1-sta0") != "fe80::9632:51ff:fe71:893c" {
		t.Fatalf("expected default GW link-local match")
	}
}
