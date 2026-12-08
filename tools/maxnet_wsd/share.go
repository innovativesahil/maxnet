package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
}

var shareMu sync.Mutex

func loadPublicSharesLocked(nowMs int64) ([]publicShareEntry, bool) {
	data, err := os.ReadFile(publicSharesFile)
	if err != nil {
		return nil, false
	}
	var all []publicShareEntry
	_ = json.Unmarshal(data, &all)
	active := make([]publicShareEntry, 0, len(all))
	changed := false
	for _, s := range all {
		if s.Token == "" || s.RelPath == "" || s.RootPath == "" {
			changed = true
			continue
		}
		if s.ExpiresAt > 0 && nowMs > s.ExpiresAt {
			changed = true
			continue
		}
		active = append(active, s)
	}
	return active, changed
}

func savePublicSharesLocked(shares []publicShareEntry) error {
	if shares == nil {
		shares = []publicShareEntry{}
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

func shareURLsForRequest(r *http.Request, ent publicShareEntry) (httpURL, httpsURL string) {
	hostOnly := strings.Trim(hostWithoutPort(r.Host), "[]")
	if hostOnly == "" {
		hostOnly, _, _ = net.SplitHostPort(r.Host)
		hostOnly = strings.Trim(hostOnly, "[]")
	}
	if hostOnly == "" {
		hostOnly = "10.0.0.1"
	}
	escapedName := url.PathEscape(ent.Name)
	httpURL = fmt.Sprintf("http://%s:7682/s/%s/%s", hostOnly, ent.Token, escapedName)
	httpsURL = fmt.Sprintf("https://%s/s/%s/%s", hostOnly, ent.Token, escapedName)
	return httpURL, httpsURL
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
			HttpURL  string `json:"http_url"`
			HttpsURL string `json:"https_url"`
			Missing  bool   `json:"missing"`
		}
		out := make([]shareView, 0, len(shares))
		for i := len(shares) - 1; i >= 0; i-- {
			s := shares[i]
			_, _, err := resolveSafeStorageFile(s.RootPath, s.RelPath)
			hu, hsu := shareURLsForRequest(r, s)
			out = append(out, shareView{
				publicShareEntry: s,
				HttpURL:          hu,
				HttpsURL:         hsu,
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
			ExpiryHours int    `json:"expiry_hours"`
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
		var expiresAt int64
		if req.ExpiryHours > 0 {
			if req.ExpiryHours > 24*365 {
				req.ExpiryHours = 24 * 365
			}
			expiresAt = nowMs + int64(req.ExpiryHours)*3600*1000
		}

		var rawTok [16]byte
		if _, err := rand.Read(rawTok[:]); err != nil {
			writeZipJSONError(w, http.StatusInternalServerError, "Failed to generate share token")
			return
		}
		tok := hex.EncodeToString(rawTok[:])

		ent := publicShareEntry{
			Token:     tok,
			RootPath:  filepath.Clean(root),
			RelPath:   normRel,
			Name:      info.Name(),
			Size:      info.Size(),
			CreatedAt: nowMs,
			ExpiresAt: expiresAt,
			Downloads: 0,
		}

		shareMu.Lock()
		shares, _ := loadPublicSharesLocked(nowMs)
		shares = append(shares, ent)
		err = savePublicSharesLocked(shares)
		shareMu.Unlock()
		if err != nil {
			writeZipJSONError(w, http.StatusInternalServerError, "Failed to save share link")
			return
		}

		hu, hsu := shareURLsForRequest(r, ent)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":    "ok",
			"share":     ent,
			"http_url":  hu,
			"https_url": hsu,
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
		kept := make([]publicShareEntry, 0, len(shares))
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

func handlePublicShareDownload(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, HEAD, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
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
	var found *publicShareEntry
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

	// Count initial GET request (avoid counting repeat chunk Range seeks)
	if r.Method == http.MethodGet {
		rng := r.Header.Get("Range")
		if rng == "" || strings.HasPrefix(strings.ToLower(rng), "bytes=0-") {
			shareMu.Lock()
			curShares, _ := loadPublicSharesLocked(nowMs)
			for i := range curShares {
				if curShares[i].Token == token {
					curShares[i].Downloads++
					_ = savePublicSharesLocked(curShares)
					break
				}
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
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
