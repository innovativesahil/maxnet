package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

const (
	securityPolicyFile   = "/etc/maxnet_security.json"
	uhttpdBackendOrigin  = "http://127.0.0.1:8080"
	certServeFile        = "/etc/uhttpd.crt"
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
		return "10.0.0.1"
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

func newUhttpdReverseProxy() http.Handler {
	target, _ := url.Parse(uhttpdBackendOrigin)
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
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
	mux.HandleFunc("/files/stream", handleFileStream)
	mux.HandleFunc("/files/zip", handleFileZip)
	mux.HandleFunc("/files/info", handleFileInfo)
	mux.HandleFunc("/files/transfer", handleFileTransfer)
	mux.HandleFunc("/files/session", handleFileSession)
	mux.HandleFunc("/files/hash", handleFileHash)
	mux.HandleFunc("/files/trash/list", handleFileTrashList)
	mux.HandleFunc("/files/trash/move", handleFileTrashMove)
	mux.HandleFunc("/files/trash/restore", handleFileTrashRestore)
	mux.HandleFunc("/files/trash/purge", handleFileTrashPurge)
	mux.HandleFunc("/files/share", handleFileShare)
	mux.HandleFunc("/s/", handlePublicShareDownload)
	mux.HandleFunc("/maxnet-root-ca.crt", func(w http.ResponseWriter, r *http.Request) {
		data, err := os.ReadFile(certServeFile)
		if err != nil || len(data) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", "attachment; filename=\"maxnet-root-ca.crt\"")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.Handle("/", proxy)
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
	}
	if sErr := srv80.Serve(ln80); sErr != nil {
		fmt.Fprintf(os.Stderr, "[MAXNET-WEB] HTTP :80 stopped: %v\n", sErr)
	}
}
