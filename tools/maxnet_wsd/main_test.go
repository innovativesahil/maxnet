package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsTrustedStorageOriginAndRedirectSanitization(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "https://10.0.0.1/files/transfer", nil)
	req.Host = "10.0.0.1"

	if !isTrustedStorageOrigin(req, "https://10.0.0.1") {
		t.Fatalf("expected matching HTTPS origin to be allowed")
	}
	if !isTrustedStorageOrigin(req, "https://10.0.0.1:5000") {
		t.Fatalf("expected router port 5000 origin on same host to be allowed")
	}
	for _, bad := range []string{
		"https://evil.example.com",
		"javascript://10.0.0.1/%0aalert(1)",
		"file://10.0.0.1",
		"ftp://10.0.0.1:5000",
	} {
		if isTrustedStorageOrigin(req, bad) {
			t.Fatalf("expected untrusted origin %q to be blocked", bad)
		}
	}

	if got := sanitizeRedirectHost("10.0.0.1:80\r\nX-Injected: 1"); got != "10.0.0.1" {
		t.Fatalf("expected host sanitization without CRLF, got %q", got)
	}
}

func TestResolveSafeDestinationPathAndCopyRejectSymlinks(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "storage")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	symDir := filepath.Join(root, "escape")
	if err := os.Symlink(outside, symDir); err != nil {
		t.Fatal(err)
	}

	if _, _, err := resolveSafeDestinationPath(root, "escape/newsub/target.txt"); err == nil {
		t.Fatalf("expected symlink ancestor escape to be rejected")
	}

	validDst, rel, err := resolveSafeDestinationPath(root, "safe/file.txt")
	if err != nil || rel != "safe/file.txt" || validDst == "" {
		t.Fatalf("expected normal path to resolve, got (%q, %q, %v)", validDst, rel, err)
	}

	symSrc := filepath.Join(root, "link.txt")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), symSrc); err != nil {
		t.Fatal(err)
	}
	if err := copyRecursiveFS(symSrc, filepath.Join(root, "copied.txt")); err == nil {
		t.Fatalf("expected copyRecursiveFS to reject symlink source")
	}
}

func TestWebSocketOriginGuard(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://10.0.0.1/ws", nil)
	req.Host = "10.0.0.1"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	rec := httptest.NewRecorder()
	handleWebSocket(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-origin /ws, got %d", rec.Code)
	}

	treq := httptest.NewRequest(http.MethodGet, "https://192.168.100.1/ws/terminal", nil)
	treq.Host = "192.168.100.1"
	treq.Header.Set("Origin", "https://evil.example")
	treq.Header.Set("Upgrade", "websocket")
	treq.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	trec := httptest.NewRecorder()
	handleTerminalWebSocket(trec, treq)
	if trec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for cross-origin /ws/terminal, got %d", trec.Code)
	}
}

func TestIsTokenValidInDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Unix()

	validTok := "0123456789abcdef0123456789abcdef"
	validJSON := fmt.Sprintf(`{"token":"%s","user":"root","created":%d,"last_active":%d}`, validTok, now, now)
	if err := os.WriteFile(filepath.Join(dir, validTok), []byte(validJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isTokenValidInDir(dir, validTok) {
		t.Fatalf("expected active 32-hex token to be valid")
	}

	expiredTok := "fedcba9876543210fedcba9876543210"
	oldTS := now - authIdleSeconds - 60
	expiredJSON := fmt.Sprintf(`{"token":"%s","user":"root","created":%d,"last_active":%d}`, expiredTok, oldTS, oldTS)
	expPath := filepath.Join(dir, expiredTok)
	if err := os.WriteFile(expPath, []byte(expiredJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if isTokenValidInDir(dir, expiredTok) {
		t.Fatalf("expected expired token to be rejected")
	}
	if _, err := os.Stat(expPath); !os.IsNotExist(err) {
		t.Fatalf("expected expired session file to be pruned")
	}

	emptyTok := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := os.WriteFile(filepath.Join(dir, emptyTok), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if isTokenValidInDir(dir, emptyTok) {
		t.Fatalf("expected empty session file to be rejected")
	}

	for _, bad := range []string{"", "abc", "../etc/passwd", "ZZZZ456789abcdef0123456789abcdef", validTok + "a"} {
		if isTokenValidInDir(dir, bad) {
			t.Fatalf("expected malformed token %q to be rejected", bad)
		}
	}
}

func TestUhttpdReverseProxySanitizesForwardedHeaders(t *testing.T) {
	var gotXRealIP, gotXFF, gotForwarded string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXRealIP = r.Header.Get("X-Real-IP")
		gotXFF = r.Header.Get("X-Forwarded-For")
		gotForwarded = r.Header.Get("Forwarded")
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	proxy := newUhttpdReverseProxyTo(backend.URL)
	req := httptest.NewRequest(http.MethodGet, "https://10.0.0.1/cgi-bin/auth", nil)
	req.RemoteAddr = "10.0.0.141:43210"
	req.Header.Set("X-Real-IP", "127.0.0.1")
	req.Header.Set("X-Forwarded-For", "127.0.0.1, 10.0.0.99")
	req.Header.Set("Forwarded", "for=127.0.0.1;proto=https")

	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from backend, got %d", rec.Code)
	}
	if gotXRealIP != "10.0.0.141" {
		t.Fatalf("expected X-Real-IP to be sanitized to 10.0.0.141, got %q", gotXRealIP)
	}
	if gotXFF != "10.0.0.141" {
		t.Fatalf("expected X-Forwarded-For to contain only client IP 10.0.0.141, got %q", gotXFF)
	}
	if gotForwarded != "" {
		t.Fatalf("expected spoofed Forwarded header to be stripped, got %q", gotForwarded)
	}
}

func TestCGIHandlerSanitizesClientIPAndPreservesCustomHeaders(t *testing.T) {
	cgiDir := t.TempDir()
	script := `#!/bin/sh
printf "Content-Type: text/plain\r\n\r\n"
printf "REMOTE_ADDR=%s\n" "${REMOTE_ADDR:-}"
printf "HTTP_X_REAL_IP=%s\n" "${HTTP_X_REAL_IP:-}"
printf "HTTP_X_FORWARDED_FOR=%s\n" "${HTTP_X_FORWARDED_FOR:-}"
printf "HTTP_FORWARDED=%s\n" "${HTTP_FORWARDED:-}"
printf "HTTP_X_SESSION_TOKEN=%s\n" "${HTTP_X_SESSION_TOKEN:-}"
printf "HTTP_X_FIRMWARE_SIGNATURE=%s\n" "${HTTP_X_FIRMWARE_SIGNATURE:-}"
printf "HTTP_X_OpenWrt_INTERNAL=%s\n" "${HTTP_X_OpenWrt_INTERNAL:-}"
printf "HTTP_AUTHORIZATION=%s\n" "${HTTP_AUTHORIZATION:-}"
`
	if err := os.WriteFile(filepath.Join(cgiDir, "probe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cgiDir, "index.html"), []byte("<html></html>"), 0o755); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "https://10.0.0.1/cgi-bin/probe?action=check", nil)
	req.RemoteAddr = "10.0.0.141:54321"
	req.Header.Set("X-Real-IP", "127.0.0.1")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("Forwarded", "for=127.0.0.1")
	req.Header.Set("X-Session-Token", "0123456789abcdef0123456789abcdef")
	req.Header.Set("X-Firmware-Signature", "dGVzdC1zaWc=")
	req.Header.Set("X-OpenWrt-Internal", "spoofed-internal")
	req.Header.Set("Authorization", "Internal spoofed-secret")

	rec := httptest.NewRecorder()
	if !serveCGIRequest(rec, req, cgiDir) {
		t.Fatalf("expected /cgi-bin/probe to be handled directly by CGI handler")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from CGI probe, got %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"REMOTE_ADDR=10.0.0.141\n",
		"HTTP_X_REAL_IP=10.0.0.141\n",
		"HTTP_X_FORWARDED_FOR=\n",
		"HTTP_FORWARDED=\n",
		"HTTP_X_SESSION_TOKEN=0123456789abcdef0123456789abcdef\n",
		"HTTP_X_FIRMWARE_SIGNATURE=dGVzdC1zaWc=\n",
		"HTTP_X_OpenWrt_INTERNAL=\n",
		"HTTP_AUTHORIZATION=\n",
	} {
		if !containsSubstring(body, want) {
			t.Fatalf("expected %q in CGI output, got:\n%s", want, body)
		}
	}

	for _, badPath := range []string{"/cgi-bin/index.html", "/cgi-bin/../probe", "/cgi-bin/lib/auth_check.sh"} {
		badReq := httptest.NewRequest(http.MethodGet, "https://10.0.0.1"+badPath, nil)
		badRec := httptest.NewRecorder()
		if serveCGIRequest(badRec, badReq, cgiDir) {
			t.Fatalf("expected unsafe/static path %q to be rejected by CGI handler", badPath)
		}
	}
}

func containsSubstring(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
