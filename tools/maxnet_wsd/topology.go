package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	meshPeersCachePath   = "/tmp/maxnet_mesh_peers_cache.json"
	topologyAutoDetectSh = "/usr/bin/topology_auto_detect.sh"
	topologyRAMCachePath = "/tmp/topology_tree.json"
)

type NodeLocalWiredClient struct {
	Port      string  `json:"port"`
	PortNum   int     `json:"port_num"`
	MAC       string  `json:"mac"`
	IP        string  `json:"ip,omitempty"`
	Name      string  `json:"name,omitempty"`
	SpeedMbps int     `json:"speed_mbps,omitempty"`
	AgeSec    float64 `json:"age_sec,omitempty"`
}

type NodeLocalPortInfo struct {
	Name      string                 `json:"name"`
	PortNum   int                    `json:"port_num"`
	Label     string                 `json:"label"`
	LinkUp    bool                   `json:"link_up"`
	SpeedMbps int                    `json:"speed_mbps,omitempty"`
	IsUplink  bool                   `json:"is_uplink"`
	Clients   []NodeLocalWiredClient `json:"clients,omitempty"`
}

type NodeLocalTopology struct {
	UplinkPort   string                 `json:"uplink_port,omitempty"`
	Ports        []NodeLocalPortInfo    `json:"ports"`
	WiredClients []NodeLocalWiredClient `json:"wired_clients,omitempty"`
	WifiStations int                    `json:"wifi_stations_count"`
}

type bridgeSysPort struct {
	Iface     string
	PortNum   int
	LinkUp    bool
	SpeedMbps int
}

type fdbEntry struct {
	PortNum int
	MAC     string
	IsLocal bool
	AgeSec  float64
}

func isWirelessNetIface(iface string) bool {
	if _, err := os.Stat("/sys/class/net/" + iface + "/wireless"); err == nil {
		return true
	}
	if _, err := os.Stat("/sys/class/net/" + iface + "/phy80211"); err == nil {
		return true
	}
	low := strings.ToLower(iface)
	return strings.HasPrefix(low, "wlan") || strings.HasPrefix(low, "phy") ||
		strings.HasPrefix(low, "ath") || strings.HasPrefix(low, "ra") ||
		strings.HasPrefix(low, "wds") || strings.HasPrefix(low, "apcli")
}

func formatLocalPortLabel(iface string) string {
	low := strings.ToLower(strings.TrimSpace(iface))
	if strings.HasPrefix(low, "lan") && len(low) > 3 {
		return "LAN " + strings.ToUpper(low[3:])
	}
	if low == "wan" {
		return "WAN (LAN)"
	}
	return strings.ToUpper(iface)
}

func localPortSortKey(iface string) (int, int, string) {
	low := strings.ToLower(strings.TrimSpace(iface))
	if strings.HasPrefix(low, "lan") {
		if n, err := strconv.Atoi(low[3:]); err == nil {
			return 0, n, low
		}
	}
	if low == "wan" {
		return 1, 0, low
	}
	return 2, 0, low
}

func isUnicastStationMAC(mac string) bool {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(mac)), ":")
	if len(parts) != 6 {
		return false
	}
	if mac == "00:00:00:00:00:00" || mac == "ff:ff:ff:ff:ff:ff" {
		return false
	}
	b0, err := strconv.ParseUint(parts[0], 16, 8)
	if err != nil {
		return false
	}
	// Reject multicast/broadcast MACs (LSB of first octet = 1)
	return (b0 & 0x01) == 0
}

func readBridgeEthPortsSys() map[int]bridgeSysPort {
	out := make(map[int]bridgeSysPort)
	entries, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return out
	}
	for _, ent := range entries {
		iface := ent.Name()
		if iface == "" || isWirelessNetIface(iface) {
			continue
		}
		pBytes, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "brport", "port_no"))
		if err != nil {
			continue
		}
		pNum64, err := strconv.ParseInt(strings.TrimSpace(string(pBytes)), 0, 32)
		if err != nil || pNum64 <= 0 {
			continue
		}
		linkUp := false
		if cb, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "carrier")); err == nil {
			linkUp = strings.TrimSpace(string(cb)) == "1"
		}
		speed := 0
		if linkUp {
			if sb, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "speed")); err == nil {
				if v, verr := strconv.Atoi(strings.TrimSpace(string(sb))); verr == nil && v > 0 {
					speed = v
				}
			}
		}
		out[int(pNum64)] = bridgeSysPort{
			Iface:     iface,
			PortNum:   int(pNum64),
			LinkUp:    linkUp,
			SpeedMbps: speed,
		}
	}
	return out
}

func parseBrctlShowmacs(raw string) []fdbEntry {
	var out []fdbEntry
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		portNum, err := strconv.Atoi(f[0])
		if err != nil || portNum <= 0 {
			continue
		}
		mac := strings.ToLower(strings.TrimSpace(f[1]))
		if !macRe.MatchString(mac) {
			continue
		}
		isLocal := strings.EqualFold(f[2], "yes")
		age, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			age = 0
		}
		out = append(out, fdbEntry{
			PortNum: portNum,
			MAC:     mac,
			IsLocal: isLocal,
			AgeSec:  age,
		})
	}
	return out
}

func readLocalHostHints() (ipByMAC map[string]string, nameByMAC map[string]string) {
	ipByMAC = make(map[string]string)
	nameByMAC = make(map[string]string)

	for ip, mac := range readARPNeighborMap(nil) {
		m := strings.ToLower(mac)
		if _, exists := ipByMAC[m]; !exists {
			ipByMAC[m] = ip
		}
	}
	if leaseBytes, err := os.ReadFile("/tmp/dhcp.leases"); err == nil {
		for _, line := range strings.Split(string(leaseBytes), "\n") {
			f := strings.Fields(line)
			if len(f) < 4 {
				continue
			}
			mac := strings.ToLower(f[1])
			ip := f[2]
			name := f[3]
			if mac != "" && ip != "" {
				ipByMAC[mac] = ip
			}
			if name != "" && name != "*" {
				nameByMAC[mac] = cleanDisplayName(name)
			}
		}
	}
	saved := loadPersistedLANNames()
	for mac, ip := range ipByMAC {
		if nameByMAC[mac] == "" {
			if rec, ok := saved[ip]; ok && rec.Name != "" {
				nameByMAC[mac] = cleanDisplayName(rec.Name)
			}
		}
	}
	return ipByMAC, nameByMAC
}

func buildNodeLocalTopologyFromInputs(
	ethPorts map[int]bridgeSysPort,
	fdb []fdbEntry,
	wifiStations []map[string]interface{},
	backhaul BackhaulInfo,
	upstreamMACs map[string]bool,
	ipByMAC map[string]string,
	nameByMAC map[string]string,
) NodeLocalTopology {
	wifiMACs := make(map[string]bool, len(wifiStations))
	for _, st := range wifiStations {
		if m, _ := st["mac"].(string); m != "" {
			wifiMACs[strings.ToLower(strings.TrimSpace(m))] = true
		}
	}

	localMACs := make(map[string]bool)
	// Deduplicate (portNum, mac) keeping minimum age across VLANs
	type portMacKey struct {
		port int
		mac  string
	}
	bestByPortMac := make(map[portMacKey]fdbEntry)
	for _, e := range fdb {
		if e.IsLocal {
			localMACs[e.MAC] = true
			continue
		}
		if !isUnicastStationMAC(e.MAC) || e.AgeSec > 295.0 {
			continue
		}
		k := portMacKey{port: e.PortNum, mac: e.MAC}
		if prev, ok := bestByPortMac[k]; !ok || e.AgeSec < prev.AgeSec {
			bestByPortMac[k] = e
		}
	}

	// Detect uplink Ethernet port unless backhaul is over Wi-Fi
	uplinkPortNum := 0
	uplinkPortName := ""
	if backhaul.Type != "wifi" {
		bestAge := 1e9
		for _, e := range bestByPortMac {
			if _, isEth := ethPorts[e.PortNum]; !isEth {
				continue
			}
			if upstreamMACs[e.MAC] && e.AgeSec < bestAge {
				bestAge = e.AgeSec
				uplinkPortNum = e.PortNum
				uplinkPortName = ethPorts[e.PortNum].Iface
			}
		}
		if uplinkPortNum == 0 && backhaul.Type == "ethernet" && backhaul.Interface != "" {
			for pNum, pInfo := range ethPorts {
				if strings.EqualFold(pInfo.Iface, backhaul.Interface) {
					uplinkPortNum = pNum
					uplinkPortName = pInfo.Iface
					break
				}
			}
		}
	}

	// Track per-MAC best Ethernet port (prefer lowest age if roaming between switch ports)
	bestEthPortForMac := make(map[string]fdbEntry)
	for _, e := range bestByPortMac {
		if _, isEth := ethPorts[e.PortNum]; !isEth {
			continue
		}
		if prev, ok := bestEthPortForMac[e.MAC]; !ok || e.AgeSec < prev.AgeSec {
			bestEthPortForMac[e.MAC] = e
		}
	}

	sortedPorts := make([]bridgeSysPort, 0, len(ethPorts))
	for _, p := range ethPorts {
		sortedPorts = append(sortedPorts, p)
	}
	sort.Slice(sortedPorts, func(i, j int) bool {
		gi, ni, si := localPortSortKey(sortedPorts[i].Iface)
		gj, nj, sj := localPortSortKey(sortedPorts[j].Iface)
		if gi != gj {
			return gi < gj
		}
		if ni != nj {
			return ni < nj
		}
		return si < sj
	})

	clientsByPort := make(map[int][]NodeLocalWiredClient)
	for mac, e := range bestEthPortForMac {
		if localMACs[mac] || wifiMACs[mac] || upstreamMACs[mac] {
			continue
		}
		if e.PortNum == uplinkPortNum {
			continue
		}
		pInfo, ok := ethPorts[e.PortNum]
		if !ok {
			continue
		}
		clientsByPort[e.PortNum] = append(clientsByPort[e.PortNum], NodeLocalWiredClient{
			Port:      pInfo.Iface,
			PortNum:   e.PortNum,
			MAC:       mac,
			IP:        ipByMAC[mac],
			Name:      nameByMAC[mac],
			SpeedMbps: pInfo.SpeedMbps,
			AgeSec:    e.AgeSec,
		})
	}

	portsOut := make([]NodeLocalPortInfo, 0, len(sortedPorts))
	var wiredOut []NodeLocalWiredClient
	for _, p := range sortedPorts {
		cl := clientsByPort[p.PortNum]
		sort.Slice(cl, func(i, j int) bool {
			return cl[i].MAC < cl[j].MAC
		})
		isUp := (uplinkPortNum > 0 && p.PortNum == uplinkPortNum) ||
			(uplinkPortName != "" && strings.EqualFold(p.Iface, uplinkPortName))
		portsOut = append(portsOut, NodeLocalPortInfo{
			Name:      p.Iface,
			PortNum:   p.PortNum,
			Label:     formatLocalPortLabel(p.Iface),
			LinkUp:    p.LinkUp,
			SpeedMbps: p.SpeedMbps,
			IsUplink:  isUp,
			Clients:   cl,
		})
		if !isUp {
			wiredOut = append(wiredOut, cl...)
		}
	}

	return NodeLocalTopology{
		UplinkPort:   uplinkPortName,
		Ports:        portsOut,
		WiredClients: wiredOut,
		WifiStations: len(wifiStations),
	}
}

func readNodeLocalTopology(wifiStations []map[string]interface{}, backhaul BackhaulInfo) NodeLocalTopology {
	ethPorts := readBridgeEthPortsSys()
	var fdb []fdbEntry
	if out, err := exec.Command("brctl", "showmacs", "br-lan").Output(); err == nil {
		fdb = parseBrctlShowmacs(string(out))
	}
	ipByMAC, nameByMAC := readLocalHostHints()

	upstreamMACs := make(map[string]bool)
	if ctrlID := strings.ToLower(strings.TrimSpace(uciGet("maxnet_mesh.local.paired_controller_id"))); macRe.MatchString(ctrlID) {
		upstreamMACs[ctrlID] = true
	}
	arpMap := readARPNeighborMap(nil)
	if ctrlIP := strings.TrimSpace(uciGet("maxnet_mesh.local.paired_controller_ip")); ctrlIP != "" {
		if m, ok := arpMap[ctrlIP]; ok && m != "" {
			upstreamMACs[strings.ToLower(m)] = true
		}
	}
	if gwIP := readDefaultGatewayIP(); gwIP != "" {
		if m, ok := arpMap[gwIP]; ok && m != "" {
			upstreamMACs[strings.ToLower(m)] = true
		}
	}

	return buildNodeLocalTopologyFromInputs(ethPorts, fdb, wifiStations, backhaul, upstreamMACs, ipByMAC, nameByMAC)
}

func computePeerTopoSignature(online bool, tel map[string]interface{}) string {
	var b strings.Builder
	if online {
		b.WriteString("1|")
	} else {
		b.WriteString("0|")
	}
	if tel != nil {
		if v, _ := tel["lan_ip"].(string); v != "" {
			b.WriteString(v)
		}
		b.WriteByte('|')
		if v, _ := tel["mode"].(string); v != "" {
			b.WriteString(v)
		}
		b.WriteByte('|')
		if bh, ok := tel["backhaul"].(map[string]interface{}); ok {
			b.WriteString(fmt.Sprint(bh["type"]))
			b.WriteByte(':')
			b.WriteString(fmt.Sprint(bh["interface"]))
		}
		b.WriteByte('|')

		var stas []string
		switch raw := tel["wifi_stations"].(type) {
		case []interface{}:
			for _, item := range raw {
				if m, ok := item.(map[string]interface{}); ok {
					if mac, _ := m["mac"].(string); mac != "" {
						stas = append(stas, strings.ToLower(mac))
					}
				}
			}
		case []map[string]interface{}:
			for _, m := range raw {
				if mac, _ := m["mac"].(string); mac != "" {
					stas = append(stas, strings.ToLower(mac))
				}
			}
		}
		sort.Strings(stas)
		b.WriteString(strings.Join(stas, ","))
		b.WriteByte('|')

		var wired []string
		if lt, ok := tel["local_topology"].(map[string]interface{}); ok {
			if wc, ok := lt["wired_clients"].([]interface{}); ok {
				for _, item := range wc {
					if c, ok := item.(map[string]interface{}); ok {
						wired = append(wired, fmt.Sprintf("%s:%s:%s", c["port"], strings.ToLower(fmt.Sprint(c["mac"])), c["ip"]))
					}
				}
			}
		} else if lt, ok := tel["local_topology"].(NodeLocalTopology); ok {
			for _, c := range lt.WiredClients {
				wired = append(wired, fmt.Sprintf("%s:%s:%s", c.Port, strings.ToLower(c.MAC), c.IP))
			}
		}
		sort.Strings(wired)
		b.WriteString(strings.Join(wired, ","))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

var (
	topoSigMu     sync.Mutex
	peerTopoSigs  = make(map[string]string)
	localTopoSig  string
	topoTimerMu   sync.Mutex
	topoTimer     *time.Timer
	topoRebuildMu sync.Mutex
	topoLastRunAt time.Time
)

func checkAndRecordPeerTopoChange(apID string, online bool, tel map[string]interface{}) bool {
	id := strings.ToLower(strings.TrimSpace(apID))
	sig := computePeerTopoSignature(online, tel)
	topoSigMu.Lock()
	defer topoSigMu.Unlock()
	if prev, ok := peerTopoSigs[id]; ok && prev == sig {
		return false
	}
	peerTopoSigs[id] = sig
	return true
}

func computeLocalRouterTopoSignature() string {
	var parts []string
	// Track carrier state of switch ports
	if matches, err := filepath.Glob("/sys/class/net/*/carrier"); err == nil {
		sort.Strings(matches)
		for _, m := range matches {
			if b, err := os.ReadFile(m); err == nil {
				parts = append(parts, filepath.Base(filepath.Dir(m))+"="+strings.TrimSpace(string(b)))
			}
		}
	}
	// Track local Wi-Fi stations & FDB MACs cleanly
	for _, st := range readLocalWifiStations() {
		if m, _ := st["mac"].(string); m != "" {
			parts = append(parts, "w:"+strings.ToLower(m))
		}
	}
	if out, err := exec.Command("brctl", "showmacs", "br-lan").Output(); err == nil {
		var fdbKeys []string
		for _, e := range parseBrctlShowmacs(string(out)) {
			if !e.IsLocal && isUnicastStationMAC(e.MAC) {
				fdbKeys = append(fdbKeys, fmt.Sprintf("f:%d:%s", e.PortNum, e.MAC))
			}
		}
		sort.Strings(fdbKeys)
		parts = append(parts, fdbKeys...)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, ";")))
	return hex.EncodeToString(sum[:8])
}

func writeMeshPeersCacheSnapshot() {
	mode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
	if mode != "router" && mode != "wisp" && mode != "ap" && mode != "repeater" && mode != "bridge" && mode != "mesh_node" {
		return
	}
	peers := loadMeshPeers()
	selfID := strings.ToLower(getLocalDeviceID())
	type cacheDevice struct {
		MeshDiscoveryMsg
		PairedToSelf bool                   `json:"paired_to_self"`
		Online       bool                   `json:"online"`
		LastPairedAt int64                  `json:"paired_at,omitempty"`
		LastSyncAt   int64                  `json:"last_sync_at,omitempty"`
		LastSeen     int64                  `json:"last_seen,omitempty"`
		CustomWifi   bool                   `json:"custom_wifi"`
		Telemetry    map[string]interface{} `json:"telemetry,omitempty"`
	}
	nowSec := time.Now().Unix()
	peerCacheMu.RLock()
	seenIDs := make(map[string]bool, len(peers)+len(discoveredPeers))
	devices := make([]cacheDevice, 0, len(peers)+len(discoveredPeers))
	for _, p := range peers {
		id := strings.ToLower(p.ApID)
		if id == "" || id == selfID {
			continue
		}
		seenIDs[id] = true
		cached, hasCached := peerCache[id]
		online := hasCached && cached.Online && (nowSec-cached.LastSeen <= 45)
		m := p.Mode
		if disc, ok := discoveredPeers[id]; ok && disc.Mode != "" {
			m = disc.Mode
		}
		if m == "" {
			m = "mesh_node"
		}
		var staMACs []string
		var bh *BackhaulInfo
		if disc, ok := discoveredPeers[id]; ok {
			staMACs = disc.StaMACs
			bh = disc.Backhaul
		}
		devices = append(devices, cacheDevice{
			MeshDiscoveryMsg: MeshDiscoveryMsg{
				DeviceID: id,
				Hostname: p.Name,
				Model:    p.Model,
				IP:       p.IP,
				Mode:     m,
				Paired:   true,
				StaMACs:  staMACs,
				Backhaul: bh,
			},
			PairedToSelf: true,
			Online:       online,
			LastPairedAt: p.PairedAt,
			LastSyncAt:   p.LastSyncAt,
			LastSeen:     cached.LastSeen,
			CustomWifi:   p.CustomWifi,
			Telemetry:    cached.Telemetry,
		})
	}
	for id, disc := range discoveredPeers {
		id = strings.ToLower(id)
		if id == "" || id == selfID || seenIDs[id] {
			continue
		}
		seenIDs[id] = true
		seenTs := discoveredPeerSeen[id]
		cached, hasCached := peerCache[id]
		online := (nowSec-seenTs <= 60) || (hasCached && cached.Online && (nowSec-cached.LastSeen <= 45))
		m := normalizeOperationMode(disc.Mode)
		devices = append(devices, cacheDevice{
			MeshDiscoveryMsg: MeshDiscoveryMsg{
				DeviceID: id,
				Hostname: disc.Hostname,
				Model:    disc.Model,
				Firmware: disc.Firmware,
				IP:       disc.IP,
				Mode:     m,
				ApIPMode: disc.ApIPMode,
				Paired:   false,
				StaMACs:  disc.StaMACs,
				Backhaul: disc.Backhaul,
			},
			PairedToSelf: false,
			Online:       online,
			LastSeen:     cached.LastSeen,
			Telemetry:    cached.Telemetry,
		})
	}
	peerCacheMu.RUnlock()

	sort.Slice(devices, func(i, j int) bool {
		return devices[i].DeviceID < devices[j].DeviceID
	})
	payload := map[string]interface{}{
		"status":          "ok",
		"cached":          true,
		"auto_sync_wifi":  uciGet("maxnet_mesh.local.auto_sync_wifi") != "0",
		"roaming_enabled": uciGet("maxnet_mesh.local.roaming_enabled") != "0",
		"mobility_domain": computeMobilityDomain(selfID),
		"devices":         devices,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = writeFileIfChangedAtomic(meshPeersCachePath, raw)
}

func runTopologyTreeRebuildRAM() {
	if _, err := os.Stat(topologyAutoDetectSh); err != nil {
		return
	}
	mode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
	if mode != "router" && mode != "wisp" && mode != "ap" && mode != "mesh_node" && mode != "repeater" && mode != "bridge" {
		return
	}
	topoRebuildMu.Lock()
	defer topoRebuildMu.Unlock()
	if since := time.Since(topoLastRunAt); since < 2*time.Second {
		topoTimerMu.Lock()
		wait := 2200*time.Millisecond - since
		if wait < 300*time.Millisecond {
			wait = 300 * time.Millisecond
		}
		if topoTimer != nil {
			topoTimer.Reset(wait)
		} else {
			topoTimer = time.AfterFunc(wait, func() { runTopologyTreeRebuildRAM() })
		}
		topoTimerMu.Unlock()
		return
	}
	writeMeshPeersCacheSnapshot()
	cmd := exec.Command(topologyAutoDetectSh, "--ram-only")
	_ = cmd.Run()
	topoLastRunAt = time.Now()
}

func scheduleTopologyTreeRebuild() {
	if _, err := os.Stat(topologyAutoDetectSh); err != nil {
		return
	}
	topoTimerMu.Lock()
	defer topoTimerMu.Unlock()
	if topoTimer != nil {
		topoTimer.Reset(900 * time.Millisecond)
		return
	}
	topoTimer = time.AfterFunc(900*time.Millisecond, func() {
		runTopologyTreeRebuildRAM()
	})
}

func maybeScheduleTopologyRebuildFromLocalChange() {
	if _, err := os.Stat(topologyAutoDetectSh); err != nil {
		return
	}
	sig := computeLocalRouterTopoSignature()
	topoSigMu.Lock()
	changed := (sig != localTopoSig)
	if changed {
		localTopoSig = sig
	}
	topoSigMu.Unlock()
	if changed {
		scheduleTopologyTreeRebuild()
	}
}
