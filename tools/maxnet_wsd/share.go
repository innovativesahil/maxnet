package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var publicSharesFile = "/etc/maxnet_shares.json"

type publicShareEntry struct {
	Token     string `json:"token"`
	RootPath  string `json:"root_path"`
	RelPath   string `json:"rel_path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"` // 0 means never expires
	Downloads int64  `json:"downloads"`
	HasPin    bool   `json:"has_pin"`
}

type storedShareEntry struct {
	publicShareEntry
	PinHash string `json:"pin_hash,omitempty"`
}

var shareMu sync.Mutex

type sharePinAttemptState struct {
	Failures    int
	WindowStart time.Time
	BlockedTill time.Time
}

var (
	sharePinMu            sync.Mutex
	sharePinAttempts      = map[string]*sharePinAttemptState{}
	lastShareDlFlush      time.Time
	pendingShareDlUpdates = map[string]int64{}
)

func shareClientIPKey(r *http.Request, token string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil || host == "" {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	return host + "|" + token
}

func isSharePinRateLimited(r *http.Request, token string) (bool, int) {
	k := shareClientIPKey(r, token)
	now := time.Now()
	sharePinMu.Lock()
	defer sharePinMu.Unlock()
	if len(sharePinAttempts) > 512 {
		for ek, st := range sharePinAttempts {
			if now.After(st.BlockedTill) && now.Sub(st.WindowStart) > 10*time.Minute {
				delete(sharePinAttempts, ek)
			}
		}
	}
	st, ok := sharePinAttempts[k]
	if !ok {
		return false, 0
	}
	if !st.BlockedTill.IsZero() && now.Before(st.BlockedTill) {
		sec := int(st.BlockedTill.Sub(now).Seconds()) + 1
		return true, sec
	}
	if now.Sub(st.WindowStart) > 5*time.Minute {
		delete(sharePinAttempts, k)
	}
	return false, 0
}

func recordSharePinFailure(r *http.Request, token string) {
	k := shareClientIPKey(r, token)
	now := time.Now()
	sharePinMu.Lock()
	defer sharePinMu.Unlock()
	st, ok := sharePinAttempts[k]
	if !ok || now.Sub(st.WindowStart) > 5*time.Minute {
		st = &sharePinAttemptState{WindowStart: now}
		sharePinAttempts[k] = st
	}
	st.Failures++
	if st.Failures >= 5 {
		st.BlockedTill = now.Add(120 * time.Second)
	}
}

func clearSharePinFailure(r *http.Request, token string) {
	k := shareClientIPKey(r, token)
	sharePinMu.Lock()
	delete(sharePinAttempts, k)
	sharePinMu.Unlock()
}

func hashSharePin(token, pin string) string {
	sum := sha256.Sum256([]byte("maxnet-share-v1:" + token + ":" + pin))
	return hex.EncodeToString(sum[:])
}

func verifySharePin(ent storedShareEntry, provided string) bool {
	if !ent.HasPin || ent.PinHash == "" {
		return true
	}
	provided = strings.TrimSpace(provided)
	if provided == "" {
		return false
	}
	expect := hashSharePin(ent.Token, provided)
	return subtle.ConstantTimeCompare([]byte(expect), []byte(ent.PinHash)) == 1
}

func generateShareToken() (string, error) {
	// 18 random bytes = 144 bits of entropy (>= 128-bit baseline), 24 URL-safe base64url chars
	var rawTok [18]byte
	if _, err := rand.Read(rawTok[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(rawTok[:]), nil
}

const preNTPEpochFloorMs = int64(1700000000000)

func loadPublicSharesLocked(nowMs int64) ([]storedShareEntry, bool) {
	data, err := os.ReadFile(publicSharesFile)
	if err != nil {
		return nil, false
	}
	var all []storedShareEntry
	_ = json.Unmarshal(data, &all)
	active := make([]storedShareEntry, 0, len(all))
	changed := false
	for _, s := range all {
		if s.Token == "" || s.RelPath == "" || s.RootPath == "" {
			changed = true
			continue
		}
		// If share was created before NTP sync and wall clock jumped forward, preserve its TTL window cleanly
		if s.CreatedAt > 0 && s.CreatedAt < preNTPEpochFloorMs && nowMs >= preNTPEpochFloorMs {
			if s.ExpiresAt > s.CreatedAt {
				dur := s.ExpiresAt - s.CreatedAt
				s.CreatedAt = nowMs
				s.ExpiresAt = nowMs + dur
				changed = true
			} else if s.ExpiresAt == 0 {
				s.CreatedAt = nowMs
				changed = true
			}
		}
		if s.ExpiresAt > 0 && nowMs > s.ExpiresAt {
			changed = true
			continue
		}
		if s.PinHash != "" && !s.HasPin {
			s.HasPin = true
		}
		active = append(active, s)
	}
	return active, changed
}

func savePublicSharesLocked(shares []storedShareEntry) error {
	if shares == nil {
		shares = []storedShareEntry{}
	}
	raw, err := json.MarshalIndent(shares, "", "  ")
	if err != nil {
		return err
	}
	tmp := publicSharesFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, publicSharesFile)
}

type shareURLSet struct {
	HttpURL    string
	HttpsURL   string
	HttpURLv4  string
	HttpsURLv4 string
	HttpURLv6  string
	HttpsURLv6 string
	FunnelURL  string
	PublicIPv6 string
}

var detectShareIPv4Fn = detectRouterLANIPv4
var detectShareIPv6Fn = detectRouterPublicIPv6
var detectTailscaleFunnelBaseFn = detectTailscaleFunnelBase

const tailscaleSockPath = "/var/run/tailscale/tailscaled.sock"

var (
	tailscaleUnixHTTPClient = &http.Client{
		Timeout: 1200 * time.Millisecond,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", tailscaleSockPath)
			},
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		},
	}
	funnelCacheMu   sync.Mutex
	funnelCachePort int
	funnelCacheAt   time.Time
	funnelCacheBase string
)

func detectTailscaleFunnelBase(storagePort int) string {
	funnelCacheMu.Lock()
	if funnelCachePort == storagePort && time.Since(funnelCacheAt) < 5*time.Second {
		cached := funnelCacheBase
		funnelCacheMu.Unlock()
		return cached
	}
	funnelCacheMu.Unlock()

	updateFunnelCache := func(val string) string {
		funnelCacheMu.Lock()
		funnelCachePort = storagePort
		funnelCacheAt = time.Now()
		funnelCacheBase = val
		funnelCacheMu.Unlock()
		return val
	}

	if _, err := os.Stat(tailscaleSockPath); err != nil {
		return updateFunnelCache("")
	}
	stResp, err := tailscaleUnixHTTPClient.Get("http://local-tailscaled.sock/localapi/v0/status")
	if err != nil {
		return updateFunnelCache("")
	}
	defer stResp.Body.Close()
	if stResp.StatusCode != http.StatusOK {
		return updateFunnelCache("")
	}
	var st struct {
		BackendState string `json:"BackendState"`
		Self         struct {
			Online  bool   `json:"Online"`
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if err := json.NewDecoder(io.LimitReader(stResp.Body, 262144)).Decode(&st); err != nil {
		return updateFunnelCache("")
	}
	if st.BackendState != "Running" || !st.Self.Online {
		return updateFunnelCache("")
	}
	dnsHost := strings.TrimSuffix(strings.TrimSpace(st.Self.DNSName), ".")
	if dnsHost == "" {
		return updateFunnelCache("")
	}

	scResp, err := tailscaleUnixHTTPClient.Get("http://local-tailscaled.sock/localapi/v0/serve-config")
	if err != nil {
		return updateFunnelCache("")
	}
	defer scResp.Body.Close()
	if scResp.StatusCode != http.StatusOK {
		return updateFunnelCache("")
	}
	var sc struct {
		AllowFunnel map[string]bool `json:"AllowFunnel"`
		Web         map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
			} `json:"Handlers"`
		} `json:"Web"`
	}
	if err := json.NewDecoder(io.LimitReader(scResp.Body, 262144)).Decode(&sc); err != nil {
		return updateFunnelCache("")
	}
	portToken := fmt.Sprintf(":%d", storagePort)
	lanIP := detectShareIPv4Fn()
	// Check Funnel web handlers targeting local storage (/s or /)
	for hostPort, allowed := range sc.AllowFunnel {
		if !allowed {
			continue
		}
		webCfg, ok := sc.Web[hostPort]
		if !ok {
			continue
		}
		matchesLocalStorage := false
		for pathPrefix, h := range webCfg.Handlers {
			if pathPrefix != "/s" && pathPrefix != "/s/" && pathPrefix != "/" {
				continue
			}
			px := strings.ToLower(strings.TrimSpace(h.Proxy))
			if strings.Contains(px, portToken) &&
				(strings.Contains(px, "127.0.0.1") || strings.Contains(px, "localhost") || strings.Contains(px, "[::1]") || (lanIP != "" && strings.Contains(px, lanIP))) {
				matchesLocalStorage = true
				break
			}
		}
		if !matchesLocalStorage {
			continue
		}
		_, fPort, err := net.SplitHostPort(hostPort)
		if err != nil || fPort == "" || fPort == "443" {
			return updateFunnelCache("https://" + dnsHost)
		}
		return updateFunnelCache("https://" + net.JoinHostPort(dnsHost, fPort))
	}
	return updateFunnelCache("")
}

func formatShareHostURL(scheme, host, port, token, escapedName string) string {
	hp := net.JoinHostPort(host, port)
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		if strings.Contains(host, ":") {
			hp = "[" + host + "]"
		} else {
			hp = host
		}
	}
	return fmt.Sprintf("%s://%s/s/%s/%s", scheme, hp, token, escapedName)
}

func buildShareURLSetForRequest(r *http.Request, ent publicShareEntry) shareURLSet {
	hostOnly := strings.Trim(hostWithoutPort(r.Host), "[]")
	reqPort := ""
	if _, p, err := net.SplitHostPort(strings.TrimSpace(r.Host)); err == nil && p != "" {
		reqPort = p
	}
	cfg := loadDufsDiskConfig()
	port := fmt.Sprintf("%d", cfg.Port)
	if cfg.Port <= 0 {
		port = "5000"
	}
	if reqPort != "" && reqPort != "80" && reqPort != "443" && reqPort != "7682" {
		port = reqPort
	}
	if hostOnly == "" {
		hostOnly = detectShareIPv4Fn()
	}
	escapedName := url.PathEscape(ent.Name)

	ipv4Host := ""
	if p := net.ParseIP(hostOnly); p != nil && p.To4() != nil {
		ipv4Host = p.To4().String()
	} else {
		ipv4Host = detectShareIPv4Fn()
	}

	ipv6Host := ""
	if p := net.ParseIP(hostOnly); p != nil && p.To4() == nil && isGlobalUnicastPublicIPv6(p) {
		ipv6Host = p.String()
	} else {
		ipv6Host = detectShareIPv6Fn()
	}

	out := shareURLSet{
		HttpURL:    formatShareHostURL("http", hostOnly, port, ent.Token, escapedName),
		HttpsURL:   formatShareHostURL("https", hostOnly, port, ent.Token, escapedName),
		PublicIPv6: ipv6Host,
	}
	if ipv4Host != "" {
		out.HttpURLv4 = formatShareHostURL("http", ipv4Host, port, ent.Token, escapedName)
		out.HttpsURLv4 = formatShareHostURL("https", ipv4Host, port, ent.Token, escapedName)
	}
	if ipv6Host != "" {
		out.HttpURLv6 = formatShareHostURL("http", ipv6Host, port, ent.Token, escapedName)
		out.HttpsURLv6 = formatShareHostURL("https", ipv6Host, port, ent.Token, escapedName)
	}
	portNum := 5000
	if cfg.Port > 0 {
		portNum = cfg.Port
	}
	if pVal, err := strconv.Atoi(port); err == nil && pVal > 0 {
		portNum = pVal
	}
	if fBase := strings.TrimRight(detectTailscaleFunnelBaseFn(portNum), "/"); fBase != "" {
		out.FunnelURL = fmt.Sprintf("%s/s/%s/%s", fBase, ent.Token, escapedName)
	}
	return out
}

func shareURLsForRequest(r *http.Request, ent publicShareEntry) (httpURL, httpsURL string) {
	u := buildShareURLSetForRequest(r, ent)
	return u.HttpURL, u.HttpsURL
}

func handleFileShare(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, POST, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !authorizeDufsOrSessionRequest(r) {
		writeZipJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	nowMs := time.Now().UnixMilli()

	switch r.Method {
	case http.MethodGet:
		shareMu.Lock()
		shares, changed := loadPublicSharesLocked(nowMs)
		if changed {
			_ = savePublicSharesLocked(shares)
		}
		shareMu.Unlock()

		type shareView struct {
			publicShareEntry
			HttpURL    string `json:"http_url"`
			HttpsURL   string `json:"https_url"`
			HttpURLv4  string `json:"http_url_v4,omitempty"`
			HttpsURLv4 string `json:"https_url_v4,omitempty"`
			HttpURLv6  string `json:"http_url_v6,omitempty"`
			HttpsURLv6 string `json:"https_url_v6,omitempty"`
			FunnelURL  string `json:"funnel_url,omitempty"`
			PublicIPv6 string `json:"public_ipv6,omitempty"`
			Missing    bool   `json:"missing"`
		}
		out := make([]shareView, 0, len(shares))
		for i := len(shares) - 1; i >= 0; i-- {
			s := shares[i]
			_, _, err := resolveSafeStorageFile(s.RootPath, s.RelPath)
			urls := buildShareURLSetForRequest(r, s.publicShareEntry)
			out = append(out, shareView{
				publicShareEntry: s.publicShareEntry,
				HttpURL:          urls.HttpURL,
				HttpsURL:         urls.HttpsURL,
				HttpURLv4:        urls.HttpURLv4,
				HttpsURLv4:       urls.HttpsURLv4,
				HttpURLv6:        urls.HttpURLv6,
				HttpsURLv6:       urls.HttpsURLv6,
				FunnelURL:        urls.FunnelURL,
				PublicIPv6:       urls.PublicIPv6,
				Missing:          err != nil,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "ok",
			"shares": out,
		})

	case http.MethodPost:
		var req struct {
			Path        string `json:"path"`
			ExpiryHours *int   `json:"expiry_hours"` // nil defaults to 24h; 0 means explicit Never
			Pin         string `json:"pin"`
			ClearPin    bool   `json:"clear_pin"`
			Regenerate  bool   `json:"regenerate"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&req); err != nil {
			writeZipJSONError(w, http.StatusBadRequest, "Invalid share payload")
			return
		}
		root := resolveActiveStorageRoot()
		_, normRel, info, err := resolveSafeStorageEntry(root, req.Path, true)
		if err != nil {
			writeZipJSONError(w, http.StatusBadRequest, "Only existing files can be shared publicly: "+err.Error())
			return
		}
		effHours := 24
		if req.ExpiryHours != nil {
			effHours = *req.ExpiryHours
		}
		var expiresAt int64
		if effHours > 0 {
			if effHours > 24*365 {
				effHours = 24 * 365
			}
			expiresAt = nowMs + int64(effHours)*3600*1000
		}

		cleanRoot := filepath.Clean(root)
		pinTrim := strings.TrimSpace(req.Pin)

		shareMu.Lock()
		shares, _ := loadPublicSharesLocked(nowMs)

		existingIdx := -1
		for i := range shares {
			if filepath.Clean(shares[i].RootPath) == cleanRoot && shares[i].RelPath == normRel {
				existingIdx = i
				break
			}
		}

		var resultEnt storedShareEntry
		reused := false

		if existingIdx >= 0 && !req.Regenerate {
			reused = true
			ent := shares[existingIdx]
			ent.Name = info.Name()
			ent.Size = info.Size()
			if req.ExpiryHours != nil {
				ent.ExpiresAt = expiresAt
			}
			if req.ClearPin {
				ent.PinHash = ""
				ent.HasPin = false
			} else if pinTrim != "" {
				ent.PinHash = hashSharePin(ent.Token, pinTrim)
				ent.HasPin = true
			}
			shares[existingIdx] = ent
			resultEnt = ent
		} else {
			tok, gErr := generateShareToken()
			if gErr != nil {
				shareMu.Unlock()
				writeZipJSONError(w, http.StatusInternalServerError, "Failed to generate share token")
				return
			}
			if existingIdx >= 0 {
				// Replace old entry for same file path so duplicates never accumulate
				shares = append(shares[:existingIdx], shares[existingIdx+1:]...)
			}
			ent := storedShareEntry{
				publicShareEntry: publicShareEntry{
					Token:     tok,
					RootPath:  cleanRoot,
					RelPath:   normRel,
					Name:      info.Name(),
					Size:      info.Size(),
					CreatedAt: nowMs,
					ExpiresAt: expiresAt,
					Downloads: 0,
					HasPin:    pinTrim != "",
				},
			}
			if pinTrim != "" {
				ent.PinHash = hashSharePin(tok, pinTrim)
			}
			shares = append(shares, ent)
			resultEnt = ent
		}

		err = savePublicSharesLocked(shares)
		shareMu.Unlock()
		if err != nil {
			writeZipJSONError(w, http.StatusInternalServerError, "Failed to save share link")
			return
		}

		urls := buildShareURLSetForRequest(r, resultEnt.publicShareEntry)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":       "ok",
			"reused":       reused,
			"share":        resultEnt.publicShareEntry,
			"http_url":     urls.HttpURL,
			"https_url":    urls.HttpsURL,
			"http_url_v4":  urls.HttpURLv4,
			"https_url_v4": urls.HttpsURLv4,
			"http_url_v6":  urls.HttpURLv6,
			"https_url_v6": urls.HttpsURLv6,
			"funnel_url":   urls.FunnelURL,
			"public_ipv6":  urls.PublicIPv6,
		})

	case http.MethodDelete:
		tok := strings.TrimSpace(r.URL.Query().Get("token"))
		if tok == "" {
			var req struct {
				Token string `json:"token"`
			}
			_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
			tok = strings.TrimSpace(req.Token)
		}
		if tok == "" {
			writeZipJSONError(w, http.StatusBadRequest, "Missing share token")
			return
		}
		shareMu.Lock()
		shares, _ := loadPublicSharesLocked(nowMs)
		kept := make([]storedShareEntry, 0, len(shares))
		removed := false
		for _, s := range shares {
			if s.Token == tok {
				removed = true
				continue
			}
			kept = append(kept, s)
		}
		_ = savePublicSharesLocked(kept)
		shareMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "ok",
			"removed": removed,
		})

	default:
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func sharePinCookieName(tok string) string {
	prefix := tok
	if len(prefix) > 10 {
		prefix = prefix[:10]
	}
	return "maxnet_sp_" + prefix
}

func writeSharePinPrompt(w http.ResponseWriter, r *http.Request, ent storedShareEntry, badPin bool) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self' 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if badPin {
		w.WriteHeader(http.StatusUnauthorized)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	errBanner := ""
	if badPin {
		errBanner = `<div class="err">Incorrect PIN or password. Try again.</div>`
	}
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>Protected Share — %s</title>
<style>
  body{margin:0;min-height:100dvh;display:flex;align-items:flex-start;justify-content:center;padding:max(28px,10vh) 16px 24px;background:#090b10;color:#f3f4f6;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif}
  .card{width:100%%;max-width:360px;background:#12151e;border:1px solid rgba(255,255,255,.12);border-radius:16px;padding:22px;box-shadow:0 20px 50px rgba(0,0,0,.5)}
  h1{margin:0 0 6px;font-size:16px;word-break:break-word}
  p{margin:0 0 16px;font-size:12.5px;color:#9ca3af}
  .err{margin-bottom:12px;padding:9px 11px;border-radius:9px;background:rgba(239,68,68,.12);border:1px solid rgba(239,68,68,.4);color:#fca5a5;font-size:12.5px}
  input{width:100%%;box-sizing:border-box;height:42px;padding:0 12px;border-radius:10px;border:1px solid rgba(255,255,255,.14);background:#0c0f16;color:#f3f4f6;font-size:15px;margin-bottom:12px}
  button{width:100%%;height:42px;border:0;border-radius:10px;background:#10b981;color:#042f2e;font-weight:800;font-size:14px;cursor:pointer}
</style>
</head>
<body>
<div class="card">
  <h1>Protected File: %s</h1>
  <p>Enter the PIN or password set by the owner to access this shared file.</p>
  %s
  <form method="POST" action="%s">
    <input name="pin" type="password" placeholder="Enter PIN / password" autocomplete="off" required autofocus>
    <button type="submit">Unlock File</button>
  </form>
</div>
</body>
</html>`, html.EscapeString(ent.Name), html.EscapeString(ent.Name), errBanner, html.EscapeString(r.URL.RequestURI()))
}

func handlePublicShareDownload(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, HEAD, POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, "/s/")
	rest = strings.TrimLeft(rest, "/")
	parts := strings.SplitN(rest, "/", 2)
	token := strings.TrimSpace(parts[0])
	if len(token) < 8 || strings.Contains(token, "..") {
		http.NotFound(w, r)
		return
	}

	nowMs := time.Now().UnixMilli()
	shareMu.Lock()
	shares, changed := loadPublicSharesLocked(nowMs)
	var found *storedShareEntry
	for i := range shares {
		if shares[i].Token == token {
			copyEnt := shares[i]
			found = &copyEnt
			break
		}
	}
	if changed {
		_ = savePublicSharesLocked(shares)
	}
	shareMu.Unlock()

	if found == nil {
		http.NotFound(w, r)
		return
	}

	cookieName := sharePinCookieName(found.Token)
	if r.Method == http.MethodPost {
		if limited, waitSec := isSharePinRateLimited(r, found.Token); limited {
			w.Header().Set("Retry-After", strconv.Itoa(waitSec))
			http.Error(w, fmt.Sprintf("Too many incorrect PIN attempts. Try again in %d seconds.", waitSec), http.StatusTooManyRequests)
			return
		}
		_ = r.ParseForm()
		pinVal := r.FormValue("pin")
		if !verifySharePin(*found, pinVal) {
			recordSharePinFailure(r, found.Token)
			writeSharePinPrompt(w, r, *found, true)
			return
		}
		clearSharePinFailure(r, found.Token)
		http.SetCookie(w, &http.Cookie{
			Name:     cookieName,
			Value:    found.PinHash,
			Path:     "/s/" + found.Token,
			MaxAge:   3600,
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			Secure:   r.TLS != nil,
		})
		http.Redirect(w, r, r.URL.RequestURI(), http.StatusSeeOther)
		return
	}

	if found.HasPin {
		authorized := false
		if hdrPin := strings.TrimSpace(r.Header.Get("X-Share-Pin")); hdrPin != "" {
			if limited, waitSec := isSharePinRateLimited(r, found.Token); limited {
				w.Header().Set("Retry-After", strconv.Itoa(waitSec))
				http.Error(w, fmt.Sprintf("Too many incorrect PIN attempts. Try again in %d seconds.", waitSec), http.StatusTooManyRequests)
				return
			}
			authorized = verifySharePin(*found, hdrPin)
			if authorized {
				clearSharePinFailure(r, found.Token)
			} else {
				recordSharePinFailure(r, found.Token)
			}
		} else if c, err := r.Cookie(cookieName); err == nil && found.PinHash != "" {
			authorized = subtle.ConstantTimeCompare([]byte(c.Value), []byte(found.PinHash)) == 1
		}
		if !authorized {
			if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") && r.Method == http.MethodGet {
				writeSharePinPrompt(w, r, *found, false)
			} else {
				http.Error(w, "PIN required", http.StatusUnauthorized)
			}
			return
		}
	}

	targetPath, info, err := resolveSafeStorageFile(found.RootPath, found.RelPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(targetPath)
	if err != nil {
		http.Error(w, "Unable to open shared file", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	// Count initial GET request while throttling flash writes to prevent NOR/NAND flash wear
	if r.Method == http.MethodGet {
		rng := r.Header.Get("Range")
		if rng == "" || strings.HasPrefix(strings.ToLower(rng), "bytes=0-") {
			nowTime := time.Now()
			shareMu.Lock()
			pendingShareDlUpdates[token]++
			if lastShareDlFlush.IsZero() || nowTime.Sub(lastShareDlFlush) >= 30*time.Second {
				curShares, _ := loadPublicSharesLocked(nowMs)
				dirty := false
				for i := range curShares {
					if delta := pendingShareDlUpdates[curShares[i].Token]; delta > 0 {
						curShares[i].Downloads += delta
						dirty = true
					}
				}
				if dirty {
					_ = savePublicSharesLocked(curShares)
				}
				pendingShareDlUpdates = map[string]int64{}
				lastShareDlFlush = nowTime
			}
			shareMu.Unlock()
		}
	}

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
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
