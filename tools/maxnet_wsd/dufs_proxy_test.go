package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func resetTestStorageState() {
	filesFailMu.Lock()
	filesFailByIP = map[string][]time.Time{}
	filesFailMu.Unlock()
	filesSessionMu.Lock()
	filesSessions = map[string]time.Time{}
	filesSessionMu.Unlock()
}

func setupTestStorageEnv(t *testing.T) (tmpRoot string, confPath string, cleanup func()) {
	t.Helper()
	resetTestStorageState()
	tmpDir := t.TempDir()
	tmpRoot = filepath.Join(tmpDir, "usb")
	if err := os.MkdirAll(tmpRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	confPath = filepath.Join(tmpDir, "dufs.json")
	sharesPath := filepath.Join(tmpDir, "shares.json")
	mountsPath := filepath.Join(tmpDir, "mounts")
	if err := os.WriteFile(mountsPath, []byte("/dev/sda1 "+tmpRoot+" ext4 rw 0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	origConf := streamDufsConfPath
	origMounts := streamProcMountsPath
	origShares := publicSharesFile
	origVal := streamTokenValidator

	streamDufsConfPath = confPath
	streamProcMountsPath = mountsPath
	publicSharesFile = sharesPath
	streamTokenValidator = func(tok string) bool { return false }

	if err := os.WriteFile(confPath, []byte(`{"enabled":true,"port":5000,"path":"`+tmpRoot+`","user":"maxnet","pass":"StrongPass99","has_auth":true,"allow_open":false}`), 0o644); err != nil {
		t.Fatal(err)
	}

	return tmpRoot, confPath, func() {
		streamDufsConfPath = origConf
		streamProcMountsPath = origMounts
		publicSharesFile = origShares
		streamTokenValidator = origVal
	}
}

func TestStorageProxyAuthLogoutAndSandbox(t *testing.T) {
	tmpRoot, confPath, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	// Write a benign HTML payload & SVG script payload in storage root
	if err := os.WriteFile(filepath.Join(tmpRoot, "USB Bandwidth.html"), []byte("<html><script>alert(document.cookie)</script></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRoot, "bad.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Mock internal dufs loopback backend on dynamically allocated port + 1
	mockDufs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "maxnet" || p != "StrongPass99" {
			w.Header().Set("WWW-Authenticate", `Basic realm="dufs"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><body>DUFS UI</body></html>"))
			return
		}
		if r.URL.Path == "/USB Bandwidth.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><script>alert(1)</script></html>"))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockDufs.Close()

	u, _ := url.Parse(mockDufs.URL)
	mockPort, _ := strconv.Atoi(u.Port())
	if err := os.WriteFile(confPath, []byte(fmt.Sprintf(`{"enabled":true,"port":%d,"path":"%s","user":"maxnet","pass":"StrongPass99","has_auth":true,"allow_open":false}`, mockPort-1, tmpRoot)), 0o644); err != nil {
		t.Fatal(err)
	}

	mux := buildStorageProxyMux()

	// 1. Browser request without cookie gets Login HTML WITHOUT WWW-Authenticate Basic popup
	reqUnauth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqUnauth.RemoteAddr = "10.0.0.105:1234"
	reqUnauth.Header.Set("Accept", "text/html")
	reqUnauth.Header.Set("User-Agent", "Mozilla/5.0")
	rrUnauth := httptest.NewRecorder()
	mux.ServeHTTP(rrUnauth, reqUnauth)
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 login page for browser, got %d", rrUnauth.Code)
	}
	if rrUnauth.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("browser response must not emit WWW-Authenticate Basic header, got %q", rrUnauth.Header().Get("WWW-Authenticate"))
	}
	if body := rrUnauth.Body.String(); !strings.Contains(body, "Personal Cloud") || !strings.Contains(body, ">Login<") || strings.Contains(body, "openwrt-root-ca.crt") || strings.Contains(body, `value="maxnet"`) {
		t.Fatalf("expected clean Personal Cloud login form, got %q", body)
	}

	// 2. WebDAV PROPFIND without browser UA still receives Basic challenge
	reqDav := httptest.NewRequest("PROPFIND", "/", nil)
	reqDav.RemoteAddr = "10.0.0.105:1234"
	rrDav := httptest.NewRecorder()
	mux.ServeHTTP(rrDav, reqDav)
	if rrDav.Code != http.StatusUnauthorized || !strings.Contains(rrDav.Header().Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("expected Basic challenge for WebDAV PROPFIND, got %d (%q)", rrDav.Code, rrDav.Header().Get("WWW-Authenticate"))
	}

	// 3. Form POST /_auth/login sets HttpOnly SameSite=Strict cookie
	form := url.Values{"username": {"maxnet"}, "password": {"StrongPass99"}, "next": {"/"}}
	reqLogin := httptest.NewRequest(http.MethodPost, "/_auth/login", strings.NewReader(form.Encode()))
	reqLogin.RemoteAddr = "10.0.0.105:1234"
	reqLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rrLogin := httptest.NewRecorder()
	mux.ServeHTTP(rrLogin, reqLogin)
	if rrLogin.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect after login, got %d", rrLogin.Code)
	}
	cookies := rrLogin.Result().Cookies()
	var sidCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "maxnet_files_sid" && c.Value != "" {
			sidCookie = c
		}
	}
	if sidCookie == nil || !sidCookie.HttpOnly || sidCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict maxnet_files_sid cookie, got %+v", sidCookie)
	}

	// 4. Directory UI '/' is served WITHOUT sandbox header, while HTML file IS isolated sandbox with scripts allowed (no allow-same-origin)
	reqHome := httptest.NewRequest(http.MethodGet, "/", nil)
	reqHome.RemoteAddr = "10.0.0.105:1234"
	reqHome.AddCookie(sidCookie)
	rrHome := httptest.NewRecorder()
	mux.ServeHTTP(rrHome, reqHome)
	if rrHome.Code != http.StatusOK || strings.Contains(rrHome.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("directory UI must execute normally (code=%d csp=%q)", rrHome.Code, rrHome.Header().Get("Content-Security-Policy"))
	}

	reqHTML := httptest.NewRequest(http.MethodGet, "/USB%20Bandwidth.html", nil)
	reqHTML.RemoteAddr = "10.0.0.105:1234"
	reqHTML.AddCookie(sidCookie)
	rrHTML := httptest.NewRecorder()
	mux.ServeHTTP(rrHTML, reqHTML)
	if rrHTML.Code != http.StatusOK || rrHTML.Header().Get("Content-Security-Policy") != userFileSandboxCSP || strings.Contains(rrHTML.Header().Get("Content-Security-Policy"), "allow-same-origin") {
		t.Fatalf("expected isolated sandbox allow-scripts on HTML file (code=%d csp=%q)", rrHTML.Code, rrHTML.Header().Get("Content-Security-Policy"))
	}
	if rrHTML.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff on user file")
	}

	// Also verify /files/stream applies isolated sandbox without allow-same-origin on SVG
	reqSVG := httptest.NewRequest(http.MethodGet, "/files/stream?path=bad.svg", nil)
	reqSVG.RemoteAddr = "10.0.0.105:1234"
	reqSVG.AddCookie(sidCookie)
	rrSVG := httptest.NewRecorder()
	mux.ServeHTTP(rrSVG, reqSVG)
	if rrSVG.Code != http.StatusOK || rrSVG.Header().Get("Content-Security-Policy") != userFileSandboxCSP || strings.Contains(rrSVG.Header().Get("Content-Security-Policy"), "allow-same-origin") {
		t.Fatalf("expected isolated sandbox allow-scripts on streamed SVG (code=%d csp=%q)", rrSVG.Code, rrSVG.Header().Get("Content-Security-Policy"))
	}

	// 4b. Verify /_auth/quick auto-login issues HttpOnly SameSite=Strict cookie & rejects wrong token
	if err := os.WriteFile(confPath, []byte(fmt.Sprintf(`{"enabled":true,"port":%d,"path":"%s","user":"maxnet","pass":"StrongPass99","quick_token":"0123456789abcdef0123456789abcdef","has_auth":true,"allow_open":false}`, mockPort-1, tmpRoot)), 0o600); err != nil {
		t.Fatal(err)
	}
	reqBadQuick := httptest.NewRequest(http.MethodGet, "/_auth/quick?t=wrongtoken123456", nil)
	reqBadQuick.RemoteAddr = "10.0.0.106:1234"
	rrBadQuick := httptest.NewRecorder()
	mux.ServeHTTP(rrBadQuick, reqBadQuick)
	if rrBadQuick.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong quick token, got %d", rrBadQuick.Code)
	}
	reqGoodQuick := httptest.NewRequest(http.MethodGet, "/_auth/quick?t=0123456789abcdef0123456789abcdef", nil)
	reqGoodQuick.RemoteAddr = "10.0.0.106:1234"
	rrGoodQuick := httptest.NewRecorder()
	mux.ServeHTTP(rrGoodQuick, reqGoodQuick)
	if rrGoodQuick.Code != http.StatusSeeOther || rrGoodQuick.Header().Get("Location") != "/" {
		t.Fatalf("expected 303 -> / on valid quick login, got %d (%q)", rrGoodQuick.Code, rrGoodQuick.Header().Get("Location"))
	}
	if len(rrGoodQuick.Result().Cookies()) == 0 || rrGoodQuick.Result().Cookies()[0].Name != "maxnet_files_sid" {
		t.Fatalf("expected maxnet_files_sid session cookie from /_auth/quick")
	}

	// 5. POST /logout invalidates session and rejects subsequent access cleanly
	reqLogout := httptest.NewRequest(http.MethodPost, "/logout", nil)
	reqLogout.Header.Set("Accept", "application/json")
	reqLogout.AddCookie(sidCookie)
	rrLogout := httptest.NewRecorder()
	mux.ServeHTTP(rrLogout, reqLogout)
	if rrLogout.Code != http.StatusOK {
		t.Fatalf("expected 200 on JSON /logout, got %d", rrLogout.Code)
	}
	reqPostLogout := httptest.NewRequest(http.MethodGet, "/", nil)
	reqPostLogout.RemoteAddr = "10.0.0.105:1234"
	reqPostLogout.Header.Set("Accept", "text/html")
	reqPostLogout.AddCookie(sidCookie)
	rrPostLogout := httptest.NewRecorder()
	mux.ServeHTTP(rrPostLogout, reqPostLogout)
	if rrPostLogout.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", rrPostLogout.Code)
	}
}

func TestShareDeduplicateDefaultExpiryAndPin(t *testing.T) {
	tmpRoot, _, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	if err := os.WriteFile(filepath.Join(tmpRoot, "demo.mp4"), []byte("video-bytes-here"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create first share with omitted expiry_hours & PIN -> expects 24h expiry, 24-char token, has_pin=true
	req1 := httptest.NewRequest(http.MethodPost, "/files/share", bytes.NewBufferString(`{"path":"demo.mp4","pin":"4321"}`))
	req1.RemoteAddr = "10.0.0.105:1234"
	req1.Host = "10.0.0.228:5000"
	req1.SetBasicAuth("maxnet", "StrongPass99")
	rr1 := httptest.NewRecorder()
	handleFileShare(rr1, req1)
	if rr1.Code != http.StatusOK {
		t.Fatalf("share create 1 failed: %d (%s)", rr1.Code, rr1.Body.String())
	}
	var resp1 struct {
		Status string           `json:"status"`
		Reused bool             `json:"reused"`
		Share  publicShareEntry `json:"share"`
	}
	if err := json.Unmarshal(rr1.Body.Bytes(), &resp1); err != nil {
		t.Fatal(err)
	}
	if len(resp1.Share.Token) < 22 || resp1.Share.ExpiresAt == 0 || !resp1.Share.HasPin || resp1.Reused {
		t.Fatalf("unexpected share 1 response: %+v", resp1)
	}
	if strings.Contains(rr1.Body.String(), "pin_hash") {
		t.Fatalf("API must never leak pin_hash: %s", rr1.Body.String())
	}

	// Second POST for same file deduplicates and returns the SAME token cleanly
	req2 := httptest.NewRequest(http.MethodPost, "/files/share", bytes.NewBufferString(`{"path":"demo.mp4"}`))
	req2.RemoteAddr = "10.0.0.105:1234"
	req2.Host = "10.0.0.228:5000"
	req2.SetBasicAuth("maxnet", "StrongPass99")
	rr2 := httptest.NewRecorder()
	handleFileShare(rr2, req2)
	var resp2 struct {
		Reused bool             `json:"reused"`
		Share  publicShareEntry `json:"share"`
	}
	_ = json.Unmarshal(rr2.Body.Bytes(), &resp2)
	if !resp2.Reused || resp2.Share.Token != resp1.Share.Token {
		t.Fatalf("expected share reuse for duplicate path; got %+v (wanted token %s)", resp2, resp1.Share.Token)
	}

	// Protected share rejects missing PIN, accepts correct X-Share-Pin
	reqNoPin := httptest.NewRequest(http.MethodGet, "/s/"+resp1.Share.Token+"/demo.mp4", nil)
	rrNoPin := httptest.NewRecorder()
	handlePublicShareDownload(rrNoPin, reqNoPin)
	if rrNoPin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN, got %d", rrNoPin.Code)
	}

	reqWithPin := httptest.NewRequest(http.MethodGet, "/s/"+resp1.Share.Token+"/demo.mp4", nil)
	reqWithPin.Header.Set("X-Share-Pin", "4321")
	rrWithPin := httptest.NewRecorder()
	handlePublicShareDownload(rrWithPin, reqWithPin)
	if rrWithPin.Code != http.StatusOK || rrWithPin.Body.String() != "video-bytes-here" {
		t.Fatalf("expected 200 with valid PIN, got %d (%q)", rrWithPin.Code, rrWithPin.Body.String())
	}

	// PIN brute-force rate limit: 5 bad attempts -> 6th blocked with 429 Too Many Requests
	for i := 0; i < 5; i++ {
		badReq := httptest.NewRequest(http.MethodPost, "/s/"+resp1.Share.Token+"/demo.mp4", strings.NewReader("pin=0000"))
		badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		badReq.RemoteAddr = "10.0.0.200:5555"
		badRR := httptest.NewRecorder()
		handlePublicShareDownload(badRR, badReq)
		if badRR.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401 on bad PIN, got %d", i+1, badRR.Code)
		}
	}
	lockedReq := httptest.NewRequest(http.MethodPost, "/s/"+resp1.Share.Token+"/demo.mp4", strings.NewReader("pin=4321"))
	lockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	lockedReq.RemoteAddr = "10.0.0.200:5555"
	lockedRR := httptest.NewRecorder()
	handlePublicShareDownload(lockedRR, lockedReq)
	if lockedRR.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 5 failed PIN attempts, got %d", lockedRR.Code)
	}
}

func TestHandleFileThumbResize(t *testing.T) {
	tmpRoot, _, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{R: 16, G: 185, B: 129, A: 255})
		}
	}
	var rawBuf bytes.Buffer
	if err := png.Encode(&rawBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRoot, "big.png"), rawBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/files/thumb?path=big.png", nil)
	req.RemoteAddr = "10.0.0.105:1234"
	req.SetBasicAuth("maxnet", "StrongPass99")
	rr := httptest.NewRecorder()
	handleFileThumb(rr, req)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("expected resized JPEG thumbnail, got %d (%q)", rr.Code, rr.Header().Get("Content-Type"))
	}
	if rr.Body.Len() == 0 {
		t.Fatalf("expected non-empty thumbnail bytes")
	}
}

func TestClockSafeCertAndSharePreNTPJump(t *testing.T) {
	dir := t.TempDir()
	crt := filepath.Join(dir, "uhttpd.crt")
	key := filepath.Join(dir, "uhttpd.key")

	// Simulate pre-NTP boot at year 2021 for custom IP 172.16.5.1
	bootNow := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := generateClockSafeRouterCert(crt, key, "172.16.5.1", bootNow); err != nil {
		t.Fatalf("generateClockSafeRouterCert failed: %v", err)
	}
	pair, err := tls.LoadX509KeyPair(crt, key)
	if err != nil {
		t.Fatalf("LoadX509KeyPair failed: %v", err)
	}
	// Still valid after NTP forward jump to 2026
	if certNeedsRefresh(&pair, "172.16.5.1", time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected backdated cert to stay valid across NTP forward jump")
	}
	// Detects SAN mismatch when router IP changes to 192.168.50.1
	if !certNeedsRefresh(&pair, "192.168.50.1", time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected IP SAN change to trigger cert refresh")
	}

	// Simulate public share created before NTP sync (epoch ~ 60s), followed by NTP jump to 2026
	oldSharesFile := publicSharesFile
	publicSharesFile = filepath.Join(dir, "shares.json")
	defer func() { publicSharesFile = oldSharesFile }()

	preNTPCreated := int64(60 * 1000)
	preNTPExpires := preNTPCreated + 24*3600*1000
	shareMu.Lock()
	_ = savePublicSharesLocked([]storedShareEntry{{
		publicShareEntry: publicShareEntry{
			Token:     "tokPreNTP0123456789abc",
			RootPath:  "/mnt/pendrive",
			RelPath:   "demo.bin",
			Name:      "demo.bin",
			CreatedAt: preNTPCreated,
			ExpiresAt: preNTPExpires,
		},
	}})
	nowReal := int64(1796800000000)
	shares, changed := loadPublicSharesLocked(nowReal)
	shareMu.Unlock()
	if !changed || len(shares) != 1 {
		t.Fatalf("expected pre-NTP share to survive NTP forward jump, changed=%v len=%d", changed, len(shares))
	}
	if shares[0].ExpiresAt != nowReal+24*3600*1000 {
		t.Fatalf("expected re-anchored 24h expiry %d, got %d", nowReal+24*3600*1000, shares[0].ExpiresAt)
	}
}

func TestStorageCSRFOriginGuard(t *testing.T) {
	_, _, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	h := buildStorageProxyMux()
	reqEvil := httptest.NewRequest(http.MethodPost, "/files/share", strings.NewReader(`{"path":"x"}`))
	reqEvil.Host = "10.0.0.228:5000"
	reqEvil.Header.Set("Origin", "https://evil.example")
	rrEvil := httptest.NewRecorder()
	h.ServeHTTP(rrEvil, reqEvil)
	if rrEvil.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rrEvil.Code)
	}
	if acao := rrEvil.Header().Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("expected no ACAO for evil origin, got %q", acao)
	}
}

func TestLoginPageThemeSyncAndPasswordToggle(t *testing.T) {
	_, _, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	mux := buildStorageProxyMux()
	req := httptest.NewRequest(http.MethodGet, "/_auth/login", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for /_auth/login, got %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"maxnet_theme", "prefers-color-scheme", `html[data-theme="light"]`, "pwToggleBtn", "loginThemeToggle"} {
		if !strings.Contains(body, want) {
			t.Fatalf("login page missing %q", want)
		}
	}

	reqFav := httptest.NewRequest(http.MethodGet, "/favicon.ico", nil)
	rrFav := httptest.NewRecorder()
	mux.ServeHTTP(rrFav, reqFav)
	if rrFav.Code >= http.StatusBadRequest {
		t.Fatalf("expected /favicon.ico status < 400, got %d", rrFav.Code)
	}
}

func TestGuestAccessPreservesSavedCredentials(t *testing.T) {
	tmpRoot, confPath, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	if err := os.WriteFile(confPath, []byte(`{"enabled":true,"port":5000,"path":"`+tmpRoot+`","user":"maxnet","pass":"SavedPass123","has_auth":true,"allow_open":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	reqLan := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqLan.RemoteAddr = "192.168.1.50:43210"
	cfg := loadDufsDiskConfig()
	if !authorizeStorageProxyRequest(reqLan, cfg) {
		t.Fatalf("expected LAN guest request to succeed even when credentials remain saved")
	}
	if !authorizeDufsOrSessionRequest(reqLan) {
		t.Fatalf("expected /files/info LAN guest request to succeed when allow_open=true")
	}

	reqWan := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqWan.RemoteAddr = "8.8.8.8:43210"
	if authorizeStorageProxyRequest(reqWan, cfg) {
		t.Fatalf("expected non-private WAN request to be rejected even when allow_open=true")
	}
	if authorizeDufsOrSessionRequest(reqWan) {
		t.Fatalf("expected non-private WAN /files/info request to be rejected")
	}
}

func TestShareURLsDualStackIPv4AndPublicIPv6(t *testing.T) {
	_, _, cleanup := setupTestStorageEnv(t)
	defer cleanup()

	if !isGlobalUnicastPublicIPv6(net.ParseIP("2409:40c1:6436:7df::1234")) {
		t.Fatalf("expected 2000::/3 global IPv6 to pass")
	}
	for _, bad := range []string{"fd00::1", "fc00::1", "fe80::1", "::1", "ff02::1", "10.0.0.1"} {
		if isGlobalUnicastPublicIPv6(net.ParseIP(bad)) {
			t.Fatalf("expected %s not to pass public global IPv6 check", bad)
		}
	}

	origV4, origV6, origFunnel := detectShareIPv4Fn, detectShareIPv6Fn, detectTailscaleFunnelBaseFn
	detectShareIPv4Fn = func() string { return "172.16.5.1" }
	detectShareIPv6Fn = func() string { return "2001:db8:abcd::42" }
	detectTailscaleFunnelBaseFn = func(storagePort int) string { return "https://home-gateway.tail123.ts.net:8443" }
	defer func() {
		detectShareIPv4Fn = origV4
		detectShareIPv6Fn = origV6
		detectTailscaleFunnelBaseFn = origFunnel
	}()

	req := httptest.NewRequest(http.MethodGet, "https://172.16.5.1:5000/files/share", nil)
	req.Host = "172.16.5.1:5000"
	urls := buildShareURLSetForRequest(req, publicShareEntry{Token: "tok1234567890abcdef", Name: "report final.pdf"})
	if urls.HttpsURLv4 != "https://172.16.5.1:5000/s/tok1234567890abcdef/report%20final.pdf" {
		t.Fatalf("unexpected v4 share URL: %s", urls.HttpsURLv4)
	}
	if urls.HttpsURLv6 != "https://[2001:db8:abcd::42]:5000/s/tok1234567890abcdef/report%20final.pdf" {
		t.Fatalf("unexpected v6 share URL: %s", urls.HttpsURLv6)
	}
	if urls.FunnelURL != "https://home-gateway.tail123.ts.net:8443/s/tok1234567890abcdef/report%20final.pdf" {
		t.Fatalf("unexpected funnel_url: %s", urls.FunnelURL)
	}
	if urls.PublicIPv6 != "2001:db8:abcd::42" {
		t.Fatalf("unexpected public_ipv6: %s", urls.PublicIPv6)
	}

	// Ensure Tailscale Funnel proxy requests NEVER inherit allow_open LAN guest bypass
	reqFunnel := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqFunnel.RemoteAddr = "127.0.0.1:44123"
	reqFunnel.Header.Set("Tailscale-Funnel-Request", "?1")
	reqFunnel.Header.Set("X-Forwarded-For", "192.168.1.10")
	if isPrivateRequestClient(reqFunnel) {
		t.Fatalf("expected Tailscale-Funnel-Request to be denied private LAN guest access")
	}
	reqXff := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqXff.RemoteAddr = "127.0.0.1:44124"
	reqXff.Header.Set("X-Forwarded-For", "152.59.41.136")
	if isPrivateRequestClient(reqXff) {
		t.Fatalf("expected public X-Forwarded-For via loopback proxy to be denied private LAN guest access")
	}
}
