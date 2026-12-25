package main

import (
	"bytes"
	"compress/gzip"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var thumbDecodeSem = make(chan struct{}, 2)

func withTrustedStorageMutation(h http.HandlerFunc, jsonOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
		default:
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isTrustedStorageOrigin(r, origin) {
				http.Error(w, `{"status":"error","message":"Cross-origin mutation blocked"}`, http.StatusForbidden)
				return
			}
			if jsonOnly {
				ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
				if strings.HasPrefix(ct, "application/x-www-form-urlencoded") || strings.HasPrefix(ct, "text/plain") || strings.HasPrefix(ct, "multipart/form-data") {
					http.Error(w, `{"status":"error","message":"Unsupported cross-site form Content-Type"}`, http.StatusUnsupportedMediaType)
					return
				}
			}
		}
		h(w, r)
	}
}

// registerStorageRoutes mounts all Storage APIs, thumbnails, public shares, and TLS cert download on mux.
func registerStorageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/files/stream", handleFileStream)
	mux.HandleFunc("/files/zip", handleFileZip)
	mux.HandleFunc("/files/info", handleFileInfo)
	mux.HandleFunc("/files/transfer", withTrustedStorageMutation(handleFileTransfer, true))
	mux.HandleFunc("/files/session", withTrustedStorageMutation(handleFileSession, false))
	mux.HandleFunc("/files/hash", handleFileHash)
	mux.HandleFunc("/files/thumb", handleFileThumb)
	mux.HandleFunc("/files/trash/list", handleFileTrashList)
	mux.HandleFunc("/files/trash/move", withTrustedStorageMutation(handleFileTrashMove, true))
	mux.HandleFunc("/files/trash/restore", withTrustedStorageMutation(handleFileTrashRestore, true))
	mux.HandleFunc("/files/trash/purge", withTrustedStorageMutation(handleFileTrashPurge, true))
	mux.HandleFunc("/files/share", withTrustedStorageMutation(handleFileShare, true))
	mux.HandleFunc("/files/drives", handleFileDrives)
	mux.HandleFunc("/files/disk/rename", withTrustedStorageMutation(handleFileDiskRename, true))
	mux.HandleFunc("/files/disk/format", withTrustedStorageMutation(handleFileDiskFormat, true))
	mux.HandleFunc("/files/disk/eject", withTrustedStorageMutation(handleFileDiskEject, true))
	mux.HandleFunc("/files/disk/mount", withTrustedStorageMutation(handleFileDiskMount, true))
	mux.HandleFunc("/s/", handlePublicShareDownload)
	mux.HandleFunc("/openwrt-root-ca.crt", handleRootCACertDownload)
	mux.HandleFunc("/favicon.ico", handleStorageFavicon)
}

// handleStorageFavicon serves a lightweight inline SVG icon so login and share routes do not trigger 404 console errors.
func handleStorageFavicon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	const svgIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="8" fill="#1860e8"/><path d="M8 11a2 2 0 0 1 2-2h4.2l2 2H22a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2z" fill="#fff"/></svg>`
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(svgIcon))
	}
}

func handleRootCACertDownload(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(certServeFile)
	if err != nil || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", "attachment; filename=\"openwrt-root-ca.crt\"")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func isSandboxableDocument(name, contentType string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".html", ".htm", ".xhtml", ".shtml", ".svg", ".svgz", ".xml", ".xsl", ".xslt", ".mhtml", ".swf":
		return true
	}
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return strings.Contains(ct, "text/html") ||
		strings.Contains(ct, "image/svg") ||
		strings.Contains(ct, "application/xhtml") ||
		strings.Contains(ct, "application/xml") ||
		strings.Contains(ct, "text/xml") ||
		strings.Contains(ct, "x-shockwave-flash")
}

const userFileSandboxCSP = "sandbox allow-scripts allow-forms allow-downloads allow-popups"

func applyUserFileSandboxHeaders(w http.ResponseWriter, fileName, contentType string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if isSandboxableDocument(fileName, contentType) {
		// Isolate via opaque null origin (never allow-same-origin) while allowing interactive HTML/SVG scripts
		w.Header().Set("Content-Security-Policy", userFileSandboxCSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
}

func isBrowserHTMLRequest(r *http.Request) bool {
	ua := strings.ToLower(r.Header.Get("User-Agent"))
	accept := strings.ToLower(r.Header.Get("Accept"))
	switch r.Method {
	case "PROPFIND", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK", "PROPPATCH":
		return false
	}
	if strings.Contains(accept, "text/html") || strings.Contains(ua, "mozilla/") {
		return true
	}
	return r.Header.Get("Authorization") == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

func authorizeStorageProxyRequest(r *http.Request, cfg dufsDiskConfig) bool {
	if !cfg.Enabled {
		return false
	}
	if isFilesSessionValid(extractFilesSessionID(r)) {
		return true
	}
	if cfg.AllowOpen && isPrivateRequestClient(r) {
		return true
	}
	if cfg.User != "" && cfg.Pass != "" && !isBrowserHTMLRequest(r) {
		// Allow explicit Basic auth ONLY for non-browser WebDAV/CLI tools
		if u, p, ok := r.BasicAuth(); ok {
			uOk := subtle.ConstantTimeCompare([]byte(u), []byte(cfg.User)) == 1
			pOk := subtle.ConstantTimeCompare([]byte(p), []byte(cfg.Pass)) == 1
			return uOk && pOk
		}
	}
	return false
}

func setFilesSessionCookie(w http.ResponseWriter, r *http.Request, sid string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     "maxnet_files_sid",
		Value:    sid,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
}

func writeStorageLoginPage(w http.ResponseWriter, r *http.Request, errMsg string, loggedOut bool, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)

	notice := ""
	if errMsg != "" {
		notice = `<div class="notice is-err">` + html.EscapeString(errMsg) + `</div>`
	} else if loggedOut {
		notice = `<div class="notice is-ok">Signed out.</div>`
	}
	nextVal := r.URL.RequestURI()
	if strings.HasPrefix(nextVal, "/_auth/") || strings.HasPrefix(nextVal, "/logout") {
		nextVal = "/"
	}

	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>Personal Cloud</title>
<script>
(function(){
  try{
    var s=localStorage.getItem('maxnet_theme');
    var t=(s==='light'||s==='dark')?s:(window.matchMedia&&window.matchMedia('(prefers-color-scheme: light)').matches?'light':'dark');
    document.documentElement.setAttribute('data-theme',t);
  }catch(e){}
})();
</script>
<style>
  :root{--bg:#000000;--bg-grad:#0a1420;--panel:#0e1118;--input-bg:#07090e;--border:rgba(255,255,255,.12);--text:#f3f4f6;--muted:#9ca3af;--accent:#10b981;--btn-fg:#042f2e;--danger:#ef4444;--shadow:0 24px 60px rgba(0,0,0,.65);}
  html[data-theme="light"]{--bg:#f3f5f8;--bg-grad:#e5ebf3;--panel:#ffffff;--input-bg:#f8fafc;--border:#d4dce7;--text:#0f172a;--muted:#64748b;--accent:#059669;--btn-fg:#ffffff;--danger:#dc2626;--shadow:0 14px 36px rgba(15,23,42,.10);}
  *{box-sizing:border-box}
  body{margin:0;min-height:100dvh;display:flex;align-items:flex-start;justify-content:center;padding:max(28px,10vh) 16px 24px;background:radial-gradient(circle at top,var(--bg-grad),var(--bg) 62%%);color:var(--text);font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;transition:background .15s,color .15s}
  .card{width:100%%;max-width:360px;background:var(--panel);border:1px solid var(--border);border-radius:16px;padding:22px;box-shadow:var(--shadow)}
  .head{display:flex;align-items:center;justify-content:space-between;gap:10px;margin-bottom:18px}
  .brand{display:flex;align-items:center;gap:8px;font-weight:700;font-size:16px;letter-spacing:.01em}
  .dot{width:9px;height:9px;border-radius:999px;background:var(--accent);box-shadow:0 0 8px var(--accent)}
  .theme-btn{width:34px;height:34px;border-radius:999px;border:1px solid var(--border);background:var(--input-bg);color:var(--muted);display:inline-flex;align-items:center;justify-content:center;cursor:pointer;padding:0;flex-shrink:0}
  .theme-btn:hover{color:var(--text)}
  .theme-btn svg,.eye-btn svg{width:16px;height:16px;fill:none;stroke:currentColor;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}
  html[data-theme="light"] .icon-sun{display:none}
  html:not([data-theme="light"]) .icon-moon{display:none}
  .notice{padding:10px 12px;border-radius:10px;font-size:12.5px;margin-bottom:14px;border:1px solid var(--border)}
  .notice.is-err{background:rgba(239,68,68,.12);border-color:rgba(239,68,68,.4);color:#ef4444}
  .notice.is-ok{background:rgba(16,185,129,.12);border-color:rgba(16,185,129,.4);color:var(--accent)}
  label{display:block;font-size:11.5px;font-weight:600;color:var(--muted);margin-bottom:6px;text-transform:uppercase;letter-spacing:.04em}
  input{width:100%%;height:42px;padding:0 12px;border-radius:10px;border:1px solid var(--border);background:var(--input-bg);color:var(--text);font-size:15px;margin-bottom:14px;outline:none}
  input:focus{border-color:var(--accent)}
  .pw-wrap{position:relative;margin-bottom:16px}
  .pw-wrap input{margin-bottom:0;padding-right:42px}
  .eye-btn{position:absolute;top:50%%;right:6px;transform:translateY(-50%%);width:32px;height:32px;border:0;border-radius:8px;background:transparent;color:var(--muted);display:inline-flex;align-items:center;justify-content:center;cursor:pointer;padding:0}
  .eye-btn:hover{color:var(--text)}
  .submit-btn{width:100%%;height:42px;border:0;border-radius:10px;background:var(--accent);color:var(--btn-fg);font-weight:700;font-size:14px;cursor:pointer}
  .submit-btn:hover{filter:brightness(1.06)}
</style>
</head>
<body>
<div class="card">
  <div class="head">
    <div class="brand"><span class="dot"></span>Personal Cloud</div>
    <button type="button" class="theme-btn" id="loginThemeToggle" title="Toggle Theme" aria-label="Toggle Light or Dark Theme">
      <svg class="icon-moon" viewBox="0 0 24 24"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>
      <svg class="icon-sun" viewBox="0 0 24 24"><circle cx="12" cy="12" r="5"/><line x1="12" y1="1" x2="12" y2="3"/><line x1="12" y1="21" x2="12" y2="23"/><line x1="4.22" y1="4.22" x2="5.64" y2="5.64"/><line x1="18.36" y1="18.36" x2="19.78" y2="19.78"/><line x1="1" y1="12" x2="3" y2="12"/><line x1="21" y1="12" x2="23" y2="12"/><line x1="4.22" y1="19.78" x2="5.64" y2="18.36"/><line x1="18.36" y1="5.64" x2="19.78" y2="4.22"/></svg>
    </button>
  </div>
  %s
  <form method="POST" action="/_auth/login">
    <input type="hidden" name="next" value="%s">
    <label for="u">Username</label>
    <input id="u" name="username" type="text" autocomplete="username" required autofocus>
    <label for="p">Password</label>
    <div class="pw-wrap">
      <input id="p" name="password" type="password" autocomplete="current-password" required>
      <button type="button" class="eye-btn" id="pwToggleBtn" title="Show / Hide Password" aria-label="Show or Hide Password">
        <svg viewBox="0 0 24 24"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>
      </button>
    </div>
    <button type="submit" class="submit-btn">Login</button>
  </form>
</div>
<script>
(function(){
  var tBtn=document.getElementById('loginThemeToggle');
  if(tBtn){tBtn.addEventListener('click',function(){
    var c=document.documentElement.getAttribute('data-theme')||'dark';
    var n=c==='light'?'dark':'light';
    document.documentElement.setAttribute('data-theme',n);
    try{localStorage.setItem('maxnet_theme',n);}catch(e){}
  });}
  var pInp=document.getElementById('p');
  var eBtn=document.getElementById('pwToggleBtn');
  if(pInp&&eBtn){eBtn.addEventListener('click',function(){
    var show=pInp.type==='password';
    pInp.type=show?'text':'password';
    eBtn.setAttribute('aria-pressed',show?'true':'false');
  });}
})();
</script>
</body>
</html>`, notice, html.EscapeString(nextVal))
}

func isSafeAssetPrefix(p string) bool {
	return strings.HasPrefix(p, "/__dufs_v") || p == "/favicon.ico"
}

func isRealStorageFilePath(root, urlPath string) (string, os.FileInfo, bool) {
	if strings.HasSuffix(urlPath, "/") || urlPath == "" {
		return "", nil, false
	}
	unesc, err := url.PathUnescape(strings.TrimPrefix(urlPath, "/"))
	if err != nil {
		unesc = strings.TrimPrefix(urlPath, "/")
	}
	full, info, err := resolveSafeStorageFile(root, unesc)
	if err != nil || info == nil || info.IsDir() {
		return "", nil, false
	}
	return full, info, true
}

func detectRouterLANIPv4() string {
	if readMeshMode() == "repeater" {
		if raw, err := os.ReadFile("/tmp/maxnet_repeater_active_ip"); err == nil {
			if p := net.ParseIP(strings.TrimSpace(string(raw))); p != nil && p.To4() != nil {
				return p.To4().String()
			}
		}
		for _, sta := range findRepeaterSTAIfaces() {
			if ip := ifacePrimaryIPv4(sta); ip != "" {
				return ip
			}
		}
	}
	if ifc, err := net.InterfaceByName("br-lan"); err == nil {
		if addrs, err := ifc.Addrs(); err == nil {
			for _, a := range addrs {
				if ipnet, ok := a.(*net.IPNet); ok {
					v4 := ipnet.IP.To4()
					if v4 != nil && !v4.IsLoopback() && v4.String() != "10.0.0.254" && v4.String() != "192.168.100.254" && v4.String() != "192.168.254.1" {
						return v4.String()
					}
				}
			}
		}
	}
	if out, err := exec.Command("uci", "-q", "get", "network.lan.ipaddr").Output(); err == nil {
		for _, tok := range strings.Fields(string(out)) {
			ip := strings.SplitN(tok, "/", 2)[0]
			if parsed := net.ParseIP(ip); parsed != nil && parsed.To4() != nil && parsed.To4().String() != "192.168.254.1" {
				return parsed.To4().String()
			}
		}
	}
	return "192.168.100.1"
}

func isGlobalUnicastPublicIPv6(ip net.IP) bool {
	if ip == nil || ip.To4() != nil {
		return false
	}
	v6 := ip.To16()
	if v6 == nil || v6.IsLoopback() || v6.IsUnspecified() || v6.IsLinkLocalUnicast() || v6.IsLinkLocalMulticast() || v6.IsMulticast() || v6.IsPrivate() {
		return false
	}
	// Restrict to IANA Global Unicast range 2000::/3
	return (v6[0] & 0xe0) == 0x20
}

func interfaceGlobalPublicIPv6(ifaceName string) string {
	ifc, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return ""
	}
	if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
		return ""
	}
	addrs, err := ifc.Addrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && isGlobalUnicastPublicIPv6(ipnet.IP) {
			return ipnet.IP.String()
		}
	}
	return ""
}

func detectRouterPublicIPv6() string {
	// Prefer active default WAN or repeater STA interfaces first, then br-lan, then any non-tunnel interface.
	if raw, err := os.ReadFile("/proc/net/ipv6_route"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 10 && fields[0] == "00000000000000000000000000000000" && fields[1] == "00" {
				dev := fields[len(fields)-1]
				if dev != "" && dev != "lo" && !strings.HasPrefix(dev, "tailscale") && !strings.HasPrefix(dev, "tun") {
					if v6 := interfaceGlobalPublicIPv6(dev); v6 != "" {
						return v6
					}
				}
			}
		}
	}
	for _, sta := range findRepeaterSTAIfaces() {
		if v6 := interfaceGlobalPublicIPv6(sta.Name); v6 != "" {
			return v6
		}
	}
	for _, pref := range []string{"usb0", "wan", "br-lan"} {
		if v6 := interfaceGlobalPublicIPv6(pref); v6 != "" {
			return v6
		}
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 {
				continue
			}
			if strings.HasPrefix(ifc.Name, "tailscale") || strings.HasPrefix(ifc.Name, "tun") || strings.HasPrefix(ifc.Name, "tap") {
				continue
			}
			if v6 := interfaceGlobalPublicIPv6(ifc.Name); v6 != "" {
				return v6
			}
		}
	}
	return ""
}

func storageBackendPort(publicPort int) int {
	if publicPort <= 0 {
		publicPort = 5000
	}
	sshPort := getActiveSSHPort()
	bp := publicPort + 1
	for bp == 80 || bp == 443 || bp == 7681 || bp == 7682 || bp == 8080 || bp == 15600 || bp == sshPort || bp > 65535 {
		if bp > 65535 {
			bp = 18501
			break
		}
		bp += 10
	}
	return bp
}

func newDufsReverseProxy() http.Handler {
	getBackendURL := func() *url.URL {
		cfg := loadDufsDiskConfig()
		u, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", storageBackendPort(cfg.Port)))
		return u
	}
	proxy := &httputil.ReverseProxy{
		FlushInterval: 50 * time.Millisecond,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			DisableCompression:    true,
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
		Director: func(req *http.Request) {
			cfg := loadDufsDiskConfig()
			target := getBackendURL()
			origHost := req.Host
			clientIP := clientHostOnly(req.RemoteAddr)
			proto := "http"
			if req.TLS != nil {
				proto = "https"
			}
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			if origHost != "" {
				req.Host = origHost
			}
			if clientIP != "" {
				req.Header.Set("X-Real-IP", clientIP)
				req.Header.Set("X-Forwarded-For", clientIP)
			}
			req.Header.Set("X-Forwarded-Proto", proto)
			if cfg.User != "" && cfg.Pass != "" {
				creds := base64.StdEncoding.EncodeToString([]byte(cfg.User + ":" + cfg.Pass))
				req.Header.Set("Authorization", "Basic "+creds)
			} else {
				req.Header.Del("Authorization")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			// Prevent browser native Basic Auth prompts & leaks
			resp.Header.Del("WWW-Authenticate")
			if resp.Request != nil && (resp.Request.Method == http.MethodGet || resp.Request.Method == http.MethodHead) {
				root := resolveActiveStorageRoot()
				if _, info, ok := isRealStorageFilePath(root, resp.Request.URL.Path); ok && !isSafeAssetPrefix(resp.Request.URL.Path) {
					ct := resp.Header.Get("Content-Type")
					if ct == "" {
						ct = detectStreamContentType(info.Name())
					}
					resp.Header.Set("X-Content-Type-Options", "nosniff")
					if isSandboxableDocument(info.Name(), ct) {
						resp.Header.Set("Content-Security-Policy", userFileSandboxCSP)
						resp.Header.Set("Referrer-Policy", "no-referrer")
					}
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprintf(w, `<!doctype html><html><body style="font-family:sans-serif;background:#090b10;color:#e5e7eb;padding:32px;"><h2>OpenWrt Storage Service Starting</h2><p>Local storage engine is initializing. Reloading shortly...</p><script>setTimeout(function(){location.reload();},1200);</script></body></html>`)
		},
	}
	return proxy
}

type dufsGzipAssetEntry struct {
	modTime time.Time
	rawLen  int
	gz      []byte
}

var (
	dufsGzipMu    sync.Mutex
	dufsGzipCache = map[string]dufsGzipAssetEntry{}
)

func serveDufsFastStaticAsset(w http.ResponseWriter, r *http.Request) bool {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || !strings.HasPrefix(r.URL.Path, "/__dufs_v") {
		return false
	}
	idx := strings.Index(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if idx < 0 {
		return false
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/")[idx:], "/")
	switch rel {
	case "index.js", "index.css", "editor.js", "qr.js":
	default:
		return false
	}
	fullPath := filepath.Join("/www/dufs-assets", rel)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return false
	}
	ct := "application/javascript; charset=utf-8"
	if strings.HasSuffix(rel, ".css") {
		ct = "text/css; charset=utf-8"
	}
	etag := fmt.Sprintf(`"%x-%x"`, info.Size(), info.ModTime().Unix())
	w.Header().Set("Content-Type", ct)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		dufsGzipMu.Lock()
		ent, ok := dufsGzipCache[fullPath]
		if !ok || !ent.modTime.Equal(info.ModTime()) || ent.rawLen != int(info.Size()) {
			raw, rErr := os.ReadFile(fullPath)
			if rErr == nil {
				var buf bytes.Buffer
				gzw := gzip.NewWriter(&buf)
				if _, wErr := gzw.Write(raw); wErr == nil && gzw.Close() == nil {
					ent = dufsGzipAssetEntry{modTime: info.ModTime(), rawLen: len(raw), gz: buf.Bytes()}
					dufsGzipCache[fullPath] = ent
					ok = true
				}
			}
		}
		dufsGzipMu.Unlock()
		if ok && len(ent.gz) > 0 {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(len(ent.gz)))
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(ent.gz)
			}
			return true
		}
	}
	http.ServeFile(w, r, fullPath)
	return true
}

func buildStorageProxyMux() http.Handler {
	mux := http.NewServeMux()
	registerStorageRoutes(mux)
	dufsProxy := newDufsReverseProxy()

	mux.HandleFunc("/_auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			loggedOut := r.URL.Query().Get("logged_out") == "1"
			writeStorageLoginPage(w, r, "", loggedOut, http.StatusOK)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clientIP := clientHostOnly(r.RemoteAddr)
		if isFilesLoginRateLimited(clientIP) {
			writeStorageLoginPage(w, r, "Too many failed attempts. Wait 60 seconds and try again.", false, http.StatusTooManyRequests)
			return
		}
		_ = r.ParseForm()
		user := strings.TrimSpace(r.FormValue("username"))
		pass := r.FormValue("password")
		nextPath := r.FormValue("next")
		if !strings.HasPrefix(nextPath, "/") || strings.HasPrefix(nextPath, "//") || strings.Contains(nextPath, "\\") {
			nextPath = "/"
		}
		cfg := loadDufsDiskConfig()
		uOk := subtle.ConstantTimeCompare([]byte(user), []byte(cfg.User)) == 1
		pOk := subtle.ConstantTimeCompare([]byte(pass), []byte(cfg.Pass)) == 1
		if !cfg.Enabled || cfg.User == "" || cfg.Pass == "" || !uOk || !pOk {
			recordFilesLoginFail(clientIP)
			writeStorageLoginPage(w, r, "Invalid username or password.", false, http.StatusUnauthorized)
			return
		}
		clearFilesLoginFail(clientIP)
		sid := issueFilesSession()
		setFilesSessionCookie(w, r, sid, 12*3600)
		http.Redirect(w, r, nextPath, http.StatusSeeOther)
	})

	mux.HandleFunc("/_auth/quick", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cfg := loadDufsDiskConfig()
		if !cfg.Enabled {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<!doctype html><html><body style="font-family:sans-serif;background:#090b10;color:#e5e7eb;padding:32px;"><h2>OpenWrt USB Storage Paused</h2><p>Enable Storage Sharing in OpenWrt Router Settings to browse files.</p></body></html>`))
			return
		}
		clientIP := clientHostOnly(r.RemoteAddr)
		if isFilesLoginRateLimited(clientIP) {
			writeStorageLoginPage(w, r, "Too many failed attempts. Wait 60 seconds and try again.", false, http.StatusTooManyRequests)
			return
		}
		nextPath := r.URL.Query().Get("next")
		if !strings.HasPrefix(nextPath, "/") || strings.HasPrefix(nextPath, "//") || strings.Contains(nextPath, "\\") {
			nextPath = "/"
		}
		tok := strings.TrimSpace(r.URL.Query().Get("t"))
		exp := strings.TrimSpace(cfg.QuickToken)
		if !cfg.HasAuth || len(exp) < 16 || len(tok) != len(exp) || subtle.ConstantTimeCompare([]byte(tok), []byte(exp)) != 1 {
			recordFilesLoginFail(clientIP)
			writeStorageLoginPage(w, r, "Quick login link expired or invalid. Sign in with username and password.", false, http.StatusUnauthorized)
			return
		}
		clearFilesLoginFail(clientIP)
		sid := issueFilesSession()
		setFilesSessionCookie(w, r, sid, 12*3600)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, nextPath, http.StatusSeeOther)
	})

	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		revokeFilesSession(extractFilesSessionID(r))
		setFilesSessionCookie(w, r, "", -1)
		if r.Method == http.MethodPost && strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(`{"status":"ok","message":"Signed out"}`))
			return
		}
		http.Redirect(w, r, "/_auth/login?logged_out=1", http.StatusSeeOther)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cfg := loadDufsDiskConfig()
		if !cfg.Enabled {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<!doctype html><html><body style="font-family:sans-serif;background:#090b10;color:#e5e7eb;padding:32px;"><h2>OpenWrt USB Storage Paused</h2><p>Enable Storage Sharing in OpenWrt Router Settings to browse files.</p></body></html>`))
			return
		}
		if serveDufsFastStaticAsset(w, r) {
			return
		}
		if (!isSafeAssetPrefix(r.URL.Path) || (r.Method != http.MethodGet && r.Method != http.MethodHead)) && !authorizeStorageProxyRequest(r, cfg) {
			if !isBrowserHTMLRequest(r) {
				w.Header().Set("WWW-Authenticate", `Basic realm="OpenWrt Storage"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			writeStorageLoginPage(w, r, "", r.URL.Query().Get("logged_out") == "1", http.StatusUnauthorized)
			return
		}
		root := resolveActiveStorageRoot()
		if blockMsg, blocked := checkContainerRootMutationBlocked(r, root); blocked {
			http.Error(w, blockMsg, http.StatusForbidden)
			return
		}
		dufsProxy.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
		default:
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !isTrustedStorageOrigin(r, origin) {
				http.Error(w, `{"status":"error","message":"Cross-origin mutation blocked"}`, http.StatusForbidden)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func handleFileThumb(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, `{"status":"error","message":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	if !authorizeDufsOrSessionRequest(r) {
		http.Error(w, `{"status":"error","message":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}

	root := resolveActiveStorageRoot()
	targetPath, info, err := resolveSafeStorageFile(root, r.URL.Query().Get("path"))
	if err != nil || info == nil {
		http.NotFound(w, r)
		return
	}

	ext := strings.ToLower(filepath.Ext(info.Name()))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		http.Error(w, "Unsupported thumbnail format", http.StatusUnsupportedMediaType)
		return
	}
	if info.Size() > 24*1024*1024 {
		http.Error(w, "Image too large for thumbnail", http.StatusRequestEntityTooLarge)
		return
	}

	etag := fmt.Sprintf(`W/"%x-%x"`, info.Size(), info.ModTime().UnixNano())
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	thumbDecodeSem <- struct{}{}
	defer func() { <-thumbDecodeSem }()

	f, err := os.Open(targetPath)
	if err != nil {
		http.Error(w, "Unable to open image", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	imgCfg, _, cfgErr := image.DecodeConfig(f)
	if cfgErr != nil || imgCfg.Width <= 0 || imgCfg.Height <= 0 || imgCfg.Width > 6000 || imgCfg.Height > 6000 || int64(imgCfg.Width)*int64(imgCfg.Height) > 16000000 {
		ct := mime.TypeByExtension(ext)
		if ct == "" {
			ct = "application/octet-stream"
		}
		_, _ = f.Seek(0, 0)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=1800")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return
	}
	_, _ = f.Seek(0, 0)
	srcImg, _, err := image.Decode(f)
	if err != nil {
		// Fallback to raw image with nosniff if progressive/CMYK decode unsupported by stdlib
		ct := mime.TypeByExtension(ext)
		if ct == "" {
			ct = "application/octet-stream"
		}
		_, _ = f.Seek(0, 0)
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=1800")
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return
	}

	thumb := resizeImageMaxDim(srcImg, 280)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, thumb, &jpeg.Options{Quality: 74}); err != nil {
		http.Error(w, "Encode error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", out.Len()))
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(out.Bytes())
}

func resizeImageMaxDim(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 || (w <= maxDim && h <= maxDim) {
		return src
	}
	var dstW, dstH int
	if w >= h {
		dstW = maxDim
		dstH = (h * maxDim) / w
	} else {
		dstH = maxDim
		dstW = (w * maxDim) / h
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + (y*h)/dstH
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + (x*w)/dstW
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func startStorageProxy(tlsCfg *tls.Config) {
	mux := buildStorageProxyMux()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldRedirectHTTPToHTTPS(r) {
			cfg := loadDufsDiskConfig()
			p := cfg.Port
			if p <= 0 {
				p = 5000
			}
			hostOnly := sanitizeRedirectHost(r.Host)
			target := "https://" + net.JoinHostPort(hostOnly, strconv.Itoa(p)) + r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		mux.ServeHTTP(w, r)
	})

	var (
		mu         sync.Mutex
		activePort int
		launching  bool
		activeSrv  *http.Server
	)

	launch := func(port int) {
		defer func() {
			mu.Lock()
			launching = false
			mu.Unlock()
		}()
		addr := fmt.Sprintf(":%d", port)
		var ln net.Listener
		var err error
		for attempt := 0; attempt < 6; attempt++ {
			ln, err = net.Listen("tcp", addr)
			if err == nil {
				break
			}
			time.Sleep(1 * time.Second)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "[OpenWrt-STORAGE] Proxy %s listen failed: %v\n", addr, err)
			return
		}
		srv := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       60 * time.Second,
			TLSConfig:         tlsCfg,
		}
		mu.Lock()
		activePort = port
		activeSrv = srv
		launching = false
		mu.Unlock()
		fmt.Printf("[OpenWrt-STORAGE] Unified TLS+Auth Storage Proxy listening on %s\n", addr)
		if sErr := srv.Serve(&dualTLSListener{Listener: ln, tlsCfg: tlsCfg}); sErr != nil && sErr != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "[OpenWrt-STORAGE] Proxy %s stopped: %v\n", addr, sErr)
			mu.Lock()
			if activeSrv == srv {
				activePort = 0
				activeSrv = nil
			}
			mu.Unlock()
		}
	}

	for {
		cfg := loadDufsDiskConfig()
		targetPort := cfg.Port
		if targetPort <= 0 {
			targetPort = 5000
		}
		mu.Lock()
		curPort := activePort
		curSrv := activeSrv
		alreadyLaunching := launching
		if curPort != targetPort && !alreadyLaunching {
			launching = true
			mu.Unlock()
			if curSrv != nil {
				_ = curSrv.Close()
			}
			go launch(targetPort)
		} else {
			mu.Unlock()
		}
		time.Sleep(2 * time.Second)
	}
}
