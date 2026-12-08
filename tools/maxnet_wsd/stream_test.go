package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

	// 1. Unauthorized without valid token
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
