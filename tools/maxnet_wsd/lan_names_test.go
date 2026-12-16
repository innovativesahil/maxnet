package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestParseNetBIOSNodeStatus(t *testing.T) {
	// Minimal NBSTAT response header + name + TYPE=0x0021 + 2 entries (__MSBROWSE__ group, HOMEDRIVE<00>)
	pkt := make([]byte, 0, 128)
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[0:2], 0xA519)
	binary.BigEndian.PutUint16(hdr[2:4], 0x8400)
	binary.BigEndian.PutUint16(hdr[6:8], 1) // ANCOUNT = 1
	pkt = append(pkt, hdr...)
	pkt = append(pkt, 0x20)
	pkt = append(pkt, 'C', 'K')
	for i := 0; i < 30; i++ {
		pkt = append(pkt, 'A')
	}
	pkt = append(pkt, 0x00)
	rr := make([]byte, 10)
	binary.BigEndian.PutUint16(rr[0:2], 0x0021)
	binary.BigEndian.PutUint16(rr[2:4], 0x0001)
	binary.BigEndian.PutUint16(rr[8:10], 1+36)
	pkt = append(pkt, rr...)
	pkt = append(pkt, 2) // NUM_NAMES = 2
	// Entry 1: group __MSBROWSE__ (must be skipped)
	e1 := make([]byte, 18)
	copy(e1[:15], "__MSBROWSE__   ")
	e1[15] = 0x01
	binary.BigEndian.PutUint16(e1[16:18], 0x8000)
	pkt = append(pkt, e1...)
	// Entry 2: HOMEDRIVE<00> unique workstation name
	e2 := make([]byte, 18)
	copy(e2[:15], "HOMEDRIVE      ")
	e2[15] = 0x00
	binary.BigEndian.PutUint16(e2[16:18], 0x0400)
	pkt = append(pkt, e2...)

	if got := parseNetBIOSNodeStatus(pkt); got != "HOMEDRIVE" {
		t.Fatalf("expected HOMEDRIVE, got %q", got)
	}
}

func TestParseDNSResponsePTRAndA(t *testing.T) {
	// mDNS PTR response: 2.0.0.10.in-addr.arpa PTR AP-1.local
	pkt := make([]byte, 0, 128)
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[6:8], 1) // ANCOUNT = 1
	pkt = append(pkt, hdr...)
	// Owner: AP-1.local -> test via buildDNSQuery name format for answer
	writeLabels := func(name string) {
		for _, p := range []string{"2", "0", "0", "10", "in-addr", "arpa"} {
			pkt = append(pkt, byte(len(p)))
			pkt = append(pkt, p...)
		}
		_ = name
		pkt = append(pkt, 0)
	}
	writeLabels("")
	target := []byte{4, 'A', 'P', '-', '1', 5, 'l', 'o', 'c', 'a', 'l', 0}
	rr := make([]byte, 10)
	binary.BigEndian.PutUint16(rr[0:2], 12) // PTR
	binary.BigEndian.PutUint16(rr[2:4], 1)
	binary.BigEndian.PutUint16(rr[8:10], uint16(len(target)))
	pkt = append(pkt, rr...)
	pkt = append(pkt, target...)

	fqdn, _, _ := parseDNSResponseHost(pkt)
	if fqdn != "AP-1.local" {
		t.Fatalf("expected AP-1.local, got %q", fqdn)
	}
	if clean := cleanDNSLabel(fqdn); clean != "AP-1" {
		t.Fatalf("expected clean label AP-1, got %q", clean)
	}
}

func TestFormatClientCapsAndTSVCol7(t *testing.T) {
	if got := formatClientCaps(true, true, true, true); got != "W,B,U,P" {
		t.Fatalf("expected W,B,U,P, got %q", got)
	}
	if got := formatClientCaps(true, false, false, true); got != "W,P" {
		t.Fatalf("expected W,P, got %q", got)
	}
	if got := formatClientCaps(false, false, false, false); got != "" {
		t.Fatalf("expected empty caps, got %q", got)
	}

	tmpDir := t.TempDir()
	origPersist := lanNamesPersistPath
	origTSV := lanNamesTSVPath
	lanNamesPersistPath = filepath.Join(tmpDir, "lan_names_cache.tsv")
	lanNamesTSVPath = filepath.Join(tmpDir, "lan_names.tsv")
	defer func() {
		lanNamesPersistPath = origPersist
		lanNamesTSVPath = origTSV
	}()

	tsv := "aa:bb:cc:dd:ee:ff\t10.0.0.55\tMyLaptop\tMyLaptop.local\t\tHTTP Web UI\tW,B,P\n" +
		"11:22:33:44:55:66\t10.0.0.99\tNAS\t\tNAS\tUPnP\tU\n"
	if err := os.WriteFile(lanNamesTSVPath, []byte(tsv), 0644); err != nil {
		t.Fatalf("write tsv: %v", err)
	}

	recs := loadPersistedLANNames()
	r1, ok := recs["aa:bb:cc:dd:ee:ff"]
	if !ok || r1.Caps != "W,B,P" || r1.IP != "10.0.0.55" {
		t.Fatalf("unexpected record 1: %+v (ok=%v)", r1, ok)
	}
	r2, ok := recs["11:22:33:44:55:66"]
	if !ok || r2.Caps != "U" || r2.NetBIOS != "NAS" {
		t.Fatalf("unexpected record 2: %+v (ok=%v)", r2, ok)
	}

	// Verify shared proxy-ARP MAC across multiple downstream repeater IPs stays distinct
	tsvShared := "fe:b0:de:49:aa:83\t10.0.0.228\tRepeater\tRepeater.local\t\t\tW,B,P\n" +
		"fe:b0:de:49:aa:83\t10.0.0.195\tespled\t\t\tHTTP Web UI\tW,P\n"
	if err := os.WriteFile(lanNamesTSVPath, []byte(tsvShared), 0644); err != nil {
		t.Fatalf("write shared mac tsv: %v", err)
	}
	byIP := loadPersistedLANNamesByIP()
	if got := byIP["10.0.0.195"]; got.Name != "espled" || got.Caps != "W,P" {
		t.Fatalf("expected distinct espled record behind shared MAC, got %+v", got)
	}
	if got := byIP["10.0.0.228"]; got.Name != "Repeater" || got.Caps != "W,B,P" {
		t.Fatalf("expected distinct Repeater record behind shared MAC, got %+v", got)
	}
}
