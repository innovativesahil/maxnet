package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	securityPolicyFile  = "/etc/maxnet_security.json"
	uhttpdBackendOrigin = "http://127.0.0.1:8080"
	cgiScriptRootDir    = "/www/cgi-bin"
	certServeFile       = "/etc/uhttpd.crt"
	webStaticRootDir    = "/www"
)

var (
	httpsListenerReady atomic.Bool
	cgiConcurrencySem  = make(chan struct{}, 64)
)

func isHTTPSRedirectEnabledOnDisk() bool {
	data, err := os.ReadFile(securityPolicyFile)
	if err != nil {
		// Default to HTTPS enabled when policy file has not been initialized yet
		return true
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return true
	}
	val, exists := doc["force_https"]
	if !exists {
		return true
	}
	if b, ok := val.(bool); ok {
		return b
	}
	return true
}

func isHTTPSReadyForRedirect() bool {
	if !httpsListenerReady.Load() {
		return false
	}
	if !isHTTPSRedirectEnabledOnDisk() {
		return false
	}
	_, err := getDynamicCertificate(nil)
	return err == nil
}

func hostWithoutPort(hostport string) string {
	h := strings.TrimSpace(hostport)
	if h == "" {
		return detectRouterLANIPv4()
	}
	if strings.HasPrefix(h, "[") {
		if end := strings.Index(h, "]"); end != -1 {
			return h[:end+1]
		}
		return h
	}
	if host, _, err := net.SplitHostPort(h); err == nil && host != "" {
		return host
	}
	return h
}

func sanitizeRedirectHost(hostport string) string {
	h := strings.TrimSpace(hostport)
	if i := strings.IndexAny(h, "\r\n\t "); i != -1 {
		h = h[:i]
	}
	raw := strings.Trim(hostWithoutPort(h), "[]")
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	clean := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '-' {
			clean = append(clean, c)
		}
	}
	res := string(clean)
	if res == "" {
		return detectRouterLANIPv4()
	}
	return res
}

func isLoopbackClientOrHost(r *http.Request) bool {
	ip := clientHostOnly(r.RemoteAddr)
	if ip == "127.0.0.1" || ip == "::1" {
		return true
	}
	h := strings.ToLower(strings.Trim(hostWithoutPort(r.Host), "[]"))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func shouldRedirectHTTPToHTTPS(r *http.Request) bool {
	if r == nil || r.TLS != nil {
		return false
	}
	if !isHTTPSReadyForRedirect() {
		return false
	}
	if isLoopbackClientOrHost(r) {
		return false
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/.well-known/acme-challenge/") || strings.HasPrefix(p, "/internal/") || strings.HasPrefix(p, "/s/") || p == "/openwrt-root-ca.crt" {
		return false
	}
	return true
}

func serveStaticWebAsset(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	reqPath := r.URL.Path
	isImmutable := false
	switch {
	case reqPath == "/" || reqPath == "/index.html":
		reqPath = "/index.html"
	case strings.HasPrefix(reqPath, "/assets/"):
		isImmutable = true
	case reqPath == "/favicon.svg" || reqPath == "/icons.svg" || reqPath == "/ttyd.html":
	default:
		return false
	}
	cleanRel := filepath.Clean(strings.TrimPrefix(reqPath, "/"))
	if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, string(filepath.Separator)+"..") {
		return false
	}
	fullPath := filepath.Join(webStaticRootDir, cleanRel)
	if !strings.HasPrefix(fullPath, webStaticRootDir+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return false
	}

	ext := strings.ToLower(filepath.Ext(fullPath))
	ct := ""
	switch ext {
	case ".js":
		ct = "application/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".svg":
		ct = "image/svg+xml"
	default:
		ct = mime.TypeByExtension(ext)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	etag := fmt.Sprintf(`"%x-%x"`, info.Size(), info.ModTime().Unix())
	w.Header().Set("ETag", etag)
	if isImmutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if reqPath == "/index.html" || reqPath == "/ttyd.html" {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	w.Header().Set("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}

	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		gzPath := fullPath + ".gz"
		if gzInfo, gzErr := os.Stat(gzPath); gzErr == nil && !gzInfo.IsDir() {
			if f, openErr := os.Open(gzPath); openErr == nil {
				defer f.Close()
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Length", fmt.Sprintf("%d", gzInfo.Size()))
				http.ServeContent(w, r, gzInfo.Name(), gzInfo.ModTime(), f)
				return true
			}
		}
	}

	f, openErr := os.Open(fullPath)
	if openErr != nil {
		return false
	}
	defer f.Close()
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

func newUhttpdReverseProxy() http.Handler {
	return newUhttpdReverseProxyTo(uhttpdBackendOrigin)
}

func newUhttpdReverseProxyTo(backendOrigin string) http.Handler {
	target, _ := url.Parse(backendOrigin)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = 100 * time.Millisecond
	proxy.Transport = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		DisableCompression:    true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 600 * time.Second,
	}
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origHost := req.Host
		clientIP := clientHostOnly(req.RemoteAddr)
		proto := "http"
		if req.TLS != nil {
			proto = "https"
		}
		origDirector(req)
		if origHost != "" {
			req.Host = origHost
		}
		req.Header.Del("X-Real-IP")
		req.Header.Del("X-Forwarded-For")
		req.Header.Del("Forwarded")
		if clientIP != "" {
			req.Header.Set("X-Real-IP", clientIP)
		}
		req.Header.Set("X-Forwarded-Proto", proto)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, "<!doctype html><html><body style=\"font-family:sans-serif;background:#0b0d12;color:#e5e7eb;padding:32px;\"><h2>OpenWrt Web Service Starting</h2><p>Local CGI backend (%s) is starting up. Retrying automatically...</p><script>setTimeout(function(){location.reload();},1500);</script></body></html>", backendOrigin)
	}
	return proxy
}

func isSafeCGIScriptName(name string) bool {
	if name == "" || name == "." || name == ".." || name == "index.html" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func serveCGIRequest(w http.ResponseWriter, r *http.Request, cgiDir string) bool {
	if !strings.HasPrefix(r.URL.Path, "/cgi-bin/") {
		return false
	}
	name := strings.TrimPrefix(r.URL.Path, "/cgi-bin/")
	if !isSafeCGIScriptName(name) {
		return false
	}
	scriptPath := filepath.Join(cgiDir, name)
	info, err := os.Stat(scriptPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return false
	}

	select {
	case cgiConcurrencySem <- struct{}{}:
		defer func() { <-cgiConcurrencySem }()
	default:
		http.Error(w, "Busy: too many concurrent CGI requests", http.StatusServiceUnavailable)
		return true
	}

	ctx, cancel := context.WithTimeout(r.Context(), 600*time.Second)
	defer cancel()
	r2 := r.Clone(ctx)
	r2.Header.Del("X-Real-IP")
	r2.Header.Del("X-Forwarded-For")
	r2.Header.Del("Forwarded")
	r2.Header.Del("X-OpenWrt-Internal")
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r2.Header.Get("Authorization"))), "internal ") {
		r2.Header.Del("Authorization")
	}
	clientIP := clientHostOnly(r.RemoteAddr)
	if clientIP != "" {
		r2.Header.Set("X-Real-IP", clientIP)
		r2.RemoteAddr = net.JoinHostPort(clientIP, "0")
	}
	proto := "http"
	if r.TLS != nil {
		proto = "https"
	}
	r2.Header.Set("X-Forwarded-Proto", proto)

	handler := &cgi.Handler{
		Path: scriptPath,
		Root: "/cgi-bin/" + name,
		Dir:  cgiDir,
		Env: []string{
			"PATH=/usr/sbin:/usr/bin:/sbin:/bin",
			"SCRIPT_FILENAME=" + scriptPath,
		},
	}
	handler.ServeHTTP(w, r2)
	return true
}

func buildUnifiedWebMux() *http.ServeMux {
	mux := http.NewServeMux()
	proxy := newUhttpdReverseProxy()

	mux.HandleFunc("/ws", handleWebSocket)
	mux.HandleFunc("/ws/terminal", handleTerminalWebSocket)
	registerStorageRoutes(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if serveStaticWebAsset(w, r) {
			return
		}
		if strings.HasPrefix(r.URL.Path, "/cgi-bin/") {
			if !serveCGIRequest(w, r, cgiScriptRootDir) {
				http.NotFound(w, r)
			}
			return
		}
		proxy.ServeHTTP(w, r)
	})
	return mux
}

func startUnifiedWebFrontends(tlsCfg *tls.Config) {
	mux := buildUnifiedWebMux()

	// 1. HTTPS Listener (:443) - Same origin for WebUI, WSS telemetry, and WSS PTY terminal
	ln443, err := net.Listen("tcp", ":443")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[OpenWrt-WEB] HTTPS :443 listen failed: %v\n", err)
	} else {
		httpsListenerReady.Store(true)
		fmt.Printf("[OpenWrt-WEB] Unified HTTPS + WSS listening on :443\n")
		tlsLn := tls.NewListener(ln443, tlsCfg)
		srv443 := &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       60 * time.Second,
			TLSConfig:         tlsCfg,
		}
		go func() {
			if sErr := srv443.Serve(tlsLn); sErr != nil {
				httpsListenerReady.Store(false)
				fmt.Fprintf(os.Stderr, "[OpenWrt-WEB] HTTPS :443 stopped: %v\n", sErr)
			}
		}()
	}

	// 2. HTTP Listener (:80) - Redirects to HTTPS when enabled & cert valid, otherwise serves UI directly
	ln80, err := net.Listen("tcp", ":80")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[OpenWrt-WEB] HTTP :80 listen failed: %v\n", err)
		return
	}
	fmt.Printf("[OpenWrt-WEB] HTTP entrypoint listening on :80\n")
	httpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldRedirectHTTPToHTTPS(r) {
			host := sanitizeRedirectHost(r.Host)
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			target := "https://" + host + r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		mux.ServeHTTP(w, r)
	})
	srv80 := &http.Server{
		Handler:           httpHandler,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if sErr := srv80.Serve(ln80); sErr != nil {
		fmt.Fprintf(os.Stderr, "[OpenWrt-WEB] HTTP :80 stopped: %v\n", sErr)
	}
}
