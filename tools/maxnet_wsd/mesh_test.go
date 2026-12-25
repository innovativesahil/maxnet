package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestMeshEncryptDecryptAndAADBinding(t *testing.T) {
	keyHex, err := generateRandomHexKey()
	if err != nil {
		t.Fatalf("generateRandomHexKey failed: %v", err)
	}
	ctrlID := "c2:47:f6:13:b4:ca"
	apID := "fc:b0:de:49:aa:c1"
	nonce := "00112233445566778899aabbccddeeff"
	ts := time.Now().Unix()

	payload := map[string]interface{}{
		"action": "set_wifi",
		"params": map[string]string{"ssid_5g": "OpenWrt-OFFICE"},
	}

	env, err := encryptMeshPayload(keyHex, ctrlID, apID, nonce, ts, payload)
	if err != nil {
		t.Fatalf("encryptMeshPayload failed: %v", err)
	}

	decBytes, err := decryptMeshPayload(keyHex, env)
	if err != nil {
		t.Fatalf("decryptMeshPayload failed: %v", err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(decBytes, &out); err != nil || out["action"] != "set_wifi" {
		t.Fatalf("unexpected decoded payload: %s", string(decBytes))
	}

	// Wrong key must fail GCM tag verification
	wrongKey, _ := generateRandomHexKey()
	if _, err := decryptMeshPayload(wrongKey, env); err == nil {
		t.Fatal("expected decryption failure with wrong pairing key")
	}

	// Tampered metadata in AAD must fail GCM authentication
	tampered := *env
	tampered.ApID = "aa:bb:cc:dd:ee:ff"
	if _, err := decryptMeshPayload(keyHex, &tampered); err == nil {
		t.Fatal("expected decryption failure when AAD ApID is tampered")
	}
}

func TestMeshChallengeSingleUseAndKeyNormalization(t *testing.T) {
	cache := newMeshChallengeCache()
	nonce, err := cache.Issue()
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !cache.Consume(nonce) {
		t.Fatal("expected first challenge consume to succeed")
	}
	if cache.Consume(nonce) {
		t.Fatal("expected second challenge consume (replay) to fail")
	}

	raw := strings.Repeat("Ab12", 16)
	formatted := "Ab12-Ab12-" + strings.Repeat("Ab12", 14)
	n1, err := normalizeHexKey(raw)
	if err != nil {
		t.Fatalf("normalizeHexKey raw failed: %v", err)
	}
	n2, err := normalizeHexKey(formatted)
	if err != nil {
		t.Fatalf("normalizeHexKey formatted failed: %v", err)
	}
	if n1 != n2 || len(n1) != 64 {
		t.Fatalf("key normalization mismatch: %s vs %s", n1, n2)
	}
	if fp := keyFingerprint(n1); len(fp) != 8 {
		t.Fatalf("expected 8-char hex fingerprint, got %q", fp)
	}
}

func TestECDHSharedSecretAgreementAndContextBinding(t *testing.T) {
	privCtrl, pubCtrlHex, err := generateX25519Keypair()
	if err != nil {
		t.Fatalf("controller keygen failed: %v", err)
	}
	privAP, pubAPHex, err := generateX25519Keypair()
	if err != nil {
		t.Fatalf("AP keygen failed: %v", err)
	}
	ctrlID := "94:32:51:71:89:3e"
	apID := "fc:b0:de:49:aa:c1"
	nonce := "deadbeef01020304"

	kCtrl, err := deriveECDHSharedHex(privCtrl, pubAPHex, ctrlID, apID, nonce)
	if err != nil {
		t.Fatalf("controller ECDH derive failed: %v", err)
	}
	kAP, err := deriveECDHSharedHex(privAP, pubCtrlHex, ctrlID, apID, nonce)
	if err != nil {
		t.Fatalf("AP ECDH derive failed: %v", err)
	}
	if kCtrl != kAP || len(kCtrl) != 64 {
		t.Fatalf("ECDH keys mismatched: %q vs %q", kCtrl, kAP)
	}

	// Context binding: swapping nonce or peer ID produces distinct key
	kWrongNonce, err := deriveECDHSharedHex(privAP, pubCtrlHex, ctrlID, apID, "cafebabe")
	if err != nil || kWrongNonce == kAP {
		t.Fatalf("expected distinct derived key for mismatched nonce")
	}

	env, err := encryptMeshPayload(kAP, ctrlID, apID, nonce, time.Now().Unix(), map[string]string{"status": "ok"})
	if err != nil {
		t.Fatalf("encrypt with ECDH key failed: %v", err)
	}
	if _, err := decryptMeshPayload(kCtrl, env); err != nil {
		t.Fatalf("controller failed to decrypt AP ECDH response: %v", err)
	}
}

func TestParseIwStationDumpAndReplacementLock(t *testing.T) {
	dump := `Station aa:bb:cc:dd:ee:01 (on phy1-ap0)
	inactive time:	120 ms
	rx bytes:	123456
	tx bytes:	654321
	signal:  	-58 dBm
	signal avg:	-55 [-59, -56] dBm
	tx bitrate:	866.7 MBit/s VHT-MCS 9 80MHz short GI VHT-NSS 2
	rx bitrate:	780.0 MBit/s VHT-MCS 8 80MHz short GI VHT-NSS 2
	connected time:	412 seconds
`
	stations := parseIwStationDumpOutput("phy1-ap0", "5 GHz", "OpenWrt-A-5G", dump)
	if len(stations) != 1 {
		t.Fatalf("expected 1 parsed station, got %d", len(stations))
	}
	st := stations[0]
	if st["mac"] != "aa:bb:cc:dd:ee:01" || st["signal_dbm"] != -55 || st["band"] != "5 GHz" || st["connected_sec"] != 412 {
		t.Fatalf("unexpected parsed station fields: %+v", st)
	}

	// Verify active controller blocks replacement while unreachable/matching controller allows it
	origProbe := probeHelloFn
	defer func() { probeHelloFn = origProbe }()
	probeHelloFn = func(ip string) (*MeshDiscoveryMsg, error) {
		return &MeshDiscoveryMsg{DeviceID: "94:32:51:71:89:3e", Mode: "router"}, nil
	}
	if isAuthorizedAutoBondReplacement("94:32:51:71:89:3e", "11:22:33:44:55:66", "10.0.0.1") {
		t.Fatal("expected active controller to block replacement by another controller")
	}
	if !isAuthorizedAutoBondReplacement("94:32:51:71:89:3e", "94:32:51:71:89:3e", "10.0.0.1") {
		t.Fatal("expected matching controller to re-bond cleanly")
	}
	probeHelloFn = func(ip string) (*MeshDiscoveryMsg, error) {
		return nil, http.ErrHandlerTimeout
	}
	if !isAuthorizedAutoBondReplacement("c2:47:f6:13:b4:ca", "94:32:51:71:89:3e", "10.0.0.1") {
		t.Fatal("expected stale/offline controller replacement to succeed cleanly")
	}
}

func TestIPv4SubnetAndDNSValidation(t *testing.T) {
	if err := validateIPv4SubnetRelation("10.0.0.4", "255.255.255.0", "10.0.0.1"); err != nil {
		t.Fatalf("expected valid LAN relation, got: %v", err)
	}
	badCases := [][3]string{
		{"0.0.0.0", "255.255.255.0", "10.0.0.1"},
		{"127.0.0.1", "255.255.255.0", "127.0.0.2"},
		{"224.0.0.5", "255.255.255.0", "224.0.0.1"},
		{"10.0.0.0", "255.255.255.0", "10.0.0.1"},
		{"10.0.0.255", "255.255.255.0", "10.0.0.1"},
		{"10.0.0.4", "255.0.255.0", "10.0.0.1"},
		{"10.0.0.4", "255.255.255.0", "10.0.0.4"},
		{"10.0.0.4", "255.255.255.0", "10.0.1.1"},
		{"010.0.0.4", "255.255.255.0", "10.0.0.1"},
	}
	for _, tc := range badCases {
		if err := validateIPv4SubnetRelation(tc[0], tc[1], tc[2]); err == nil {
			t.Fatalf("expected error for case %+v, got nil", tc)
		}
	}

	norm, err := normalizeAndValidateDNSList("10.0.0.1, 1.1.1.1, 1.1.1.1 2606:4700:4700::1111")
	if err != nil {
		t.Fatalf("expected valid mixed DNS list, got: %v", err)
	}
	if norm != "10.0.0.1 1.1.1.1 2606:4700:4700::1111" {
		t.Fatalf("unexpected normalized DNS string: %q", norm)
	}
	for _, bad := range []string{"bad:colon", "999.1.1.1", "127.0.0.1", "1.1.1.1 8.8.8.8 9.9.9.9 1.0.0.1 4.2.2.2"} {
		if _, err := normalizeAndValidateDNSList(bad); err == nil {
			t.Fatalf("expected error for DNS %q, got nil", bad)
		}
	}
}

func TestAllSixRolesMobilityDomainAndPeerCache(t *testing.T) {
	roles := map[string]string{
		"router":       "router",
		"mesh_node":    "mesh_node",
		"mesh":         "mesh_node",
		"ap":           "ap",
		"access_point": "ap",
		"repeater":     "repeater",
		"bridge":       "bridge",
		"wisp":         "wisp",
		"invalid":      "router",
	}
	for in, want := range roles {
		if got := normalizeOperationMode(in); got != want {
			t.Fatalf("normalizeOperationMode(%q) = %q, want %q", in, got, want)
		}
	}

	if !isMeshSatelliteNode("mesh_node", "") {
		t.Fatal("expected mesh_node to always qualify as mesh satellite")
	}
	if isMeshSatelliteNode("ap", "") {
		t.Fatal("expected standalone unbonded ap NOT to qualify as mesh satellite")
	}
	if !isMeshSatelliteNode("ap", "94:32:51:71:89:3e") {
		t.Fatal("expected legacy paired ap to migrate cleanly as mesh satellite")
	}

	md1 := computeMobilityDomain("94:32:51:71:89:3E")
	md2 := computeMobilityDomain("94:32:51:71:89:3e")
	if len(md1) != 4 || md1 != md2 {
		t.Fatalf("expected deterministic 4-hex mobility domain, got %q vs %q", md1, md2)
	}

	testID := "aa:11:22:33:44:55"
	updatePeerCache(testID, true, map[string]interface{}{"cpu_pct": 12.5, "temp_c": 41})
	peerCacheMu.RLock()
	st, ok := peerCache[testID]
	peerCacheMu.RUnlock()
	if !ok || !st.Online || st.Telemetry["temp_c"] != 41 {
		t.Fatalf("unexpected cached peer state: %+v (ok=%v)", st, ok)
	}
}

func TestMeshNonOverlappingChannelCoordinator(t *testing.T) {
	iwSample := `phy#1
	Interface phy1-ap0
		ifindex 9
		type AP
		channel 149 (5745 MHz), width: 80 MHz, center1: 5775 MHz
phy#0
	Interface phy0-ap0
		ifindex 8
		type AP
		channel 6 (2437 MHz), width: 20 MHz, center1: 2437 MHz
`
	if got := parseIwDevActiveChannel(iwSample, "2g"); got != "6" {
		t.Fatalf("parseIwDevActiveChannel(2g) = %q, want %q", got, "6")
	}
	if got := parseIwDevActiveChannel(iwSample, "5g"); got != "149" {
		t.Fatalf("parseIwDevActiveChannel(5g) = %q, want %q", got, "149")
	}

	// Case 1: Controller on ch 6 (2G) and ch 149 (5G), two nodes starting on conflicting defaults (6 / 149)
	peers := []MeshPeer{
		{ApID: "aa:bb:cc:dd:ee:01", PairedAt: 100},
		{ApID: "aa:bb:cc:dd:ee:02", PairedAt: 200},
		{ApID: "aa:bb:cc:dd:ee:03", PairedAt: 300, CustomWifi: true},
	}
	telConflict := map[string]map[string]interface{}{
		"aa:bb:cc:dd:ee:01": {
			"wifi": map[string]interface{}{
				"radio_2g": map[string]interface{}{"channel": "6", "htmode": "HE20"},
				"radio_5g": map[string]interface{}{"channel": "149", "htmode": "HE80"},
			},
		},
	}
	plans := planMeshChannels("6", "149", "HE20", "HE80", "US", peers, telConflict)
	if _, hasCustom := plans["aa:bb:cc:dd:ee:03"]; hasCustom {
		t.Fatal("expected CustomWifi peer to be excluded from automatic channel plan")
	}
	p1, p2 := plans["aa:bb:cc:dd:ee:01"], plans["aa:bb:cc:dd:ee:02"]
	if p1.Ch2g != "1" || p2.Ch2g != "11" {
		t.Fatalf("expected non-overlapping 2.4G [1, 11] around ctrl=6, got p1=%q p2=%q", p1.Ch2g, p2.Ch2g)
	}
	if p1.Ch5g != "36" || p2.Ch5g != "52" {
		t.Fatalf("expected non-overlapping 5G [36, 52] around ctrl=149, got p1=%q p2=%q", p1.Ch5g, p2.Ch5g)
	}

	// Case 2: Sticky preservation when node 1 already uses orthogonal channels (1 and 36), node 2 joins
	telSticky := map[string]map[string]interface{}{
		"aa:bb:cc:dd:ee:01": {
			"wifi": map[string]interface{}{
				"radio_2g": map[string]interface{}{"channel": "11", "htmode": "HE20"},
				"radio_5g": map[string]interface{}{"channel": "36", "htmode": "HE80"},
			},
		},
	}
	plans2 := planMeshChannels("6", "149", "HE20", "HE80", "US", peers[:2], telSticky)
	if plans2["aa:bb:cc:dd:ee:01"].Ch2g != "11" || plans2["aa:bb:cc:dd:ee:01"].Ch5g != "36" {
		t.Fatalf("expected already non-overlapping node 1 channels [11, 36] to stay sticky, got %+v", plans2["aa:bb:cc:dd:ee:01"])
	}
	if plans2["aa:bb:cc:dd:ee:02"].Ch2g != "1" || plans2["aa:bb:cc:dd:ee:02"].Ch5g != "52" {
		t.Fatalf("expected new node 2 to pick unused [1, 52], got %+v", plans2["aa:bb:cc:dd:ee:02"])
	}

	// Case 3: Controller on ch 36 with HE160 consumes blocks 36+52 -> IN lacks 160 DFS so peer falls back to 149
	plans160 := planMeshChannels("1", "36", "HE20", "HE160", "IN", peers[:1], nil)
	if plans160["aa:bb:cc:dd:ee:01"].Ch2g != "6" || plans160["aa:bb:cc:dd:ee:01"].Ch5g != "149" {
		t.Fatalf("expected HE160 ctrl ch 36 exclusion to assign 2g=6 and 5g=149, got %+v", plans160["aa:bb:cc:dd:ee:01"])
	}

	// Case 4: Panama (PA) + Controller on ch 36 HE160 upgrades stale peer (149/HE80) to ch 100 (HE160 block 100+116)
	plansPA := planMeshChannels("1", "36", "HE20", "HE160", "PA", peers[:1], telConflict)
	if plansPA["aa:bb:cc:dd:ee:01"].Ch5g != "100" {
		t.Fatalf("expected PA HE160 ctrl=36 to assign peer ch 100 (overriding stale 149), got %+v", plansPA["aa:bb:cc:dd:ee:01"])
	}
	baseSync := map[string]interface{}{"htmode_5g": "HE160", "country_5g": "PA"}
	plPA := plansPA["aa:bb:cc:dd:ee:01"]
	outPA := buildMainWifiSyncParamsForPeer(baseSync, &plPA, true)
	if outPA["channel_5g"] != "100" || outPA["htmode_5g"] != "HE160" || outPA["country_5g"] != "PA" {
		t.Fatalf("expected PA peer sync params channel=100 htmode=HE160, got %+v", outPA)
	}

	// Case 5: Regulatory 160 MHz channel guard
	if !countryCan160Channel("PA", "100") || !countryCan160Channel("PA", "36") {
		t.Fatal("expected PA channels 36 and 100 to permit HE160")
	}
	if countryCan160Channel("PA", "132") || countryCan160Channel("PA", "149") || countryCan160Channel("IN", "100") || countryCan160Channel("AU", "100") {
		t.Fatal("expected ch 132/149 or IN/AU ch 100 to disallow HE160")
	}

	// Case 6: Respect he160_enabled=false toggle when syncing peer params
	baseOff := map[string]interface{}{"htmode_5g": "HE160", "base_htmode_5g": "HE80", "he160_enabled": false, "country_5g": "US"}
	outOff := buildMainWifiSyncParamsForPeer(baseOff, &plPA, true)
	if outOff["htmode_5g"] != "HE80" {
		t.Fatalf("expected he160_enabled=false to sync HE80 instead of HE160, got %+v", outOff)
	}
}

func TestScale550MeshNodesChannelBalanceMemoryStoreAndIPv6(t *testing.T) {
	// 1. Verify dual-stack IPv4 & IPv6 URL formatting & LAN ACLs
	if got := meshBaseURL("10.0.5.12"); got != "http://10.0.5.12:7682" {
		t.Fatalf("IPv4 meshBaseURL mismatch: %q", got)
	}
	if got := meshBaseURL("fd00::42"); got != "http://[fd00::42]:7682" {
		t.Fatalf("IPv6 meshBaseURL mismatch: %q", got)
	}
	if !isLANRemoteAddr("10.0.7.250:54321") {
		t.Fatal("expected /21 LAN IPv4 address 10.0.7.250 to pass LAN ACL")
	}
	if !isLANRemoteAddr("[fd00::2]:44321") || !isLANRemoteAddr("[fe80::1%br-lan]:44321") {
		t.Fatal("expected ULA/link-local IPv6 LAN addresses to pass LAN ACL")
	}
	if isLANRemoteAddr("[2001:4860:4860::8888]:443") || isLANRemoteAddr("8.8.8.8:53") {
		t.Fatal("expected public global IPs to be rejected by LAN ACL")
	}

	// 2. Verify /21 2000-node IPv4 subnet relation validation
	if err := validateIPv4SubnetRelation("10.0.3.200", "255.255.248.0", "10.0.0.1"); err != nil {
		t.Fatalf("expected /21 subnet relation between 10.0.3.200 and gw 10.0.0.1 to validate cleanly, got: %v", err)
	}

	// 3. Stress test 550 Mesh Nodes RF distribution & runtime speed (< 50ms)
	peers := make([]MeshPeer, 0, 550)
	tel := make(map[string]map[string]interface{}, 550)
	for i := 0; i < 550; i++ {
		id := fmt.Sprintf("aa:bb:%02x:%02x:%02x:%02x", (i>>16)&0xff, (i>>8)&0xff, i&0xff, 1)
		peers = append(peers, MeshPeer{
			ApID:      id,
			Name:      fmt.Sprintf("OpenWrt-%03d", i),
			IP:        fmt.Sprintf("10.0.%d.%d", 1+(i/250), 2+(i%250)),
			SharedKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			PairedAt:  int64(1000 + i),
		})
		// Deliberately start all 550 nodes on conflicting channel 6 / 149 to force balanced redistribution
		tel[id] = map[string]interface{}{
			"wifi": map[string]interface{}{
				"radio_2g": map[string]interface{}{"channel": "6", "htmode": "HE20"},
				"radio_5g": map[string]interface{}{"channel": "149", "htmode": "HE80"},
			},
		}
	}

	start := time.Now()
	plans := planMeshChannels("6", "149", "HE20", "HE80", "US", peers, tel)
	elapsed := time.Since(start)
	if len(plans) != 550 {
		t.Fatalf("expected 550 plans, got %d", len(plans))
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("550-node channel plan took too long: %v", elapsed)
	}

	c2 := map[string]int{}
	c5 := map[string]int{}
	for _, pl := range plans {
		c2[pl.Ch2g]++
		c5[pl.Ch5g]++
	}
	if c2["1"] == 0 || c2["11"] == 0 || c2["6"] == 0 || c2["1"] > 220 || c2["11"] > 220 {
		t.Fatalf("expected balanced 2.4G spread across 550 nodes, got %v", c2)
	}
	for _, ch := range []string{"36", "52", "100", "132", "149"} {
		if c5[ch] < 80 || c5[ch] > 140 {
			t.Fatalf("expected balanced 5G distribution on ch %s across 550 nodes (~110), got %v", ch, c5)
		}
	}

	// 4. Verify in-memory peerStore O(1) lookup handles 550 peers cleanly without touching disk UCI
	peerStoreMu.Lock()
	origLoaded, origMap := peerStoreLoaded, peerStoreMap
	peerStoreLoaded = true
	peerStoreMap = make(map[string]MeshPeer, len(peers))
	for _, p := range peers {
		peerStoreMap[p.ApID] = p
	}
	peerStoreMu.Unlock()
	defer func() {
		peerStoreMu.Lock()
		peerStoreLoaded = origLoaded
		peerStoreMap = origMap
		peerStoreMu.Unlock()
	}()

	gotPeers := loadMeshPeers()
	if len(gotPeers) != 550 {
		t.Fatalf("loadMeshPeers returned %d, want 550", len(gotPeers))
	}
	if found, ok := findMeshPeer(peers[549].ApID); !ok || found.Name != "OpenWrt-549" {
		t.Fatalf("findMeshPeer failed for 550th peer: %+v ok=%v", found, ok)
	}
}

func TestMeshPeerTopologyEndpointAndDiscoveryCache(t *testing.T) {
	// Reset discoveredPeers around test cleanly
	peerCacheMu.Lock()
	origDisc := discoveredPeers
	origSeen := discoveredPeerSeen
	origCache := peerCache
	discoveredPeers = make(map[string]MeshDiscoveryMsg)
	discoveredPeerSeen = make(map[string]int64)
	peerCache = make(map[string]CachedPeerState)
	peerCacheMu.Unlock()
	defer func() {
		peerCacheMu.Lock()
		discoveredPeers = origDisc
		discoveredPeerSeen = origSeen
		peerCache = origCache
		peerCacheMu.Unlock()
	}()

	// Non-LAN remote must receive 403 Forbidden
	if isLANRemoteAddr("8.8.8.8:443") {
		t.Fatal("8.8.8.8 must not be treated as LAN remote")
	}
	if !isLANRemoteAddr("10.0.0.228:54321") && !isLANRemoteAddr("192.168.1.50:54321") {
		t.Fatal("private LAN IPv4 addresses must satisfy isLANRemoteAddr")
	}

	// Verify discoveredPeers + peerCache tracks repeater & secondary router peers cleanly
	pollDiscoveredPeersConcurrent([]MeshDiscoveryMsg{
		{
			Type:     "OpenWrt_ANNOUNCE_V1",
			DeviceID: "fc:b0:de:49:aa:c1",
			Hostname: "OpenWrt",
			Model:    "OpenWrt AX6000",
			Mode:     "repeater",
			IP:       "",
			StaMACs:  []string{"fe:b0:de:49:aa:83"},
			Backhaul: &BackhaulInfo{Type: "wifi", Interface: "phy1-sta0", LinkMbps: 865},
		},
	})

	peerCacheMu.RLock()
	d, ok := discoveredPeers["fc:b0:de:49:aa:c1"]
	peerCacheMu.RUnlock()
	if !ok || d.Mode != "repeater" || len(d.StaMACs) != 1 || d.StaMACs[0] != "fe:b0:de:49:aa:83" {
		t.Fatalf("unexpected discovered peer entry: ok=%v d=%+v", ok, d)
	}
}
