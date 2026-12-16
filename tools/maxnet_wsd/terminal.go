package main

import (
	"bufio"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	termWSPort = ":7681"
	// Linux asm-generic ioctl numbers (identical on amd64 and arm64)
	ioctlTIOCGPTN   = 0x80045430
	ioctlTIOCSPTLCK = 0x40045431
	ioctlTIOCSWINSZ = 0x5414
)

type winsize struct {
	Rows   uint16
	Cols   uint16
	Xpixel uint16
	Ypixel uint16
}

type termResizeMsg struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

type termAuthMsg struct {
	AuthToken string `json:"AuthToken"`
}

var (
	certCacheMu   sync.Mutex
	cachedCert    *tls.Certificate
	cachedCertMod time.Time
	cachedKeyMod  time.Time
)

func generateClockSafeRouterCert(crtPath, keyPath, lanIP string, now time.Time) error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		serial = big.NewInt(now.UnixNano())
	}

	notBefore := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if now.Before(notBefore) {
		notBefore = now.Add(-24 * time.Hour)
	}
	notAfter := time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC)
	if now.After(notAfter.AddDate(-1, 0, 0)) {
		notAfter = now.AddDate(25, 0, 0)
	}

	ipSANs := []net.IP{}
	if parsed := net.ParseIP(strings.TrimSpace(lanIP)); parsed != nil {
		ipSANs = append(ipSANs, parsed)
	}
	tpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Country:      []string{"IN"},
			Province:     []string{"GJ"},
			Locality:     []string{"MAXNET"},
			Organization: []string{"MAXNET Enterprise"},
			CommonName:   "maxnet.lan",
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"maxnet.lan", "maxnet.local"},
		IPAddresses:           ipSANs,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}

	crtTmp := crtPath + ".tmp"
	keyTmp := keyPath + ".tmp"
	crtPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyTmp, keyPEM, 0o600); err != nil {
		_ = os.Remove(keyTmp)
		return err
	}
	if err := os.WriteFile(crtTmp, crtPEM, 0o644); err != nil {
		_ = os.Remove(keyTmp)
		_ = os.Remove(crtTmp)
		return err
	}
	_ = os.Chmod(keyTmp, 0o600)
	_ = os.Chmod(crtTmp, 0o644)
	if err := os.Rename(keyTmp, keyPath); err != nil {
		_ = os.Remove(keyTmp)
		_ = os.Remove(crtTmp)
		return err
	}
	if err := os.Rename(crtTmp, crtPath); err != nil {
		_ = os.Remove(crtTmp)
		return err
	}
	_ = os.Remove("/www/maxnet-root-ca.crt")
	_ = os.Symlink(crtPath, "/www/maxnet-root-ca.crt")
	return nil
}

func certNeedsRefresh(cert *tls.Certificate, wantIP string, now time.Time) bool {
	if cert == nil || len(cert.Certificate) == 0 {
		return true
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return true
	}
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return true
	}
	want := net.ParseIP(strings.TrimSpace(wantIP))
	if want == nil {
		return false
	}
	for _, ip := range leaf.IPAddresses {
		if ip.Equal(want) {
			return false
		}
	}
	return true
}

// getDynamicCertificate reloads /etc/uhttpd.crt and /etc/uhttpd.key, healing clock-jump or IP-SAN drift cleanly.
func getDynamicCertificate(_ *tls.ClientHelloInfo) (*tls.Certificate, error) {
	const crtPath = "/etc/uhttpd.crt"
	const keyPath = "/etc/uhttpd.key"

	certCacheMu.Lock()
	defer certCacheMu.Unlock()

	now := time.Now()
	wantIP := detectRouterLANIPv4()
	crtInfo, errC := os.Stat(crtPath)
	keyInfo, errK := os.Stat(keyPath)
	if errC == nil && errK == nil {
		if cachedCert != nil && crtInfo.ModTime().Equal(cachedCertMod) && keyInfo.ModTime().Equal(cachedKeyMod) && !certNeedsRefresh(cachedCert, wantIP, now) {
			return cachedCert, nil
		}
		if cert, err := tls.LoadX509KeyPair(crtPath, keyPath); err == nil && !certNeedsRefresh(&cert, wantIP, now) {
			cachedCert = &cert
			cachedCertMod = crtInfo.ModTime()
			cachedKeyMod = keyInfo.ModTime()
			return cachedCert, nil
		}
	}

	if err := generateClockSafeRouterCert(crtPath, keyPath, wantIP, now); err != nil && cachedCert != nil {
		return cachedCert, nil
	}
	cert, err := tls.LoadX509KeyPair(crtPath, keyPath)
	if err != nil {
		return nil, err
	}
	if ci, e1 := os.Stat(crtPath); e1 == nil {
		cachedCertMod = ci.ModTime()
	}
	if ki, e2 := os.Stat(keyPath); e2 == nil {
		cachedKeyMod = ki.ModTime()
	}
	cachedCert = &cert
	return cachedCert, nil
}

func newDynamicTLSConfig() *tls.Config {
	return &tls.Config{
		GetCertificate: getDynamicCertificate,
	}
}

func openPTY() (*os.File, *os.File, error) {
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}

	var unlock int32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		_ = ptmx.Close()
		return nil, nil, fmt.Errorf("unlockpt failed: %w", errno)
	}

	var ptyNum uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCGPTN, uintptr(unsafe.Pointer(&ptyNum))); errno != 0 {
		_ = ptmx.Close()
		return nil, nil, fmt.Errorf("ptsname failed: %w", errno)
	}

	ptsName := "/dev/pts/" + strconv.FormatUint(uint64(ptyNum), 10)
	slave, err := os.OpenFile(ptsName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		_ = ptmx.Close()
		return nil, nil, err
	}
	return ptmx, slave, nil
}

func setPTYSize(ptmx *os.File, cols, rows int) error {
	if cols < 10 {
		cols = 80
	} else if cols > 500 {
		cols = 500
	}
	if rows < 4 {
		rows = 24
	} else if rows > 200 {
		rows = 200
	}
	ws := winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), ioctlTIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
	if errno != 0 {
		return errno
	}
	return nil
}

func writeWSBinaryFrame(conn net.Conn, mu *sync.Mutex, payload []byte) error {
	length := len(payload)
	header := make([]byte, 0, 10)
	header = append(header, 0x82) // FIN + Binary frame
	if length <= 125 {
		header = append(header, byte(length))
	} else if length <= 65535 {
		var ext [2]byte
		binary.BigEndian.PutUint16(ext[:], uint16(length))
		header = append(header, 126, ext[0], ext[1])
	} else {
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(length))
		header = append(header, 127)
		header = append(header, ext[:]...)
	}

	mu.Lock()
	defer mu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
	defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	if _, err := conn.Write(header); err != nil {
		return err
	}
	if length > 0 {
		_, err := conn.Write(payload)
		return err
	}
	return nil
}

func readWSFrame(reader *bufio.Reader, maxLen int) (byte, []byte, error) {
	for {
		b1, err := reader.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		b2, err := reader.ReadByte()
		if err != nil {
			return 0, nil, err
		}

		opcode := b1 & 0x0F
		isMasked := (b2 & 0x80) != 0
		payloadLen := int(b2 & 0x7F)

		if payloadLen == 126 {
			var ext [2]byte
			if _, err := io.ReadFull(reader, ext[:]); err != nil {
				return 0, nil, err
			}
			payloadLen = int(binary.BigEndian.Uint16(ext[:]))
		} else if payloadLen == 127 {
			var ext [8]byte
			if _, err := io.ReadFull(reader, ext[:]); err != nil {
				return 0, nil, err
			}
			n := binary.BigEndian.Uint64(ext[:])
			if n > uint64(maxLen) {
				return 0, nil, fmt.Errorf("frame too large: %d", n)
			}
			payloadLen = int(n)
		}

		if payloadLen > maxLen {
			return 0, nil, fmt.Errorf("frame exceeds limit: %d", payloadLen)
		}

		var mask [4]byte
		if isMasked {
			if _, err := io.ReadFull(reader, mask[:]); err != nil {
				return 0, nil, err
			}
		}

		payload := make([]byte, payloadLen)
		if payloadLen > 0 {
			if _, err := io.ReadFull(reader, payload); err != nil {
				return 0, nil, err
			}
			if isMasked {
				for i := 0; i < payloadLen; i++ {
					payload[i] ^= mask[i%4]
				}
			}
		}
		return opcode, payload, nil
	}
}

func resolveTermShellCommand() (string, []string) {
	if _, err := os.Stat("/bin/login"); err == nil {
		return "/bin/login", []string{"-f", "root"}
	}
	if _, err := os.Stat("/bin/ash"); err == nil {
		return "/bin/ash", []string{"-l"}
	}
	return "/bin/sh", []string{"-l"}
}

func extractRequestToken(r *http.Request) string {
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
		return tok
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		low := strings.ToLower(auth)
		if strings.HasPrefix(low, "bearer ") {
			return strings.TrimSpace(auth[7:])
		}
		return auth
	}
	if tok := strings.TrimSpace(r.Header.Get("X-Session-Token")); tok != "" {
		return tok
	}
	if c, err := r.Cookie("maxnet_token"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func parseTerminalControlMessage(payload []byte) (kind string, data []byte, cols int, rows int, authTok string) {
	if len(payload) == 0 {
		return "", nil, 0, 0, ""
	}
	trimmed := strings.TrimSpace(string(payload))
	if strings.HasPrefix(trimmed, "{") {
		var auth termAuthMsg
		if err := json.Unmarshal([]byte(trimmed), &auth); err == nil {
			return "auth", nil, 0, 0, strings.TrimSpace(auth.AuthToken)
		}
	}
	switch payload[0] {
	case '0':
		return "input", payload[1:], 0, 0, ""
	case '1':
		var sz termResizeMsg
		if err := json.Unmarshal(payload[1:], &sz); err == nil {
			return "resize", nil, sz.Columns, sz.Rows, ""
		}
		return "ignore", nil, 0, 0, ""
	case '2':
		return "ignore", nil, 0, 0, ""
	default:
		return "input", payload, 0, 0, ""
	}
}

func hasRequestedSubprotocol(headerVal, wanted string) bool {
	for _, part := range strings.Split(headerVal, ",") {
		if strings.EqualFold(strings.TrimSpace(part), wanted) {
			return true
		}
	}
	return false
}

func handleTerminalWebSocket(w http.ResponseWriter, r *http.Request) {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isTrustedStorageOrigin(r, origin) {
		http.Error(w, "Cross-origin WebSocket blocked", http.StatusForbidden)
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

	reqToken := extractRequestToken(r)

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
	defer func() { _ = conn.Close() }()

	handshake := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if hasRequestedSubprotocol(r.Header.Get("Sec-WebSocket-Protocol"), "tty") {
		handshake += "Sec-WebSocket-Protocol: tty\r\n"
	}
	handshake += "\r\n"

	if _, err := bufrw.WriteString(handshake); err != nil {
		return
	}
	if err := bufrw.Flush(); err != nil {
		return
	}

	var writeMu sync.Mutex
	reader := bufio.NewReader(conn)

	// Allow token via query/cookie OR via first tty JSON AuthToken frame before spawning a shell.
	var pendingFrames [][]byte
	authenticated := isTokenValid(reqToken)
	if !authenticated {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		for !authenticated {
			op, pl, readErr := readWSFrame(reader, 1<<20)
			if readErr != nil {
				msg := append([]byte{'0'}, []byte("\r\n\x1b[31m[Unauthorized: router session token missing or expired]\x1b[0m\r\n")...)
				_ = writeWSBinaryFrame(conn, &writeMu, msg)
				return
			}
			if op == 0x08 {
				return
			}
			if op == 0x09 {
				writeMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				_, _ = conn.Write([]byte{0x8A, 0x00})
				_ = conn.SetWriteDeadline(time.Time{})
				writeMu.Unlock()
				continue
			}
			kind, _, _, _, authTok := parseTerminalControlMessage(pl)
			if kind == "auth" {
				if isTokenValid(authTok) {
					authenticated = true
					break
				}
				msg := append([]byte{'0'}, []byte("\r\n\x1b[31m[Unauthorized: invalid session token]\x1b[0m\r\n")...)
				_ = writeWSBinaryFrame(conn, &writeMu, msg)
				return
			}
			pendingFrames = append(pendingFrames, pl)
			break
		}
		_ = conn.SetReadDeadline(time.Time{})
		if !authenticated {
			msg := append([]byte{'0'}, []byte("\r\n\x1b[31m[Unauthorized: authentication required]\x1b[0m\r\n")...)
			_ = writeWSBinaryFrame(conn, &writeMu, msg)
			return
		}
	}

	ptmx, slave, err := openPTY()
	if err != nil {
		msg := append([]byte{'0'}, []byte("\r\n\x1b[31m[Unable to allocate PTY: "+err.Error()+"]\x1b[0m\r\n")...)
		_ = writeWSBinaryFrame(conn, &writeMu, msg)
		return
	}
	_ = setPTYSize(ptmx, 80, 24)

	shellBin, shellArgs := resolveTermShellCommand()
	cmd := exec.Command(shellBin, shellArgs...)
	cmd.Env = []string{
		"HOME=/root",
		"USER=root",
		"LOGNAME=root",
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
	}
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = ptmx.Close()
		msg := append([]byte{'0'}, []byte("\r\n\x1b[31m[Failed to start shell: "+err.Error()+"]\x1b[0m\r\n")...)
		_ = writeWSBinaryFrame(conn, &writeMu, msg)
		return
	}
	_ = slave.Close()

	var closeOnce sync.Once
	cleanup := func() {
		closeOnce.Do(func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = ptmx.Close()
			_ = conn.Close()
		})
	}
	defer cleanup()

	go func() {
		_ = cmd.Wait()
		cleanup()
	}()

	for _, pl := range pendingFrames {
		kind, data, cols, rows, _ := parseTerminalControlMessage(pl)
		if kind == "input" && len(data) > 0 {
			_, _ = ptmx.Write(data)
		} else if kind == "resize" {
			_ = setPTYSize(ptmx, cols, rows)
		}
	}

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		buf := make([]byte, 8192)
		for {
			n, rErr := ptmx.Read(buf)
			if n > 0 {
				out := make([]byte, n+1)
				out[0] = '0'
				copy(out[1:], buf[:n])
				if wErr := writeWSBinaryFrame(conn, &writeMu, out); wErr != nil {
					break
				}
			}
			if rErr != nil {
				break
			}
		}
		cleanup()
	}()

	for {
		op, pl, err := readWSFrame(reader, 1<<20)
		if err != nil {
			break
		}
		if op == 0x08 {
			break
		}
		if op == 0x09 {
			writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			_, _ = conn.Write([]byte{0x8A, 0x00})
			_ = conn.SetWriteDeadline(time.Time{})
			writeMu.Unlock()
			continue
		}
		if op != 0x01 && op != 0x02 {
			continue
		}
		kind, data, cols, rows, _ := parseTerminalControlMessage(pl)
		switch kind {
		case "input":
			if len(data) > 0 {
				if _, wErr := ptmx.Write(data); wErr != nil {
					return
				}
			}
		case "resize":
			_ = setPTYSize(ptmx, cols, rows)
		}
	}

	cleanup()
	<-doneCh
}

func startTerminalServer(tlsCfg *tls.Config) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", handleTerminalWebSocket)
	mux.HandleFunc("/", handleTerminalWebSocket)

	ln, err := net.Listen("tcp", termWSPort)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[MAXNET-WSD] Terminal server listen %s failed: %v\n", termWSPort, err)
		return
	}
	fmt.Printf("[MAXNET-WSD] Pure-Go PTY Terminal listening on %s (WS + WSS)\n", termWSPort)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := srv.Serve(&dualTLSListener{Listener: ln, tlsCfg: tlsCfg}); err != nil {
		fmt.Fprintf(os.Stderr, "[MAXNET-WSD] Terminal server stopped: %v\n", err)
	}
}
