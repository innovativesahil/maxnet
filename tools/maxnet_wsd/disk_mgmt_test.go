package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContainerRootMutationGuard(t *testing.T) {
	tmp := t.TempDir()
	container := filepath.Join(tmp, "storage")
	sdaDir := filepath.Join(container, "sda1")
	if err := os.MkdirAll(sdaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mountsFile := filepath.Join(tmp, "mounts")
	mountsTxt := fmt.Sprintf("/dev/sda1 %s ext4 rw,noatime 0 0\n", sdaDir)
	if err := os.WriteFile(mountsFile, []byte(mountsTxt), 0o644); err != nil {
		t.Fatal(err)
	}

	origContainer := storageContainerRoot
	origMounts := streamProcMountsPath
	defer func() {
		storageContainerRoot = origContainer
		streamProcMountsPath = origMounts
	}()
	storageContainerRoot = container
	streamProcMountsPath = mountsFile

	cases := []struct {
		name      string
		method    string
		path      string
		dest      string
		wantBlock bool
	}{
		{"put at root blocked", http.MethodPut, "/evil.txt", "", true},
		{"mkcol at root blocked", "MKCOL", "/newdir", "", true},
		{"delete drive root blocked", http.MethodDelete, "/sda1", "", true},
		{"delete slash blocked", http.MethodDelete, "/", "", true},
		{"put inside unmounted drive blocked", http.MethodPut, "/sdb1/file.txt", "", true},
		{"move to root blocked", "MOVE", "/sda1/file.txt", "https://router.local/file.txt", true},
		{"move into unmounted drive blocked", "MOVE", "/sda1/file.txt", "https://router.local/sdb1/file.txt", true},
		{"get root allowed", http.MethodGet, "/", "", false},
		{"put inside mounted drive allowed", http.MethodPut, "/sda1/file.txt", "", false},
		{"mkcol inside mounted drive allowed", "MKCOL", "/sda1/docs", "", false},
		{"delete inside mounted drive allowed", http.MethodDelete, "/sda1/file.txt", "", false},
		{"move inside mounted drive allowed", "MOVE", "/sda1/a.txt", "https://router.local/sda1/b.txt", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.dest != "" {
				req.Header.Set("Destination", tc.dest)
			}
			_, blocked := checkContainerRootMutationBlocked(req, container)
			if blocked != tc.wantBlock {
				t.Fatalf("method=%s path=%s dest=%s: got blocked=%v want=%v", tc.method, tc.path, tc.dest, blocked, tc.wantBlock)
			}
		})
	}
}

func TestPerDriveTrashIsolation(t *testing.T) {
	tmp := t.TempDir()
	container := filepath.Join(tmp, "storage")
	sda := filepath.Join(container, "sda1")
	sdb := filepath.Join(container, "sdb1")
	if err := os.MkdirAll(filepath.Join(sda, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sdb, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sda, "work", "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	mountsFile := filepath.Join(tmp, "mounts")
	mountsTxt := fmt.Sprintf("/dev/sda1 %s ext4 rw,noatime 0 0\n/dev/sdb1 %s vfat rw,noatime 0 0\n", sda, sdb)
	if err := os.WriteFile(mountsFile, []byte(mountsTxt), 0o644); err != nil {
		t.Fatal(err)
	}
	confPath := filepath.Join(tmp, "dufs.json")
	if err := os.WriteFile(confPath, []byte(`{"enabled":true,"port":5000,"path":"`+container+`","allow_upload":true,"allow_delete":true,"allow_open":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	origContainer := storageContainerRoot
	origMounts := streamProcMountsPath
	origDufs := streamDufsConfPath
	origAuth := streamTokenValidator
	defer func() {
		storageContainerRoot = origContainer
		streamProcMountsPath = origMounts
		streamDufsConfPath = origDufs
		streamTokenValidator = origAuth
	}()
	storageContainerRoot = container
	streamProcMountsPath = mountsFile
	streamDufsConfPath = confPath
	streamTokenValidator = func(tok string) bool { return tok == "tok12345" }

	// Deleting a mounted drive folder itself must be rejected
	reqBad := httptest.NewRequest(http.MethodPost, "/files/trash/move?token=tok12345", bytes.NewBufferString(`{"items":["sda1"]}`))
	rrBad := httptest.NewRecorder()
	handleFileTrashMove(rrBad, reqBad)
	if rrBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when trashing drive root, got %d", rrBad.Code)
	}

	// Moving sda1/work/note.txt puts trash ONLY inside sda1/.maxnet_trash
	reqMove := httptest.NewRequest(http.MethodPost, "/files/trash/move?token=tok12345", bytes.NewBufferString(`{"items":["sda1/work/note.txt"]}`))
	rrMove := httptest.NewRecorder()
	handleFileTrashMove(rrMove, reqMove)
	if rrMove.Code != http.StatusOK {
		t.Fatalf("expected 200 on move to drive trash, got %d (%s)", rrMove.Code, rrMove.Body.String())
	}
	if _, err := os.Stat(filepath.Join(container, maxnetTrashDirName)); !os.IsNotExist(err) {
		t.Fatalf("trash dir leaked onto container root instead of USB drive")
	}
	if _, err := os.Stat(filepath.Join(sda, maxnetTrashDirName, maxnetTrashIndexName)); err != nil {
		t.Fatalf("expected per-drive trash index in sda1, err=%v", err)
	}

	var mvResp struct {
		MovedIDs []string `json:"moved_ids"`
	}
	_ = json.Unmarshal(rrMove.Body.Bytes(), &mvResp)
	if len(mvResp.MovedIDs) != 1 || !strings.HasPrefix(mvResp.MovedIDs[0], "sda1:") {
		t.Fatalf("expected composite sda1: ID, got %v", mvResp.MovedIDs)
	}

	// Restore back to sda1/work/note.txt cleanly
	reqRest := httptest.NewRequest(http.MethodPost, "/files/trash/restore?token=tok12345", bytes.NewBufferString(fmt.Sprintf(`{"ids":[%q]}`, mvResp.MovedIDs[0])))
	rrRest := httptest.NewRecorder()
	handleFileTrashRestore(rrRest, reqRest)
	if rrRest.Code != http.StatusOK {
		t.Fatalf("expected 200 on restore, got %d (%s)", rrRest.Code, rrRest.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(sda, "work", "note.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("expected restored file contents, err=%v data=%q", err, string(data))
	}
}

func TestVolumeLabelValidationAndHardwareProbe(t *testing.T) {
	if lbl, err := validateVolumeLabelForFS("vfat", "usb_32"); err != nil || lbl != "USB_32" {
		t.Fatalf("unexpected vfat normalization: lbl=%q err=%v", lbl, err)
	}
	if _, err := validateVolumeLabelForFS("vfat", "TOO_LONG_LABEL_12"); err == nil {
		t.Fatalf("expected FAT32 >11 char error")
	}
	if _, err := validateVolumeLabelForFS("ext4", "12345678901234567"); err == nil {
		t.Fatalf("expected ext4 >16 char error")
	}
	if _, err := validateVolumeLabelForFS("exfat", "bad/name"); err == nil {
		t.Fatalf("expected slash rejection in volume name")
	}

	// Mock sysfs with two drives: sda1 (with hwmon temp) and sdb1 (no hwmon)
	tmp := t.TempDir()
	sysBlk := filepath.Join(tmp, "sysblock")
	container := filepath.Join(tmp, "storage")
	sdaMnt := filepath.Join(container, "sda1")
	_ = os.MkdirAll(sdaMnt, 0o755)
	_ = os.MkdirAll(filepath.Join(sysBlk, "sda", "sda1"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysBlk, "sda", "queue"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysBlk, "sda", "device", "hwmon", "hwmon0"), 0o755)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "size"), []byte("125829120\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "sda1", "size"), []byte("125827072\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "sda1", "partition"), []byte("1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "queue", "hw_sector_size"), []byte("512\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "queue", "rotational"), []byte("0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "removable"), []byte("1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "device", "vendor"), []byte("SanDisk\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "device", "model"), []byte("ExtremeSSD\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "device", "ioerr_cnt"), []byte("0x0\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "device", "hwmon", "hwmon0", "temp1_input"), []byte("41000\n"), 0o644)

	_ = os.MkdirAll(filepath.Join(sysBlk, "sdb", "queue"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysBlk, "sdb", "device"), 0o755)
	_ = os.WriteFile(filepath.Join(sysBlk, "sdb", "size"), []byte("62914560\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sdb", "queue", "hw_sector_size"), []byte("512\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sdb", "device", "vendor"), []byte("VendorCo\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sdb", "device", "model"), []byte("ProductCode\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sdb", "device", "iotmo_cnt"), []byte("0x2\n"), 0o644)

	mountsFile := filepath.Join(tmp, "mounts")
	_ = os.WriteFile(mountsFile, []byte(fmt.Sprintf("/dev/sda1 %s ext4 rw,noatime 0 0\n", sdaMnt)), 0o644)

	origSys := sysBlockRoot
	origMounts := streamProcMountsPath
	origContainer := storageContainerRoot
	origLook := lookPathFunc
	defer func() {
		sysBlockRoot = origSys
		streamProcMountsPath = origMounts
		storageContainerRoot = origContainer
		lookPathFunc = origLook
	}()
	sysBlockRoot = sysBlk
	streamProcMountsPath = mountsFile
	storageContainerRoot = container
	lookPathFunc = func(name string) string {
		if name == "mkfs.ext4" || name == "e2label" {
			return "/usr/sbin/" + name
		}
		return ""
	}

	drives, fcap, rcap := collectAttachedDrives()
	if !fcap.Ext4 || fcap.VFAT || !rcap.Ext4 || rcap.ExFAT {
		t.Fatalf("unexpected capability detection: fcap=%+v rcap=%+v", fcap, rcap)
	}
	if len(drives) != 2 {
		t.Fatalf("expected 2 drives (sda1, sdb), got %d (%+v)", len(drives), drives)
	}
	if drives[0].Name != "sda1" || drives[0].TempC == nil || *drives[0].TempC != 41 {
		t.Fatalf("expected sda1 with 41C drivetemp, got %+v", drives[0])
	}
	if drives[1].Name != "sdb" || drives[1].TempC != nil || !strings.Contains(drives[1].TempStatus, "N/A") {
		t.Fatalf("expected sdb with N/A temp status, got %+v", drives[1])
	}
	if !strings.Contains(drives[1].HealthStatus, "2 I/O timeouts") {
		t.Fatalf("expected timeout count in health status, got %q", drives[1].HealthStatus)
	}
}

func TestHandleFileDiskFormatValidationGuards(t *testing.T) {
	tmp := t.TempDir()
	confPath := filepath.Join(tmp, "dufs.json")
	_ = os.WriteFile(confPath, []byte(`{"enabled":true}`), 0o644)

	origDufs := streamDufsConfPath
	origAuth := streamTokenValidator
	origLook := lookPathFunc
	defer func() {
		streamDufsConfPath = origDufs
		streamTokenValidator = origAuth
		lookPathFunc = origLook
	}()
	streamDufsConfPath = confPath
	streamTokenValidator = func(tok string) bool { return tok == "tok12345" }
	lookPathFunc = func(string) string { return "" }

	// Reject internal flash devices
	reqFlash := httptest.NewRequest(http.MethodPost, "/files/disk/format?token=tok12345", bytes.NewBufferString(`{"device":"ubi0_2","fs_type":"ext4","confirm":"ubi0_2"}`))
	rrFlash := httptest.NewRecorder()
	handleFileDiskFormat(rrFlash, reqFlash)
	if rrFlash.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for internal flash target, got %d", rrFlash.Code)
	}

	// Reject confirm mismatch
	reqConf := httptest.NewRequest(http.MethodPost, "/files/disk/format?token=tok12345", bytes.NewBufferString(`{"device":"sda1","fs_type":"ext4","confirm":"wrong"}`))
	rrConf := httptest.NewRecorder()
	handleFileDiskFormat(rrConf, reqConf)
	if rrConf.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on confirmation mismatch, got %d", rrConf.Code)
	}
}

func TestHandleFileDiskEjectAndMountGuards(t *testing.T) {
	tmp := t.TempDir()
	sysBlk := filepath.Join(tmp, "sysblock")
	container := filepath.Join(tmp, "storage")
	mountsFile := filepath.Join(tmp, "mounts")
	confPath := filepath.Join(tmp, "dufs.json")
	lockPath := filepath.Join(tmp, "busy.lock")
	ejDir := filepath.Join(tmp, "ej")

	_ = os.MkdirAll(filepath.Join(sysBlk, "sda", "queue"), 0o755)
	_ = os.MkdirAll(filepath.Join(sysBlk, "sda", "device"), 0o755)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "size"), []byte("102400\n"), 0o644)
	_ = os.WriteFile(filepath.Join(sysBlk, "sda", "queue", "hw_sector_size"), []byte("512\n"), 0o644)
	_ = os.MkdirAll(container, 0o755)
	_ = os.WriteFile(mountsFile, []byte(""), 0o644)
	_ = os.WriteFile(confPath, []byte(`{"enabled":true}`), 0o644)

	origSys := sysBlockRoot
	origMounts := streamProcMountsPath
	origContainer := storageContainerRoot
	origDufs := streamDufsConfPath
	origAuth := streamTokenValidator
	origLock := diskBusyLockPath
	origEj := diskEjectedDir
	defer func() {
		sysBlockRoot = origSys
		streamProcMountsPath = origMounts
		storageContainerRoot = origContainer
		streamDufsConfPath = origDufs
		streamTokenValidator = origAuth
		diskBusyLockPath = origLock
		diskEjectedDir = origEj
	}()
	sysBlockRoot = sysBlk
	streamProcMountsPath = mountsFile
	storageContainerRoot = container
	streamDufsConfPath = confPath
	streamTokenValidator = func(tok string) bool { return tok == "tok12345" }
	diskBusyLockPath = lockPath
	diskEjectedDir = ejDir

	// Reject internal flash devices on eject and mount
	for _, h := range []func(http.ResponseWriter, *http.Request){handleFileDiskEject, handleFileDiskMount} {
		req := httptest.NewRequest(http.MethodPost, "/files/disk/op?token=tok12345", bytes.NewBufferString(`{"device":"mtdblock0"}`))
		rr := httptest.NewRecorder()
		h(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for mtdblock0, got %d", rr.Code)
		}
	}

	// Eject unmounted attached drive marks ejected sentinel cleanly
	reqEj := httptest.NewRequest(http.MethodPost, "/files/disk/eject?token=tok12345", bytes.NewBufferString(`{"device":"sda"}`))
	rrEj := httptest.NewRecorder()
	handleFileDiskEject(rrEj, reqEj)
	if rrEj.Code != http.StatusOK {
		t.Fatalf("expected 200 ejecting sda, got %d (%s)", rrEj.Code, rrEj.Body.String())
	}
	var resMap map[string]interface{}
	if err := json.Unmarshal(rrEj.Body.Bytes(), &resMap); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	drv, _ := resMap["drive"].(map[string]interface{})
	if drv == nil || drv["ejected"] != true {
		t.Fatalf("expected drive.ejected=true after eject, got %+v", resMap)
	}
}
