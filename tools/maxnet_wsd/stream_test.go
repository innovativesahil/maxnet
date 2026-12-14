package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapOpenEndedRange(t *testing.T) {
	if got := capOpenEndedRange("bytes=0-", 14489990, 2*1024*1024); got != "bytes=0-2097151" {
		t.Fatalf("expected capped start range, got %q", got)
	}
	if got := capOpenEndedRange("bytes=0-1023", 14489990, 2*1024*1024); got != "bytes=0-1023" {
		t.Fatalf("expected explicit closed range preserved, got %q", got)
	}
	if got := capOpenEndedRange("bytes=14000000-", 14489990, 2*1024*1024); got != "bytes=14000000-" {
		t.Fatalf("expected near-EOF range left open, got %q", got)
	}
}

func TestHandleFileStreamRangeAndTraversal(t *testing.T) {
	tmpRoot := t.TempDir()
	subDir := filepath.Join(tmpRoot, "videos")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("0123456789ABCDEF"), 200*1024) // 3.2 MiB
	samplePath := filepath.Join(subDir, "clip.mp4")
	if err := os.WriteFile(samplePath, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	resetTestStorageState()

	origDufs := streamDufsConfPath
	origMounts := streamProcMountsPath
	origAuth := streamTokenValidator
	defer func() {
		streamDufsConfPath = origDufs
		streamProcMountsPath = origMounts
		streamTokenValidator = origAuth
	}()

	confPath := filepath.Join(tmpRoot, "dufs.json")
	if err := os.WriteFile(confPath, []byte(`{"path":"`+tmpRoot+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	streamDufsConfPath = confPath
	streamProcMountsPath = filepath.Join(tmpRoot, "missing_mounts")
	streamTokenValidator = func(tok string) bool { return tok == "validtoken12345678" }

	// 1. Unauthorized without valid token (when dufs disabled)
	reqUnauth := httptest.NewRequest(http.MethodGet, "/files/stream?path=videos/clip.mp4", nil)
	rrUnauth := httptest.NewRecorder()
	handleFileStream(rrUnauth, reqUnauth)
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rrUnauth.Code)
	}

	// 2. Traversal blocked
	reqTrav := httptest.NewRequest(http.MethodGet, "/files/stream?path=../etc/passwd&token=validtoken12345678", nil)
	rrTrav := httptest.NewRecorder()
	handleFileStream(rrTrav, reqTrav)
	if rrTrav.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for traversal, got %d", rrTrav.Code)
	}

	// 3. Open-ended range request returns 206 capped to 2 MiB window
	reqOpen := httptest.NewRequest(http.MethodGet, "/files/stream?path=videos/clip.mp4&token=validtoken12345678", nil)
	reqOpen.Header.Set("Range", "bytes=0-")
	rrOpen := httptest.NewRecorder()
	handleFileStream(rrOpen, reqOpen)
	if rrOpen.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", rrOpen.Code)
	}
	if cr := rrOpen.Header().Get("Content-Range"); cr != "bytes 0-2097151/3276800" {
		t.Fatalf("unexpected Content-Range: %q", cr)
	}
	if rrOpen.Body.Len() != 2*1024*1024 {
		t.Fatalf("expected 2 MiB body, got %d", rrOpen.Body.Len())
	}

	// 4. Seek to middle range works instantaneously
	reqSeek := httptest.NewRequest(http.MethodGet, "/files/stream?path=videos/clip.mp4&token=validtoken12345678", nil)
	reqSeek.Header.Set("Range", "bytes=3000000-3000015")
	rrSeek := httptest.NewRecorder()
	handleFileStream(rrSeek, reqSeek)
	if rrSeek.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 seek response, got %d", rrSeek.Code)
	}
	if rrSeek.Body.Len() != 16 {
		t.Fatalf("expected 16 bytes, got %d", rrSeek.Body.Len())
	}
}

func TestHandleFileZipSelectionAndSafety(t *testing.T) {
	tmpRoot := t.TempDir()
	docsDir := filepath.Join(tmpRoot, "docs")
	extraDir := filepath.Join(tmpRoot, "ignored_large_dir")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extraDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "notes.txt"), []byte("hello maxnet"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpRoot, "clip.mp4"), []byte("MP4BYTES"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extraDir, "unselected.bin"), bytes.Repeat([]byte("Z"), 4096), 0o644); err != nil {
		t.Fatal(err)
	}

	resetTestStorageState()

	origDufs := streamDufsConfPath
	origMounts := streamProcMountsPath
	origAuth := streamTokenValidator
	origMax := maxZipTotalBytes
	defer func() {
		streamDufsConfPath = origDufs
		streamProcMountsPath = origMounts
		streamTokenValidator = origAuth
		maxZipTotalBytes = origMax
	}()

	confPath := filepath.Join(tmpRoot, "dufs.json")
	if err := os.WriteFile(confPath, []byte(`{"enabled":true,"port":5000,"path":"`+tmpRoot+`","allow_upload":true,"allow_delete":true,"allow_open":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	streamDufsConfPath = confPath
	streamProcMountsPath = filepath.Join(tmpRoot, "missing_mounts")
	streamTokenValidator = func(tok string) bool { return tok == "validtoken12345678" }

	// 1. Reject empty/root selection (prevents full pendrive zip)
	reqEmpty := httptest.NewRequest(http.MethodPost, "/files/zip?token=validtoken12345678", bytes.NewBufferString(`{"items":[""]}`))
	reqEmpty.Header.Set("Content-Type", "application/json")
	rrEmpty := httptest.NewRecorder()
	handleFileZip(rrEmpty, reqEmpty)
	if rrEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on root/empty zip, got %d", rrEmpty.Code)
	}

	// 2. Reject oversized selection before writing zip stream
	maxZipTotalBytes = 10
	reqBig := httptest.NewRequest(http.MethodPost, "/files/zip?token=validtoken12345678", bytes.NewBufferString(`{"items":["docs/notes.txt","clip.mp4"]}`))
	reqBig.Header.Set("Content-Type", "application/json")
	rrBig := httptest.NewRecorder()
	handleFileZip(rrBig, reqBig)
	if rrBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized selection, got %d", rrBig.Code)
	}
	maxZipTotalBytes = origMax

	// 3. Pre-flight check issues one-time ticket & direct LAN download works without exposing creds
	reqCheck := httptest.NewRequest(http.MethodPost, "/files/zip?check=1", bytes.NewBufferString(`{"items":["docs","clip.mp4"],"name":"bundle.zip"}`))
	reqCheck.RemoteAddr = "10.0.0.105:54321"
	reqCheck.Header.Set("Content-Type", "application/json")
	rrCheck := httptest.NewRecorder()
	handleFileZip(rrCheck, reqCheck)
	if rrCheck.Code != http.StatusOK {
		t.Fatalf("expected 200 on preflight check, got %d (%s)", rrCheck.Code, rrCheck.Body.String())
	}
	var checkResp struct {
		Status string `json:"status"`
		Ticket string `json:"ticket"`
		Files  int    `json:"files"`
	}
	if err := json.Unmarshal(rrCheck.Body.Bytes(), &checkResp); err != nil {
		t.Fatal(err)
	}
	if checkResp.Status != "ok" || checkResp.Ticket == "" || checkResp.Files != 2 {
		t.Fatalf("unexpected preflight response: %+v", checkResp)
	}

	// 4. Download stream using issued ticket contains ONLY selected items (never ignored_large_dir)
	reqDl := httptest.NewRequest(http.MethodGet, "/files/zip?ticket="+checkResp.Ticket, nil)
	reqDl.RemoteAddr = "10.0.0.105:54322"
	rrDl := httptest.NewRecorder()
	handleFileZip(rrDl, reqDl)
	if rrDl.Code != http.StatusOK {
		t.Fatalf("expected 200 streaming zip, got %d", rrDl.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rrDl.Body.Bytes()), int64(rrDl.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip output: %v", err)
	}
	gotNames := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		gotNames[f.Name] = string(data)
	}
	if gotNames["docs/notes.txt"] != "hello maxnet" || gotNames["clip.mp4"] != "MP4BYTES" {
		t.Fatalf("unexpected archive entries: %+v", gotNames)
	}
	if _, leaked := gotNames["ignored_large_dir/unselected.bin"]; leaked {
		t.Fatalf("unselected directory included in zip!")
	}

	// 5. Batch Copy & Move of nested folder via /files/transfer
	reqCopy := httptest.NewRequest(http.MethodPost, "/files/transfer", bytes.NewBufferString(`{"mode":"copy","items":[{"src":"docs","dst":"copied/docs"}]}`))
	reqCopy.RemoteAddr = "10.0.0.105:54323"
	reqCopy.Header.Set("Content-Type", "application/json")
	rrCopy := httptest.NewRecorder()
	handleFileTransfer(rrCopy, reqCopy)
	if rrCopy.Code != http.StatusOK {
		t.Fatalf("expected 200 on folder copy, got %d (%s)", rrCopy.Code, rrCopy.Body.String())
	}
	if data, err := os.ReadFile(filepath.Join(tmpRoot, "copied", "docs", "notes.txt")); err != nil || string(data) != "hello maxnet" {
		t.Fatalf("expected copied file intact, got err=%v data=%q", err, string(data))
	}

	// Reject self-nesting copy
	reqSelf := httptest.NewRequest(http.MethodPost, "/files/transfer", bytes.NewBufferString(`{"mode":"move","items":[{"src":"docs","dst":"docs/sub/docs"}]}`))
	reqSelf.RemoteAddr = "10.0.0.105:54324"
	reqSelf.Header.Set("Content-Type", "application/json")
	rrSelf := httptest.NewRecorder()
	handleFileTransfer(rrSelf, reqSelf)
	if rrSelf.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on self-nested move, got %d", rrSelf.Code)
	}

	// Batch Move
	reqMove := httptest.NewRequest(http.MethodPost, "/files/transfer", bytes.NewBufferString(`{"mode":"move","items":[{"src":"copied/docs","dst":"moved_docs"}]}`))
	reqMove.RemoteAddr = "10.0.0.105:54325"
	reqMove.Header.Set("Content-Type", "application/json")
	rrMove := httptest.NewRecorder()
	handleFileTransfer(rrMove, reqMove)
	if rrMove.Code != http.StatusOK {
		t.Fatalf("expected 200 on move, got %d (%s)", rrMove.Code, rrMove.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "moved_docs", "notes.txt")); err != nil {
		t.Fatalf("expected moved_docs/notes.txt present: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpRoot, "copied", "docs")); !os.IsNotExist(err) {
		t.Fatalf("expected old folder removed after move")
	}

	// 6. Block non-private remote IPs when open access is configured without token
	reqWan := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqWan.RemoteAddr = "8.8.8.8:1234"
	rrWan := httptest.NewRecorder()
	handleFileInfo(rrWan, reqWan)
	if rrWan.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for non-private IP on /files/info, got %d", rrWan.Code)
	}

	// 7. Strict default mode: require password & /files/session rate limit
	if err := os.WriteFile(confPath, []byte(`{"enabled":true,"port":5000,"path":"`+tmpRoot+`","user":"maxnet","pass":"SuperSecret12","has_auth":true,"allow_open":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	reqAnonLan := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqAnonLan.RemoteAddr = "10.0.0.105:1234"
	rrAnonLan := httptest.NewRecorder()
	handleFileInfo(rrAnonLan, reqAnonLan)
	if rrAnonLan.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when auth required even on LAN, got %d", rrAnonLan.Code)
	}

	// Successful /files/session issues cookie & authorizes subsequent requests
	reqLogin := httptest.NewRequest(http.MethodPost, "/files/session", bytes.NewBufferString(`{"username":"maxnet","password":"SuperSecret12"}`))
	reqLogin.RemoteAddr = "10.0.0.105:1234"
	reqLogin.Header.Set("Content-Type", "application/json")
	rrLogin := httptest.NewRecorder()
	handleFileSession(rrLogin, reqLogin)
	if rrLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on session login, got %d (%s)", rrLogin.Code, rrLogin.Body.String())
	}
	var loginResp struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(rrLogin.Body.Bytes(), &loginResp); err != nil || loginResp.Token == "" {
		t.Fatalf("expected session token, got %v %+v", err, loginResp)
	}
	reqWithSess := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqWithSess.RemoteAddr = "10.0.0.105:1234"
	reqWithSess.Header.Set("X-Files-Token", loginResp.Token)
	rrWithSess := httptest.NewRecorder()
	handleFileInfo(rrWithSess, reqWithSess)
	if rrWithSess.Code != http.StatusOK {
		t.Fatalf("expected 200 with files session token, got %d", rrWithSess.Code)
	}

	// Logout revokes session token
	reqLogout := httptest.NewRequest(http.MethodDelete, "/files/session", nil)
	reqLogout.Header.Set("X-Files-Token", loginResp.Token)
	rrLogout := httptest.NewRecorder()
	handleFileSession(rrLogout, reqLogout)
	if rrLogout.Code != http.StatusOK {
		t.Fatalf("expected 200 on session delete, got %d", rrLogout.Code)
	}
	reqAfterRevoke := httptest.NewRequest(http.MethodGet, "/files/info", nil)
	reqAfterRevoke.RemoteAddr = "10.0.0.105:1234"
	reqAfterRevoke.Header.Set("X-Files-Token", loginResp.Token)
	rrAfterRevoke := httptest.NewRecorder()
	handleFileInfo(rrAfterRevoke, reqAfterRevoke)
	if rrAfterRevoke.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after session revoke, got %d", rrAfterRevoke.Code)
	}

	// Rate limit brute force after maxFilesLoginFailsPerMin bad attempts
	for i := 0; i < maxFilesLoginFailsPerMin; i++ {
		reqBad := httptest.NewRequest(http.MethodPost, "/files/session", bytes.NewBufferString(`{"username":"maxnet","password":"wrong"}`))
		reqBad.RemoteAddr = "10.0.0.222:5555"
		rrBad := httptest.NewRecorder()
		handleFileSession(rrBad, reqBad)
		if rrBad.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on try %d, got %d", i+1, rrBad.Code)
		}
	}
	reqLocked := httptest.NewRequest(http.MethodPost, "/files/session", bytes.NewBufferString(`{"username":"maxnet","password":"SuperSecret12"}`))
	reqLocked.RemoteAddr = "10.0.0.222:5556"
	rrLocked := httptest.NewRecorder()
	handleFileSession(rrLocked, reqLocked)
	if rrLocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate limit lockout, got %d", rrLocked.Code)
	}

	// 8. /files/hash requires auth and returns MD5/SHA1/SHA256 digests cleanly
	reqHashUnauth := httptest.NewRequest(http.MethodGet, "/files/hash?path=clip.mp4", nil)
	reqHashUnauth.RemoteAddr = "10.0.0.105:1234"
	rrHashUnauth := httptest.NewRecorder()
	handleFileHash(rrHashUnauth, reqHashUnauth)
	if rrHashUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /files/hash, got %d", rrHashUnauth.Code)
	}

	reqHashAuth := httptest.NewRequest(http.MethodGet, "/files/hash?path=clip.mp4", nil)
	reqHashAuth.RemoteAddr = "10.0.0.105:1234"
	reqHashAuth.SetBasicAuth("maxnet", "SuperSecret12")
	rrHashAuth := httptest.NewRecorder()
	handleFileHash(rrHashAuth, reqHashAuth)
	if rrHashAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated /files/hash, got %d (%s)", rrHashAuth.Code, rrHashAuth.Body.String())
	}
	var hashResp struct {
		Status string `json:"status"`
		MD5    string `json:"md5"`
		SHA1   string `json:"sha1"`
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(rrHashAuth.Body.Bytes(), &hashResp); err != nil || len(hashResp.SHA256) != 64 || len(hashResp.MD5) != 32 || len(hashResp.SHA1) != 40 {
		t.Fatalf("unexpected hash response: %v %+v", err, hashResp)
	}

	// 9. Custom path resolution (/tmp or custom dir overrides USB mount when custom_path=true)
	customSubDir := t.TempDir()
	customDufsCfg, _ := json.Marshal(map[string]interface{}{
		"enabled":     true,
		"port":        5000,
		"path":        customSubDir,
		"custom_path": true,
		"user":        "maxnet",
		"pass":        "SuperSecret12",
		"has_auth":    true,
	})
	_ = os.WriteFile(streamDufsConfPath, customDufsCfg, 0o600)
	resolvedRoot, _, _ := resolveMountDetails()
	if resolvedRoot != customSubDir {
		t.Fatalf("expected custom_path root %q, got %q", customSubDir, resolvedRoot)
	}
	// Switch back to tmpRoot so subsequent trash/share tests run on tmpRoot
	origDufsCfg, _ := json.Marshal(map[string]interface{}{
		"enabled":      true,
		"port":         5000,
		"path":         tmpRoot,
		"custom_path":  true,
		"allow_upload": true,
		"allow_delete": true,
		"user":         "maxnet",
		"pass":         "SuperSecret12",
		"has_auth":     true,
	})
	_ = os.WriteFile(streamDufsConfPath, origDufsCfg, 0o600)

	// 10. Recycle Bin (.maxnet_trash) move / list / restore / purge
	prevSharesFile := publicSharesFile
	publicSharesFile = filepath.Join(t.TempDir(), "shares.json")
	defer func() { publicSharesFile = prevSharesFile }()

	trashTarget := filepath.Join(tmpRoot, "docs", "trash_me.txt")
	if err := os.WriteFile(trashTarget, []byte("recoverable data\n"), 0o644); err != nil {
		t.Fatalf("write trashTarget: %v", err)
	}
	reqTrashMove := httptest.NewRequest(http.MethodPost, "/files/trash/move", bytes.NewBufferString(`{"items":["docs/trash_me.txt"]}`))
	reqTrashMove.RemoteAddr = "10.0.0.105:1234"
	reqTrashMove.SetBasicAuth("maxnet", "SuperSecret12")
	rrTrashMove := httptest.NewRecorder()
	handleFileTrashMove(rrTrashMove, reqTrashMove)
	if rrTrashMove.Code != http.StatusOK {
		t.Fatalf("trash move failed: %d (%s)", rrTrashMove.Code, rrTrashMove.Body.String())
	}
	if _, err := os.Stat(trashTarget); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be moved to trash", trashTarget)
	}
	reqTrashList := httptest.NewRequest(http.MethodGet, "/files/trash/list", nil)
	reqTrashList.RemoteAddr = "10.0.0.105:1234"
	reqTrashList.SetBasicAuth("maxnet", "SuperSecret12")
	rrTrashList := httptest.NewRecorder()
	handleFileTrashList(rrTrashList, reqTrashList)
	var trashListResp struct {
		Status     string       `json:"status"`
		TrashCount int          `json:"trash_count"`
		Items      []trashEntry `json:"items"`
	}
	if err := json.Unmarshal(rrTrashList.Body.Bytes(), &trashListResp); err != nil || trashListResp.TrashCount != 1 {
		t.Fatalf("unexpected trash list: %d %v %+v", rrTrashList.Code, err, trashListResp)
	}
	reqRestore := httptest.NewRequest(http.MethodPost, "/files/trash/restore", bytes.NewBufferString(fmt.Sprintf(`{"ids":["%s"]}`, trashListResp.Items[0].ID)))
	reqRestore.RemoteAddr = "10.0.0.105:1234"
	reqRestore.SetBasicAuth("maxnet", "SuperSecret12")
	rrRestore := httptest.NewRecorder()
	handleFileTrashRestore(rrRestore, reqRestore)
	if rrRestore.Code != http.StatusOK {
		t.Fatalf("trash restore failed: %d (%s)", rrRestore.Code, rrRestore.Body.String())
	}
	if _, err := os.Stat(trashTarget); err != nil {
		t.Fatalf("expected restored file back at %s: %v", trashTarget, err)
	}
	// Move again then purge permanently
	reqTrashMove2 := httptest.NewRequest(http.MethodPost, "/files/trash/move", bytes.NewBufferString(`{"items":["docs/trash_me.txt"]}`))
	reqTrashMove2.RemoteAddr = "10.0.0.105:1234"
	reqTrashMove2.SetBasicAuth("maxnet", "SuperSecret12")
	rrTrashMove2 := httptest.NewRecorder()
	handleFileTrashMove(rrTrashMove2, reqTrashMove2)
	if rrTrashMove2.Code != http.StatusOK {
		t.Fatalf("second trash move failed: %d", rrTrashMove2.Code)
	}
	reqPurge := httptest.NewRequest(http.MethodPost, "/files/trash/purge", bytes.NewBufferString(`{"all":true}`))
	reqPurge.RemoteAddr = "10.0.0.105:1234"
	reqPurge.SetBasicAuth("maxnet", "SuperSecret12")
	rrPurge := httptest.NewRecorder()
	handleFileTrashPurge(rrPurge, reqPurge)
	if rrPurge.Code != http.StatusOK || countTrashItems(tmpRoot) != 0 {
		t.Fatalf("trash purge failed: %d (%s)", rrPurge.Code, rrPurge.Body.String())
	}

	// 11. Public no-password share link create / fetch unauthenticated / revoke
	reqShareCreate := httptest.NewRequest(http.MethodPost, "/files/share", bytes.NewBufferString(`{"path":"docs/notes.txt","expiry_hours":24}`))
	reqShareCreate.RemoteAddr = "10.0.0.105:1234"
	reqShareCreate.Host = "10.0.0.228:7682"
	reqShareCreate.SetBasicAuth("maxnet", "SuperSecret12")
	rrShareCreate := httptest.NewRecorder()
	handleFileShare(rrShareCreate, reqShareCreate)
	if rrShareCreate.Code != http.StatusOK {
		t.Fatalf("share create failed: %d (%s)", rrShareCreate.Code, rrShareCreate.Body.String())
	}
	var shareCreateResp struct {
		Status string           `json:"status"`
		Share  publicShareEntry `json:"share"`
	}
	if err := json.Unmarshal(rrShareCreate.Body.Bytes(), &shareCreateResp); err != nil || shareCreateResp.Share.Token == "" {
		t.Fatalf("unexpected share create resp: %v %+v", err, shareCreateResp)
	}
	// Unauthenticated public download must succeed without any password or token header
	reqPublic := httptest.NewRequest(http.MethodGet, "/s/"+shareCreateResp.Share.Token+"/notes.txt?dl=1", nil)
	rrPublic := httptest.NewRecorder()
	handlePublicShareDownload(rrPublic, reqPublic)
	if rrPublic.Code != http.StatusOK || rrPublic.Body.String() != "hello maxnet" {
		t.Fatalf("unauthenticated public share failed: %d (%q)", rrPublic.Code, rrPublic.Body.String())
	}
	if !strings.Contains(rrPublic.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected attachment disposition on ?dl=1, got %q", rrPublic.Header().Get("Content-Disposition"))
	}
	// Revoke token and verify 404
	reqRevoke := httptest.NewRequest(http.MethodDelete, "/files/share?token="+shareCreateResp.Share.Token, nil)
	reqRevoke.RemoteAddr = "10.0.0.105:1234"
	reqRevoke.SetBasicAuth("maxnet", "SuperSecret12")
	rrRevoke := httptest.NewRecorder()
	handleFileShare(rrRevoke, reqRevoke)
	if rrRevoke.Code != http.StatusOK {
		t.Fatalf("share revoke failed: %d", rrRevoke.Code)
	}
	reqPublicAfter := httptest.NewRequest(http.MethodGet, "/s/"+shareCreateResp.Share.Token+"/notes.txt", nil)
	rrPublicAfter := httptest.NewRecorder()
	handlePublicShareDownload(rrPublicAfter, reqPublicAfter)
	if rrPublicAfter.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after revoke, got %d", rrPublicAfter.Code)
	}
}
