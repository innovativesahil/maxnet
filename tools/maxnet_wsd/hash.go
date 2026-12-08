package main

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
)

func handleFileHash(w http.ResponseWriter, r *http.Request) {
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
	targetPath, info, err := resolveSafeStorageFile(root, r.URL.Query().Get("path"))
	if err != nil {
		writeZipJSONError(w, http.StatusNotFound, "File not found")
		return
	}

	f, err := os.Open(targetPath)
	if err != nil {
		writeZipJSONError(w, http.StatusInternalServerError, "Unable to open file")
		return
	}
	defer f.Close()

	hMD5 := md5.New()
	hSHA1 := sha1.New()
	hSHA256 := sha256.New()
	mw := io.MultiWriter(hMD5, hSHA1, hSHA256)

	buf := make([]byte, 64*1024)
	ctx := r.Context()
	for {
		if err := ctx.Err(); err != nil {
			return
		}
		n, rErr := f.Read(buf)
		if n > 0 {
			if _, wErr := mw.Write(buf[:n]); wErr != nil {
				writeZipJSONError(w, http.StatusInternalServerError, "Hash calculation error")
				return
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			writeZipJSONError(w, http.StatusInternalServerError, "Read error while hashing file")
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		"name":   info.Name(),
		"size":   info.Size(),
		"md5":    hex.EncodeToString(hMD5.Sum(nil)),
		"sha1":   hex.EncodeToString(hSHA1.Sum(nil)),
		"sha256": hex.EncodeToString(hSHA256.Sum(nil)),
	})
}
