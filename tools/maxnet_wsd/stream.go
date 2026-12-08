package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const streamChunkWindowBytes int64 = 2 * 1024 * 1024 // 2 MiB chunk window for progressive range streaming

var (
	streamProcMountsPath = "/proc/mounts"
	streamDufsConfPath   = "/etc/dufs.json"
	streamTokenValidator = isTokenValid
)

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
		} else {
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

func resolveActiveStorageRoot() string {
	if f, err := os.Open(streamProcMountsPath); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 2 {
				continue
			}
			mp := fields[1]
			if isAllowedStorageMount(mp) {
				if info, stErr := os.Stat(mp); stErr == nil && info.IsDir() {
					return mp
				}
			}
		}
	}
	if data, err := os.ReadFile(streamDufsConfPath); err == nil {
		var cfg struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(data, &cfg) == nil && strings.TrimSpace(cfg.Path) != "" {
			return filepath.Clean(strings.TrimSpace(cfg.Path))
		}
	}
	return "/mnt/storage"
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

func resolveSafeStorageFile(root, relPath string) (string, os.FileInfo, error) {
	cleanedRel := strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/")
	cleanedRel = strings.TrimLeft(cleanedRel, "/")
	if cleanedRel == "" {
		return "", nil, fmt.Errorf("missing path")
	}
	for _, seg := range strings.Split(cleanedRel, "/") {
		if seg == ".." {
			return "", nil, fmt.Errorf("invalid path segment")
		}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", nil, err
	}
	if evalRoot, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		absRoot = evalRoot
	}
	joined := filepath.Join(absRoot, filepath.FromSlash(cleanedRel))
	if evalTarget, evalErr := filepath.EvalSymlinks(joined); evalErr == nil {
		joined = evalTarget
	} else {
		joined = filepath.Clean(joined)
	}
	relCheck, err := filepath.Rel(absRoot, joined)
	if err != nil || relCheck == "." || strings.HasPrefix(relCheck, "..") {
		return "", nil, fmt.Errorf("path outside root")
	}
	info, err := os.Stat(joined)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		return "", nil, fmt.Errorf("target is directory")
	}
	return joined, info, nil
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
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Range, Authorization, X-Session-Token, Content-Type")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, `{"status":"error","message":"Method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	if !streamTokenValidator(extractStreamToken(r)) {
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

	if disp == "inline" && r.Method == http.MethodGet {
		if rng := r.Header.Get("Range"); rng != "" {
			r.Header.Set("Range", capOpenEndedRange(rng, info.Size(), streamChunkWindowBytes))
		}
	}

	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
