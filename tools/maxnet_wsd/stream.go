package main

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const streamChunkWindowBytes int64 = 2 * 1024 * 1024 // 2 MiB chunk window for progressive range streaming

var (
	streamProcMountsPath       = "/proc/mounts"
	streamDufsConfPath         = "/etc/dufs.json"
	streamTokenValidator       = isTokenValid
	maxZipTotalBytes     int64 = 512 * 1024 * 1024 // 512 MiB safe selection cap on embedded router
	maxZipFileCount            = 5000
)

type dufsDiskConfig struct {
	Enabled     bool   `json:"enabled"`
	Port        int    `json:"port"`
	Path        string `json:"path"`
	CustomPath  bool   `json:"custom_path"`
	ForceLocal  bool   `json:"force_local"`
	AllowUpload *bool  `json:"allow_upload"`
	AllowDelete *bool  `json:"allow_delete"`
	User        string `json:"user"`
	Pass        string `json:"pass"`
	QuickToken  string `json:"quick_token"`
	HasAuth     bool   `json:"has_auth"`
	AllowOpen   bool   `json:"allow_open"`
}

type zipTicketEntry struct {
	Items   []string
	Name    string
	Expires time.Time
}

const maxFilesLoginFailsPerMin = 10

var (
	zipTicketMu    sync.Mutex
	zipTickets     = map[string]zipTicketEntry{}
	filesSessionMu sync.Mutex
	filesSessions  = map[string]time.Time{}
	filesFailMu    sync.Mutex
	filesFailByIP  = map[string][]time.Time{}
	dufsCfgMu      sync.RWMutex
	dufsCfgPath    string
	dufsCfgModNS   int64
	dufsCfgCached  dufsDiskConfig
)

func loadDufsDiskConfig() dufsDiskConfig {
	path := streamDufsConfPath
	info, statErr := os.Stat(path)
	if statErr == nil {
		modNS := info.ModTime().UnixNano()
		dufsCfgMu.RLock()
		if dufsCfgPath == path && dufsCfgModNS == modNS && dufsCfgCached.Path != "" {
			cached := dufsCfgCached
			dufsCfgMu.RUnlock()
			return cached
		}
		dufsCfgMu.RUnlock()
	}

	cfg := dufsDiskConfig{Port: 5000, Path: "/mnt/storage"}
	data, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.Port <= 0 {
		cfg.Port = 5000
	}
	if strings.TrimSpace(cfg.Path) == "" {
		cfg.Path = "/mnt/storage"
	}

	if statErr == nil {
		dufsCfgMu.Lock()
		dufsCfgPath = path
		dufsCfgModNS = info.ModTime().UnixNano()
		dufsCfgCached = cfg
		dufsCfgMu.Unlock()
	}
	return cfg
}

func isTrustedStorageOrigin(r *http.Request, origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	reqHost := strings.ToLower(strings.TrimSpace(r.Host))
	origHost := strings.ToLower(strings.TrimSpace(u.Host))
	if reqHost != "" && origHost == reqHost {
		return true
	}
	reqName := strings.ToLower(strings.Trim(hostWithoutPort(r.Host), "[]"))
	origName := strings.ToLower(strings.Trim(hostWithoutPort(u.Host), "[]"))
	if reqName == "" || origName != reqName {
		return false
	}
	// Same router hostname/IP across router WebUI/Share/Storage ports
	_, origPort, errP := net.SplitHostPort(origHost)
	if errP != nil {
		return true
	}
	cfg := loadDufsDiskConfig()
	return origPort == "80" || origPort == "443" || origPort == "7682" || origPort == fmt.Sprintf("%d", cfg.Port)
}

func applyStorageCORS(w http.ResponseWriter, r *http.Request, methods string) {
	w.Header().Set("Vary", "Origin")
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" && isTrustedStorageOrigin(r, origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Set("Access-Control-Allow-Methods", methods)
		w.Header().Set("Access-Control-Allow-Headers", "Range, Authorization, X-Session-Token, X-Files-Token, Content-Type")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length, Content-Disposition")
	}
}

func extractStreamToken(r *http.Request) string {
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
		return tok
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		low := strings.ToLower(auth)
		if strings.HasPrefix(low, "bearer ") {
			if tok := strings.TrimSpace(auth[7:]); tok != "" {
				return tok
			}
		} else if !strings.HasPrefix(low, "basic ") {
			return auth
		}
	}
	if tok := strings.TrimSpace(r.Header.Get("X-Session-Token")); tok != "" {
		return tok
	}
	for _, name := range []string{"maxnet_token", "token"} {
		if c, err := r.Cookie(name); err == nil && strings.TrimSpace(c.Value) != "" {
			return strings.TrimSpace(c.Value)
		}
	}
	return ""
}

func clientHostOnly(remoteAddr string) string {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	return strings.Trim(host, "[]")
}

func isPrivateClientAddr(remoteAddr string) bool {
	ip := net.ParseIP(clientHostOnly(remoteAddr))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func isStrictPrivateNotLoopback(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// isPrivateRequestClient checks LAN-only eligibility for Guest Open (allow_open),
// strictly rejecting external traffic proxied through Tailscale Funnel or reverse proxies.
func isPrivateRequestClient(r *http.Request) bool {
	if r == nil || !isPrivateClientAddr(r.RemoteAddr) {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Tailscale-Funnel-Request")) != "" {
		return false
	}
	if strings.TrimSpace(r.Header.Get("Tailscale-User-Login")) != "" {
		return false
	}
	remoteIP := net.ParseIP(clientHostOnly(r.RemoteAddr))
	if remoteIP != nil && remoteIP.IsLoopback() {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			for _, part := range strings.Split(xff, ",") {
				p := net.ParseIP(strings.Trim(strings.TrimSpace(part), "[]"))
				if !isStrictPrivateNotLoopback(p) {
					return false
				}
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-Ip")); xri != "" {
			p := net.ParseIP(strings.Trim(xri, "[]"))
			if !isStrictPrivateNotLoopback(p) {
				return false
			}
		}
	}
	return true
}

func extractFilesSessionID(r *http.Request) string {
	if tok := strings.TrimSpace(r.Header.Get("X-Files-Token")); tok != "" {
		return tok
	}
	if ft := strings.TrimSpace(r.URL.Query().Get("ft")); ft != "" {
		return ft
	}
	if c, err := r.Cookie("maxnet_files_sid"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func issueFilesSession() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	sid := hex.EncodeToString(raw[:])
	now := time.Now()
	filesSessionMu.Lock()
	for k, exp := range filesSessions {
		if now.After(exp) {
			delete(filesSessions, k)
		}
	}
	filesSessions[sid] = now.Add(12 * time.Hour)
	filesSessionMu.Unlock()
	return sid
}

func isFilesSessionValid(sid string) bool {
	if sid == "" {
		return false
	}
	now := time.Now()
	filesSessionMu.Lock()
	defer filesSessionMu.Unlock()
	exp, ok := filesSessions[sid]
	if !ok {
		return false
	}
	if now.After(exp) {
		delete(filesSessions, sid)
		return false
	}
	return true
}

func revokeFilesSession(sid string) {
	if sid == "" {
		return
	}
	filesSessionMu.Lock()
	delete(filesSessions, sid)
	filesSessionMu.Unlock()
}

func isFilesLoginRateLimited(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)
	filesFailMu.Lock()
	defer filesFailMu.Unlock()
	prev := filesFailByIP[ip]
	var active []time.Time
	for _, ts := range prev {
		if ts.After(cutoff) {
			active = append(active, ts)
		}
	}
	if len(active) == 0 {
		delete(filesFailByIP, ip)
		return false
	}
	filesFailByIP[ip] = active
	return len(active) >= maxFilesLoginFailsPerMin
}

func recordFilesLoginFail(ip string) {
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)
	filesFailMu.Lock()
	defer filesFailMu.Unlock()
	prev := filesFailByIP[ip]
	var active []time.Time
	for _, ts := range prev {
		if ts.After(cutoff) {
			active = append(active, ts)
		}
	}
	active = append(active, now)
	filesFailByIP[ip] = active
}

func clearFilesLoginFail(ip string) {
	filesFailMu.Lock()
	delete(filesFailByIP, ip)
	filesFailMu.Unlock()
}

func authorizeDufsOrSessionRequest(r *http.Request) bool {
	if streamTokenValidator(extractStreamToken(r)) {
		return true
	}
	cfg := loadDufsDiskConfig()
	if !cfg.Enabled {
		return false
	}
	if isFilesSessionValid(extractFilesSessionID(r)) {
		return true
	}
	if cfg.AllowOpen && isPrivateRequestClient(r) {
		return true
	}
	if cfg.User != "" && cfg.Pass != "" {
		u, p, ok := r.BasicAuth()
		if !ok {
			return false
		}
		uOk := subtle.ConstantTimeCompare([]byte(u), []byte(cfg.User)) == 1
		pOk := subtle.ConstantTimeCompare([]byte(p), []byte(cfg.Pass)) == 1
		return uOk && pOk
	}
	return false
}

func handleFileSession(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, POST, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet {
		ok := authorizeDufsOrSessionRequest(r)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":"error","authenticated":false,"message":"Authentication required"}`))
			return
		}
		cfg := loadDufsDiskConfig()
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":        "ok",
			"authenticated": true,
			"user":          cfg.User,
		})
		return
	}
	if r.Method == http.MethodDelete {
		revokeFilesSession(extractFilesSessionID(r))
		http.SetCookie(w, &http.Cookie{
			Name:     "maxnet_files_sid",
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			Secure:   r.TLS != nil,
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","message":"Session cleared"}`))
		return
	}
	if r.Method != http.MethodPost {
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	clientIP := clientHostOnly(r.RemoteAddr)
	if isFilesLoginRateLimited(clientIP) {
		writeZipJSONError(w, http.StatusTooManyRequests, "Too many failed storage login attempts. Try again in 60 seconds.")
		return
	}

	cfg := loadDufsDiskConfig()
	if !cfg.Enabled || cfg.User == "" || cfg.Pass == "" {
		writeZipJSONError(w, http.StatusForbidden, "Storage credentials not configured")
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		if u, p, ok := r.BasicAuth(); ok {
			req.Username = u
			req.Password = p
		} else {
			writeZipJSONError(w, http.StatusBadRequest, "Invalid login payload")
			return
		}
	}

	uOk := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Username)), []byte(cfg.User)) == 1
	pOk := subtle.ConstantTimeCompare([]byte(req.Password), []byte(cfg.Pass)) == 1
	if !uOk || !pOk {
		recordFilesLoginFail(clientIP)
		writeZipJSONError(w, http.StatusUnauthorized, "Invalid storage username or password")
		return
	}

	clearFilesLoginFail(clientIP)
	sid := issueFilesSession()
	http.SetCookie(w, &http.Cookie{
		Name:     "maxnet_files_sid",
		Value:    sid,
		Path:     "/",
		MaxAge:   12 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		"user":   cfg.User,
		"token":  sid,
	})
}

func isSystemRiskPath(p string) bool {
	c := filepath.Clean(strings.TrimSpace(p))
	if c == "/" || c == "/tmp" || strings.HasPrefix(c, "/tmp/") {
		return true
	}
	for _, pref := range []string{"/etc", "/www", "/usr", "/bin", "/sbin", "/lib", "/overlay", "/rom", "/proc", "/sys", "/dev"} {
		if c == pref || strings.HasPrefix(c, pref+"/") {
			return true
		}
	}
	return false
}

func isRootSystemDir(p string) bool {
	return filepath.Clean(strings.TrimSpace(p)) == "/"
}

func findMountFsTypeForPath(target string) (mountedExternal bool, fsType string) {
	c := filepath.Clean(target)
	bestLen := -1
	bestFs := ""
	bestMount := ""
	if f, err := os.Open(streamProcMountsPath); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 3 {
				continue
			}
			mp := filepath.Clean(fields[1])
			if c == mp || mp == "/" || strings.HasPrefix(c, mp+"/") {
				if len(mp) > bestLen {
					bestLen = len(mp)
					bestFs = fields[2]
					bestMount = mp
				}
			}
		}
	}
	return isAllowedStorageMount(bestMount), bestFs
}

func resolveMountDetails() (mountPath string, mounted bool, fsType string) {
	cfg := loadDufsDiskConfig()
	cfgPath := filepath.Clean(strings.TrimSpace(cfg.Path))
	if cfgPath == "" || cfgPath == "." || cfgPath == "/mnt/pendrive" {
		cfgPath = storageContainerRoot
	}
	explicitCustom := cfg.CustomPath && cfgPath != storageContainerRoot && cfgPath != "/mnt/pendrive"
	if explicitCustom {
		if info, stErr := os.Stat(cfgPath); stErr == nil && info.IsDir() {
			isExt, fst := findMountFsTypeForPath(cfgPath)
			return cfgPath, isExt, fst
		}
	}
	if containerDrives := listMountedContainerDrives(storageContainerRoot); len(containerDrives) > 0 {
		firstFS := "multi"
		if len(containerDrives) == 1 {
			for _, m := range containerDrives {
				firstFS = m.FSType
				break
			}
		}
		return storageContainerRoot, true, firstFS
	}
	if isDirectBlockMountAt(storageContainerRoot) {
		_, fst := findMountFsTypeForPath(storageContainerRoot)
		return storageContainerRoot, true, fst
	}
	for _, r := range parseProcMountsRows() {
		if isAllowedStorageMount(r.Mount) {
			if info, stErr := os.Stat(r.Mount); stErr == nil && info.IsDir() {
				return r.Mount, true, r.FSType
			}
		}
	}
	_, fst := findMountFsTypeForPath(cfgPath)
	if filepath.Clean(cfgPath) == filepath.Clean(storageContainerRoot) && !isDirectBlockMountAt(storageContainerRoot) {
		fst = "none"
	}
	return cfgPath, false, fst
}

func resolveActiveStorageRoot() string {
	mp, _, _ := resolveMountDetails()
	return mp
}

func isAllowedStorageMount(mp string) bool {
	if mp == "/mnt/pendrive" || mp == "/mnt/storage" || strings.HasPrefix(mp, "/mnt/storage/") {
		return true
	}
	if strings.HasPrefix(mp, "/mnt/sd") && len(mp) >= len("/mnt/sda") {
		ch := mp[len("/mnt/sd")]
		return ch >= 'a' && ch <= 'z'
	}
	return false
}

func resolveSafeStorageEntry(root, relPath string, requireFile bool) (string, string, os.FileInfo, error) {
	cleanedRel := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	cleanedRel = strings.TrimLeft(cleanedRel, "/")
	cleanedRel = strings.TrimRight(cleanedRel, "/")
	if cleanedRel == "" || cleanedRel == "." {
		return "", "", nil, fmt.Errorf("missing path")
	}
	var cleanSegs []string
	for _, seg := range strings.Split(cleanedRel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." || seg == maxnetTrashDirName {
			return "", "", nil, fmt.Errorf("invalid path segment")
		}
		cleanSegs = append(cleanSegs, seg)
	}
	if len(cleanSegs) == 0 {
		return "", "", nil, fmt.Errorf("missing path")
	}
	normRel := strings.Join(cleanSegs, "/")

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", nil, err
	}
	if evalRoot, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = evalRoot
	}
	joined := filepath.Join(absRoot, filepath.FromSlash(normRel))
	if evalTarget, evalErr := filepath.EvalSymlinks(joined); evalErr == nil {
		joined = evalTarget
	} else {
		joined = filepath.Clean(joined)
	}
	relCheck, err := filepath.Rel(absRoot, joined)
	if err != nil || relCheck == "." || strings.HasPrefix(relCheck, "..") {
		return "", "", nil, fmt.Errorf("path outside root")
	}
	info, err := os.Stat(joined)
	if err != nil {
		return "", "", nil, err
	}
	if requireFile && info.IsDir() {
		return "", "", nil, fmt.Errorf("target is directory")
	}
	return joined, normRel, info, nil
}

func resolveSafeStorageFile(root, relPath string) (string, os.FileInfo, error) {
	p, _, info, err := resolveSafeStorageEntry(root, relPath, true)
	return p, info, err
}

// capOpenEndedRange bounds open-ended "bytes=START-" requests on streams so browsers
// buffer small progressive chunks (like YouTube) rather than pre-downloading entire videos.
func capOpenEndedRange(rangeHdr string, fileSize, maxWindow int64) string {
	trimmed := strings.TrimSpace(rangeHdr)
	if trimmed == "" || fileSize <= 0 || maxWindow <= 0 {
		return rangeHdr
	}
	low := strings.ToLower(trimmed)
	if !strings.HasPrefix(low, "bytes=") {
		return rangeHdr
	}
	spec := strings.TrimSpace(trimmed[6:])
	if strings.Contains(spec, ",") || !strings.HasSuffix(spec, "-") {
		return rangeHdr
	}
	startStr := strings.TrimSuffix(spec, "-")
	if startStr == "" {
		return rangeHdr
	}
	start, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || start < 0 || start >= fileSize {
		return rangeHdr
	}
	end := start + maxWindow - 1
	if end >= fileSize {
		return rangeHdr
	}
	return fmt.Sprintf("bytes=%d-%d", start, end)
}

func detectStreamContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".3gp":
		return "video/3gpp"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".flac":
		return "audio/flac"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func sanitizeHeaderFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == ' ' {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "media.bin"
	}
	return out
}

func handleFileStream(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, HEAD, OPTIONS")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, `{"status":"error","message":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	if !authorizeDufsOrSessionRequest(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","message":"Unauthorized"}`))
		return
	}

	root := resolveActiveStorageRoot()
	targetPath, info, err := resolveSafeStorageFile(root, r.URL.Query().Get("path"))
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status":"error","message":"File not found"}`))
		return
	}

	f, err := os.Open(targetPath)
	if err != nil {
		http.Error(w, `{"status":"error","message":"Unable to open file"}`, http.StatusInternalServerError)
		return
	}
	defer f.Close()

	ctype := detectStreamContentType(info.Name())
	disp := "inline"
	if r.URL.Query().Get("dl") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, sanitizeHeaderFilename(info.Name())))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	applyUserFileSandboxHeaders(w, info.Name(), ctype)

	if disp == "inline" && r.Method == http.MethodGet {
		if rng := r.Header.Get("Range"); rng != "" {
			r.Header.Set("Range", capOpenEndedRange(rng, info.Size(), streamChunkWindowBytes))
		}
	}

	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func formatHumanStorageBytes(b uint64) string {
	const unit = 1024.0
	val := float64(b)
	switch {
	case b >= 1024*1024*1024*1024:
		return fmt.Sprintf("%.2f TB", val/(unit*unit*unit*unit))
	case b >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB", val/(unit*unit*unit))
	case b >= 1024*1024:
		return fmt.Sprintf("%.1f MB", val/(unit*unit))
	case b >= 1024:
		return fmt.Sprintf("%.1f KB", val/unit)
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func handleFileInfo(w http.ResponseWriter, r *http.Request) {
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
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","message":"Unauthorized"}`))
		return
	}

	cfg := loadDufsDiskConfig()
	mountPath, mounted, fsType := resolveMountDetails()
	drives, fcap, rcap := collectAttachedDrives()
	if drives == nil {
		drives = []driveHardwareInfo{}
	}

	reqRel := strings.Trim(strings.TrimSpace(r.URL.Query().Get("rel")), "/")
	reqDriveSeg := reqRel
	if idx := strings.IndexByte(reqDriveSeg, '/'); idx >= 0 {
		reqDriveSeg = reqDriveSeg[:idx]
	}

	var activeDrive *driveHardwareInfo
	for i := range drives {
		if !drives[i].Mounted {
			continue
		}
		if reqDriveSeg != "" && drives[i].Name == reqDriveSeg {
			activeDrive = &drives[i]
			break
		}
		if activeDrive == nil {
			activeDrive = &drives[i]
		}
	}
	if activeDrive == nil && len(drives) > 0 {
		activeDrive = &drives[0]
	}

	isContainer := isContainerStorageRoot(mountPath)
	statTarget := mountPath
	if isContainer {
		if activeDrive != nil && activeDrive.Mounted && activeDrive.MountPath != "" {
			statTarget = activeDrive.MountPath
			mounted = true
			if activeDrive.FSType != "" {
				fsType = activeDrive.FSType
			}
		} else {
			mounted = false
			statTarget = ""
			fsType = "NONE"
		}
	}

	totalStr, usedStr, freeStr, reservedStr, usableStr, usedPctStr := "--", "--", "--", "0 B", "--", "0%"
	var totalBytes, usedBytes, availBytes, reservedBytes, usableBytes, pctNum uint64

	var st syscall.Statfs_t
	if statTarget != "" {
		if err := syscall.Statfs(statTarget, &st); err == nil && st.Blocks > 0 {
			totalBytes = uint64(st.Blocks) * uint64(st.Bsize)
			availBytes = uint64(st.Bavail) * uint64(st.Bsize)
			if st.Blocks > st.Bfree {
				usedBytes = (uint64(st.Blocks) - uint64(st.Bfree)) * uint64(st.Bsize)
			}
			if st.Bfree > st.Bavail {
				reservedBytes = (uint64(st.Bfree) - uint64(st.Bavail)) * uint64(st.Bsize)
			}
			usableBytes = usedBytes + availBytes
			if usableBytes > 0 {
				pctNum = (usedBytes * 100) / usableBytes
			}
			totalStr = formatHumanStorageBytes(totalBytes)
			usedStr = formatHumanStorageBytes(usedBytes)
			freeStr = formatHumanStorageBytes(availBytes)
			reservedStr = formatHumanStorageBytes(reservedBytes)
			usableStr = formatHumanStorageBytes(usableBytes)
			usedPctStr = fmt.Sprintf("%d%%", pctNum)
		}
	}

	allowUpload := cfg.AllowUpload == nil || *cfg.AllowUpload
	allowDelete := cfg.AllowDelete == nil || *cfg.AllowDelete
	hasAuth := cfg.User != "" && cfg.Pass != ""
	lanIP, _, _ := net.SplitHostPort(r.Host)
	if lanIP == "" {
		lanIP = r.Host
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":              "ok",
		"mount_path":          mountPath,
		"stat_mount_path":     statTarget,
		"is_container_root":   isContainer,
		"mounted":             mounted,
		"is_system_path":      isSystemRiskPath(mountPath),
		"is_root_path":        isRootSystemDir(mountPath),
		"fs_type":             strings.ToUpper(fsType),
		"total_space":         totalStr,
		"used_space":          usedStr,
		"free_space":          freeStr,
		"reserved_space":      reservedStr,
		"usable_space":        usableStr,
		"used_pct":            usedPctStr,
		"total_bytes":         totalBytes,
		"used_bytes":          usedBytes,
		"avail_bytes":         availBytes,
		"reserved_bytes":      reservedBytes,
		"usable_bytes":        usableBytes,
		"used_pct_num":        pctNum,
		"trash_count":         countTrashItems(mountPath),
		"port":                cfg.Port,
		"allow_upload":        allowUpload,
		"allow_delete":        allowDelete,
		"has_auth":            hasAuth,
		"allow_open":          cfg.AllowOpen,
		"lan_ip":              strings.Trim(lanIP, "[]"),
		"active_drive":        activeDrive,
		"drives":              drives,
		"capabilities":        fcap,
		"rename_capabilities": rcap,
	})
}

type zipArchiveEntry struct {
	absPath string
	zipName string
	isDir   bool
	info    os.FileInfo
}

var errZipLimitExceeded = errors.New("zip limit exceeded")

func isPrecompressedFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v", ".mkv", ".webm", ".mov", ".3gp", ".avi",
		".mp3", ".m4a", ".aac", ".flac", ".ogg",
		".jpg", ".jpeg", ".png", ".gif", ".webp",
		".zip", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar", ".apk", ".ipa":
		return true
	}
	return false
}

func collectZipEntries(root string, rawItems []string) ([]zipArchiveEntry, int, int64, error) {
	if len(rawItems) == 0 {
		return nil, 0, 0, fmt.Errorf("select at least one file or folder")
	}

	var entries []zipArchiveEntry
	seen := make(map[string]bool)
	var fileCount int
	var totalBytes int64

	// Detect common basename collisions so search results across subfolders don't overwrite each other.
	resolvedTop := make([]struct {
		absPath string
		relPath string
		info    os.FileInfo
	}, 0, len(rawItems))
	baseCounts := make(map[string]int)
	seenTopRel := make(map[string]bool)

	for _, raw := range rawItems {
		absPath, normRel, info, err := resolveSafeStorageEntry(root, raw, false)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("invalid selection: %s", raw)
		}
		if seenTopRel[normRel] {
			continue
		}
		seenTopRel[normRel] = true
		baseCounts[filepath.Base(normRel)]++
		resolvedTop = append(resolvedTop, struct {
			absPath string
			relPath string
			info    os.FileInfo
		}{absPath: absPath, relPath: normRel, info: info})
	}

	if len(resolvedTop) == 0 {
		return nil, 0, 0, fmt.Errorf("select at least one file or folder")
	}

	absRoot, _ := filepath.Abs(root)
	if evalRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = evalRoot
	}

	for _, top := range resolvedTop {
		basePrefix := filepath.Base(top.relPath)
		if baseCounts[basePrefix] > 1 {
			basePrefix = top.relPath
		}

		if !top.info.IsDir() {
			if seen[basePrefix] {
				continue
			}
			fileCount++
			totalBytes += top.info.Size()
			if fileCount > maxZipFileCount || totalBytes > maxZipTotalBytes {
				return nil, fileCount, totalBytes, errZipLimitExceeded
			}
			seen[basePrefix] = true
			entries = append(entries, zipArchiveEntry{
				absPath: top.absPath,
				zipName: filepath.ToSlash(basePrefix),
				isDir:   false,
				info:    top.info,
			})
			continue
		}

		walkErr := filepath.WalkDir(top.absPath, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.Name() == maxnetTrashDirName {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			relFromTop, err := filepath.Rel(top.absPath, p)
			if err != nil {
				return err
			}
			zipRel := basePrefix
			if relFromTop != "." {
				zipRel = filepath.ToSlash(filepath.Join(basePrefix, relFromTop))
			} else {
				zipRel = filepath.ToSlash(basePrefix)
			}
			if d.IsDir() {
				dirKey := strings.TrimSuffix(zipRel, "/") + "/"
				if !seen[dirKey] {
					seen[dirKey] = true
					fi, _ := d.Info()
					entries = append(entries, zipArchiveEntry{
						absPath: p,
						zipName: dirKey,
						isDir:   true,
						info:    fi,
					})
				}
				return nil
			}
			if relCheck, err := filepath.Rel(absRoot, p); err != nil || strings.HasPrefix(relCheck, "..") {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			if seen[zipRel] {
				return nil
			}
			fileCount++
			totalBytes += fi.Size()
			if fileCount > maxZipFileCount || totalBytes > maxZipTotalBytes {
				return errZipLimitExceeded
			}
			seen[zipRel] = true
			entries = append(entries, zipArchiveEntry{
				absPath: p,
				zipName: zipRel,
				isDir:   false,
				info:    fi,
			})
			return nil
		})
		if walkErr != nil {
			return nil, fileCount, totalBytes, walkErr
		}
	}

	return entries, fileCount, totalBytes, nil
}

func issueZipTicket(items []string, name string) string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	tok := hex.EncodeToString(raw[:])
	now := time.Now()
	zipTicketMu.Lock()
	for k, v := range zipTickets {
		if now.After(v.Expires) {
			delete(zipTickets, k)
		}
	}
	zipTickets[tok] = zipTicketEntry{
		Items:   append([]string(nil), items...),
		Name:    name,
		Expires: now.Add(60 * time.Second),
	}
	zipTicketMu.Unlock()
	return tok
}

func consumeZipTicket(tok string) (zipTicketEntry, bool) {
	if tok == "" {
		return zipTicketEntry{}, false
	}
	now := time.Now()
	zipTicketMu.Lock()
	defer zipTicketMu.Unlock()
	ent, ok := zipTickets[tok]
	if ok {
		delete(zipTickets, tok)
	}
	if !ok || now.After(ent.Expires) {
		return zipTicketEntry{}, false
	}
	return ent, true
}

func writeZipJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "error",
		"message": msg,
	})
}

func handleFileZip(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var items []string
	var archiveName string
	var ticket string

	if r.Method == http.MethodPost {
		ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
		if strings.Contains(ct, "application/json") {
			var req struct {
				Items []string `json:"items"`
				Name  string   `json:"name"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
				writeZipJSONError(w, http.StatusBadRequest, "Invalid ZIP selection payload")
				return
			}
			items = req.Items
			archiveName = req.Name
		} else {
			if err := r.ParseForm(); err == nil {
				ticket = strings.TrimSpace(r.FormValue("ticket"))
				archiveName = strings.TrimSpace(r.FormValue("name"))
				items = append(items, r.Form["item"]...)
				if rawJSON := strings.TrimSpace(r.FormValue("items_json")); rawJSON != "" {
					var parsed []string
					if json.Unmarshal([]byte(rawJSON), &parsed) == nil {
						items = append(items, parsed...)
					}
				}
			}
		}
	}

	q := r.URL.Query()
	if ticket == "" {
		ticket = strings.TrimSpace(q.Get("ticket"))
	}
	if archiveName == "" {
		archiveName = strings.TrimSpace(q.Get("name"))
	}
	if len(items) == 0 {
		items = append(items, q["item"]...)
		if rawJSON := strings.TrimSpace(q.Get("items_json")); rawJSON != "" {
			var parsed []string
			if json.Unmarshal([]byte(rawJSON), &parsed) == nil {
				items = append(items, parsed...)
			}
		}
	}

	authorized := false
	if ticket != "" {
		if ent, ok := consumeZipTicket(ticket); ok {
			authorized = true
			if len(items) == 0 {
				items = ent.Items
			}
			if archiveName == "" {
				archiveName = ent.Name
			}
		}
	}
	if !authorized && authorizeDufsOrSessionRequest(r) {
		authorized = true
	}
	if !authorized {
		writeZipJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	root := resolveActiveStorageRoot()
	entries, fileCount, totalBytes, err := collectZipEntries(root, items)
	if err != nil {
		if errors.Is(err, errZipLimitExceeded) {
			writeZipJSONError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Selected items exceed safe router ZIP limit (%s / %d files). Download large media files directly.", formatHumanStorageBytes(uint64(maxZipTotalBytes)), maxZipFileCount))
			return
		}
		writeZipJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	safeArchive := sanitizeHeaderFilename(archiveName)
	if safeArchive == "media.bin" || safeArchive == "" {
		if len(items) == 1 {
			safeArchive = sanitizeHeaderFilename(filepath.Base(items[0])) + ".zip"
		} else {
			safeArchive = fmt.Sprintf("maxnet_selected_%d.zip", len(items))
		}
	}
	if !strings.HasSuffix(strings.ToLower(safeArchive), ".zip") {
		safeArchive += ".zip"
	}

	if q.Get("check") == "1" {
		dlTicket := issueZipTicket(items, safeArchive)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":      "ok",
			"files":       fileCount,
			"total_bytes": totalBytes,
			"name":        safeArchive,
			"ticket":      dlTicket,
		})
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeArchive))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	zw := zip.NewWriter(w)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestSpeed)
	})

	buf := make([]byte, 32*1024)
	for _, ent := range entries {
		if r.Context().Err() != nil {
			break
		}
		var hdr *zip.FileHeader
		if ent.info != nil {
			var hErr error
			hdr, hErr = zip.FileInfoHeader(ent.info)
			if hErr != nil {
				hdr = &zip.FileHeader{Name: ent.zipName}
			}
		} else {
			hdr = &zip.FileHeader{Name: ent.zipName}
		}
		hdr.Name = ent.zipName
		if ent.isDir {
			if !strings.HasSuffix(hdr.Name, "/") {
				hdr.Name += "/"
			}
			hdr.Method = zip.Store
			_, _ = zw.CreateHeader(hdr)
			continue
		}
		if isPrecompressedFile(ent.zipName) {
			hdr.Method = zip.Store
		} else {
			hdr.Method = zip.Deflate
		}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			break
		}
		f, err := os.Open(ent.absPath)
		if err != nil {
			continue
		}
		_, copyErr := io.CopyBuffer(fw, f, buf)
		_ = f.Close()
		if copyErr != nil {
			break
		}
	}
	_ = zw.Close()
}

func resolveSafeDestinationPath(root, relPath string) (string, string, error) {
	cleanedRel := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	cleanedRel = strings.TrimLeft(cleanedRel, "/")
	cleanedRel = strings.TrimRight(cleanedRel, "/")
	if cleanedRel == "" || cleanedRel == "." {
		return "", "", fmt.Errorf("missing destination path")
	}
	var cleanSegs []string
	for _, seg := range strings.Split(cleanedRel, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." || seg == maxnetTrashDirName {
			return "", "", fmt.Errorf("invalid destination segment")
		}
		cleanSegs = append(cleanSegs, seg)
	}
	if len(cleanSegs) == 0 {
		return "", "", fmt.Errorf("missing destination path")
	}
	normRel := strings.Join(cleanSegs, "/")
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	if evalRoot, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = evalRoot
	}
	joined := filepath.Clean(filepath.Join(absRoot, filepath.FromSlash(normRel)))
	relCheck, err := filepath.Rel(absRoot, joined)
	if err != nil || relCheck == "." || strings.HasPrefix(relCheck, "..") {
		return "", "", fmt.Errorf("destination outside root")
	}
	// Walk ancestor directories up to absRoot to prevent creating subdirs through an existing symlink outside root
	cursor := filepath.Dir(joined)
	var tail []string
	for {
		if evalCursor, pErr := filepath.EvalSymlinks(cursor); pErr == nil {
			if relP, rErr := filepath.Rel(absRoot, evalCursor); rErr != nil || strings.HasPrefix(relP, "..") {
				return "", "", fmt.Errorf("destination parent outside root")
			}
			rebuilt := evalCursor
			for i := len(tail) - 1; i >= 0; i-- {
				rebuilt = filepath.Join(rebuilt, tail[i])
			}
			joined = filepath.Join(rebuilt, filepath.Base(joined))
			break
		}
		if cursor == absRoot || cursor == string(filepath.Separator) || cursor == "." {
			break
		}
		tail = append(tail, filepath.Base(cursor))
		parentUp := filepath.Dir(cursor)
		if parentUp == cursor {
			break
		}
		cursor = parentUp
	}
	if linfo, lErr := os.Lstat(joined); lErr == nil && linfo.Mode()&fs.ModeSymlink != 0 {
		return "", "", fmt.Errorf("destination cannot be a symlink")
	}
	return joined, normRel, nil
}

func copyRecursiveFS(srcPath, dstPath string) error {
	info, err := os.Lstat(srcPath)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("symlinks cannot be transferred")
	}
	if !info.IsDir() {
		if linfo, lErr := os.Lstat(dstPath); lErr == nil && linfo.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("refusing to overwrite symlink destination")
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		in, err := os.Open(srcPath)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode()&fs.ModePerm)
		if err != nil {
			return err
		}
		buf := make([]byte, 32*1024)
		_, copyErr := io.CopyBuffer(out, in, buf)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}

	if err := os.MkdirAll(dstPath, 0o755); err != nil {
		return err
	}
	return filepath.WalkDir(srcPath, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlinks cannot be transferred")
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(srcPath, p)
		if err != nil {
			return err
		}
		target := dstPath
		if rel != "." {
			target = filepath.Join(dstPath, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyRecursiveFS(p, target)
	})
}

func handleFileTransfer(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !authorizeDufsOrSessionRequest(r) {
		writeZipJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	cfg := loadDufsDiskConfig()
	allowUpload := cfg.AllowUpload == nil || *cfg.AllowUpload
	allowDelete := cfg.AllowDelete == nil || *cfg.AllowDelete

	var req struct {
		Mode  string `json:"mode"`
		Items []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid transfer request")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "copy" && mode != "move" {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid transfer mode (expected copy or move)")
		return
	}
	if !allowUpload {
		writeZipJSONError(w, http.StatusForbidden, "Write permission is disabled in Dufs settings")
		return
	}
	if mode == "move" && !allowDelete {
		writeZipJSONError(w, http.StatusForbidden, "Delete permission is required to move items")
		return
	}
	if len(req.Items) == 0 {
		writeZipJSONError(w, http.StatusBadRequest, "Select at least one item")
		return
	}

	root := resolveActiveStorageRoot()
	isContainer := isContainerStorageRoot(root)
	var mountedDrives map[string]mountTableRow
	if isContainer {
		mountedDrives = listMountedContainerDrives(root)
	}
	completed := 0
	failed := 0
	lastErr := ""

	for _, it := range req.Items {
		srcAbs, srcRel, _, err := resolveSafeStorageEntry(root, it.Src, false)
		if err != nil {
			failed++
			lastErr = err.Error()
			continue
		}
		dstAbs, dstRel, err := resolveSafeDestinationPath(root, it.Dst)
		if err != nil {
			failed++
			lastErr = err.Error()
			continue
		}
		if isContainer {
			sDrv, sInner, sOK := splitContainerDriveRel(srcRel)
			dDrv, dInner, dOK := splitContainerDriveRel(dstRel)
			if !sOK || sInner == "" || !dOK || dInner == "" {
				failed++
				lastErr = "Cannot copy or move directly at storage root (/)"
				continue
			}
			if _, ok := mountedDrives[sDrv]; !ok {
				failed++
				lastErr = "Source drive is not mounted"
				continue
			}
			if _, ok := mountedDrives[dDrv]; !ok {
				failed++
				lastErr = "Destination drive is not mounted"
				continue
			}
		}
		if srcRel == dstRel || strings.HasPrefix(dstRel, srcRel+"/") {
			failed++
			lastErr = "Cannot copy or move a folder inside itself"
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
			failed++
			lastErr = err.Error()
			continue
		}
		if mode == "copy" {
			if err := copyRecursiveFS(srcAbs, dstAbs); err != nil {
				failed++
				lastErr = err.Error()
				continue
			}
			completed++
		} else {
			if err := os.Rename(srcAbs, dstAbs); err != nil {
				if cErr := copyRecursiveFS(srcAbs, dstAbs); cErr != nil {
					failed++
					lastErr = cErr.Error()
					continue
				}
				_ = os.RemoveAll(srcAbs)
			}
			completed++
		}
	}

	if completed == 0 {
		if lastErr == "" {
			lastErr = "Transfer failed"
		}
		writeZipJSONError(w, http.StatusBadRequest, lastErr)
		return
	}

	verb := "Copied"
	if mode == "move" {
		verb = "Moved"
	}
	msg := fmt.Sprintf("%s %d item(s)", verb, completed)
	if failed > 0 {
		msg += fmt.Sprintf(" (%d failed)", failed)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "ok",
		"completed": completed,
		"failed":    failed,
		"message":   msg,
	})
}
