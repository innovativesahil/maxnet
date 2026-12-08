package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxnetTrashDirName   = ".maxnet_trash"
	maxnetTrashIndexName = ".trash_index.json"
)

type trashEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OrigRel   string `json:"orig_rel"`
	IsDir     bool   `json:"is_dir"`
	Size      int64  `json:"size"`
	DeletedAt int64  `json:"deleted_at"`
	TrashName string `json:"trash_name"`
}

var trashMu sync.Mutex

func trashDirForRoot(root string) string {
	return filepath.Join(filepath.Clean(root), maxnetTrashDirName)
}

func trashIndexPath(root string) string {
	return filepath.Join(trashDirForRoot(root), maxnetTrashIndexName)
}

func loadTrashEntriesLocked(root string) []trashEntry {
	data, err := os.ReadFile(trashIndexPath(root))
	if err != nil {
		return nil
	}
	var list []trashEntry
	_ = json.Unmarshal(data, &list)
	tdir := trashDirForRoot(root)
	var active []trashEntry
	changed := false
	for _, it := range list {
		if it.ID == "" || it.TrashName == "" || strings.Contains(it.TrashName, "/") || strings.Contains(it.TrashName, "..") {
			changed = true
			continue
		}
		if _, stErr := os.Lstat(filepath.Join(tdir, it.TrashName)); stErr != nil {
			changed = true
			continue
		}
		active = append(active, it)
	}
	if changed {
		_ = saveTrashEntriesLocked(root, active)
	}
	return active
}

func saveTrashEntriesLocked(root string, entries []trashEntry) error {
	tdir := trashDirForRoot(root)
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		return err
	}
	if entries == nil {
		entries = []trashEntry{}
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := trashIndexPath(root) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, trashIndexPath(root))
}

func countTrashItems(root string) int {
	if isRootSystemDir(root) {
		return 0
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	return len(loadTrashEntriesLocked(root))
}

func measureEntryBytes(absPath string, info os.FileInfo) int64 {
	if !info.IsDir() {
		return info.Size()
	}
	var sum int64
	_ = filepath.WalkDir(absPath, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if fi, fErr := d.Info(); fErr == nil {
			sum += fi.Size()
		}
		return nil
	})
	return sum
}

func uniqueRestoreRel(root, origRel string) (string, string, error) {
	dstAbs, dstRel, err := resolveSafeDestinationPath(root, origRel)
	if err != nil {
		return "", "", err
	}
	if _, stErr := os.Lstat(dstAbs); os.IsNotExist(stErr) {
		return dstAbs, dstRel, nil
	}
	ext := filepath.Ext(origRel)
	stem := strings.TrimSuffix(origRel, ext)
	for i := 1; i <= 999; i++ {
		cand := fmt.Sprintf("%s (restored %d)%s", stem, i, ext)
		cAbs, cRel, cErr := resolveSafeDestinationPath(root, cand)
		if cErr != nil {
			continue
		}
		if _, stErr := os.Lstat(cAbs); os.IsNotExist(stErr) {
			return cAbs, cRel, nil
		}
	}
	return "", "", fmt.Errorf("destination name already exists")
}

func movePathAtomicOrCopy(srcAbs, dstAbs string) error {
	if err := os.Rename(srcAbs, dstAbs); err == nil {
		return nil
	}
	if err := copyRecursiveFS(srcAbs, dstAbs); err != nil {
		return err
	}
	return os.RemoveAll(srcAbs)
}

func handleFileTrashList(w http.ResponseWriter, r *http.Request) {
	applyStorageCORS(w, r, "GET, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !authorizeDufsOrSessionRequest(r) {
		writeZipJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	root := resolveActiveStorageRoot()
	if isRootSystemDir(root) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status":      "ok",
			"supported":   false,
			"trash_count": 0,
			"total_bytes": 0,
			"total_space": "0 B",
			"items":       []trashEntry{},
		})
		return
	}

	trashMu.Lock()
	entries := loadTrashEntriesLocked(root)
	trashMu.Unlock()

	var totalBytes int64
	for _, it := range entries {
		totalBytes += it.Size
	}
	// Newest first
	ordered := make([]trashEntry, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		ordered = append(ordered, entries[i])
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "ok",
		"supported":   true,
		"trash_count": len(ordered),
		"total_bytes": totalBytes,
		"total_space": formatHumanStorageBytes(uint64(maxInt64(0, totalBytes))),
		"items":       ordered,
	})
}

func handleFileTrashMove(w http.ResponseWriter, r *http.Request) {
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
	if cfg.AllowDelete != nil && !*cfg.AllowDelete {
		writeZipJSONError(w, http.StatusForbidden, "Delete permission is disabled")
		return
	}
	root := resolveActiveStorageRoot()
	if isRootSystemDir(root) {
		writeZipJSONError(w, http.StatusBadRequest, "Recycle Bin is disabled on router root (/) to protect system flash. Use Permanent Delete or select USB storage.")
		return
	}

	var req struct {
		Items []string `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || len(req.Items) == 0 {
		writeZipJSONError(w, http.StatusBadRequest, "Select at least one file or folder")
		return
	}

	trashMu.Lock()
	defer trashMu.Unlock()

	tdir := trashDirForRoot(root)
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		writeZipJSONError(w, http.StatusInternalServerError, "Unable to create Recycle Bin folder: "+err.Error())
		return
	}
	entries := loadTrashEntriesLocked(root)
	moved := 0
	failed := 0
	lastErr := ""

	for _, rel := range req.Items {
		srcAbs, normRel, info, err := resolveSafeStorageEntry(root, rel, false)
		if err != nil {
			failed++
			lastErr = err.Error()
			continue
		}
		var rawID [6]byte
		_, _ = rand.Read(rawID[:])
		id := hex.EncodeToString(rawID[:])
		base := sanitizeHeaderFilename(filepath.Base(normRel))
		if base == "" {
			base = "item"
		}
		trashName := id + "_" + base
		dstAbs := filepath.Join(tdir, trashName)
		size := measureEntryBytes(srcAbs, info)
		if mErr := movePathAtomicOrCopy(srcAbs, dstAbs); mErr != nil {
			failed++
			lastErr = mErr.Error()
			continue
		}
		entries = append(entries, trashEntry{
			ID:        id,
			Name:      filepath.Base(normRel),
			OrigRel:   normRel,
			IsDir:     info.IsDir(),
			Size:      size,
			DeletedAt: time.Now().UnixMilli(),
			TrashName: trashName,
		})
		moved++
	}

	if err := saveTrashEntriesLocked(root, entries); err != nil {
		writeZipJSONError(w, http.StatusInternalServerError, "Failed to update Recycle Bin index: "+err.Error())
		return
	}
	if moved == 0 {
		if lastErr == "" {
			lastErr = "Failed to move items to Recycle Bin"
		}
		writeZipJSONError(w, http.StatusBadRequest, lastErr)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "ok",
		"moved":       moved,
		"failed":      failed,
		"trash_count": len(entries),
		"message":     fmt.Sprintf("Moved %d item(s) to Recycle Bin", moved),
	})
}

func handleFileTrashRestore(w http.ResponseWriter, r *http.Request) {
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
	if cfg.AllowUpload != nil && !*cfg.AllowUpload {
		writeZipJSONError(w, http.StatusForbidden, "Write permission is disabled in Dufs settings")
		return
	}
	root := resolveActiveStorageRoot()
	if isRootSystemDir(root) {
		writeZipJSONError(w, http.StatusBadRequest, "Recycle Bin unavailable on /")
		return
	}

	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil || len(req.IDs) == 0 {
		writeZipJSONError(w, http.StatusBadRequest, "Missing trash item ID(s)")
		return
	}
	idSet := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if t := strings.TrimSpace(id); t != "" {
			idSet[t] = true
		}
	}

	trashMu.Lock()
	defer trashMu.Unlock()

	tdir := trashDirForRoot(root)
	entries := loadTrashEntriesLocked(root)
	remaining := make([]trashEntry, 0, len(entries))
	restored := 0
	lastErr := ""

	for _, ent := range entries {
		if !idSet[ent.ID] {
			remaining = append(remaining, ent)
			continue
		}
		srcAbs := filepath.Join(tdir, ent.TrashName)
		dstAbs, _, rErr := uniqueRestoreRel(root, ent.OrigRel)
		if rErr != nil {
			lastErr = rErr.Error()
			remaining = append(remaining, ent)
			continue
		}
		if mkErr := os.MkdirAll(filepath.Dir(dstAbs), 0o755); mkErr != nil {
			lastErr = mkErr.Error()
			remaining = append(remaining, ent)
			continue
		}
		if mErr := movePathAtomicOrCopy(srcAbs, dstAbs); mErr != nil {
			lastErr = mErr.Error()
			remaining = append(remaining, ent)
			continue
		}
		restored++
	}
	_ = saveTrashEntriesLocked(root, remaining)
	if restored == 0 {
		if lastErr == "" {
			lastErr = "Item not found in Recycle Bin"
		}
		writeZipJSONError(w, http.StatusBadRequest, lastErr)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "ok",
		"restored":    restored,
		"trash_count": len(remaining),
		"message":     fmt.Sprintf("Restored %d item(s)", restored),
	})
}

func handleFileTrashPurge(w http.ResponseWriter, r *http.Request) {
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
	if cfg.AllowDelete != nil && !*cfg.AllowDelete {
		writeZipJSONError(w, http.StatusForbidden, "Delete permission is disabled")
		return
	}
	root := resolveActiveStorageRoot()
	if isRootSystemDir(root) {
		writeZipJSONError(w, http.StatusBadRequest, "Recycle Bin unavailable on /")
		return
	}

	var req struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid purge payload")
		return
	}
	idSet := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if t := strings.TrimSpace(id); t != "" {
			idSet[t] = true
		}
	}

	trashMu.Lock()
	defer trashMu.Unlock()

	tdir := trashDirForRoot(root)
	entries := loadTrashEntriesLocked(root)
	remaining := make([]trashEntry, 0, len(entries))
	purged := 0

	for _, ent := range entries {
		if req.All || idSet[ent.ID] {
			_ = os.RemoveAll(filepath.Join(tdir, ent.TrashName))
			purged++
		} else {
			remaining = append(remaining, ent)
		}
	}
	_ = saveTrashEntriesLocked(root, remaining)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "ok",
		"purged":      purged,
		"trash_count": len(remaining),
		"message":     fmt.Sprintf("Permanently removed %d item(s)", purged),
	})
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
