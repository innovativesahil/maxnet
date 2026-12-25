package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	meshDiscoveryPort      = 7683
	meshConfigPath         = "/etc/config/maxnet_mesh"
	meshModeScript         = "/usr/lib/maxnet/operation_mode.sh"
	meshChallengeTTL       = 25 * time.Second
	meshWorkerPoolSize     = 16
	meshChallengeMax       = 16384
	meshMaxFallbackProbes  = 24
	meshStalePeerAfterSec  = 25
	meshMaxPollBatchPerRun = 64
)

var (
	meshMu              sync.Mutex
	localIDMu           sync.Mutex
	cachedLocalID       string
	autoBondMu          sync.Mutex
	autoBondCool        = make(map[string]time.Time)
	peerCacheMu         sync.RWMutex
	peerCache           = make(map[string]CachedPeerState)
	discoveredPeers     = make(map[string]MeshDiscoveryMsg)
	discoveredPeerSeen  = make(map[string]int64)
	verifiedPeerCallers = make(map[string]time.Time)
	peerStoreMu         sync.RWMutex
	peerStoreLoaded     bool
	peerStoreMap        = make(map[string]MeshPeer)
	peerDirtyMap        = make(map[string]MeshPeer)
	peerFlushMu         sync.Mutex
	peerFlushActive     bool
	bgRefreshMu         sync.Mutex
	lastBgRefreshAt     time.Time
	bgRefreshBusy       bool
	challengeStore      = newMeshChallengeCache()
	ssidRe              = regexp.MustCompile(`^.{1,32}$`)
	hostRe              = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,61}[A-Za-z0-9])?$`)
	chanRe              = regexp.MustCompile(`^(auto|[0-9]{1,3})$`)
	macRe               = regexp.MustCompile(`^([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}$`)
	probeHelloFn        = probeHelloHTTP
	meshTransport       = &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 1500 * time.Millisecond, KeepAlive: 15 * time.Second}).DialContext,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     20 * time.Second,
		TLSHandshakeTimeout: 3 * time.Second,
	}
	meshProbeTransport = &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 350 * time.Millisecond, KeepAlive: -1}).DialContext,
		DisableKeepAlives:   true,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 2,
		TLSHandshakeTimeout: 400 * time.Millisecond,
	}
	meshHTTPClient      = &http.Client{Timeout: 5 * time.Second, Transport: meshTransport}
	meshProbeClient     = &http.Client{Timeout: 750 * time.Millisecond, Transport: meshProbeTransport}
	meshChClient        = &http.Client{Timeout: 3 * time.Second, Transport: meshTransport}
	lastFallbackProbeAt    time.Time
	fallbackProbeMu        sync.Mutex
	meshAutoJoinWindowMu   sync.Mutex
	meshAutoJoinWindowUntil time.Time
)

func openMeshAutoJoinWindow(d time.Duration) {
	meshAutoJoinWindowMu.Lock()
	meshAutoJoinWindowUntil = time.Now().Add(d)
	meshAutoJoinWindowMu.Unlock()
}

func isMeshAutoJoinWindowOpen() bool {
	meshAutoJoinWindowMu.Lock()
	until := meshAutoJoinWindowUntil
	meshAutoJoinWindowMu.Unlock()
	return !until.IsZero() && time.Now().Before(until)
}

type MeshEnvelope struct {
	Version      int    `json:"version"`
	ControllerID string `json:"controller_id"`
	ApID         string `json:"ap_id"`
	Ts           int64  `json:"ts"`
	Nonce        string `json:"nonce"`
	Ciphertext   string `json:"ciphertext"`
}

type BackhaulInfo struct {
	Type      string `json:"type"`
	Interface string `json:"interface,omitempty"`
	LinkMbps  int    `json:"link_mbps,omitempty"`
	Duplex    string `json:"duplex,omitempty"`
	SSID      string `json:"ssid,omitempty"`
	SignalDbm int    `json:"signal_dbm,omitempty"`
}

type CachedPeerState struct {
	Online    bool
	LastSeen  int64
	Telemetry map[string]interface{}
}

type MeshDiscoveryMsg struct {
	Type         string        `json:"type"`
	Nonce        string        `json:"nonce,omitempty"`
	DeviceID     string        `json:"device_id"`
	Hostname     string        `json:"hostname"`
	Model        string        `json:"model"`
	Firmware     string        `json:"firmware"`
	Mode         string        `json:"mode"`
	ApIPMode     string        `json:"ap_ip_mode,omitempty"`
	IP           string        `json:"ip"`
	HttpPort     int           `json:"http_port"`
	WsdPort      int           `json:"wsd_port"`
	Paired       bool          `json:"paired"`
	ControllerID string        `json:"controller_id,omitempty"`
	KeyFP        string        `json:"key_fp,omitempty"`
	StaMACs      []string      `json:"sta_macs,omitempty"`
	Backhaul     *BackhaulInfo `json:"backhaul,omitempty"`
}

type MeshPeer struct {
	ApID       string `json:"ap_id"`
	Section    string `json:"section"`
	Name       string `json:"name"`
	Model      string `json:"model,omitempty"`
	Mode       string `json:"mode,omitempty"`
	IP         string `json:"ip"`
	SharedKey  string `json:"-"`
	KeyFP      string `json:"key_fp,omitempty"`
	PairedAt   int64  `json:"paired_at"`
	CustomWifi bool   `json:"custom_wifi"`
	LastSyncAt int64  `json:"last_sync_at,omitempty"`
}

type MeshChallengeEntry struct {
	Expires time.Time
}

type MeshChallengeCache struct {
	mu       sync.Mutex
	entries  map[string]MeshChallengeEntry
	issueOps uint64
}

func newMeshChallengeCache() *MeshChallengeCache {
	return &MeshChallengeCache{entries: make(map[string]MeshChallengeEntry, 64)}
}

func (c *MeshChallengeCache) Issue() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	nonce := hex.EncodeToString(buf)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.issueOps++
	if c.issueOps%64 == 0 || len(c.entries) >= 512 {
		for k, v := range c.entries {
			if now.After(v.Expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= meshChallengeMax {
			removed := 0
			for k := range c.entries {
				delete(c.entries, k)
				removed++
				if removed >= meshChallengeMax/4 {
					break
				}
			}
		}
	}
	c.entries[nonce] = MeshChallengeEntry{Expires: now.Add(meshChallengeTTL)}
	return nonce, nil
}

func (c *MeshChallengeCache) Consume(nonce string) bool {
	if len(nonce) < 16 {
		return false
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[nonce]
	delete(c.entries, nonce)
	if !ok {
		return false
	}
	return now.Before(entry.Expires)
}

func normalizeHexKey(raw string) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	cleaned = strings.NewReplacer("-", "", " ", "", ":", "", "\n", "", "\r", "").Replace(cleaned)
	if len(cleaned) != 64 {
		return "", fmt.Errorf("pairing key must be 64 hex characters (256-bit)")
	}
	if _, err := hex.DecodeString(cleaned); err != nil {
		return "", fmt.Errorf("invalid hex pairing key")
	}
	return cleaned, nil
}

func keyFingerprint(rawHex string) string {
	norm, err := normalizeHexKey(rawHex)
	if err != nil {
		return ""
	}
	b, _ := hex.DecodeString(norm)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}

func deriveMeshAESKey(rawHex string) ([32]byte, error) {
	var zero [32]byte
	norm, err := normalizeHexKey(rawHex)
	if err != nil {
		return zero, err
	}
	rawBytes, _ := hex.DecodeString(norm)
	h := sha256.New()
	h.Write(rawBytes)
	h.Write([]byte("maxnet-mesh-aes256gcm-v1"))
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}

func meshAAD(controllerID, apID string, ts int64, nonce string) []byte {
	return []byte(fmt.Sprintf("v1|%s|%s|%d|%s", strings.ToLower(controllerID), strings.ToLower(apID), ts, nonce))
}

func encryptMeshPayload(rawHexKey, controllerID, apID, nonce string, ts int64, plaintext interface{}) (*MeshEnvelope, error) {
	aesKey, err := deriveMeshAESKey(rawHexKey)
	if err != nil {
		return nil, err
	}
	plainBytes, err := json.Marshal(plaintext)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	aad := meshAAD(controllerID, apID, ts, nonce)
	sealed := gcm.Seal(iv, iv, plainBytes, aad)
	return &MeshEnvelope{
		Version:      1,
		ControllerID: strings.ToLower(controllerID),
		ApID:         strings.ToLower(apID),
		Ts:           ts,
		Nonce:        nonce,
		Ciphertext:   base64.StdEncoding.EncodeToString(sealed),
	}, nil
}

func decryptMeshPayload(rawHexKey string, env *MeshEnvelope) ([]byte, error) {
	if env == nil || env.Version != 1 {
		return nil, errors.New("unsupported envelope version")
	}
	aesKey, err := deriveMeshAESKey(rawHexKey)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(env.Ciphertext)
	if err != nil {
		return nil, errors.New("invalid ciphertext encoding")
	}
	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(raw) <= ns {
		return nil, errors.New("ciphertext too short")
	}
	iv, ct := raw[:ns], raw[ns:]
	aad := meshAAD(env.ControllerID, env.ApID, env.Ts, env.Nonce)
	return gcm.Open(nil, iv, ct, aad)
}

func generateRandomHexKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func generateX25519Keypair() (*ecdh.PrivateKey, string, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	return priv, hex.EncodeToString(priv.PublicKey().Bytes()), nil
}

func deriveECDHSharedHex(priv *ecdh.PrivateKey, peerPubHex, ctrlID, apID, nonce string) (string, error) {
	pubBytes, err := hex.DecodeString(strings.TrimSpace(peerPubHex))
	if err != nil {
		return "", errors.New("invalid peer X25519 public key encoding")
	}
	peerPub, err := ecdh.X25519().NewPublicKey(pubBytes)
	if err != nil {
		return "", errors.New("invalid X25519 public key")
	}
	secret, err := priv.ECDH(peerPub)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write(secret)
	h.Write([]byte("|"))
	h.Write([]byte(strings.ToLower(strings.TrimSpace(ctrlID))))
	h.Write([]byte("|"))
	h.Write([]byte(strings.ToLower(strings.TrimSpace(apID))))
	h.Write([]byte("|"))
	h.Write([]byte(strings.TrimSpace(nonce)))
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ensureMeshConfigExists() {
	if _, err := os.Stat(meshConfigPath); err == nil {
		_ = os.Chmod(meshConfigPath, 0600)
		return
	}
	content := "\nconfig settings 'local'\n\toption mode 'router'\n\toption ap_ip_mode 'dhcp'\n\toption auto_sync_wifi '1'\n"
	_ = os.WriteFile(meshConfigPath, []byte(content), 0600)
}

func uciGet(key string) string {
	out, err := exec.Command("uci", "-q", "get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func uciSet(cfg string, pairs [][2]string) error {
	if len(pairs) == 0 {
		return nil
	}
	canBatch := true
	var batchBuf strings.Builder
	for _, p := range pairs {
		if strings.ContainsAny(p[0]+p[1], "\r\n") {
			canBatch = false
			break
		}
		batchBuf.WriteString("set ")
		batchBuf.WriteString(p[0])
		batchBuf.WriteString("='")
		batchBuf.WriteString(strings.ReplaceAll(p[1], "'", "'\\''"))
		batchBuf.WriteString("'\n")
	}
	if canBatch {
		batchBuf.WriteString("commit ")
		batchBuf.WriteString(cfg)
		batchBuf.WriteByte('\n')
		cmd := exec.Command("uci", "-q", "batch")
		cmd.Stdin = strings.NewReader(batchBuf.String())
		if err := cmd.Run(); err == nil {
			if cfg == "maxnet_mesh" {
				_ = os.Chmod(meshConfigPath, 0600)
			}
			return nil
		}
	}
	for _, p := range pairs {
		if err := exec.Command("uci", "-q", "set", p[0]+"="+p[1]).Run(); err != nil {
			return err
		}
	}
	if err := exec.Command("uci", "-q", "commit", cfg).Run(); err != nil {
		return err
	}
	if cfg == "maxnet_mesh" {
		_ = os.Chmod(meshConfigPath, 0600)
	}
	return nil
}

func readHardwareDeviceIDCandidate() string {
	if data, err := os.ReadFile("/etc/board.json"); err == nil {
		var parsed struct {
			Network struct {
				Lan struct {
					Macaddr string `json:"macaddr"`
				} `json:"lan"`
			} `json:"network"`
			System struct {
				LabelMac string `json:"label_macaddr"`
			} `json:"system"`
		}
		if json.Unmarshal(data, &parsed) == nil {
			if m := strings.ToLower(strings.TrimSpace(parsed.Network.Lan.Macaddr)); m != "" && m != "00:00:00:00:00:00" {
				return m
			}
			if m := strings.ToLower(strings.TrimSpace(parsed.System.LabelMac)); m != "" && m != "00:00:00:00:00:00" {
				return m
			}
		}
	}
	for _, p := range []string{
		"/sys/class/ieee80211/phy0/macaddress",
		"/sys/class/ieee80211/phy1/macaddress",
		"/sys/class/net/lan1/address",
		"/sys/class/net/eth0/address",
		"/sys/class/net/br-lan/address",
	} {
		if d, err := os.ReadFile(p); err == nil {
			if m := strings.ToLower(strings.TrimSpace(string(d))); m != "" && m != "00:00:00:00:00:00" {
				return m
			}
		}
	}
	return "00:00:00:00:00:00"
}

func getLocalDeviceID() string {
	localIDMu.Lock()
	defer localIDMu.Unlock()
	if cachedLocalID != "" {
		return cachedLocalID
	}
	if saved := strings.ToLower(uciGet("maxnet_mesh.local.device_id")); saved != "" && saved != "00:00:00:00:00:00" {
		cachedLocalID = saved
		return cachedLocalID
	}
	id := readHardwareDeviceIDCandidate()
	if id != "00:00:00:00:00:00" {
		cachedLocalID = id
		meshMu.Lock()
		ensureMeshConfigExists()
		_ = uciSet("maxnet_mesh", [][2]string{
			{"maxnet_mesh.local", "settings"},
			{"maxnet_mesh.local.device_id", id},
		})
		meshMu.Unlock()
	}
	return id
}

func getLocalHostname() string {
	if h := uciGet("system.@system[0].hostname"); h != "" {
		return h
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "OpenWrt"
}

func getLocalModel() string {
	if d, err := os.ReadFile("/tmp/sysinfo/model"); err == nil {
		if m := strings.TrimSpace(string(d)); m != "" {
			return m
		}
	}
	if d, err := os.ReadFile("/tmp/sysinfo/board_name"); err == nil {
		if m := strings.TrimSpace(string(d)); m != "" {
			return m
		}
	}
	return "OpenWrt Router"
}

func getLocalFirmware() string {
	fw := firmwareVer
	if data, err := os.ReadFile("/etc/maxnet_version"); err == nil {
		for _, l := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(l, "VERSION=") {
				v := strings.TrimPrefix(l, "VERSION=")
				if v != "" {
					fw = "v" + strings.TrimPrefix(v, "v")
				}
			}
		}
	}
	return fw
}

func getLocalLanIP() string {
	if uciGet("maxnet_mesh.local.mode") == "repeater" && uciGet("network.repeater_bridge.proto") == "relay" {
		if b, err := os.ReadFile("/tmp/maxnet_repeater_active_ip"); err == nil {
			if repIP := strings.TrimSpace(string(b)); net.ParseIP(repIP) != nil {
				return repIP
			}
		}
		for _, ifName := range []string{"phy1-sta0", "phy0-sta0"} {
			if iface, err := net.InterfaceByName(ifName); err == nil {
				if addrs, err := iface.Addrs(); err == nil {
					for _, addr := range addrs {
						if ipNet, ok := addr.(*net.IPNet); ok {
							if v4 := ipNet.IP.To4(); v4 != nil && !v4.IsLoopback() {
								return v4.String()
							}
						}
					}
				}
			}
		}
	}
	for _, ifName := range []string{"br-lan", "eth0"} {
		iface, err := net.InterfaceByName(ifName)
		if err != nil {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok {
				if v4 := ipNet.IP.To4(); v4 != nil && !v4.IsLoopback() {
					ipStr := v4.String()
					if ipStr != "10.0.0.254" && ipStr != "192.168.100.254" {
						return ipStr
					}
				}
			}
		}
	}
	if ip := uciGet("network.lan.ipaddr"); ip != "" {
		fields := strings.Fields(ip)
		if len(fields) > 0 {
			return strings.Split(fields[0], "/")[0]
		}
	}
	return "192.168.100.1"
}

func normalizeOperationMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mesh_node", "mesh":
		return "mesh_node"
	case "ap", "access_point":
		return "ap"
	case "repeater":
		return "repeater"
	case "bridge":
		return "bridge"
	case "wisp":
		return "wisp"
	case "router", "":
		return "router"
	default:
		return "router"
	}
}

func isMeshSatelliteNode(mode, ctrlID string) bool {
	if mode == "mesh_node" {
		return true
	}
	return mode == "ap" && strings.TrimSpace(ctrlID) != ""
}

func computeMobilityDomain(controllerID string) string {
	norm := strings.ToLower(strings.TrimSpace(controllerID))
	if norm == "" {
		return "4d4e"
	}
	sum := sha256.Sum256([]byte("maxnet-ft-domain-v1|" + norm))
	return hex.EncodeToString(sum[:2])
}

func readLocalBackhaulStatus() BackhaulInfo {
	// Prefer wireless STA link metrics if an active repeater/mesh STA uplink is associated
	if out, err := exec.Command("iw", "dev").Output(); err == nil {
		var curIf, curType string
		for _, rawLine := range strings.Split(string(out), "\n") {
			line := strings.TrimSpace(rawLine)
			if strings.HasPrefix(line, "Interface ") {
				curIf = strings.TrimSpace(strings.TrimPrefix(line, "Interface "))
				curType = ""
			} else if strings.HasPrefix(line, "type ") {
				curType = strings.TrimSpace(strings.TrimPrefix(line, "type "))
				if curIf != "" && strings.EqualFold(curType, "managed") {
					if linkOut, lerr := exec.Command("iw", "dev", curIf, "link").Output(); lerr == nil {
						txt := string(linkOut)
						if strings.Contains(txt, "Connected to ") {
							info := BackhaulInfo{Type: "wifi", Interface: curIf}
							for _, l := range strings.Split(txt, "\n") {
								lt := strings.TrimSpace(l)
								if strings.HasPrefix(lt, "SSID:") {
									info.SSID = strings.TrimSpace(strings.TrimPrefix(lt, "SSID:"))
								} else if strings.HasPrefix(lt, "signal:") {
									f := strings.Fields(strings.TrimPrefix(lt, "signal:"))
									if len(f) > 0 {
										info.SignalDbm, _ = strconv.Atoi(f[0])
									}
								} else if strings.HasPrefix(lt, "tx bitrate:") {
									f := strings.Fields(strings.TrimPrefix(lt, "tx bitrate:"))
									if len(f) > 0 {
										if mbps, perr := strconv.ParseFloat(f[0], 64); perr == nil {
											info.LinkMbps = int(mbps + 0.5)
										}
									}
								}
							}
							if uciGet("maxnet_mesh.local.mode") == "repeater" || uciGet("maxnet_mesh.local.mode") == "wisp" {
								return info
							}
							// Check if wired ports lack carrier; if so, wireless backhaul is active
							wiredUp := false
							for _, nif := range []string{"wan", "lan1", "lan2", "lan3", "lan4"} {
								if c, err := os.ReadFile("/sys/class/net/" + nif + "/carrier"); err == nil && strings.TrimSpace(string(c)) == "1" {
									wiredUp = true
									break
								}
							}
							if !wiredUp {
								return info
							}
						}
					}
				}
			}
		}
	}

	// Universal Ethernet backhaul probe across DSA/switch port names (wan first, then lan1..lan8, eth0..eth2)
	candidates := []string{"wan", "lan1", "lan2", "lan3", "lan4", "lan5", "lan6", "lan7", "lan8", "eth0", "eth1"}
	for _, ifName := range candidates {
		carrierBytes, err := os.ReadFile("/sys/class/net/" + ifName + "/carrier")
		if err != nil || strings.TrimSpace(string(carrierBytes)) != "1" {
			continue
		}
		speed := 1000
		if sb, serr := os.ReadFile("/sys/class/net/" + ifName + "/speed"); serr == nil {
			if v, verr := strconv.Atoi(strings.TrimSpace(string(sb))); verr == nil && v > 0 {
				speed = v
			}
		}
		duplex := "full"
		if db, derr := os.ReadFile("/sys/class/net/" + ifName + "/duplex"); derr == nil {
			if dv := strings.TrimSpace(string(db)); dv != "" {
				duplex = dv
			}
		}
		return BackhaulInfo{
			Type:      "ethernet",
			Interface: ifName,
			LinkMbps:  speed,
			Duplex:    duplex,
		}
	}
	return BackhaulInfo{Type: "none"}
}

func updatePeerCache(apID string, online bool, telemetry map[string]interface{}) {
	id := strings.ToLower(strings.TrimSpace(apID))
	if id == "" {
		return
	}
	peerCacheMu.Lock()
	prev := peerCache[id]
	if telemetry == nil {
		telemetry = prev.Telemetry
	}
	peerCache[id] = CachedPeerState{
		Online:    online,
		LastSeen:  time.Now().Unix(),
		Telemetry: telemetry,
	}
	peerCacheMu.Unlock()
	scheduleMeshHostsSync()
	if checkAndRecordPeerTopoChange(id, online, telemetry) {
		scheduleTopologyTreeRebuild()
	}
}

func readDefaultGatewayIP() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for idx, line := range strings.Split(string(data), "\n") {
		if idx == 0 {
			continue
		}
		f := strings.Fields(line)
		if len(f) >= 3 && f[1] == "00000000" && len(f[2]) == 8 {
			b, err := hex.DecodeString(f[2])
			if err == nil && len(b) == 4 {
				// /proc/net/route stores little-endian IPv4 on LE arm64/x86
				ip := net.IPv4(b[3], b[2], b[1], b[0])
				if !ip.IsUnspecified() && !ip.IsLoopback() {
					return ip.String()
				}
			}
		}
	}
	return ""
}

func readLocalWifiStaMACs() []string {
	out, err := exec.Command("iw", "dev").Output()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var macs []string
	var curIf string
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Interface ") {
			curIf = strings.TrimSpace(strings.TrimPrefix(line, "Interface "))
		} else if strings.HasPrefix(line, "type ") && curIf != "" {
			ifType := strings.TrimSpace(strings.TrimPrefix(line, "type "))
			if strings.EqualFold(ifType, "managed") {
				if b, rerr := os.ReadFile("/sys/class/net/" + curIf + "/address"); rerr == nil {
					mac := strings.ToLower(strings.TrimSpace(string(b)))
					if macRe.MatchString(mac) && !seen[mac] {
						seen[mac] = true
						macs = append(macs, mac)
					}
				}
			}
		}
	}
	sort.Strings(macs)
	return macs
}

func getLocalMeshHello() MeshDiscoveryMsg {
	devID := getLocalDeviceID()
	meshMu.Lock()
	ensureMeshConfigExists()
	rawMode := uciGet("maxnet_mesh.local.mode")
	mode := normalizeOperationMode(rawMode)
	apIPMode := uciGet("network.lan.proto")
	if apIPMode != "dhcp" && apIPMode != "static" {
		apIPMode = uciGet("maxnet_mesh.local.ap_ip_mode")
		if apIPMode != "static" {
			apIPMode = "dhcp"
		}
	}
	ctrlID := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
	secret := uciGet("maxnet_mesh.local.pairing_secret")
	meshMu.Unlock()
	fp := ""
	if secret != "" {
		fp = keyFingerprint(secret)
	}
	bh := readLocalBackhaulStatus()
	return MeshDiscoveryMsg{
		Type:         "OpenWrt_ANNOUNCE_V1",
		DeviceID:     devID,
		Hostname:     getLocalHostname(),
		Model:        getLocalModel(),
		Firmware:     getLocalFirmware(),
		Mode:         mode,
		ApIPMode:     apIPMode,
		IP:           getLocalLanIP(),
		HttpPort:     80,
		WsdPort:      7682,
		Paired:       ctrlID != "" && secret != "" && isMeshSatelliteNode(mode, ctrlID),
		ControllerID: ctrlID,
		KeyFP:        fp,
		StaMACs:      readLocalWifiStaMACs(),
		Backhaul:     &bh,
	}
}

func peerSectionID(apID string) string {
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'f') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, strings.ToLower(apID))
	if cleaned == "" {
		return ""
	}
	return "peer_" + cleaned
}

func ensurePeerStoreLoadedLocked() {
	if peerStoreLoaded {
		return
	}
	peerStoreLoaded = true
	meshMu.Lock()
	ensureMeshConfigExists()
	out, err := exec.Command("uci", "-q", "show", "maxnet_mesh").Output()
	meshMu.Unlock()
	if err != nil {
		return
	}
	peerMap := make(map[string]*MeshPeer)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		lhs, rhs := line[:eq], strings.Trim(line[eq+1:], "'\"")
		parts := strings.Split(lhs, ".")
		if len(parts) < 2 {
			continue
		}
		sec := parts[1]
		if len(parts) == 2 && rhs == "peer" {
			if _, ok := peerMap[sec]; !ok {
				peerMap[sec] = &MeshPeer{Section: sec}
			}
			continue
		}
		if len(parts) == 3 {
			p, ok := peerMap[sec]
			if !ok {
				continue
			}
			switch parts[2] {
			case "ap_id":
				p.ApID = strings.ToLower(rhs)
			case "name":
				p.Name = rhs
			case "model":
				p.Model = rhs
			case "mode":
				p.Mode = normalizeOperationMode(rhs)
			case "ip":
				p.IP = rhs
			case "shared_key":
				p.SharedKey = rhs
			case "key_fp":
				p.KeyFP = rhs
			case "paired_at":
				p.PairedAt, _ = strconv.ParseInt(rhs, 10, 64)
			case "custom_wifi":
				p.CustomWifi = rhs == "1" || rhs == "true"
			case "last_sync_at":
				p.LastSyncAt, _ = strconv.ParseInt(rhs, 10, 64)
			}
		}
	}
	for _, p := range peerMap {
		if p.ApID != "" && p.SharedKey != "" {
			if p.KeyFP == "" {
				p.KeyFP = keyFingerprint(p.SharedKey)
			}
			if p.Mode == "" {
				p.Mode = "mesh_node"
			}
			peerStoreMap[strings.ToLower(p.ApID)] = *p
		}
	}
}

func loadMeshPeers() []MeshPeer {
	peerStoreMu.RLock()
	loaded := peerStoreLoaded
	if loaded {
		list := make([]MeshPeer, 0, len(peerStoreMap))
		for _, p := range peerStoreMap {
			list = append(list, p)
		}
		peerStoreMu.RUnlock()
		return list
	}
	peerStoreMu.RUnlock()

	peerStoreMu.Lock()
	ensurePeerStoreLoadedLocked()
	list := make([]MeshPeer, 0, len(peerStoreMap))
	for _, p := range peerStoreMap {
		list = append(list, p)
	}
	peerStoreMu.Unlock()
	return list
}

func findMeshPeer(apID string) (MeshPeer, bool) {
	id := strings.ToLower(strings.TrimSpace(apID))
	if id == "" {
		return MeshPeer{}, false
	}
	peerStoreMu.RLock()
	if peerStoreLoaded {
		p, ok := peerStoreMap[id]
		peerStoreMu.RUnlock()
		return p, ok
	}
	peerStoreMu.RUnlock()

	peerStoreMu.Lock()
	ensurePeerStoreLoadedLocked()
	p, ok := peerStoreMap[id]
	peerStoreMu.Unlock()
	return p, ok
}

func appendPeerUCIPairs(pairs [][2]string, p MeshPeer) [][2]string {
	sec := peerSectionID(p.ApID)
	customStr := "0"
	if p.CustomWifi {
		customStr = "1"
	}
	modeVal := p.Mode
	if modeVal == "" {
		modeVal = "mesh_node"
	}
	return append(pairs,
		[2]string{"maxnet_mesh." + sec, "peer"},
		[2]string{"maxnet_mesh." + sec + ".ap_id", strings.ToLower(p.ApID)},
		[2]string{"maxnet_mesh." + sec + ".name", p.Name},
		[2]string{"maxnet_mesh." + sec + ".model", p.Model},
		[2]string{"maxnet_mesh." + sec + ".mode", modeVal},
		[2]string{"maxnet_mesh." + sec + ".ip", p.IP},
		[2]string{"maxnet_mesh." + sec + ".shared_key", p.SharedKey},
		[2]string{"maxnet_mesh." + sec + ".key_fp", p.KeyFP},
		[2]string{"maxnet_mesh." + sec + ".paired_at", strconv.FormatInt(p.PairedAt, 10)},
		[2]string{"maxnet_mesh." + sec + ".custom_wifi", customStr},
		[2]string{"maxnet_mesh." + sec + ".last_sync_at", strconv.FormatInt(p.LastSyncAt, 10)},
	)
}

func flushDirtyPeersToUCI() {
	peerStoreMu.Lock()
	if len(peerDirtyMap) == 0 {
		peerStoreMu.Unlock()
		return
	}
	batch := make([]MeshPeer, 0, len(peerDirtyMap))
	for id, p := range peerDirtyMap {
		batch = append(batch, p)
		delete(peerDirtyMap, id)
	}
	peerStoreMu.Unlock()

	pairs := make([][2]string, 0, len(batch)*11)
	for _, p := range batch {
		pairs = appendPeerUCIPairs(pairs, p)
	}
	meshMu.Lock()
	ensureMeshConfigExists()
	_ = uciSet("maxnet_mesh", pairs)
	meshMu.Unlock()
}

func scheduleDirtyPeerFlush() {
	peerFlushMu.Lock()
	if peerFlushActive {
		peerFlushMu.Unlock()
		return
	}
	peerFlushActive = true
	peerFlushMu.Unlock()
	go func() {
		time.Sleep(3 * time.Second)
		flushDirtyPeersToUCI()
		peerFlushMu.Lock()
		peerFlushActive = false
		peerFlushMu.Unlock()
		peerStoreMu.RLock()
		more := len(peerDirtyMap) > 0
		peerStoreMu.RUnlock()
		if more {
			scheduleDirtyPeerFlush()
		}
	}()
}

func saveMeshPeerMode(p MeshPeer, deferred bool) error {
	sec := peerSectionID(p.ApID)
	if sec == "" {
		return errors.New("invalid ap_id")
	}
	p.ApID = strings.ToLower(strings.TrimSpace(p.ApID))
	p.Section = sec
	if p.Mode == "" {
		p.Mode = "mesh_node"
	}
	if p.KeyFP == "" && p.SharedKey != "" {
		p.KeyFP = keyFingerprint(p.SharedKey)
	}

	peerStoreMu.Lock()
	ensurePeerStoreLoadedLocked()
	prev, existed := peerStoreMap[p.ApID]
	unchanged := existed &&
		prev.Name == p.Name &&
		prev.Model == p.Model &&
		prev.Mode == p.Mode &&
		prev.IP == p.IP &&
		prev.SharedKey == p.SharedKey &&
		prev.KeyFP == p.KeyFP &&
		prev.PairedAt == p.PairedAt &&
		prev.CustomWifi == p.CustomWifi &&
		prev.LastSyncAt == p.LastSyncAt
	peerStoreMap[p.ApID] = p
	if unchanged {
		peerStoreMu.Unlock()
		return nil
	}
	if deferred {
		peerDirtyMap[p.ApID] = p
		peerStoreMu.Unlock()
		scheduleDirtyPeerFlush()
		return nil
	}
	delete(peerDirtyMap, p.ApID)
	peerStoreMu.Unlock()

	meshMu.Lock()
	defer meshMu.Unlock()
	ensureMeshConfigExists()
	return uciSet("maxnet_mesh", appendPeerUCIPairs(nil, p))
}

func saveMeshPeer(p MeshPeer) error {
	return saveMeshPeerMode(p, false)
}

func deleteMeshPeer(apID string) error {
	sec := peerSectionID(apID)
	if sec == "" {
		return errors.New("invalid ap_id")
	}
	id := strings.ToLower(strings.TrimSpace(apID))
	peerCacheMu.Lock()
	delete(peerCache, id)
	peerCacheMu.Unlock()
	peerStoreMu.Lock()
	ensurePeerStoreLoadedLocked()
	delete(peerStoreMap, id)
	delete(peerDirtyMap, id)
	peerStoreMu.Unlock()
	meshMu.Lock()
	defer meshMu.Unlock()
	ensureMeshConfigExists()
	_ = exec.Command("uci", "-q", "delete", "maxnet_mesh."+sec).Run()
	_ = exec.Command("uci", "-q", "commit", "maxnet_mesh").Run()
	_ = os.Chmod(meshConfigPath, 0600)
	scheduleMeshHostsSync()
	return nil
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func extractRemoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	return strings.TrimSpace(host)
}

func isLANRemoteAddr(remoteAddr string) bool {
	raw := extractRemoteIP(remoteAddr)
	if i := strings.IndexByte(raw, '%'); i > 0 {
		raw = raw[:i]
	}
	ip := net.ParseIP(raw)
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) || (v4[0] == 192 && v4[1] == 168) || (v4[0] == 169 && v4[1] == 254)
	}
	return ip.IsLinkLocalUnicast() || ip.IsPrivate()
}

func meshBaseURL(ip string) string {
	clean := strings.TrimSpace(ip)
	clean = strings.TrimPrefix(clean, "[")
	clean = strings.TrimSuffix(clean, "]")
	return "http://" + net.JoinHostPort(clean, "7682")
}

func randJitterMs(maxMs int) time.Duration {
	if maxMs <= 0 {
		return 0
	}
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	v := int(b[0])<<8 | int(b[1])
	return time.Duration(v%maxMs) * time.Millisecond
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func serveMeshDiscoveryPacket(pc net.PacketConn) {
	defer pc.Close()
	buf := make([]byte, 2048)
	for {
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			continue
		}
		var req MeshDiscoveryMsg
		if json.Unmarshal(buf[:n], &req) != nil || req.Type != "OpenWrt_DISCOVER_V1" {
			continue
		}
		if strings.EqualFold(req.DeviceID, getLocalDeviceID()) {
			continue
		}
		resp := getLocalMeshHello()
		resp.Nonce = req.Nonce
		payload, _ := json.Marshal(resp)
		_, _ = pc.WriteTo(payload, addr)
	}
}

func startMeshDiscoveryServer() {
	if pc6, err := net.ListenPacket("udp6", fmt.Sprintf(":%d", meshDiscoveryPort)); err == nil {
		go serveMeshDiscoveryPacket(pc6)
	}
	pc4, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", meshDiscoveryPort))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[OpenWrt-MESH] UDP discovery listener error: %v\n", err)
		return
	}
	serveMeshDiscoveryPacket(pc4)
}

func readLanBroadcastAddrs(selfIP string) []string {
	seen := map[string]bool{"255.255.255.255": true}
	out := []string{"255.255.255.255"}
	addBcast := func(ip net.IP, mask net.IPMask) {
		v4 := ip.To4()
		if v4 == nil || len(mask) != 4 {
			return
		}
		bcast := make(net.IP, 4)
		for i := 0; i < 4; i++ {
			bcast[i] = v4[i] | ^mask[i]
		}
		s := bcast.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if iface, err := net.InterfaceByName("br-lan"); err == nil {
		if addrs, aerr := iface.Addrs(); aerr == nil {
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					addBcast(ipNet.IP, ipNet.Mask)
				}
			}
		}
	}
	if len(out) == 1 {
		if ip := net.ParseIP(selfIP).To4(); ip != nil {
			s := fmt.Sprintf("%d.%d.%d.255", ip[0], ip[1], ip[2])
			if !seen[s] {
				out = append(out, s)
			}
		}
	}
	return out
}

func readNeighborCandidateIPs(selfIP string, skipIPs map[string]bool) []string {
	seen := map[string]bool{selfIP: true, "127.0.0.1": true, "::1": true, "0.0.0.0": true}
	for k := range skipIPs {
		seen[k] = true
	}
	var ips []string
	addIP := func(ip string) {
		ip = strings.TrimSpace(ip)
		if ip == "" || seen[ip] {
			return
		}
		if net.ParseIP(ip) == nil {
			return
		}
		seen[ip] = true
		ips = append(ips, ip)
	}
	for _, p := range loadMeshPeers() {
		addIP(p.IP)
	}
	addIP(readDefaultGatewayIP())
	if d, err := os.ReadFile("/proc/net/arp"); err == nil {
		for idx, line := range strings.Split(string(d), "\n") {
			if idx == 0 {
				continue
			}
			f := strings.Fields(line)
			if len(f) >= 6 && f[2] != "0x0" && f[5] == "br-lan" && !strings.HasPrefix(f[0], "10.200.0.") {
				addIP(f[0])
				if len(ips) >= meshMaxFallbackProbes {
					return ips
				}
			}
		}
	}
	// Do not spam arbitrary DHCP leases with port-7682 SYNs when UDP discovery handles live peers
	return ips
}

func probeHelloHTTP(ip string) (*MeshDiscoveryMsg, error) {
	resp, err := meshProbeClient.Get(meshBaseURL(ip) + "/mesh/hello")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var msg MeshDiscoveryMsg
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&msg); err != nil {
		return nil, err
	}
	if msg.DeviceID == "" {
		return nil, errors.New("empty device_id")
	}
	msg.IP = ip
	return &msg, nil
}

func discoverLANOpenWrtNodes() []MeshDiscoveryMsg {
	selfID := getLocalDeviceID()
	selfIP := getLocalLanIP()
	results := make(map[string]MeshDiscoveryMsg)
	respondedIPs := make(map[string]bool)
	var resMu sync.Mutex

	addNode := func(m MeshDiscoveryMsg) {
		m.DeviceID = strings.ToLower(m.DeviceID)
		if m.DeviceID == "" || m.DeviceID == selfID {
			return
		}
		resMu.Lock()
		defer resMu.Unlock()
		if m.IP != "" {
			respondedIPs[m.IP] = true
		}
		if existing, ok := results[m.DeviceID]; !ok || existing.IP == "" {
			results[m.DeviceID] = m
		}
	}

	// 1. Dual-stack UDP broadcast & multicast sweep on br-lan (IPv4 subnet/global broadcast + IPv6 ff02::1)
	reqNonce, _ := challengeStore.Issue()
	reqBytes, _ := json.Marshal(MeshDiscoveryMsg{
		Type:     "OpenWrt_DISCOVER_V1",
		Nonce:    reqNonce,
		DeviceID: selfID,
	})
	if pc, err := net.ListenPacket("udp4", ":0"); err == nil {
		for _, dst := range readLanBroadcastAddrs(selfIP) {
			if ua, uerr := net.ResolveUDPAddr("udp4", fmt.Sprintf("%s:%d", dst, meshDiscoveryPort)); uerr == nil {
				_, _ = pc.WriteTo(reqBytes, ua)
			}
		}
		_ = pc.SetReadDeadline(time.Now().Add(650 * time.Millisecond))
		buf := make([]byte, 2048)
		for {
			n, addr, rerr := pc.ReadFrom(buf)
			if rerr != nil {
				break
			}
			var ann MeshDiscoveryMsg
			if json.Unmarshal(buf[:n], &ann) == nil && ann.Type == "OpenWrt_ANNOUNCE_V1" && ann.Nonce == reqNonce {
				if ua, ok := addr.(*net.UDPAddr); ok && ua.IP != nil {
					ann.IP = ua.IP.String()
				}
				addNode(ann)
			}
		}
		_ = pc.Close()
	}
	if pc6, err := net.ListenPacket("udp6", ":0"); err == nil {
		if ua6, uerr := net.ResolveUDPAddr("udp6", fmt.Sprintf("[ff02::1%%br-lan]:%d", meshDiscoveryPort)); uerr == nil {
			_, _ = pc6.WriteTo(reqBytes, ua6)
			_ = pc6.SetReadDeadline(time.Now().Add(350 * time.Millisecond))
			buf := make([]byte, 2048)
			for {
				n, addr, rerr := pc6.ReadFrom(buf)
				if rerr != nil {
					break
				}
				var ann MeshDiscoveryMsg
				if json.Unmarshal(buf[:n], &ann) == nil && ann.Type == "OpenWrt_ANNOUNCE_V1" && ann.Nonce == reqNonce {
					if ua, ok := addr.(*net.UDPAddr); ok && ua.IP != nil {
						if ua.Zone != "" && ua.IP.IsLinkLocalUnicast() {
							ann.IP = ua.IP.String() + "%" + ua.Zone
						} else {
							ann.IP = ua.IP.String()
						}
					}
					addNode(ann)
				}
			}
		}
		_ = pc6.Close()
	}

	// 2. Bounded concurrent TCP/HTTP fallback ONLY for saved peers, gateway, or slow-throttled ARP neighbors
	fallbackProbeMu.Lock()
	allowNeighborScan := len(results) == 0 && time.Since(lastFallbackProbeAt) >= 45*time.Second
	if allowNeighborScan {
		lastFallbackProbeAt = time.Now()
	}
	fallbackProbeMu.Unlock()

	var ips []string
	if allowNeighborScan {
		ips = readNeighborCandidateIPs(selfIP, respondedIPs)
	} else {
		seenFB := map[string]bool{selfIP: true, "127.0.0.1": true, "::1": true, "0.0.0.0": true}
		for k := range respondedIPs {
			seenFB[k] = true
		}
		for _, p := range loadMeshPeers() {
			if p.IP != "" && !seenFB[p.IP] {
				seenFB[p.IP] = true
				ips = append(ips, p.IP)
			}
		}
		if gw := readDefaultGatewayIP(); gw != "" && !seenFB[gw] {
			ips = append(ips, gw)
		}
	}
	if len(ips) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, meshWorkerPoolSize)
		for _, ip := range ips {
			wg.Add(1)
			go func(targetIP string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if msg, err := probeHelloFn(targetIP); err == nil {
					addNode(*msg)
				}
			}(ip)
		}
		wg.Wait()
	}

	list := make([]MeshDiscoveryMsg, 0, len(results))
	for _, v := range results {
		list = append(list, v)
	}
	return list
}

func fetchAPChallenge(apIP string) (nonce string, apTime int64, apID string, err error) {
	resp, err := meshChClient.Get(meshBaseURL(apIP) + "/mesh/challenge")
	if err != nil {
		return "", 0, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", 0, "", fmt.Errorf("challenge HTTP %d", resp.StatusCode)
	}
	var out struct {
		Nonce    string `json:"nonce"`
		ApTime   int64  `json:"ap_time"`
		DeviceID string `json:"device_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out); err != nil {
		return "", 0, "", err
	}
	if out.Nonce == "" {
		return "", 0, "", errors.New("empty challenge nonce")
	}
	return out.Nonce, out.ApTime, strings.ToLower(out.DeviceID), nil
}

func callEncryptedAPEndpoint(apIP, path, rawKey, apID string, inner interface{}) ([]byte, error) {
	nonce, apTime, resolvedID, err := fetchAPChallenge(apIP)
	if err != nil {
		return nil, err
	}
	if apID == "" {
		apID = resolvedID
	}
	ctrlID := getLocalDeviceID()
	env, err := encryptMeshPayload(rawKey, ctrlID, apID, nonce, apTime, inner)
	if err != nil {
		return nil, err
	}
	reqBytes, _ := json.Marshal(env)
	resp, err := meshHTTPClient.Post(meshBaseURL(apIP)+path, "application/json", bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("AP returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var respEnv MeshEnvelope
	if err := json.Unmarshal(body, &respEnv); err != nil {
		return nil, err
	}
	return decryptMeshPayload(rawKey, &respEnv)
}

var allowLoopbackAutoBondForTest bool

func findRadioByBand(band string) string {
	out, err := exec.Command("uci", "-q", "show", "wireless").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasSuffix(line, "=wifi-device") {
				continue
			}
			sec := strings.TrimPrefix(strings.SplitN(line, "=", 2)[0], "wireless.")
			if strings.EqualFold(uciGet("wireless."+sec+".band"), band) {
				return sec
			}
		}
	}
	if band == "5g" {
		return "radio1"
	}
	return "radio0"
}

func findAPSection(radio string) string {
	if radio == "" {
		return ""
	}
	defSec := "default_" + radio
	if uciGet("wireless."+defSec) != "" {
		return defSec
	}
	out, err := exec.Command("uci", "-q", "show", "wireless").Output()
	if err == nil {
		var ifaces []string
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasSuffix(line, "=wifi-iface") {
				sec := strings.TrimPrefix(strings.SplitN(line, "=", 2)[0], "wireless.")
				ifaces = append(ifaces, sec)
			}
		}
		for _, sec := range ifaces {
			if uciGet("wireless."+sec+".device") == radio && uciGet("wireless."+sec+".mode") == "ap" {
				return sec
			}
		}
	}
	return defSec
}

func parseIwStationDumpOutput(ifname, band, ssid, dumpOut string) []map[string]interface{} {
	stations := make([]map[string]interface{}, 0)
	var cur map[string]interface{}
	flush := func() {
		if cur != nil {
			if mac, _ := cur["mac"].(string); mac != "" {
				stations = append(stations, cur)
			}
		}
	}
	for _, rawLine := range strings.Split(dumpOut, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Station ") {
			flush()
			fields := strings.Fields(line)
			mac := ""
			if len(fields) >= 2 {
				mac = strings.ToLower(fields[1])
			}
			cur = map[string]interface{}{
				"mac":           mac,
				"ifname":        ifname,
				"band":          band,
				"ssid":          ssid,
				"signal_dbm":    -70,
				"connected_sec": 0,
				"rx_bytes":      int64(0),
				"tx_bytes":      int64(0),
				"tx_bitrate":    "--",
				"rx_bitrate":    "--",
			}
			continue
		}
		if cur == nil {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:colon])
		v := strings.TrimSpace(line[colon+1:])
		switch k {
		case "signal", "signal avg":
			if k == "signal" {
				if prev, ok := cur["_has_avg"].(bool); ok && prev {
					continue
				}
			} else {
				cur["_has_avg"] = true
			}
			if f := strings.Fields(v); len(f) > 0 {
				if sig, err := strconv.Atoi(f[0]); err == nil {
					cur["signal_dbm"] = sig
				}
			}
		case "rx bytes":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				cur["rx_bytes"] = n
			}
		case "tx bytes":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				cur["tx_bytes"] = n
			}
		case "connected time":
			if f := strings.Fields(v); len(f) > 0 {
				if sec, err := strconv.Atoi(f[0]); err == nil {
					cur["connected_sec"] = sec
				}
			}
		case "tx bitrate":
			cur["tx_bitrate"] = v
		case "rx bitrate":
			cur["rx_bitrate"] = v
		}
	}
	flush()
	for _, st := range stations {
		delete(st, "_has_avg")
	}
	return stations
}

func readLocalWifiStations() []map[string]interface{} {
	allStations := make([]map[string]interface{}, 0)
	out, err := exec.Command("iw", "dev").Output()
	if err != nil {
		return allStations
	}
	type apIface struct {
		name string
		band string
		ssid string
	}
	var ifaces []apIface
	var curName, curType, curSSID, curBand string
	flushIface := func() {
		if curName != "" && strings.EqualFold(curType, "AP") {
			if curBand == "" {
				curBand = "2.4 GHz"
			}
			ifaces = append(ifaces, apIface{name: curName, band: curBand, ssid: curSSID})
		}
	}
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Interface ") {
			flushIface()
			curName = strings.TrimSpace(strings.TrimPrefix(line, "Interface "))
			curType, curSSID, curBand = "", "", ""
		} else if strings.HasPrefix(line, "type ") {
			curType = strings.TrimSpace(strings.TrimPrefix(line, "type "))
		} else if strings.HasPrefix(line, "ssid ") {
			curSSID = strings.TrimSpace(strings.TrimPrefix(line, "ssid "))
		} else if strings.HasPrefix(line, "channel ") {
			if idx := strings.Index(line, "("); idx >= 0 {
				if f := strings.Fields(line[idx+1:]); len(f) > 0 {
					if freq, err := strconv.Atoi(f[0]); err == nil && freq >= 4900 {
						curBand = "5 GHz"
					} else {
						curBand = "2.4 GHz"
					}
				}
			}
		}
	}
	flushIface()

	for _, ifc := range ifaces {
		stOut, err := exec.Command("iw", "dev", ifc.name, "station", "dump").Output()
		if err != nil {
			continue
		}
		parsed := parseIwStationDumpOutput(ifc.name, ifc.band, ifc.ssid, string(stOut))
		allStations = append(allStations, parsed...)
	}
	return allStations
}

var (
	hostapdCapsOnce sync.Once
	hostapdHasBssTm bool
)

func hostapdSupportsBssTransition() bool {
	hostapdCapsOnce.Do(func() {
		needle := []byte("\x00bss_transition\x00")
		for _, bin := range []string{"/usr/sbin/wpad", "/usr/sbin/hostapd"} {
			if raw, err := os.ReadFile(bin); err == nil {
				if bytes.Contains(raw, needle) {
					hostapdHasBssTm = true
					return
				}
			}
		}
	})
	return hostapdHasBssTm
}

func applyBandRoamingUCI(apSec, enc, mobDomain string, enable bool) bool {
	if uciGet("wireless."+apSec) == "" {
		return false
	}
	changed := false
	setIf := func(opt, val string) {
		if uciGet("wireless."+apSec+"."+opt) != val {
			_ = exec.Command("uci", "-q", "set", "wireless."+apSec+"."+opt+"="+val).Run()
			changed = true
		}
	}
	delIf := func(opt string) {
		if uciGet("wireless."+apSec+"."+opt) != "" {
			_ = exec.Command("uci", "-q", "delete", "wireless."+apSec+"."+opt).Run()
			changed = true
		}
	}
	if enable {
		ftEn := "1"
		if enc == "" || enc == "none" {
			ftEn = "0"
		}
		setIf("ieee80211r", ftEn)
		if ftEn == "1" {
			setIf("ft_over_ds", "1")
			setIf("ft_psk_generate_local", "1")
			setIf("mobility_domain", mobDomain)
		}
		setIf("ieee80211k", "1")
		setIf("rrm_neighbor_report", "1")
		setIf("rrm_beacon_report", "1")
		// Keep multicast_to_unicast disabled so OpenWrt netifd-wireless.sh does not force hostapd ap_isolate=1 across Wi-Fi/LAN clients.
		setIf("multicast_to_unicast", "0")
		if uciGet("wireless."+apSec+".isolate") == "" {
			setIf("isolate", "0")
		}
		setIf("disassoc_low_ack", "1")
		if hostapdSupportsBssTransition() {
			setIf("bss_transition", "1")
		} else {
			delIf("bss_transition")
		}
	} else {
		setIf("ieee80211r", "0")
	}
	return changed
}

func syncControllerLocalRoaming(mobDomain string, enable bool) {
	changed := false
	for _, band := range []string{"2g", "5g"} {
		radio := findRadioByBand(band)
		if uciGet("wireless."+radio) == "" {
			continue
		}
		apSec := findAPSection(radio)
		enc := uciGet("wireless." + apSec + ".encryption")
		if applyBandRoamingUCI(apSec, enc, mobDomain, enable) {
			changed = true
		}
	}
	if changed {
		_ = exec.Command("uci", "-q", "commit", "wireless").Run()
		go func() {
			time.Sleep(150 * time.Millisecond)
			_ = exec.Command("/sbin/wifi", "reload").Run()
		}()
	}
}

func readMainWifiSyncParams() map[string]interface{} {
	bandSnap := func(band string) (bool, string, string, string, bool, string, string) {
		radio := findRadioByBand(band)
		apSec := findAPSection(radio)
		rDis := uciGet("wireless." + radio + ".disabled")
		iDis := uciGet("wireless." + apSec + ".disabled")
		en := uciGet("wireless."+radio) != "" && rDis != "1" && iDis != "1"
		ssid := uciGet("wireless." + apSec + ".ssid")
		enc := uciGet("wireless." + apSec + ".encryption")
		if enc == "" {
			enc = "none"
		}
		key := uciGet("wireless." + apSec + ".key")
		hid := uciGet("wireless."+apSec+".hidden") == "1"
		ht := strings.TrimSpace(uciGet("wireless." + radio + ".htmode"))
		cc := strings.ToUpper(strings.TrimSpace(uciGet("wireless." + radio + ".country")))
		return en, ssid, enc, key, hid, ht, cc
	}
	en2, ssid2, enc2, key2, hid2, ht2, cc2 := bandSnap("2g")
	en5, ssid5, enc5, key5, hid5, ht5, cc5 := bandSnap("5g")
	roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
	mobDomain := computeMobilityDomain(getLocalDeviceID())
	params := map[string]interface{}{
		"enable_2g":       en2,
		"enc_2g":          enc2,
		"hidden_2g":       hid2,
		"enable_5g":       en5,
		"enc_5g":          enc5,
		"hidden_5g":       hid5,
		"roaming_enabled": roamEn,
		"mobility_domain": mobDomain,
	}
	r5 := findRadioByBand("5g")
	he160Raw := strings.TrimSpace(uciGet("wireless." + r5 + ".he160_enabled"))
	if he160Raw == "" {
		if strings.Contains(strings.ToUpper(ht5), "160") {
			he160Raw = "1"
		} else {
			he160Raw = "0"
		}
	}
	baseHt5 := strings.TrimSpace(uciGet("wireless." + r5 + ".base_htmode"))
	if baseHt5 == "" {
		if strings.EqualFold(ht5, "VHT160") {
			baseHt5 = "VHT80"
		} else if strings.Contains(strings.ToUpper(ht5), "160") || ht5 == "" {
			baseHt5 = "HE80"
		} else {
			baseHt5 = ht5
		}
	}
	if he160Raw != "1" && strings.Contains(strings.ToUpper(ht5), "160") {
		ht5 = baseHt5
	}
	params["he160_enabled"] = (he160Raw == "1")
	params["base_htmode_5g"] = baseHt5
	if ht2 != "" {
		params["htmode_2g"] = ht2
	}
	if cc2 != "" {
		params["country_2g"] = cc2
	}
	if ht5 != "" {
		params["htmode_5g"] = ht5
	}
	if cc5 != "" {
		params["country_5g"] = cc5
	}
	if ssid2 != "" {
		params["ssid_2g"] = ssid2
	}
	if key2 != "" && enc2 != "none" {
		params["key_2g"] = key2
	}
	if ssid5 != "" {
		params["ssid_5g"] = ssid5
	}
	if key5 != "" && enc5 != "none" {
		params["key_5g"] = key5
	}
	return params
}

type MeshChannelPlan struct {
	Ch2g string
	Ch5g string
}

func parseIwDevActiveChannel(iwOut, band string) string {
	wantLow, wantHigh := 2400, 2500
	if band == "5g" {
		wantLow, wantHigh = 5000, 5950
	}
	for _, rawLine := range strings.Split(iwOut, "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "channel ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		chNum, err := strconv.Atoi(fields[1])
		if err != nil || chNum <= 0 {
			continue
		}
		freqStr := strings.TrimPrefix(fields[2], "(")
		if freq, ferr := strconv.Atoi(freqStr); ferr == nil && freq >= wantLow && freq <= wantHigh {
			return strconv.Itoa(chNum)
		}
	}
	return ""
}

func readControllerRadioContext() (ctrl2g, ctrl5g, ht2g, ht5g, country string) {
	iwOut := ""
	iwLoaded := false
	readBand := func(band string) (string, string, string) {
		radio := findRadioByBand(band)
		if uciGet("wireless."+radio) == "" {
			return "", "", ""
		}
		ch := strings.TrimSpace(uciGet("wireless." + radio + ".channel"))
		ht := strings.TrimSpace(uciGet("wireless." + radio + ".htmode"))
		c := strings.ToUpper(strings.TrimSpace(uciGet("wireless." + radio + ".country")))
		if ch == "" || strings.EqualFold(ch, "auto") || ch == "0" {
			if !iwLoaded {
				if out, err := exec.Command("iw", "dev").Output(); err == nil {
					iwOut = string(out)
				}
				iwLoaded = true
			}
			if liveCh := parseIwDevActiveChannel(iwOut, band); liveCh != "" {
				ch = liveCh
			}
		}
		return ch, ht, c
	}
	var c2Country, c5Country string
	ctrl2g, ht2g, c2Country = readBand("2g")
	ctrl5g, ht5g, c5Country = readBand("5g")
	country = c5Country
	if country == "" {
		country = c2Country
	}
	return ctrl2g, ctrl5g, ht2g, ht5g, country
}

func channels2gOverlap(a, b int, wide bool) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	sep := 5
	if wide {
		sep = 8
	}
	return diff < sep
}

func blocksFor5gChannel(ch int, htmode string) []string {
	if ch <= 0 {
		return nil
	}
	base := ""
	switch {
	case ch >= 36 && ch <= 48:
		base = "36"
	case ch >= 52 && ch <= 64:
		base = "52"
	case ch >= 100 && ch <= 112:
		base = "100"
	case ch >= 116 && ch <= 128:
		base = "116"
	case ch >= 132 && ch <= 144:
		base = "132"
	case ch >= 149 && ch <= 161:
		base = "149"
	case ch >= 165 && ch <= 177:
		base = "165"
	default:
		return []string{strconv.Itoa(ch)}
	}
	if strings.Contains(strings.ToUpper(htmode), "160") {
		if base == "36" || base == "52" {
			return []string{"36", "52"}
		}
		if base == "100" || base == "116" {
			return []string{"100", "116"}
		}
		if base == "149" || base == "165" {
			return []string{"149", "165"}
		}
	}
	return []string{base}
}

func validateLocal5gCapsScript(cc, ch string) (checked bool, supports160 bool, ch160Ok bool) {
	if _, err := os.Stat("/usr/lib/maxnet/wifi_reg_caps.sh"); err != nil {
		return false, false, false
	}
	out, err := exec.Command("/bin/sh", "/usr/lib/maxnet/wifi_reg_caps.sh", "probe", cc, ch).Output()
	if err != nil || len(out) == 0 {
		return false, false, false
	}
	var parsed struct {
		Supports160  bool `json:"supports_160"`
		Channel160Ok bool `json:"channel_160_ok"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return false, false, false
	}
	return true, parsed.Supports160, parsed.Channel160Ok
}

func countrySupports160(country string) bool {
	cc := strings.ToUpper(strings.TrimSpace(country))
	if checked, supp, _ := validateLocal5gCapsScript(cc, "auto"); checked {
		return supp
	}
	switch cc {
	case "", "00", "IN":
		return false
	}
	return true
}

func countryCan160Channel(country, ch string) bool {
	c := strings.ToUpper(strings.TrimSpace(country))
	chClean := strings.TrimSpace(ch)
	if chClean == "" {
		chClean = "auto"
	}
	if checked, supp, chOk := validateLocal5gCapsScript(c, chClean); checked {
		return supp && (chClean == "auto" || chOk)
	}
	if !countrySupports160(country) {
		return false
	}
	switch chClean {
	case "36", "40", "44", "48", "52", "56", "60", "64":
		return true
	case "100", "104", "108", "112", "116", "120", "124", "128":
		return c != "AU"
	case "auto", "":
		return true
	}
	return false
}

func fiveGigPoolForCountry(country string) []string {
	c := strings.ToUpper(strings.TrimSpace(country))
	switch c {
	case "IN":
		return []string{"36", "149"}
	case "JP", "DE", "FR", "IT", "ES", "NL", "BE", "AT", "CH", "SE", "NO", "DK", "FI", "PL", "CZ", "PT", "GR", "IE", "GB", "UK", "HU", "RO":
		return []string{"36", "52", "100", "132"}
	default:
		return []string{"36", "149", "52", "100", "132"}
	}
}

func readPeerCachedWifiBand(tel map[string]interface{}, bandKey string) (ch string, ht string) {
	if tel == nil {
		return "", ""
	}
	wifiObj, ok := tel["wifi"].(map[string]interface{})
	if !ok {
		return "", ""
	}
	bandObj, ok := wifiObj[bandKey].(map[string]interface{})
	if !ok {
		return "", ""
	}
	if v, ok := bandObj["channel"].(string); ok {
		ch = strings.TrimSpace(v)
	}
	if v, ok := bandObj["htmode"].(string); ok {
		ht = strings.TrimSpace(v)
	}
	return ch, ht
}

func planMeshChannels(ctrl2g, ctrl5g, ctrlHt2g, ctrlHt5g, country string, peers []MeshPeer, telemetry map[string]map[string]interface{}) map[string]MeshChannelPlan {
	plans := make(map[string]MeshChannelPlan)
	sorted := make([]MeshPeer, 0, len(peers))
	for _, p := range peers {
		if !p.CustomWifi && p.ApID != "" {
			sorted = append(sorted, p)
		}
	}
	if len(sorted) == 0 {
		return plans
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].PairedAt != sorted[j].PairedAt {
			return sorted[i].PairedAt < sorted[j].PairedAt
		}
		return strings.ToLower(sorted[i].ApID) < strings.ToLower(sorted[j].ApID)
	})

	wide2g := strings.Contains(ctrlHt2g, "40")
	canon2g := []int{1, 6, 11}
	ctrl2Int, _ := strconv.Atoi(strings.TrimSpace(ctrl2g))
	// O(1) channel bucket counts instead of O(N^2) slices (scales linearly to 500+ nodes)
	used2gCount := map[int]int{}
	ctrl2Blocked := map[int]bool{}
	if ctrl2Int > 0 {
		used2gCount[ctrl2Int] = 1
		for _, cand := range canon2g {
			if channels2gOverlap(cand, ctrl2Int, wide2g) {
				ctrl2Blocked[cand] = true
			}
		}
	}
	free2gSlots := 0
	for _, cand := range canon2g {
		if !ctrl2Blocked[cand] {
			free2gSlots++
		}
	}
	if free2gSlots == 0 {
		free2gSlots = len(canon2g)
	}
	fairMax2g := (len(sorted) + free2gSlots - 1) / free2gSlots
	if fairMax2g < 1 {
		fairMax2g = 1
	}

	canon5g := fiveGigPoolForCountry(country)
	ctrl5Int, _ := strconv.Atoi(strings.TrimSpace(ctrl5g))
	ctrl5Blocks := make(map[string]bool)
	used5g := make(map[string]int, 8)
	if ctrl5Int > 0 {
		for _, blk := range blocksFor5gChannel(ctrl5Int, ctrlHt5g) {
			used5g[blk]++
			ctrl5Blocks[blk] = true
		}
	}
	canon5gSet := make(map[string]bool, len(canon5g))
	free5gSlots := 0
	for _, ch := range canon5g {
		canon5gSet[ch] = true
		if !ctrl5Blocks[ch] {
			free5gSlots++
		}
	}
	if free5gSlots == 0 {
		free5gSlots = len(canon5g)
	}
	fairMax5g := (len(sorted) + free5gSlots - 1) / free5gSlots
	if fairMax5g < 1 {
		fairMax5g = 1
	}

	overlap2gScore := func(cand int, pWide bool) int {
		score := 0
		for usedCh, cnt := range used2gCount {
			if cnt > 0 && channels2gOverlap(cand, usedCh, pWide) {
				score += cnt * 10
			}
		}
		if ctrl2Int > 0 && channels2gOverlap(cand, ctrl2Int, pWide) {
			score += 5
		}
		return score
	}

	// Pass 1: Sticky retention ONLY up to fair-share ceiling (prevents 500-node single-channel pileup)
	for _, p := range sorted {
		id := strings.ToLower(p.ApID)
		tel := telemetry[id]
		pl := MeshChannelPlan{}

		cur2, curHt2 := readPeerCachedWifiBand(tel, "radio_2g")
		if cur2Int, err := strconv.Atoi(cur2); err == nil && (cur2Int == 1 || cur2Int == 6 || cur2Int == 11) {
			pWide := (len(sorted) == 1) && (wide2g || strings.Contains(curHt2, "40"))
			if !ctrl2Blocked[cur2Int] && overlap2gScore(cur2Int, pWide) == 0 && used2gCount[cur2Int] < fairMax2g {
				pl.Ch2g = cur2
				used2gCount[cur2Int]++
			}
		}

		target160 := strings.Contains(strings.ToUpper(ctrlHt5g), "160") && countrySupports160(country)
		cur5, curHt5 := readPeerCachedWifiBand(tel, "radio_5g")
		if canon5gSet[cur5] && (!target160 || countryCan160Channel(country, cur5)) {
			if cur5Int, err := strconv.Atoi(cur5); err == nil {
				effHt := curHt5
				if target160 {
					effHt = ctrlHt5g
				}
				blks := blocksFor5gChannel(cur5Int, effHt)
				ok := true
				for _, blk := range blks {
					if ctrl5Blocks[blk] || used5g[blk] >= fairMax5g {
						ok = false
						break
					}
				}
				if ok {
					pl.Ch5g = cur5
					for _, blk := range blks {
						used5g[blk]++
					}
				}
			}
		}
		plans[id] = pl
	}

	// Pass 2: Even balanced non-overlapping assignment across all remaining nodes
	for _, p := range sorted {
		id := strings.ToLower(p.ApID)
		pl := plans[id]
		tel := telemetry[id]

		if pl.Ch2g == "" {
			_, curHt2 := readPeerCachedWifiBand(tel, "radio_2g")
			pWide := (len(sorted) == 1) && (wide2g || strings.Contains(curHt2, "40"))
			best2 := 0
			bestScore := 1 << 30
			for _, cand := range canon2g {
				score := overlap2gScore(cand, pWide)
				if score == 0 {
					best2 = cand
					break
				}
				if score < bestScore {
					bestScore = score
					best2 = cand
				}
			}
			if best2 > 0 {
				pl.Ch2g = strconv.Itoa(best2)
				used2gCount[best2]++
			}
		}

		if pl.Ch5g == "" {
			_, curHt5 := readPeerCachedWifiBand(tel, "radio_5g")
			ctrlWants160 := strings.Contains(strings.ToUpper(ctrlHt5g), "160") && countrySupports160(country)
			peerWants160 := ctrlHt5g == "" && strings.Contains(strings.ToUpper(curHt5), "160") && countrySupports160(country)
			is160 := ctrlWants160 || peerWants160
			planHt := curHt5
			if ctrlWants160 {
				planHt = ctrlHt5g
			}
			best5 := ""
			bestScore := 1 << 30
			for _, candStr := range canon5g {
				candCan160 := countryCan160Channel(country, candStr)
				candHt := planHt
				if is160 && !candCan160 {
					candHt = "HE80"
				}
				candInt, _ := strconv.Atoi(candStr)
				blks := blocksFor5gChannel(candInt, candHt)
				score := 0
				for _, blk := range blks {
					score += used5g[blk] * 10
					if ctrl5Blocks[blk] {
						score += 5
					}
				}
				if is160 && !candCan160 {
					// Strongly prefer valid 160 MHz blocks (36..64 / 100..128) while keeping 149 as clean non-overlapping fallback
					score += 3
				}
				if score == 0 {
					best5 = candStr
					break
				}
				if score < bestScore {
					bestScore = score
					best5 = candStr
				}
			}
			if best5 != "" {
				pl.Ch5g = best5
				bestHt := planHt
				if is160 && !countryCan160Channel(country, best5) {
					bestHt = "HE80"
				}
				best5Int, _ := strconv.Atoi(best5)
				for _, blk := range blocksFor5gChannel(best5Int, bestHt) {
					used5g[blk]++
				}
			}
		}

		plans[id] = pl
	}
	return plans
}

func buildActiveMeshChannelPlan(peers []MeshPeer) map[string]MeshChannelPlan {
	ctrl2g, ctrl5g, ht2g, ht5g, country := readControllerRadioContext()
	telSnap := make(map[string]map[string]interface{})
	peerCacheMu.RLock()
	for id, st := range peerCache {
		if st.Telemetry != nil {
			telSnap[strings.ToLower(id)] = st.Telemetry
		}
	}
	peerCacheMu.RUnlock()
	return planMeshChannels(ctrl2g, ctrl5g, ht2g, ht5g, country, peers, telSnap)
}

func buildMainWifiSyncParamsForPeer(baseParams map[string]interface{}, plan *MeshChannelPlan, multiNode bool) map[string]interface{} {
	out := make(map[string]interface{}, len(baseParams)+3)
	for k, v := range baseParams {
		out[k] = v
	}
	if plan != nil {
		if plan.Ch2g != "" {
			out["channel_2g"] = plan.Ch2g
		}
		if plan.Ch5g != "" {
			out["channel_5g"] = plan.Ch5g
			if heRaw, hasHe := out["he160_enabled"]; hasHe && fmt.Sprintf("%v", heRaw) == "false" {
				if baseHt, _ := out["base_htmode_5g"].(string); baseHt != "" {
					out["htmode_5g"] = baseHt
				} else if ht5, _ := out["htmode_5g"].(string); strings.Contains(strings.ToUpper(ht5), "160") {
					out["htmode_5g"] = "HE80"
				}
			}
			if ht5, _ := out["htmode_5g"].(string); strings.Contains(strings.ToUpper(ht5), "160") {
				cc5, _ := out["country_5g"].(string)
				if cc5 == "" {
					cc5 = "US"
				}
				if !countryCan160Channel(cc5, plan.Ch5g) {
					if strings.EqualFold(ht5, "VHT160") {
						out["htmode_5g"] = "VHT80"
					} else {
						out["htmode_5g"] = "HE80"
					}
				}
			}
		}
	}
	if multiNode {
		out["htmode_2g"] = "HE20"
	}
	return out
}

func syncMainWifiToPeerWithPlan(peer MeshPeer, baseParams map[string]interface{}, plan *MeshChannelPlan, multiNode bool) error {
	if peer.CustomWifi || peer.SharedKey == "" || peer.IP == "" {
		return nil
	}
	params := buildMainWifiSyncParamsForPeer(baseParams, plan, multiNode)
	dec, err := callEncryptedAPEndpoint(peer.IP, "/mesh/rpc", peer.SharedKey, peer.ApID, map[string]interface{}{
		"action": "set_wifi",
		"params": params,
	})
	if err != nil {
		return err
	}
	var out struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if json.Unmarshal(dec, &out) == nil && out.Status == "error" {
		return errors.New(out.Message)
	}
	peer.LastSyncAt = time.Now().Unix()
	_ = saveMeshPeerMode(peer, true)
	return nil
}

func syncMainWifiToPeer(peer MeshPeer) error {
	if peer.CustomWifi || peer.SharedKey == "" || peer.IP == "" {
		return nil
	}
	peers := loadMeshPeers()
	plans := buildActiveMeshChannelPlan(peers)
	var planPtr *MeshChannelPlan
	if pl, ok := plans[strings.ToLower(peer.ApID)]; ok {
		planPtr = &pl
	}
	return syncMainWifiToPeerWithPlan(peer, readMainWifiSyncParams(), planPtr, len(peers) >= 2)
}

func syncMainWifiToAllPeers() (int, error) {
	if normalizeOperationMode(uciGet("maxnet_mesh.local.mode")) != "router" {
		return 0, nil
	}
	peers := loadMeshPeers()
	if len(peers) > 0 {
		roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
		syncControllerLocalRoaming(computeMobilityDomain(getLocalDeviceID()), roamEn)
	}
	baseParams := readMainWifiSyncParams()
	plans := buildActiveMeshChannelPlan(peers)
	multiNode := len(peers) >= 2

	var synced int
	var lastErr error
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, meshWorkerPoolSize)

	for _, peer := range peers {
		if peer.CustomWifi || peer.SharedKey == "" || peer.IP == "" {
			continue
		}
		p := peer
		var planPtr *MeshChannelPlan
		if pl, ok := plans[strings.ToLower(p.ApID)]; ok {
			cp := pl
			planPtr = &cp
		}
		wg.Add(1)
		go func(target MeshPeer, pl *MeshChannelPlan) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := syncMainWifiToPeerWithPlan(target, baseParams, pl, multiNode); err != nil {
				mu.Lock()
				lastErr = err
				mu.Unlock()
			} else {
				mu.Lock()
				synced++
				mu.Unlock()
			}
		}(p, planPtr)
	}
	wg.Wait()
	return synced, lastErr
}

func autoBondAPNode(ann MeshDiscoveryMsg, bypassCooldown bool) (*MeshPeer, error) {
	if !isMeshSatelliteNode(ann.Mode, ann.ControllerID) || ann.IP == "" || ann.DeviceID == "" {
		return nil, errors.New("target is not an online Mesh Node")
	}
	apID := strings.ToLower(ann.DeviceID)

	if existing, ok := findMeshPeer(apID); ok && ann.Paired && strings.EqualFold(ann.ControllerID, getLocalDeviceID()) {
		if existing.KeyFP == ann.KeyFP || existing.KeyFP == "" {
			if existing.IP != ann.IP || (ann.Hostname != "" && existing.Name != ann.Hostname) || existing.Mode != ann.Mode {
				existing.IP = ann.IP
				existing.Mode = ann.Mode
				if ann.Hostname != "" {
					existing.Name = ann.Hostname
				}
				if ann.Model != "" {
					existing.Model = ann.Model
				}
				_ = saveMeshPeerMode(existing, true)
			}
			updatePeerCache(apID, true, nil)
			return &existing, nil
		}
	}

	autoBondMu.Lock()
	if !bypassCooldown {
		if lastAttempt, ok := autoBondCool[apID]; ok && time.Since(lastAttempt) < 8*time.Second {
			autoBondMu.Unlock()
			return nil, errors.New("auto-bond cooldown active")
		}
	}
	autoBondCool[apID] = time.Now()
	autoBondMu.Unlock()

	nonce, _, _, err := fetchAPChallenge(ann.IP)
	if err != nil {
		return nil, err
	}
	priv, pubHex, err := generateX25519Keypair()
	if err != nil {
		return nil, err
	}
	ctrlID := getLocalDeviceID()
	reqBody, _ := json.Marshal(map[string]interface{}{
		"nonce":           nonce,
		"controller_id":   ctrlID,
		"controller_name": getLocalHostname(),
		"controller_ip":   getLocalLanIP(),
		"ctrl_pub":        pubHex,
	})
	resp, err := meshHTTPClient.Post(meshBaseURL(ann.IP)+"/mesh/auto_bond", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("auto_bond HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var bondResp struct {
		Status   string        `json:"status"`
		Message  string        `json:"message"`
		ApPub    string        `json:"ap_pub"`
		Envelope *MeshEnvelope `json:"envelope"`
	}
	if err := json.Unmarshal(body, &bondResp); err != nil || bondResp.Status != "ok" || bondResp.ApPub == "" || bondResp.Envelope == nil {
		if bondResp.Message != "" {
			return nil, errors.New(bondResp.Message)
		}
		return nil, errors.New("invalid auto_bond response")
	}
	sharedHex, err := deriveECDHSharedHex(priv, bondResp.ApPub, ctrlID, apID, nonce)
	if err != nil {
		return nil, err
	}
	decAck, err := decryptMeshPayload(sharedHex, bondResp.Envelope)
	if err != nil {
		return nil, errors.New("ECDH key verification failed: " + err.Error())
	}
	var ackObj map[string]interface{}
	if json.Unmarshal(decAck, &ackObj) == nil {
		if apInfo, ok := ackObj["ap_info"].(map[string]interface{}); ok {
			updatePeerCache(apID, true, apInfo)
		} else {
			updatePeerCache(apID, true, nil)
		}
	} else {
		updatePeerCache(apID, true, nil)
	}

	customWifi := false
	if old, ok := findMeshPeer(apID); ok {
		customWifi = old.CustomWifi
	}
	peer := MeshPeer{
		ApID:       apID,
		Name:       ann.Hostname,
		Model:      ann.Model,
		Mode:       ann.Mode,
		IP:         ann.IP,
		SharedKey:  sharedHex,
		KeyFP:      keyFingerprint(sharedHex),
		PairedAt:   time.Now().Unix(),
		CustomWifi: customWifi,
	}
	if err := saveMeshPeer(peer); err != nil {
		return nil, err
	}
	if uciGet("maxnet_mesh.local.auto_sync_wifi") != "0" && !peer.CustomWifi {
		roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
		syncControllerLocalRoaming(computeMobilityDomain(ctrlID), roamEn)
		_ = syncMainWifiToPeer(peer)
	}
	return &peer, nil
}

func sendJoinRequestToController(ctrlIP string) error {
	ctrlIP = strings.TrimSpace(ctrlIP)
	if ctrlIP == "" {
		return errors.New("empty controller IP")
	}
	hello := getLocalMeshHello()
	payload, _ := json.Marshal(hello)
	resp, err := meshHTTPClient.Post(meshBaseURL(ctrlIP)+"/mesh/join_request", "application/json", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("join_request HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func sendHeartbeatToController(ctrlIP, secret, ctrlID string) error {
	if ctrlIP == "" || secret == "" || ctrlID == "" {
		return errors.New("mesh node not paired")
	}
	nonce, apTime, _, err := fetchAPChallenge(ctrlIP)
	if err != nil {
		return err
	}
	selfID := getLocalDeviceID()
	status := readAPFullStatus()
	env, err := encryptMeshPayload(secret, ctrlID, selfID, nonce, apTime, status)
	if err != nil {
		return err
	}
	reqBytes, _ := json.Marshal(env)
	resp, err := meshHTTPClient.Post(meshBaseURL(ctrlIP)+"/mesh/heartbeat", "application/json", bytes.NewReader(reqBytes))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("heartbeat HTTP %d", resp.StatusCode)
	}
	return nil
}

func readDefaultGatewayIPv6() string {
	out, err := exec.Command("ip", "-6", "route", "show", "default").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		var gw, dev string
		for i := 0; i < len(f)-1; i++ {
			if f[i] == "via" {
				gw = f[i+1]
			} else if f[i] == "dev" {
				dev = f[i+1]
			}
		}
		if gw != "" && net.ParseIP(gw) != nil {
			if strings.HasPrefix(strings.ToLower(gw), "fe80:") && dev != "" {
				return gw + "%" + dev
			}
			return gw
		}
	}
	return ""
}

func findControllerCandidateIPs() []string {
	seen := make(map[string]bool)
	var ips []string
	add := func(ip string) {
		ip = strings.TrimSpace(ip)
		if ip == "" || ip == "127.0.0.1" || ip == "::1" || seen[ip] {
			return
		}
		check := ip
		if i := strings.IndexByte(check, '%'); i > 0 {
			check = check[:i]
		}
		if net.ParseIP(check) == nil {
			return
		}
		seen[ip] = true
		ips = append(ips, ip)
	}
	add(uciGet("maxnet_mesh.local.paired_controller_ip"))
	add(readDefaultGatewayIP())
	add(readDefaultGatewayIPv6())
	for _, n := range discoverLANOpenWrtNodes() {
		if n.Mode == "router" && n.IP != "" {
			add(n.IP)
		}
	}
	return ips
}

func triggerMeshNodeJoinOnce() {
	mode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
	ctrlID := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
	if !isMeshSatelliteNode(mode, ctrlID) {
		return
	}
	for _, ip := range findControllerCandidateIPs() {
		if hello, err := probeHelloFn(ip); err == nil && hello.Mode == "router" {
			if err := sendJoinRequestToController(ip); err == nil {
				return
			}
		}
	}
}

func pollStaleMeshPeersConcurrent(nodeByID map[string]MeshDiscoveryMsg, peers []MeshPeer) {
	nowSec := time.Now().Unix()
	var stale []MeshPeer
	peerCacheMu.RLock()
	for _, p := range peers {
		id := strings.ToLower(p.ApID)
		cached, ok := peerCache[id]
		if !ok || !cached.Online || (nowSec-cached.LastSeen > meshStalePeerAfterSec) {
			stale = append(stale, p)
			if len(stale) >= meshMaxPollBatchPerRun {
				break
			}
		}
	}
	peerCacheMu.RUnlock()
	if len(stale) == 0 {
		return
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, meshWorkerPoolSize)
	for _, peer := range stale {
		p := peer
		wg.Add(1)
		go func(target MeshPeer) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id := strings.ToLower(target.ApID)
			targetIP := target.IP
			if nodeByID != nil {
				if n, ok := nodeByID[id]; ok && n.IP != "" {
					targetIP = n.IP
				}
			}
			if targetIP == "" {
				updatePeerCache(id, false, nil)
				return
			}
			dec, err := callEncryptedAPEndpoint(targetIP, "/mesh/rpc", target.SharedKey, target.ApID, map[string]interface{}{"action": "status"})
			if err == nil {
				var st map[string]interface{}
				if json.Unmarshal(dec, &st) == nil {
					updatePeerCache(id, true, st)
					if h, _ := st["hostname"].(string); h != "" && (target.Name != h || target.IP != targetIP) {
						target.Name = h
						target.IP = targetIP
						_ = saveMeshPeerMode(target, true)
					}
				}
			} else {
				onlineViaHello := false
				if nodeByID != nil {
					_, onlineViaHello = nodeByID[id]
				}
				if !onlineViaHello {
					if _, herr := probeHelloFn(targetIP); herr == nil {
						onlineViaHello = true
					}
				}
				updatePeerCache(id, onlineViaHello, nil)
			}
		}(p)
	}
	wg.Wait()
}

func fetchDiscoveredPeerTopology(ip string) (map[string]interface{}, error) {
	resp, err := meshChClient.Get(meshBaseURL(ip) + "/mesh/peer_topology")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("peer_topology HTTP %d", resp.StatusCode)
	}
	var st map[string]interface{}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 262144)).Decode(&st); err != nil {
		return nil, err
	}
	return st, nil
}

func pollDiscoveredPeersConcurrent(nodes []MeshDiscoveryMsg) {
	nowSec := time.Now().Unix()
	peerCacheMu.Lock()
	for _, n := range nodes {
		id := strings.ToLower(n.DeviceID)
		if id == "" {
			continue
		}
		discoveredPeers[id] = n
		discoveredPeerSeen[id] = nowSec
	}
	for id, ts := range discoveredPeerSeen {
		if nowSec-ts > 90 {
			delete(discoveredPeers, id)
			delete(discoveredPeerSeen, id)
		}
	}
	peerCacheMu.Unlock()

	peers := loadMeshPeers()
	pairedSet := make(map[string]bool, len(peers))
	for _, p := range peers {
		pairedSet[strings.ToLower(p.ApID)] = true
	}

	var toPoll []MeshDiscoveryMsg
	peerCacheMu.RLock()
	for _, n := range nodes {
		id := strings.ToLower(n.DeviceID)
		if id == "" || n.IP == "" || pairedSet[id] {
			continue
		}
		cached, ok := peerCache[id]
		if !ok || !cached.Online || (nowSec-cached.LastSeen > meshStalePeerAfterSec) {
			toPoll = append(toPoll, n)
			if len(toPoll) >= meshMaxPollBatchPerRun {
				break
			}
		}
	}
	peerCacheMu.RUnlock()

	if len(toPoll) == 0 {
		return
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, meshWorkerPoolSize)
	for _, n := range toPoll {
		wg.Add(1)
		go func(node MeshDiscoveryMsg) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id := strings.ToLower(node.DeviceID)
			if st, err := fetchDiscoveredPeerTopology(node.IP); err == nil {
				updatePeerCache(id, true, st)
			} else {
				updatePeerCache(id, true, nil)
			}
		}(n)
	}
	wg.Wait()
}

func startMeshAutoDiscoveryLoop() {
	time.Sleep(2*time.Second + randJitterMs(2500))
	scheduleTopologyTreeRebuild()
	for {
		mode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
		ctrlID := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
		if mode == "router" || mode == "wisp" || mode == "ap" || mode == "repeater" || mode == "bridge" {
			nodes := discoverLANOpenWrtNodes()
			nodeByID := make(map[string]MeshDiscoveryMsg, len(nodes))
			for _, n := range nodes {
				id := strings.ToLower(n.DeviceID)
				if id != "" {
					nodeByID[id] = n
				}
			}
			if mode == "router" {
				var wgBond sync.WaitGroup
				bondSem := make(chan struct{}, 16)
				for _, n := range nodes {
					if isMeshSatelliteNode(n.Mode, n.ControllerID) {
						nodeCopy := n
						wgBond.Add(1)
						go func() {
							defer wgBond.Done()
							bondSem <- struct{}{}
							defer func() { <-bondSem }()
							_, _ = autoBondAPNode(nodeCopy, false)
						}()
					}
				}
				wgBond.Wait()
			}
			pollStaleMeshPeersConcurrent(nodeByID, loadMeshPeers())
			pollDiscoveredPeersConcurrent(nodes)
			writeMeshPeersCacheSnapshot()
			maybeScheduleTopologyRebuildFromLocalChange()
			time.Sleep(12*time.Second + randJitterMs(3000))
		} else if isMeshSatelliteNode(mode, ctrlID) {
			secret := uciGet("maxnet_mesh.local.pairing_secret")
			ctrlIP := uciGet("maxnet_mesh.local.paired_controller_ip")
			if secret == "" || ctrlID == "" || ctrlIP == "" {
				triggerMeshNodeJoinOnce()
			} else if err := sendHeartbeatToController(ctrlIP, secret, ctrlID); err != nil {
				triggerMeshNodeJoinOnce()
			}
			time.Sleep(9*time.Second + randJitterMs(3500))
		} else {
			time.Sleep(15 * time.Second)
		}
	}
}

func readAPWifiSnapshot() map[string]interface{} {
	radioGet := func(band string) map[string]interface{} {
		radio := findRadioByBand(band)
		apSec := findAPSection(radio)
		rDis := uciGet("wireless." + radio + ".disabled")
		iDis := uciGet("wireless." + apSec + ".disabled")
		enabled := (rDis != "1" && iDis != "1")
		if uciGet("wireless."+radio) == "" {
			enabled = false
		}
		enc := uciGet("wireless." + apSec + ".encryption")
		if enc == "" {
			enc = "none"
		}
		ch := uciGet("wireless." + radio + ".channel")
		ht := uciGet("wireless." + radio + ".htmode")
		cc := strings.ToUpper(strings.TrimSpace(uciGet("wireless." + radio + ".country")))
		hid := uciGet("wireless."+apSec+".hidden") == "1"
		return map[string]interface{}{
			"enabled":    enabled,
			"ssid":       uciGet("wireless." + apSec + ".ssid"),
			"key":        uciGet("wireless." + apSec + ".key"),
			"encryption": enc,
			"channel":    ch,
			"htmode":     ht,
			"country":    cc,
			"hidden":     hid,
		}
	}
	return map[string]interface{}{
		"radio_2g": radioGet("2g"),
		"radio_5g": radioGet("5g"),
	}
}

func readAPFullStatus() map[string]interface{} {
	tel := getTelemetrySnapshot()
	wifiCfg := readAPWifiSnapshot()
	stations := readLocalWifiStations()
	ledAuto := uciGet("system.maxnet_settings.led_auto")
	if ledAuto == "" {
		ledAuto = "1"
	}
	wanAsLan := false
	if _, err := os.Stat("/sys/class/net/wan/brport"); err == nil {
		wanAsLan = true
	}
	lanProto := uciGet("network.lan.proto")
	if lanProto == "" {
		lanProto = "static"
	}
	hello := getLocalMeshHello()
	rRadio := findRadioByBand("5g")
	if uciGet("wireless."+rRadio) == "" {
		rRadio = findRadioByBand("2g")
	}
	rSec := findAPSection(rRadio)
	roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0" && uciGet("wireless."+rSec+".ieee80211r") == "1"
	mobDomain := uciGet("wireless." + rSec + ".mobility_domain")
	if mobDomain == "" {
		ctrlID := uciGet("maxnet_mesh.local.paired_controller_id")
		if ctrlID == "" {
			ctrlID = hello.DeviceID
		}
		mobDomain = computeMobilityDomain(ctrlID)
	}
	bh := readLocalBackhaulStatus()
	localTopo := readNodeLocalTopology(stations, bh)
	if totalAttached := len(stations) + len(localTopo.WiredClients); totalAttached > 0 {
		tel.ClientsOnline = totalAttached
	}
	uptimeSec := 0
	if rawUp, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(rawUp)); len(f) > 0 {
			if uf, perr := strconv.ParseFloat(f[0], 64); perr == nil {
				uptimeSec = int(uf)
			}
		}
	}
	return map[string]interface{}{
		"status":         "ok",
		"device_id":      hello.DeviceID,
		"hostname":       hello.Hostname,
		"model":          hello.Model,
		"firmware":       hello.Firmware,
		"mode":           hello.Mode,
		"ap_ip_mode":     lanProto,
		"lan_ip":         hello.IP,
		"sta_macs":       hello.StaMACs,
		"netmask":        uciGet("network.lan.netmask"),
		"gateway":        uciGet("network.lan.gateway"),
		"dns":            uciGet("network.lan.dns"),
		"wan_as_lan":     wanAsLan,
		"led_auto":       ledAuto != "0",
		"cpu_pct":        tel.CpuPct,
		"ram_pct":        tel.RamPct,
		"temp_c":         tel.TempC,
		"uptime_sec":     uptimeSec,
		"clients_online": tel.ClientsOnline,
		"backhaul":       bh,
		"roaming": map[string]interface{}{
			"enabled":         roamEn,
			"mobility_domain": mobDomain,
			"ieee80211r":      uciGet("wireless."+rSec+".ieee80211r") == "1",
			"ieee80211k":      uciGet("wireless."+rSec+".ieee80211k") == "1",
			"bss_transition":  uciGet("wireless."+rSec+".bss_transition") == "1",
		},
		"wifi":           wifiCfg,
		"wifi_stations":  stations,
		"local_topology": localTopo,
	}
}

func isValidWifiEnc(e string) bool {
	switch e {
	case "none", "psk2", "psk-mixed", "sae", "sae-mixed":
		return true
	}
	return false
}

func isValidCountryCode(c string) (string, bool) {
	up := strings.ToUpper(strings.TrimSpace(c))
	if up == "00" {
		return "00", true
	}
	if len(up) == 2 && up[0] >= 'A' && up[0] <= 'Z' && up[1] >= 'A' && up[1] <= 'Z' {
		return up, true
	}
	return "", false
}

func isValidHtmode(h string) bool {
	switch h {
	case "NOHT", "HT20", "HT40", "HT40+", "HT40-", "VHT20", "VHT40", "VHT80", "VHT160", "HE20", "HE40", "HE80", "HE160":
		return true
	}
	return false
}

func isValidUsableIPv4(raw string) (net.IP, bool) {
	s := strings.TrimSpace(raw)
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return nil, false
	}
	for _, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return nil, false
		}
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || v > 255 {
			return nil, false
		}
	}
	ip := net.ParseIP(s).To4()
	if ip == nil {
		return nil, false
	}
	if ip[0] == 0 || ip[0] == 127 || ip[0] >= 224 || (ip[0] == 169 && ip[1] == 254) {
		return nil, false
	}
	return ip, true
}

func ipv4ToUint32(ip net.IP) uint32 {
	v := ip.To4()
	return uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3])
}

func isValidHostNetmask(raw string) (uint32, bool) {
	s := strings.TrimSpace(raw)
	ip := net.ParseIP(s).To4()
	if ip == nil {
		return 0, false
	}
	parts := strings.Split(s, ".")
	if len(parts) != 4 {
		return 0, false
	}
	for _, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return 0, false
		}
	}
	m := ipv4ToUint32(ip)
	if m < 0xff000000 || m > 0xfffffffc {
		return 0, false
	}
	inv := ^m
	if inv == 0 || (inv&(inv+1)) != 0 {
		return 0, false
	}
	return m, true
}

func validateIPv4SubnetRelation(ipStr, maskStr, gwStr string) error {
	ip, ok := isValidUsableIPv4(ipStr)
	if !ok {
		return errors.New("invalid static LAN IPv4 address")
	}
	if strings.TrimSpace(maskStr) == "" {
		maskStr = "255.255.255.0"
	}
	mask, ok := isValidHostNetmask(maskStr)
	if !ok {
		return errors.New("invalid subnet mask (e.g. 255.255.255.0)")
	}
	ipU := ipv4ToUint32(ip)
	netU := ipU & mask
	bcastU := netU | ^mask
	if ipU == netU || ipU == bcastU {
		return errors.New("IP address cannot be the subnet network or broadcast address")
	}
	if strings.TrimSpace(gwStr) != "" {
		gw, ok := isValidUsableIPv4(gwStr)
		if !ok {
			return errors.New("invalid upstream gateway IPv4 address")
		}
		gwU := ipv4ToUint32(gw)
		if gwU == ipU {
			return errors.New("gateway IP cannot be the same as AP static IP")
		}
		if gwU == netU || gwU == bcastU {
			return errors.New("gateway IP cannot be the subnet network or broadcast address")
		}
		if (gwU & mask) != netU {
			return errors.New("gateway IP must be inside the same subnet as AP static IP")
		}
	}
	return nil
}

func normalizeAndValidateDNSList(raw string) (string, error) {
	cleaned := strings.NewReplacer(",", " ", "\t", " ", "\r", " ", "\n", " ").Replace(raw)
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return "", nil
	}
	if len(fields) > 4 {
		return "", errors.New("maximum 4 DNS servers allowed")
	}
	seen := make(map[string]bool)
	var out []string
	for _, tok := range fields {
		if _, ok := isValidUsableIPv4(tok); ok {
			if !seen[tok] {
				seen[tok] = true
				out = append(out, tok)
			}
			continue
		}
		ip6 := net.ParseIP(tok)
		if ip6 != nil && ip6.To4() == nil && !ip6.IsLoopback() && !ip6.IsUnspecified() && !ip6.IsMulticast() {
			norm := strings.ToLower(tok)
			if !seen[norm] {
				seen[norm] = true
				out = append(out, norm)
			}
			continue
		}
		return "", fmt.Errorf("invalid DNS server IP: %s", tok)
	}
	return strings.Join(out, " "), nil
}

func applyRemoteWifiSettings(params map[string]interface{}) error {
	anyChanged := false
	applyBand := func(band, prefix, defCh, defHt string) error {
		radio := findRadioByBand(band)
		if uciGet("wireless."+radio) == "" {
			return nil
		}
		apSec := findAPSection(radio)
		var pairs [][2]string
		setIfDiff := func(key, val string) {
			if uciGet(key) != val {
				pairs = append(pairs, [2]string{key, val})
				anyChanged = true
			}
		}

		if enRaw, ok := params["enable_"+prefix]; ok {
			en := fmt.Sprintf("%v", enRaw) == "true" || fmt.Sprintf("%v", enRaw) == "1"
			if en {
				setIfDiff("wireless."+radio+".disabled", "0")
				setIfDiff("wireless."+apSec+".disabled", "0")
			} else {
				setIfDiff("wireless."+radio+".disabled", "1")
				setIfDiff("wireless."+apSec+".disabled", "1")
			}
		}
		if ssidRaw, ok := params["ssid_"+prefix].(string); ok && ssidRaw != "" {
			if !ssidRe.MatchString(ssidRaw) {
				return fmt.Errorf("invalid %s SSID", prefix)
			}
			setIfDiff("wireless."+apSec+".ssid", ssidRaw)
		}
		encVal, hasEnc := params["enc_"+prefix].(string)
		keyVal, hasKey := params["key_"+prefix].(string)
		if hasEnc {
			if !isValidWifiEnc(encVal) {
				return fmt.Errorf("invalid %s encryption", prefix)
			}
			setIfDiff("wireless."+apSec+".encryption", encVal)
			if encVal == "none" && uciGet("wireless."+apSec+".key") != "" {
				_ = exec.Command("uci", "-q", "delete", "wireless."+apSec+".key").Run()
				anyChanged = true
			}
		}
		if hasKey && keyVal != "" && (!hasEnc || encVal != "none") {
			if len(keyVal) < 8 || len(keyVal) > 64 {
				return fmt.Errorf("%s password must be 8-64 characters", prefix)
			}
			setIfDiff("wireless."+apSec+".key", keyVal)
		}
		if chRaw, ok := params["channel_"+prefix].(string); ok && chRaw != "" {
			if !chanRe.MatchString(chRaw) {
				return fmt.Errorf("invalid %s channel", prefix)
			}
			setIfDiff("wireless."+radio+".channel", chRaw)
		} else if uciGet("wireless."+radio+".channel") == "" {
			setIfDiff("wireless."+radio+".channel", defCh)
		}
		if ccRaw, ok := params["country_"+prefix].(string); ok && strings.TrimSpace(ccRaw) != "" {
			normCC, valid := isValidCountryCode(ccRaw)
			if !valid {
				return fmt.Errorf("invalid %s country code", prefix)
			}
			setIfDiff("wireless."+radio+".country", normCC)
		} else if cRaw, ok := params["country"].(string); ok && strings.TrimSpace(cRaw) != "" {
			normCC, valid := isValidCountryCode(cRaw)
			if !valid {
				return fmt.Errorf("invalid %s country code", prefix)
			}
			setIfDiff("wireless."+radio+".country", normCC)
		}
		if prefix == "5g" {
			if baseRaw, ok := params["base_htmode_5g"].(string); ok && isValidHtmode(baseRaw) && !strings.Contains(strings.ToUpper(baseRaw), "160") {
				setIfDiff("wireless."+radio+".base_htmode", baseRaw)
			}
			if heRaw, hasHe := params["he160_enabled"]; hasHe {
				heFlag := "0"
				if fmt.Sprintf("%v", heRaw) == "true" || fmt.Sprintf("%v", heRaw) == "1" {
					heFlag = "1"
				}
				setIfDiff("wireless."+radio+".he160_enabled", heFlag)
			}
		}
		if htRaw, ok := params["htmode_"+prefix].(string); ok && htRaw != "" {
			if !isValidHtmode(htRaw) {
				return fmt.Errorf("invalid %s htmode", prefix)
			}
			if prefix == "5g" && (htRaw == "HE160" || htRaw == "VHT160") {
				chCheck, _ := params["channel_5g"].(string)
				if chCheck == "" {
					chCheck = uciGet("wireless." + radio + ".channel")
				}
				ccCheck, _ := params["country_5g"].(string)
				if ccCheck == "" {
					ccCheck, _ = params["country"].(string)
				}
				if ccCheck == "" {
					ccCheck = uciGet("wireless." + radio + ".country")
				}
				if ccCheck == "" {
					ccCheck = "US"
				}
				heOptDisabled := false
				if heRaw, hasHe := params["he160_enabled"]; hasHe && fmt.Sprintf("%v", heRaw) != "true" && fmt.Sprintf("%v", heRaw) != "1" {
					heOptDisabled = true
				}
				if heOptDisabled || !countryCan160Channel(ccCheck, chCheck) {
					if htRaw == "VHT160" {
						htRaw = "VHT80"
					} else {
						htRaw = "HE80"
					}
				} else if _, hasHe := params["he160_enabled"]; !hasHe {
					setIfDiff("wireless."+radio+".he160_enabled", "1")
				}
			}
			setIfDiff("wireless."+radio+".htmode", htRaw)
		} else if uciGet("wireless."+radio+".htmode") == "" {
			setIfDiff("wireless."+radio+".htmode", defHt)
		}
		if hidRaw, ok := params["hidden_"+prefix]; ok {
			hid := "0"
			if fmt.Sprintf("%v", hidRaw) == "true" || fmt.Sprintf("%v", hidRaw) == "1" {
				hid = "1"
			}
			setIfDiff("wireless."+apSec+".hidden", hid)
		}
		setIfDiff("wireless."+apSec+".multicast_to_unicast", "0")
		if uciGet("wireless."+apSec+".isolate") == "" {
			setIfDiff("wireless."+apSec+".isolate", "0")
		}
		if len(pairs) > 0 {
			return uciSet("wireless", pairs)
		}
		return nil
	}

	if err := applyBand("2g", "2g", "1", "HE20"); err != nil {
		return err
	}
	if err := applyBand("5g", "5g", "36", "HE80"); err != nil {
		return err
	}
	roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
	if rRaw, ok := params["roaming_enabled"]; ok {
		roamEn = fmt.Sprintf("%v", rRaw) == "true" || fmt.Sprintf("%v", rRaw) == "1"
	}
	mobDomain, _ := params["mobility_domain"].(string)
	if mobDomain == "" {
		mobDomain = computeMobilityDomain(uciGet("maxnet_mesh.local.paired_controller_id"))
	}
	for _, b := range []string{"2g", "5g"} {
		rad := findRadioByBand(b)
		if uciGet("wireless."+rad) == "" {
			continue
		}
		apSec := findAPSection(rad)
		enc := uciGet("wireless." + apSec + ".encryption")
		if applyBandRoamingUCI(apSec, enc, mobDomain, roamEn) {
			anyChanged = true
		}
	}
	if anyChanged {
		_ = exec.Command("uci", "-q", "commit", "wireless").Run()
		go func() {
			time.Sleep(150 * time.Millisecond)
			_ = exec.Command("/sbin/wifi", "reload").Run()
		}()
	}
	return nil
}

func applyRemoteSystemSettings(params map[string]interface{}) error {
	if h, ok := params["hostname"].(string); ok && h != "" {
		if !hostRe.MatchString(h) {
			return errors.New("invalid hostname")
		}
		_ = uciSet("system", [][2]string{{"system.@system[0].hostname", h}})
		_ = os.WriteFile("/proc/sys/kernel/hostname", []byte(h+"\n"), 0644)
		syncAvahiHostname(h)
	}
	if ledRaw, ok := params["led_auto"]; ok {
		ledAuto := "1"
		if fmt.Sprintf("%v", ledRaw) == "false" || fmt.Sprintf("%v", ledRaw) == "0" {
			ledAuto = "0"
		}
		_ = uciSet("system", [][2]string{
			{"system.maxnet_settings", "settings"},
			{"system.maxnet_settings.led_auto", ledAuto},
		})
	}
	validateStaticParams := func() (string, string, string, string, error) {
		sIP, _ := params["lan_ip"].(string)
		sMask, _ := params["netmask"].(string)
		sGw, _ := params["gateway"].(string)
		sDns, _ := params["dns"].(string)
		sIP = strings.TrimSpace(sIP)
		sMask = strings.TrimSpace(sMask)
		if sMask == "" {
			sMask = "255.255.255.0"
		}
		sGw = strings.TrimSpace(sGw)
		if err := validateIPv4SubnetRelation(sIP, sMask, sGw); err != nil {
			return "", "", "", "", err
		}
		normDns, err := normalizeAndValidateDNSList(sDns)
		if err != nil {
			return "", "", "", "", err
		}
		return sIP, sMask, sGw, normDns, nil
	}
	if modeRaw, ok := params["mode"].(string); ok && (modeRaw == "router" || modeRaw == "mesh_node" || modeRaw == "ap") {
		ipMode, _ := params["ap_ip_mode"].(string)
		var sIP, sMask, sGw, sDns string
		if (modeRaw == "ap" || modeRaw == "mesh_node") && ipMode == "static" {
			var err error
			sIP, sMask, sGw, sDns, err = validateStaticParams()
			if err != nil {
				return err
			}
		} else {
			sIP, _ = params["lan_ip"].(string)
			sMask, _ = params["netmask"].(string)
			sGw, _ = params["gateway"].(string)
			sDns, _ = params["dns"].(string)
		}
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = exec.Command(meshModeScript, modeRaw, ipMode, sIP, sMask, sGw, sDns).Run()
		}()
		return nil
	}
	if ipMode, ok := params["ap_ip_mode"].(string); ok && (ipMode == "dhcp" || ipMode == "static") {
		var sIP, sMask, sGw, sDns string
		if ipMode == "static" {
			var err error
			sIP, sMask, sGw, sDns, err = validateStaticParams()
			if err != nil {
				return err
			}
		} else {
			sIP, _ = params["lan_ip"].(string)
			sMask, _ = params["netmask"].(string)
			sGw, _ = params["gateway"].(string)
			sDns, _ = params["dns"].(string)
		}
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = exec.Command(meshModeScript, "set_ap_ip", ipMode, sIP, sMask, sGw, sDns).Run()
		}()
	}
	return nil
}

func kickLocalWifiClient(mac string) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	if !macRe.MatchString(mac) {
		return errors.New("invalid client MAC")
	}
	out, err := exec.Command("ubus", "list").Output()
	if err != nil {
		return err
	}
	payload := fmt.Sprintf(`{"addr":"%s","reason":5,"deauth":true,"ban_time":5000}`, mac)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "hostapd.") {
			_ = exec.Command("ubus", "call", line, "del_client", payload).Run()
		}
	}
	return nil
}

func blockLocalWifiClient(mac, name string, blocked bool) error {
	mac = strings.ToLower(strings.TrimSpace(mac))
	if !macRe.MatchString(mac) {
		return errors.New("invalid client MAC")
	}
	act := "unblock"
	if blocked {
		act = "block"
	}
	if _, err := os.Stat("/usr/bin/maxnet-client-blocks"); err == nil {
		if out, err := exec.Command("/usr/bin/maxnet-client-blocks", act, "", mac, name).CombinedOutput(); err != nil {
			return fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
	}
	if blocked {
		_ = kickLocalWifiClient(mac)
	}
	return nil
}

func isAuthorizedAutoBondReplacement(boundCtrl, newCtrl, oldCtrlIP string) bool {
	if boundCtrl == "" || strings.EqualFold(boundCtrl, newCtrl) {
		return true
	}
	// If the previously bonded Main Router is offline or no longer claims boundCtrl, allow LAN replacement
	if oldCtrlIP != "" {
		if oldHello, err := probeHelloFn(oldCtrlIP); err == nil && oldHello.Mode == "router" && strings.EqualFold(oldHello.DeviceID, boundCtrl) {
			return false
		}
	}
	return true
}

func registerMeshHandlers() {
	http.HandleFunc("/mesh/hello", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, getLocalMeshHello())
	})

	// Read-only LAN peer topology snapshot (strips Wi-Fi PSKs/secrets) for multi-router topology mapping across all OpenWrt modes
	http.HandleFunc("/mesh/peer_topology", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"status": "error", "message": "GET required"})
			return
		}
		if !allowLoopbackAutoBondForTest && !isLANRemoteAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "LAN OpenWrt peer required"})
			return
		}
		callerIP := extractRemoteIP(r.RemoteAddr)
		if !allowLoopbackAutoBondForTest {
			peerCacheMu.RLock()
			exp, cachedOK := verifiedPeerCallers[callerIP]
			peerCacheMu.RUnlock()
			if !cachedOK || time.Now().After(exp) {
				if callerHello, err := probeHelloFn(callerIP); err != nil || callerHello.DeviceID == "" {
					writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "caller is not a verified OpenWrt router"})
					return
				}
				peerCacheMu.Lock()
				verifiedPeerCallers[callerIP] = time.Now().Add(90 * time.Second)
				peerCacheMu.Unlock()
			}
		}
		full := readAPFullStatus()
		sanitizedWifi := make(map[string]interface{})
		if rawWifi, ok := full["wifi"].(map[string]interface{}); ok {
			for bandKey, bandRaw := range rawWifi {
				if bm, ok := bandRaw.(map[string]interface{}); ok {
					cp := make(map[string]interface{}, len(bm))
					for k, v := range bm {
						if k != "key" {
							cp[k] = v
						}
					}
					sanitizedWifi[bandKey] = cp
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":         "ok",
			"device_id":      full["device_id"],
			"hostname":       full["hostname"],
			"model":          full["model"],
			"firmware":       full["firmware"],
			"mode":           full["mode"],
			"ap_ip_mode":     full["ap_ip_mode"],
			"lan_ip":         full["lan_ip"],
			"sta_macs":       full["sta_macs"],
			"cpu_pct":        full["cpu_pct"],
			"ram_pct":        full["ram_pct"],
			"temp_c":         full["temp_c"],
			"uptime_sec":     full["uptime_sec"],
			"clients_online": full["clients_online"],
			"backhaul":       full["backhaul"],
			"roaming":        full["roaming"],
			"wifi":           sanitizedWifi,
			"wifi_stations":  full["wifi_stations"],
			"local_topology": full["local_topology"],
		})
	})

	http.HandleFunc("/mesh/challenge", func(w http.ResponseWriter, r *http.Request) {
		nonce, err := challengeStore.Issue()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error", "message": "rng error"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":    "ok",
			"nonce":     nonce,
			"ap_time":   time.Now().Unix(),
			"device_id": getLocalDeviceID(),
		})
	})

	// Zero-click X25519 ECDH bonding endpoint on AP Mode router (LAN only)
	http.HandleFunc("/mesh/auto_bond", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"status": "error", "message": "POST required"})
			return
		}
		if !allowLoopbackAutoBondForTest && !isLANRemoteAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "LAN controller required"})
			return
		}
		var req struct {
			Nonce          string `json:"nonce"`
			ControllerID   string `json:"controller_id"`
			ControllerName string `json:"controller_name"`
			ControllerIP   string `json:"controller_ip"`
			CtrlPub        string `json:"ctrl_pub"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid auto_bond payload"})
			return
		}
		if !challengeStore.Consume(req.Nonce) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "invalid or expired challenge nonce"})
			return
		}
		curLocalMode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
		curCtrlID := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
		if !isMeshSatelliteNode(curLocalMode, curCtrlID) && curLocalMode != "ap" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "router is not in Mesh Node / AP Mode"})
			return
		}
		callerIP := extractRemoteIP(r.RemoteAddr)
		if !allowLoopbackAutoBondForTest {
			callerHello, err := probeHelloFn(callerIP)
			if err != nil || callerHello.Mode != "router" || !strings.EqualFold(callerHello.DeviceID, req.ControllerID) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "caller is not a verified Main Router"})
				return
			}
			if req.ControllerIP == "" {
				req.ControllerIP = callerIP
			}
		}

		selfID := getLocalDeviceID()
		meshMu.Lock()
		ensureMeshConfigExists()
		boundCtrl := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
		oldCtrlIP := uciGet("maxnet_mesh.local.paired_controller_ip")
		meshMu.Unlock()

		if !isAuthorizedAutoBondReplacement(boundCtrl, req.ControllerID, oldCtrlIP) {
			writeJSON(w, http.StatusConflict, map[string]string{"status": "error", "message": "AP already bonded to active Main Router"})
			return
		}

		priv, apPubHex, err := generateX25519Keypair()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error", "message": "ECDH keygen failed"})
			return
		}
		sharedHex, err := deriveECDHSharedHex(priv, req.CtrlPub, req.ControllerID, selfID, req.Nonce)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": err.Error()})
			return
		}
		ctrlIPToSave := req.ControllerIP
		if ctrlIPToSave == "" {
			ctrlIPToSave = callerIP
		}
		meshMu.Lock()
		err = uciSet("maxnet_mesh", [][2]string{
			{"maxnet_mesh.local", "settings"},
			{"maxnet_mesh.local.paired_controller_id", strings.ToLower(req.ControllerID)},
			{"maxnet_mesh.local.paired_controller_name", req.ControllerName},
			{"maxnet_mesh.local.paired_controller_ip", ctrlIPToSave},
			{"maxnet_mesh.local.pairing_secret", sharedHex},
			{"maxnet_mesh.local.key_fp", keyFingerprint(sharedHex)},
		})
		meshMu.Unlock()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error", "message": "failed to store auto bond"})
			return
		}
		ack := map[string]interface{}{
			"status":  "ok",
			"ap_info": readAPFullStatus(),
		}
		respEnv, err := encryptMeshPayload(sharedHex, req.ControllerID, selfID, req.Nonce, time.Now().Unix(), ack)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error", "message": "encrypt error"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":   "ok",
			"ap_pub":   apPubHex,
			"envelope": respEnv,
		})
	})

	// Proactive Mesh Node -> Main Router join request ("add me to mesh")
	http.HandleFunc("/mesh/join_request", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"status": "error", "message": "POST required"})
			return
		}
		if !allowLoopbackAutoBondForTest && !isLANRemoteAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "LAN mesh node required"})
			return
		}
		if normalizeOperationMode(uciGet("maxnet_mesh.local.mode")) != "router" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "this router is not Main Router"})
			return
		}
		var req MeshDiscoveryMsg
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid join_request payload"})
			return
		}
		callerIP := extractRemoteIP(r.RemoteAddr)
		if callerIP == "" || callerIP == "::1" || callerIP == "127.0.0.1" {
			if req.IP != "" {
				callerIP = req.IP
			}
		}
		var verified *MeshDiscoveryMsg
		if allowLoopbackAutoBondForTest {
			verified = &req
		} else {
			hello, err := probeHelloFn(callerIP)
			if err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "failed to verify node hello"})
				return
			}
			verified = hello
		}
		verified.IP = callerIP
		if !isMeshSatelliteNode(verified.Mode, verified.ControllerID) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "caller is not in Mesh Node mode"})
			return
		}
		_, alreadyPaired := findMeshPeer(verified.DeviceID)
		if !alreadyPaired && !allowLoopbackAutoBondForTest && !isMeshAutoJoinWindowOpen() && uciGet("maxnet_mesh.local.auto_join_open") != "1" {
			updatePeerCache(verified.DeviceID, true, nil)
			writeJSON(w, http.StatusAccepted, map[string]interface{}{
				"status":  "pending",
				"bonded":  false,
				"message": "Open Mesh Discovery in Main Router WebUI to authorize and pair this node.",
			})
			return
		}
		peer, err := autoBondAPNode(*verified, true)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"status": "error", "message": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":          "ok",
			"bonded":          true,
			"device_id":       peer.ApID,
			"controller_id":   getLocalDeviceID(),
			"controller_name": getLocalHostname(),
			"controller_ip":   getLocalLanIP(),
		})
	})

	// Encrypted telemetry heartbeat pushed by bonded Mesh Node to Main Router cache
	http.HandleFunc("/mesh/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"status": "error", "message": "POST required"})
			return
		}
		if !allowLoopbackAutoBondForTest && !isLANRemoteAddr(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "LAN mesh node required"})
			return
		}
		var env MeshEnvelope
		if err := json.NewDecoder(io.LimitReader(r.Body, 262144)).Decode(&env); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid heartbeat envelope"})
			return
		}
		if !challengeStore.Consume(env.Nonce) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "invalid or expired challenge"})
			return
		}
		matchedVal, ok := findMeshPeer(env.ApID)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "mesh node not registered"})
			return
		}
		matched := &matchedVal
		plain, err := decryptMeshPayload(matched.SharedKey, &env)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "authentication tag mismatch"})
			return
		}
		var st map[string]interface{}
		if err := json.Unmarshal(plain, &st); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid heartbeat telemetry"})
			return
		}
		metaChanged := false
		callerIP := extractRemoteIP(r.RemoteAddr)
		if callerIP != "" && callerIP != "127.0.0.1" && callerIP != "::1" {
			if st["lan_ip"] == nil || st["lan_ip"] == "" {
				st["lan_ip"] = callerIP
			}
			if matched.IP != callerIP {
				matched.IP = callerIP
				metaChanged = true
			}
		}
		if h, _ := st["hostname"].(string); h != "" && matched.Name != h {
			matched.Name = h
			metaChanged = true
		}
		if m, _ := st["model"].(string); m != "" && matched.Model != m {
			matched.Model = m
			metaChanged = true
		}
		if metaChanged {
			_ = saveMeshPeerMode(*matched, true)
		}
		updatePeerCache(matched.ApID, true, st)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// External endpoint on AP: Execute authenticated encrypted management RPC
	http.HandleFunc("/mesh/rpc", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"status": "error", "message": "POST required"})
			return
		}
		var env MeshEnvelope
		if err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&env); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid envelope"})
			return
		}
		if !challengeStore.Consume(env.Nonce) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "invalid or expired challenge"})
			return
		}
		selfID := getLocalDeviceID()
		meshMu.Lock()
		ensureMeshConfigExists()
		secret := uciGet("maxnet_mesh.local.pairing_secret")
		boundCtrl := strings.ToLower(uciGet("maxnet_mesh.local.paired_controller_id"))
		meshMu.Unlock()
		if secret == "" || boundCtrl == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "AP is not bonded yet"})
			return
		}
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(env.ControllerID)), []byte(boundCtrl)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "controller_id unauthorized"})
			return
		}
		plain, err := decryptMeshPayload(secret, &env)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"status": "error", "message": "authentication tag mismatch"})
			return
		}
		var req struct {
			Action string                 `json:"action"`
			Params map[string]interface{} `json:"params"`
		}
		if err := json.Unmarshal(plain, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid rpc payload"})
			return
		}

		var result interface{}
		switch req.Action {
		case "status":
			result = readAPFullStatus()
		case "set_wifi":
			if err := applyRemoteWifiSettings(req.Params); err != nil {
				result = map[string]string{"status": "error", "message": err.Error()}
			} else {
				result = map[string]interface{}{"status": "ok", "message": "AP Wi-Fi synced", "wifi": readAPWifiSnapshot()}
			}
		case "set_system", "set_ap_ip":
			if err := applyRemoteSystemSettings(req.Params); err != nil {
				result = map[string]string{"status": "error", "message": err.Error()}
			} else {
				result = map[string]string{"status": "ok", "message": "AP network settings updated"}
			}
		case "client_kick":
			mac, _ := req.Params["mac"].(string)
			if err := kickLocalWifiClient(mac); err != nil {
				result = map[string]string{"status": "error", "message": err.Error()}
			} else {
				result = map[string]string{"status": "ok", "message": "Client disconnected cleanly"}
			}
		case "client_block":
			mac, _ := req.Params["mac"].(string)
			name, _ := req.Params["name"].(string)
			blocked, _ := req.Params["blocked"].(bool)
			if err := blockLocalWifiClient(mac, name, blocked); err != nil {
				result = map[string]string{"status": "error", "message": err.Error()}
			} else {
				result = map[string]string{"status": "ok", "message": "Client block rule applied"}
			}
		case "reboot":
			go func() {
				time.Sleep(1 * time.Second)
				_ = exec.Command("reboot").Run()
			}()
			result = map[string]string{"status": "ok", "message": "AP reboot initiated"}
		case "unpair":
			meshMu.Lock()
			_ = exec.Command("uci", "-q", "delete", "maxnet_mesh.local.paired_controller_id").Run()
			_ = exec.Command("uci", "-q", "delete", "maxnet_mesh.local.paired_controller_name").Run()
			_ = exec.Command("uci", "-q", "delete", "maxnet_mesh.local.paired_controller_ip").Run()
			_ = exec.Command("uci", "-q", "commit", "maxnet_mesh").Run()
			_ = os.Chmod(meshConfigPath, 0600)
			meshMu.Unlock()
			result = map[string]string{"status": "ok", "message": "AP bond cleared"}
		default:
			result = map[string]string{"status": "error", "message": "unknown rpc action"}
		}

		respEnv, err := encryptMeshPayload(secret, boundCtrl, selfID, env.Nonce, time.Now().Unix(), result)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "error", "message": "encrypt error"})
			return
		}
		writeJSON(w, http.StatusOK, respEnv)
	})

	buildInstantMeshListResponse := func(triggerBgRefresh bool) map[string]interface{} {
		peers := loadMeshPeers()
		selfID := strings.ToLower(getLocalDeviceID())
		type UIMeshDevice struct {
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
		devices := make([]UIMeshDevice, 0, len(peers)+len(discoveredPeers))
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
			dev := UIMeshDevice{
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
			}
			devices = append(devices, dev)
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
			devices = append(devices, UIMeshDevice{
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

		localModeBg := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
		if triggerBgRefresh && (localModeBg == "router" || localModeBg == "wisp" || localModeBg == "ap" || localModeBg == "repeater" || localModeBg == "bridge") {
			bgRefreshMu.Lock()
			due := !bgRefreshBusy && time.Since(lastBgRefreshAt) > 8*time.Second
			if due {
				bgRefreshBusy = true
				lastBgRefreshAt = time.Now()
			}
			bgRefreshMu.Unlock()
			if due {
				go func() {
					defer func() {
						bgRefreshMu.Lock()
						bgRefreshBusy = false
						bgRefreshMu.Unlock()
					}()
					nodes := discoverLANOpenWrtNodes()
					nodeByID := make(map[string]MeshDiscoveryMsg, len(nodes))
					for _, n := range nodes {
						id := strings.ToLower(n.DeviceID)
						if id != "" {
							nodeByID[id] = n
						}
					}
					if localModeBg == "router" {
						var wgBond sync.WaitGroup
						bondSem := make(chan struct{}, 16)
						for _, n := range nodes {
							if isMeshSatelliteNode(n.Mode, n.ControllerID) {
								nodeCopy := n
								wgBond.Add(1)
								go func() {
									defer wgBond.Done()
									bondSem <- struct{}{}
									defer func() { <-bondSem }()
									_, _ = autoBondAPNode(nodeCopy, false)
								}()
							}
						}
						wgBond.Wait()
					}
					pollStaleMeshPeersConcurrent(nodeByID, loadMeshPeers())
					pollDiscoveredPeersConcurrent(nodes)
					writeMeshPeersCacheSnapshot()
				}()
			}
		}

		return map[string]interface{}{
			"status":          "ok",
			"cached":          true,
			"auto_sync_wifi":  uciGet("maxnet_mesh.local.auto_sync_wifi") != "0",
			"roaming_enabled": uciGet("maxnet_mesh.local.roaming_enabled") != "0",
			"mobility_domain": computeMobilityDomain(getLocalDeviceID()),
			"devices":         devices,
		}
	}

	buildDiscoveryResponse := func(forceResync bool) map[string]interface{} {
		localMode := normalizeOperationMode(uciGet("maxnet_mesh.local.mode"))
		nodes := discoverLANOpenWrtNodes()
		if localMode == "router" {
			var bondWg sync.WaitGroup
			bondSem := make(chan struct{}, 16)
			for _, n := range nodes {
				if isMeshSatelliteNode(n.Mode, n.ControllerID) {
					nodeCopy := n
					bondWg.Add(1)
					go func() {
						defer bondWg.Done()
						bondSem <- struct{}{}
						defer func() { <-bondSem }()
						_, _ = autoBondAPNode(nodeCopy, forceResync)
					}()
				}
			}
			bondWg.Wait()
		}

		peers := loadMeshPeers()
		peerByID := make(map[string]MeshPeer, len(peers))
		for _, p := range peers {
			peerByID[strings.ToLower(p.ApID)] = p
		}
		selfID := getLocalDeviceID()

		type UIMeshDevice struct {
			MeshDiscoveryMsg
			PairedToSelf bool                   `json:"paired_to_self"`
			Online       bool                   `json:"online"`
			LastPairedAt int64                  `json:"paired_at,omitempty"`
			LastSyncAt   int64                  `json:"last_sync_at,omitempty"`
			CustomWifi   bool                   `json:"custom_wifi"`
			Telemetry    map[string]interface{} `json:"telemetry,omitempty"`
		}

		outMap := make(map[string]*UIMeshDevice, len(peers)+len(nodes))
		nowDiscTs := time.Now().Unix()
		peerCacheMu.Lock()
		for _, n := range nodes {
			id := strings.ToLower(n.DeviceID)
			if id == "" {
				continue
			}
			discoveredPeers[id] = n
			discoveredPeerSeen[id] = nowDiscTs
		}
		peerCacheMu.Unlock()
		for _, n := range nodes {
			id := strings.ToLower(n.DeviceID)
			d := &UIMeshDevice{
				MeshDiscoveryMsg: n,
				Online:           true,
			}
			if p, ok := peerByID[id]; ok {
				d.PairedToSelf = true
				d.LastPairedAt = p.PairedAt
				d.LastSyncAt = p.LastSyncAt
				d.CustomWifi = p.CustomWifi
			} else if n.Paired && strings.EqualFold(n.ControllerID, selfID) {
				d.PairedToSelf = true
			}
			outMap[id] = d
		}
		for _, p := range peers {
			id := strings.ToLower(p.ApID)
			if _, ok := outMap[id]; !ok {
				m := p.Mode
				if m == "" {
					m = "mesh_node"
				}
				outMap[id] = &UIMeshDevice{
					MeshDiscoveryMsg: MeshDiscoveryMsg{
						DeviceID: id,
						Hostname: p.Name,
						Model:    p.Model,
						IP:       p.IP,
						Mode:     m,
						Paired:   true,
					},
					PairedToSelf: true,
					Online:       false,
					LastPairedAt: p.PairedAt,
					LastSyncAt:   p.LastSyncAt,
					CustomWifi:   p.CustomWifi,
				}
			}
		}

		var wg sync.WaitGroup
		rpcSem := make(chan struct{}, meshWorkerPoolSize)
		for _, d := range outMap {
			if !d.Online || !d.PairedToSelf {
				if d.PairedToSelf && !d.Online {
					updatePeerCache(d.DeviceID, false, nil)
				}
				continue
			}
			p, ok := peerByID[strings.ToLower(d.DeviceID)]
			if !ok {
				continue
			}
			wg.Add(1)
			go func(dev *UIMeshDevice, peer MeshPeer) {
				defer wg.Done()
				rpcSem <- struct{}{}
				defer func() { <-rpcSem }()
				dec, err := callEncryptedAPEndpoint(dev.IP, "/mesh/rpc", peer.SharedKey, peer.ApID, map[string]interface{}{"action": "status"})
				if err == nil {
					var st map[string]interface{}
					if json.Unmarshal(dec, &st) == nil {
						dev.Telemetry = st
						updatePeerCache(dev.DeviceID, true, st)
						if peer.IP != dev.IP {
							peer.IP = dev.IP
							if h, ok := st["hostname"].(string); ok && h != "" {
								peer.Name = h
							}
							_ = saveMeshPeerMode(peer, true)
						}
					}
				}
			}(d, p)
		}
		for _, d := range outMap {
			if !d.Online || d.PairedToSelf || d.IP == "" {
				continue
			}
			wg.Add(1)
			go func(dev *UIMeshDevice) {
				defer wg.Done()
				rpcSem <- struct{}{}
				defer func() { <-rpcSem }()
				if st, err := fetchDiscoveredPeerTopology(dev.IP); err == nil {
					dev.Telemetry = st
					updatePeerCache(dev.DeviceID, true, st)
				}
			}(d)
		}
		wg.Wait()
		writeMeshPeersCacheSnapshot()
		scheduleTopologyTreeRebuild()

		devices := make([]UIMeshDevice, 0, len(outMap))
		for _, d := range outMap {
			devices = append(devices, *d)
		}
		return map[string]interface{}{
			"status":          "ok",
			"auto_sync_wifi":  uciGet("maxnet_mesh.local.auto_sync_wifi") != "0",
			"roaming_enabled": uciGet("maxnet_mesh.local.roaming_enabled") != "0",
			"mobility_domain": computeMobilityDomain(selfID),
			"devices":         devices,
		}
	}

	http.HandleFunc("/mesh/local/mesh_list", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		writeJSON(w, http.StatusOK, buildInstantMeshListResponse(true))
	})

	http.HandleFunc("/mesh/local/join_now", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		go triggerMeshNodeJoinOnce()
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "message": "Mesh join request dispatched"})
	})

	http.HandleFunc("/mesh/local/discover", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		if r.URL.Query().Get("cached") == "1" {
			writeJSON(w, http.StatusOK, buildInstantMeshListResponse(true))
			return
		}
		openMeshAutoJoinWindow(10 * time.Minute)
		writeJSON(w, http.StatusOK, buildDiscoveryResponse(false))
	})

	http.HandleFunc("/mesh/local/resync", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		openMeshAutoJoinWindow(10 * time.Minute)
		apID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("ap_id")))
		resp := buildDiscoveryResponse(true)
		var synced int
		var syncErr error
		if apID != "" {
			if peer, ok := findMeshPeer(apID); ok {
				syncErr = syncMainWifiToPeer(peer)
				if syncErr == nil {
					synced = 1
				}
			} else {
				syncErr = errors.New("mesh peer not found")
			}
		} else {
			synced, syncErr = syncMainWifiToAllPeers()
		}
		resp["synced_count"] = synced
		if syncErr != nil {
			resp["sync_warning"] = syncErr.Error()
		}
		writeJSON(w, http.StatusOK, resp)
	})

	http.HandleFunc("/mesh/local/sync_all", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		if normalizeOperationMode(uciGet("maxnet_mesh.local.mode")) != "router" || uciGet("maxnet_mesh.local.auto_sync_wifi") == "0" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "synced_count": 0})
			return
		}
		synced, err := syncMainWifiToAllPeers()
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "synced_count": synced, "warning": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "synced_count": synced})
	})

	http.HandleFunc("/mesh/local/status", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		hello := getLocalMeshHello()
		lanProto := uciGet("network.lan.proto")
		if lanProto == "" {
			lanProto = hello.ApIPMode
		}
		roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
		ctrlID := uciGet("maxnet_mesh.local.paired_controller_id")
		if ctrlID == "" {
			ctrlID = hello.DeviceID
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":          "ok",
			"device_id":       hello.DeviceID,
			"hostname":        hello.Hostname,
			"model":           hello.Model,
			"firmware":        hello.Firmware,
			"mode":            hello.Mode,
			"ap_ip_mode":      lanProto,
			"lan_ip":          hello.IP,
			"netmask":         uciGet("network.lan.netmask"),
			"gateway":         uciGet("network.lan.gateway"),
			"dns":             uciGet("network.lan.dns"),
			"auto_sync_wifi":  uciGet("maxnet_mesh.local.auto_sync_wifi") != "0",
			"roaming_enabled": roamEn,
			"mobility_domain": computeMobilityDomain(ctrlID),
			"backhaul":        hello.Backhaul,
			"controller_id":   uciGet("maxnet_mesh.local.paired_controller_id"),
			"controller_name": uciGet("maxnet_mesh.local.paired_controller_name"),
			"controller_ip":   uciGet("maxnet_mesh.local.paired_controller_ip"),
		})
	})

	http.HandleFunc("/mesh/local/set_config", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		var req struct {
			AutoSyncWifi   *bool  `json:"auto_sync_wifi"`
			RoamingEnabled *bool  `json:"roaming_enabled"`
			ApID           string `json:"ap_id"`
			CustomWifi     *bool  `json:"custom_wifi"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid request"})
			return
		}
		if req.AutoSyncWifi != nil {
			val := "0"
			if *req.AutoSyncWifi {
				val = "1"
			}
			_ = uciSet("maxnet_mesh", [][2]string{
				{"maxnet_mesh.local", "settings"},
				{"maxnet_mesh.local.auto_sync_wifi", val},
			})
			if *req.AutoSyncWifi {
				go func() { _, _ = syncMainWifiToAllPeers() }()
			}
		}
		if req.RoamingEnabled != nil {
			val := "0"
			if *req.RoamingEnabled {
				val = "1"
			}
			_ = uciSet("maxnet_mesh", [][2]string{
				{"maxnet_mesh.local", "settings"},
				{"maxnet_mesh.local.roaming_enabled", val},
			})
			ctrlID := uciGet("maxnet_mesh.local.paired_controller_id")
			if ctrlID == "" {
				ctrlID = getLocalDeviceID()
			}
			syncControllerLocalRoaming(computeMobilityDomain(ctrlID), *req.RoamingEnabled)
			if normalizeOperationMode(uciGet("maxnet_mesh.local.mode")) == "router" {
				go func() { _, _ = syncMainWifiToAllPeers() }()
			}
		}
		if req.ApID != "" && req.CustomWifi != nil {
			if p, ok := findMeshPeer(req.ApID); ok {
				p.CustomWifi = *req.CustomWifi
				_ = saveMeshPeer(p)
				if !p.CustomWifi && uciGet("maxnet_mesh.local.auto_sync_wifi") != "0" {
					peerCopy := p
					go func() { _ = syncMainWifiToPeer(peerCopy) }()
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	http.HandleFunc("/mesh/local/broadcast_rpc", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		var req struct {
			Action string                 `json:"action"`
			Params map[string]interface{} `json:"params"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&req); err != nil || req.Action == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid broadcast rpc call"})
			return
		}
		peers := loadMeshPeers()
		payload := map[string]interface{}{"action": req.Action, "params": req.Params}
		var wg sync.WaitGroup
		sem := make(chan struct{}, meshWorkerPoolSize)
		var mu sync.Mutex
		sent, okCnt := 0, 0
		for _, peer := range peers {
			if peer.IP == "" || peer.SharedKey == "" {
				continue
			}
			p := peer
			sent++
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				dec, err := callEncryptedAPEndpoint(p.IP, "/mesh/rpc", p.SharedKey, p.ApID, payload)
				if err == nil {
					var res map[string]interface{}
					if json.Unmarshal(dec, &res) == nil && res["status"] == "ok" {
						mu.Lock()
						okCnt++
						mu.Unlock()
					}
				}
			}()
		}
		wg.Wait()
		writeJSON(w, http.StatusOK, map[string]interface{}{"status": "ok", "sent": sent, "succeeded": okCnt})
	})

	http.HandleFunc("/mesh/local/rpc", func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"status": "error", "message": "loopback only"})
			return
		}
		var req struct {
			ApID   string                 `json:"ap_id"`
			Action string                 `json:"action"`
			Params map[string]interface{} `json:"params"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&req); err != nil || req.ApID == "" || req.Action == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"status": "error", "message": "invalid rpc call"})
			return
		}
		findPeer := func(apID string) *MeshPeer {
			if p, ok := findMeshPeer(apID); ok {
				cp := p
				return &cp
			}
			return nil
		}
		discoverAndBondPeer := func(apID string) *MeshPeer {
			for _, n := range discoverLANOpenWrtNodes() {
				if strings.EqualFold(n.DeviceID, apID) && n.IP != "" {
					if isMeshSatelliteNode(n.Mode, n.ControllerID) {
						if bonded, err := autoBondAPNode(n, true); err == nil && bonded != nil {
							return bonded
						}
					}
					if cur := findPeer(apID); cur != nil {
						cur.IP = n.IP
						_ = saveMeshPeer(*cur)
						return cur
					}
				}
			}
			return findPeer(apID)
		}

		peer := findPeer(req.ApID)
		if peer == nil {
			peer = discoverAndBondPeer(req.ApID)
		}
		if peer == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"status": "error", "message": "Mesh node not found on LAN or not registered yet"})
			return
		}
		if liveHello, err := probeHelloHTTP(peer.IP); err == nil && liveHello.IP != "" {
			peer.IP = liveHello.IP
		} else {
			if refreshed := discoverAndBondPeer(peer.ApID); refreshed != nil {
				peer = refreshed
			}
		}
		if req.Action == "set_wifi" && req.Params != nil {
			if cw, ok := req.Params["custom_wifi"].(bool); ok {
				peer.CustomWifi = cw
				_ = saveMeshPeer(*peer)
			}
		}
		payload := map[string]interface{}{
			"action": req.Action,
			"params": req.Params,
		}
		dec, err := callEncryptedAPEndpoint(peer.IP, "/mesh/rpc", peer.SharedKey, peer.ApID, payload)
		if err != nil && req.Action != "unpair" {
			errMsg := strings.ToLower(err.Error())
			if strings.Contains(errMsg, "401") || strings.Contains(errMsg, "bonded") ||
				strings.Contains(errMsg, "mismatch") || strings.Contains(errMsg, "challenge") ||
				strings.Contains(errMsg, "unauthorized") || strings.Contains(errMsg, "connect") ||
				strings.Contains(errMsg, "timeout") {
				if refreshed := discoverAndBondPeer(peer.ApID); refreshed != nil {
					peer = refreshed
					dec, err = callEncryptedAPEndpoint(peer.IP, "/mesh/rpc", peer.SharedKey, peer.ApID, payload)
				}
			}
		}
		if err != nil {
			if req.Action == "unpair" {
				_ = deleteMeshPeer(peer.ApID)
				writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "message": "Mesh node removed cleanly"})
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"status": "error", "message": err.Error()})
			return
		}
		if req.Action == "status" {
			var st map[string]interface{}
			if json.Unmarshal(dec, &st) == nil {
				updatePeerCache(peer.ApID, true, st)
			}
		} else if req.Action == "unpair" {
			_ = deleteMeshPeer(peer.ApID)
		} else if (req.Action == "set_system" || req.Action == "set_ap_ip") && req.Params != nil {
			var resObj map[string]interface{}
			if json.Unmarshal(dec, &resObj) == nil && resObj["status"] == "ok" {
				if newMode, ok := req.Params["mode"].(string); ok && (newMode == "router" || newMode == "ap") {
					_ = deleteMeshPeer(peer.ApID)
				} else if ipMode, ok := req.Params["ap_ip_mode"].(string); ok && ipMode == "static" {
					if newIP, ok := req.Params["lan_ip"].(string); ok && newIP != "" && newIP != peer.IP {
						peer.IP = strings.TrimSpace(newIP)
						_ = saveMeshPeer(*peer)
					}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		_, _ = w.Write(dec)
	})

	go func() {
		time.Sleep(4 * time.Second)
		if normalizeOperationMode(uciGet("maxnet_mesh.local.mode")) == "router" {
			roamEn := uciGet("maxnet_mesh.local.roaming_enabled") != "0"
			syncControllerLocalRoaming(computeMobilityDomain(getLocalDeviceID()), roamEn)
		}
	}()
}
