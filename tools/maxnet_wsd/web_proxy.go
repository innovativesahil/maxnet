package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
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
	certServeFile       = "/etc/uhttpd.crt"
	webStaticRootDir    = "/www"
)

var httpsListenerReady atomic.Bool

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
	if strings.HasPrefix(p, "/.well-known/acme-challenge/") || strings.HasPrefix(p, "/internal/") || strings.HasPrefix(p, "/s/") || p == "/maxnet-root-ca.crt" {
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
	target, _ := url.Parse(uhttpdBackendOrigin)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = 100 * time.Millisecond
	proxy.Transport = &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		DisableCompression:    true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 25 * time.Second,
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
		if clientIP != "" {
			req.Header.Set("X-Real-IP", clientIP)
			req.Header.Set("X-Forwarded-For", clientIP)
		}
		req.Header.Set("X-Forwarded-Proto", proto)
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, "<!doctype html><html><body style=\"font-family:sans-serif;background:#0b0d12;color:#e5e7eb;padding:32px;\"><h2>MAXNET Web Service Starting</h2><p>Local CGI backend (%s) is starting up. Retrying automatically...</p><script>setTimeout(function(){location.reload();},1500);</script></body></html>", uhttpdBackendOrigin)
	}
	return proxy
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
		proxy.ServeHTTP(w, r)
	})
	return mux
}

func startUnifiedWebFrontends(tlsCfg *tls.Config) {
	mux := buildUnifiedWebMux()

	// 1. HTTPS Listener (:443) - Same origin for WebUI, WSS telemetry, and WSS PTY terminal
	ln443, err := net.Listen("tcp", ":443")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[MAXNET-WEB] HTTPS :443 listen failed: %v\n", err)
	} else {
		httpsListenerReady.Store(true)
		fmt.Printf("[MAXNET-WEB] Unified HTTPS + WSS listening on :443\n")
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
				fmt.Fprintf(os.Stderr, "[MAXNET-WEB] HTTPS :443 stopped: %v\n", sErr)
			}
		}()
	}

	// 2. HTTP Listener (:80) - Redirects to HTTPS when enabled & cert valid, otherwise serves UI directly
	ln80, err := net.Listen("tcp", ":80")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[MAXNET-WEB] HTTP :80 listen failed: %v\n", err)
		return
	}
	fmt.Printf("[MAXNET-WEB] HTTP entrypoint listening on :80\n")
	httpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldRedirectHTTPToHTTPS(r) {
			target := "https://" + hostWithoutPort(r.Host) + r.URL.RequestURI()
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
		fmt.Fprintf(os.Stderr, "[MAXNET-WEB] HTTP :80 stopped: %v\n", sErr)
	}
}
