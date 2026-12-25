package main

import (
	"bufio"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	wsPort          = ":7682"
	wsGUID          = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	firmwareVer     = "v2.2.63"
	wsWriteTimeout  = 4 * time.Second
	authIdleSeconds = 604800
)

type WSClient struct {
	conn net.Conn
	mu   sync.Mutex
}

type Hub struct {
	clients map[*WSClient]bool
	mu      sync.RWMutex
}

var hub = &Hub{
	clients: make(map[*WSClient]bool),
}

func (h *Hub) Add(c *WSClient) {
	h.mu.Lock()
	h.clients[c] = true
	h.mu.Unlock()
}

func (h *Hub) Remove(c *WSClient) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		_ = c.conn.Close()
	}
	h.mu.Unlock()
}

func (h *Hub) Broadcast(msg []byte) {
	h.mu.RLock()
	clients := make([]*WSClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()
	for _, c := range clients {
		go func(client *WSClient) {
			// Drop tick cleanly if previous write is still draining to avoid goroutine pileups
			if !client.mu.TryLock() {
				return
			}
			defer client.mu.Unlock()
			if err := sendWSFrame(client.conn, msg); err != nil {
				go h.Remove(client)
			}
		}(c)
	}
}

func (h *Hub) Count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func sendWSFrame(conn net.Conn, payload []byte) error {
	length := len(payload)
	var header []byte
	header = append(header, 0x81) // FIN + Text frame

	if length <= 125 {
		header = append(header, byte(length))
	} else if length <= 65535 {
		header = append(header, 126, byte(length>>8), byte(length&0xFF))
	} else {
		header = append(header, 127,
			byte(length>>56), byte(length>>48), byte(length>>40), byte(length>>32),
			byte(length>>24), byte(length>>16), byte(length>>8), byte(length&0xFF))
	}

	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()

	if _, err := conn.Write(header); err != nil {
		return err
	}
	_, err := conn.Write(payload)
	return err
}

func isLowerHex32(s string) bool {
	if len(s) != 32 {
		return false
	}
	for i := 0; i < 32; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func isTokenValid(token string) bool {
	return isTokenValidInDir("/tmp/sessions", token)
}

func isTokenValidInDir(sessDir, token string) bool {
	cleanToken := strings.TrimSpace(token)
	if !isLowerHex32(cleanToken) {
		return false
	}
	sessionPath := filepath.Join(sessDir, cleanToken)
	info, err := os.Stat(sessionPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return false
	}
	raw, err := os.ReadFile(sessionPath)
	if err != nil {
		return false
	}
	var doc struct {
		LastActive int64 `json:"last_active"`
		Created    int64 `json:"created"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}
	last := doc.LastActive
	if last <= 0 {
		last = doc.Created
	}
	if last > 0 && time.Now().Unix()-last > authIdleSeconds {
		_ = os.Remove(sessionPath)
		return false
	}
	return true
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isTrustedStorageOrigin(r, origin) {
		http.Error(w, `{"error":"Forbidden"}`, http.StatusForbidden)
		return
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		if c, err := r.Cookie("maxnet_token"); err == nil {
			token = c.Value
		}
	}

	if !isTokenValid(token) {
		http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	if strings.ToLower(r.Header.Get("Upgrade")) != "websocket" {
		http.Error(w, "Expected WebSocket", http.StatusBadRequest)
		return
	}

	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "Missing Sec-WebSocket-Key", http.StatusBadRequest)
		return
	}

	h := sha1.New()
	h.Write([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Webserver doesn't support hijacking", http.StatusInternalServerError)
		return
	}
	conn, bufrw, err := hj.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	handshake := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"

	if _, err := bufrw.WriteString(handshake); err != nil {
		_ = conn.Close()
		return
	}
	_ = bufrw.Flush()

	client := &WSClient{conn: conn}
	hub.Add(client)
	defer hub.Remove(client)

	// Send initial greeting & full status snapshot
	initialData := getTelemetrySnapshot()
	initialJSON, _ := json.Marshal(initialData)
	client.mu.Lock()
	_ = sendWSFrame(conn, initialJSON)
	client.mu.Unlock()

	const maxWSFrameBytes = 64 * 1024

	// Reader loop for keepalive pings / incoming client commands
	reader := bufio.NewReader(conn)
	for {
		b1, err := reader.ReadByte()
		if err != nil {
			break
		}
		b2, err := reader.ReadByte()
		if err != nil {
			break
		}

		opcode := b1 & 0x0F
		if opcode == 0x08 { // Close frame
			break
		}

		isMasked := (b2 & 0x80) != 0
		payloadLen := int(b2 & 0x7F)

		if payloadLen == 126 {
			var ext [2]byte
			if _, err := io.ReadFull(reader, ext[:]); err != nil {
				break
			}
			payloadLen = int(ext[0])<<8 | int(ext[1])
		} else if payloadLen == 127 {
			var ext [8]byte
			if _, err := io.ReadFull(reader, ext[:]); err != nil {
				break
			}
			n := binary.BigEndian.Uint64(ext[:])
			if n > uint64(maxWSFrameBytes) {
				break
			}
			payloadLen = int(n)
		}

		if payloadLen < 0 || payloadLen > maxWSFrameBytes {
			break
		}

		var mask [4]byte
		if isMasked {
			if _, err := io.ReadFull(reader, mask[:]); err != nil {
				break
			}
		}

		payload := make([]byte, payloadLen)
		if _, err := io.ReadFull(reader, payload); err != nil {
			break
		}

		if isMasked {
			for i := 0; i < payloadLen; i++ {
				payload[i] ^= mask[i%4]
			}
		}

		if opcode == 0x09 { // Ping
			// Reply Pong (opcode 0x0A) under client write mutex with deadline
			pong := []byte{0x8A, 0x00}
			client.mu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			_, _ = conn.Write(pong)
			_ = conn.SetWriteDeadline(time.Time{})
			client.mu.Unlock()
		} else if opcode == 0x01 { // Text
			var req map[string]interface{}
			if err := json.Unmarshal(payload, &req); err == nil {
				if act, ok := req["action"].(string); ok && (act == "status" || act == "sync") {
					fullStatus := getFullStatusSnapshot()
					if len(fullStatus) > 0 {
						client.mu.Lock()
						_ = sendWSFrame(conn, fullStatus)
						client.mu.Unlock()
					}
				}
			}
		}
	}
}

type TelemetryPayload struct {
	Type          string  `json:"type"`
	Timestamp     int64   `json:"timestamp"`
	Firmware      string  `json:"firmware"`
	CpuPct        float64 `json:"cpu_pct"`
	RamPct        float64 `json:"ram_pct"`
	PhysUsedMb    int     `json:"phys_used_mb"`
	PhysTotalMb   int     `json:"phys_total_mb"`
	ZramUsedPct   float64 `json:"zram_used_pct"`
	TempC         float64 `json:"temp_c"`
	RxMbps        float64 `json:"rx_mbps"`
	TxMbps        float64 `json:"tx_mbps"`
	CombinedMbps  float64 `json:"combined_mbps"`
	WanRxBytes    uint64  `json:"wan_rx_bytes"`
	WanTxBytes    uint64  `json:"wan_tx_bytes"`
	ClientsOnline int     `json:"clients_online"`
	ActiveUplink  string  `json:"active_uplink"`
}

var (
	prevWork         uint64
	prevTotal        uint64
	cpuMu            sync.Mutex
	prevRx           uint64
	prevTx           uint64
	prevTime         time.Time
	prevTrafficIface string
	trafficMu        sync.Mutex
)

func readCPU() float64 {
	cpuMu.Lock()
	defer cpuMu.Unlock()
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 5 && fields[0] == "cpu" {
			var user, nice, sys, idle, iowait, irq, softirq uint64
			user, _ = strconv.ParseUint(fields[1], 10, 64)
			nice, _ = strconv.ParseUint(fields[2], 10, 64)
			sys, _ = strconv.ParseUint(fields[3], 10, 64)
			idle, _ = strconv.ParseUint(fields[4], 10, 64)
			if len(fields) >= 6 {
				iowait, _ = strconv.ParseUint(fields[5], 10, 64)
			}
			if len(fields) >= 7 {
				irq, _ = strconv.ParseUint(fields[6], 10, 64)
			}
			if len(fields) >= 8 {
				softirq, _ = strconv.ParseUint(fields[7], 10, 64)
			}

			work := user + nice + sys + irq + softirq
			total := work + idle + iowait

			if prevTotal > 0 && total > prevTotal {
				dWork := float64(work - prevWork)
				dTotal := float64(total - prevTotal)
				prevWork = work
				prevTotal = total
				pct := (dWork / dTotal) * 100
				return math.Round(pct*10) / 10
			}
			prevWork = work
			prevTotal = total
		}
	}
	return 0
}

func readMem() (ramPct float64, usedMb, totalMb int, zramPct float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0, 0
	}
	defer f.Close()

	var memTotal, memFree, memAvail, buffers, cached, swapTotal, swapFree uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) >= 2 {
			val, _ := strconv.ParseUint(parts[1], 10, 64)
			switch parts[0] {
			case "MemTotal:":
				memTotal = val
			case "MemFree:":
				memFree = val
			case "MemAvailable:":
				memAvail = val
			case "Buffers:":
				buffers = val
			case "Cached:":
				cached = val
			case "SwapTotal:":
				swapTotal = val
			case "SwapFree:":
				swapFree = val
			}
		}
	}

	if memAvail == 0 {
		memAvail = memFree + buffers + cached
	}
	totalMb = int(memTotal / 1024)
	usedMb = int((memTotal - memAvail) / 1024)
	if memTotal > 0 {
		ramPct = math.Round((float64(usedMb)/float64(totalMb))*1000) / 10
	}
	if swapTotal > 0 {
		zramPct = math.Round((float64(swapTotal-swapFree)/float64(swapTotal))*1000) / 10
	}
	return
}

func readTemp() float64 {
	tempPaths := []string{
		"/sys/class/thermal/thermal_zone0/temp",
		"/sys/class/hwmon/hwmon0/temp1_input",
	}
	for _, p := range tempPaths {
		if data, err := os.ReadFile(p); err == nil {
			str := strings.TrimSpace(string(data))
			if val, err := strconv.ParseFloat(str, 64); err == nil {
				if val > 1000 {
					return math.Round((val/1000)*10) / 10
				}
				return val
			}
		}
	}
	return 39.0
}

func detectActiveUplinkIface() string {
	// 1. Read default route (Destination == 00000000, RTF_UP bit 0x1 set) with lowest metric
	if f, err := os.Open("/proc/net/route"); err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		first := true
		bestIface := ""
		bestMetric := int(^uint(0) >> 1)
		for scanner.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(scanner.Text())
			if len(fields) < 8 || fields[1] != "00000000" {
				continue
			}
			flags, err1 := strconv.ParseUint(fields[3], 16, 64)
			metric, err2 := strconv.Atoi(fields[6])
			if err1 != nil || (flags&0x1) == 0 {
				continue
			}
			if err2 != nil {
				metric = 0
			}
			iface := fields[0]
			if iface == "lo" || iface == "br-lan" {
				continue
			}
			if bestIface == "" || metric < bestMetric {
				bestIface = iface
				bestMetric = metric
			}
		}
		if bestIface != "" {
			if _, err := os.Stat(filepath.Join("/sys/class/net", bestIface)); err == nil {
				return bestIface
			}
		}
	}

	// 2. Fallback scan across PPPoE, USB tethering, Wi-Fi STA, and unbridged/non-DSA Ethernet WAN
	candidateIfaces := []string{"pppoe-wan", "usb0", "usb1", "wwan", "phy1-sta0", "phy0-sta0", "ncm0", "wan", "eth0"}
	for _, iface := range candidateIfaces {
		netDir := filepath.Join("/sys/class/net", iface)
		if _, err := os.Stat(netDir); err == nil {
			if _, brErr := os.Stat(filepath.Join(netDir, "brport")); brErr == nil {
				continue
			}
			if _, dsaErr := os.Stat(filepath.Join(netDir, "dsa")); dsaErr == nil {
				continue
			}
			return iface
		}
	}
	if matches, err := filepath.Glob("/sys/class/net/ppp*"); err == nil && len(matches) > 0 {
		return filepath.Base(matches[0])
	}
	if matches, err := filepath.Glob("/sys/class/net/usb*"); err == nil && len(matches) > 0 {
		return filepath.Base(matches[0])
	}
	return "usb0"
}

const maxSaneThroughputMbps = 5000.0

func computeTrafficRateMbps(prevIface, activeIface string, prevT, now time.Time, prevR, curR, prevTBytes, curTBytes uint64) (float64, float64) {
	if prevIface == "" || prevIface != activeIface || prevT.IsZero() {
		return 0, 0
	}
	if curR < prevR || curTBytes < prevTBytes {
		return 0, 0
	}
	dt := now.Sub(prevT).Seconds()
	if dt <= 0.3 || dt > 10.0 {
		return 0, 0
	}
	rx := math.Round((float64(curR-prevR)*8/(dt*1000000))*100) / 100
	tx := math.Round((float64(curTBytes-prevTBytes)*8/(dt*1000000))*100) / 100
	if rx > maxSaneThroughputMbps || tx > maxSaneThroughputMbps || rx < 0 || tx < 0 {
		return 0, 0
	}
	return rx, tx
}

func readTraffic() (rxMbps, txMbps float64, totalRx, totalTx uint64, activeIface string) {
	activeIface = detectActiveUplinkIface()

	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	now := time.Now()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, activeIface+":") {
			parts := strings.Fields(line[len(activeIface)+1:])
			if len(parts) >= 9 {
				totalRx, _ = strconv.ParseUint(parts[0], 10, 64)
				totalTx, _ = strconv.ParseUint(parts[8], 10, 64)

				trafficMu.Lock()
				rxMbps, txMbps = computeTrafficRateMbps(prevTrafficIface, activeIface, prevTime, now, prevRx, totalRx, prevTx, totalTx)
				prevTrafficIface = activeIface
				prevRx = totalRx
				prevTx = totalTx
				prevTime = now
				trafficMu.Unlock()
				break
			}
		}
	}
	return
}

func readClientsCount() int {
	data, err := os.ReadFile("/tmp/dhcp.leases")
	if err != nil {
		return 0
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	cnt := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			cnt++
		}
	}
	return cnt
}

func getTelemetrySnapshot() TelemetryPayload {
	cpu := readCPU()
	ramPct, usedMb, totalMb, zramPct := readMem()
	temp := readTemp()
	rxM, txM, totRx, totTx, activeIf := readTraffic()
	clients := readClientsCount()

	fw := firmwareVer
	if data, err := os.ReadFile("/etc/maxnet_version"); err == nil {
		lines := strings.Split(string(data), "\n")
		for _, l := range lines {
			if strings.HasPrefix(l, "VERSION=") {
				v := strings.TrimPrefix(l, "VERSION=")
				if v != "" {
					fw = "v" + strings.TrimPrefix(v, "v")
				}
			}
		}
	}

	comb := math.Round((rxM+txM)*100) / 100

	return TelemetryPayload{
		Type:          "telemetry",
		Timestamp:     time.Now().Unix(),
		Firmware:      fw,
		CpuPct:        cpu,
		RamPct:        ramPct,
		PhysUsedMb:    usedMb,
		PhysTotalMb:   totalMb,
		ZramUsedPct:   zramPct,
		TempC:         temp,
		RxMbps:        rxM,
		TxMbps:        txM,
		CombinedMbps:  comb,
		WanRxBytes:    totRx,
		WanTxBytes:    totTx,
		ClientsOnline: clients,
		ActiveUplink:  activeIf,
	}
}

func findActiveSessionToken() string {
	entries, err := os.ReadDir("/tmp/sessions")
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || len(name) != 32 {
			continue
		}
		return name
	}
	return ""
}

func getFullStatusSnapshot() []byte {
	tok := findActiveSessionToken()
	if tok == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/www/cgi-bin/status")
	cmd.Env = append(os.Environ(),
		"REQUEST_METHOD=GET",
		"QUERY_STRING=action=status&token="+tok,
		"HTTP_X_SESSION_TOKEN="+tok,
	)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	parts := strings.SplitN(string(out), "\r\n\r\n", 2)
	if len(parts) < 2 {
		parts = strings.SplitN(string(out), "\n\n", 2)
	}
	if len(parts) >= 2 {
		body := strings.TrimSpace(parts[1])
		if strings.Contains(body, `"Unauthorized"`) {
			return nil
		}
		return []byte(body)
	}
	return nil
}

type peekConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekConn) Read(p []byte) (int, error) {
	return c.r.Read(p)
}

type dualTLSListener struct {
	net.Listener
	tlsCfg *tls.Config
}

func (l *dualTLSListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	br := bufio.NewReader(conn)
	first, err := br.Peek(1)
	if err == nil && len(first) == 1 && first[0] == 0x16 && l.tlsCfg != nil {
		return tls.Server(&peekConn{Conn: conn, r: br}, l.tlsCfg), nil
	}
	return &peekConn{Conn: conn, r: br}, nil
}

func main() {
	// Self-protect from kernel OOM killer immediately on start/respawn
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("-1000"), 0644)

	// Initialize CPU and Traffic baselines
	readCPU()
	readTraffic()

	// HTTP handlers
	http.HandleFunc("/ws", handleWebSocket)
	http.HandleFunc("/ws/terminal", handleTerminalWebSocket)
	registerStorageRoutes(http.DefaultServeMux)
	registerMeshHandlers()
	registerLANNameHandlers()
	go startMeshDiscoveryServer()
	go startMeshAutoDiscoveryLoop()
	go startUSBADBProxy()
	go startIPv6NDPManager()
	go startIPv4RepeaterManager()
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		hostname, _ := os.Hostname()
		if hostname == "" {
			hostname = "home-router"
		}
		fw := firmwareVer
		if data, err := os.ReadFile("/etc/maxnet_version"); err == nil {
			for _, l := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(l, "VERSION=") {
					fw = strings.TrimPrefix(l, "VERSION=")
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":   "ok",
			"hostname": hostname,
			"firmware": fw,
		})
	})

	// Background 1-second telemetry broadcast loop (only collects snapshots while clients are connected)
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		counter := 0
		for range ticker.C {
			if hub.Count() == 0 {
				continue
			}
			counter++
			telemetry := getTelemetrySnapshot()
			payload, err := json.Marshal(telemetry)
			if err == nil {
				hub.Broadcast(payload)
			}
			// Every 30 seconds broadcast full topology sync
			if counter%30 == 0 {
				full := getFullStatusSnapshot()
				if len(full) > 0 {
					hub.Broadcast(full)
				}
			}
		}
	}()

	ln, err := net.Listen("tcp", wsPort)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Server listen failed: %v\n", err)
		os.Exit(1)
	}

	tlsCfg := newDynamicTLSConfig()
	go startTerminalServer(tlsCfg)
	go startUnifiedWebFrontends(tlsCfg)
	go startStorageProxy(tlsCfg)
	if _, certErr := getDynamicCertificate(nil); certErr == nil {
		fmt.Printf("[OpenWrt-WSD] WebSocket Real-Time Telemetry Engine listening on %s (WS + WSS)\n", wsPort)
	} else {
		fmt.Printf("[OpenWrt-WSD] WebSocket Real-Time Telemetry Engine listening on %s (WS, WSS ready on cert)\n", wsPort)
	}

	srv := &http.Server{
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := srv.Serve(&dualTLSListener{Listener: ln, tlsCfg: tlsCfg}); err != nil {
		fmt.Fprintf(os.Stderr, "Server failed: %v\n", err)
		os.Exit(1)
	}
}
