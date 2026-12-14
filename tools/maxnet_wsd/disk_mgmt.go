package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	sysBlockRoot         = "/sys/block"
	devRootPath          = "/dev"
	storageContainerRoot = "/mnt/storage"
	diskBusyLockPath     = "/tmp/maxnet_disk_busy.lock"
	diskEjectedDir       = "/tmp"
	diskOpMu             sync.Mutex
	lookPathFunc         = findSystemBinary
)

type driveFormatCapabilities struct {
	Ext4     bool `json:"ext4"`
	ExFAT    bool `json:"exfat"`
	VFAT     bool `json:"vfat"`
	NTFS     bool `json:"ntfs"`
	Smartctl bool `json:"smartctl"`
}

type driveRenameCapabilities struct {
	Ext4  bool `json:"ext4"`
	ExFAT bool `json:"exfat"`
	VFAT  bool `json:"vfat"`
	NTFS  bool `json:"ntfs"`
}

type driveHardwareInfo struct {
	Name          string `json:"name"`
	BaseDisk      string `json:"base_disk"`
	DevPath       string `json:"dev_path"`
	MountPath     string `json:"mount_path"`
	Label         string `json:"label"`
	DisplayName   string `json:"display_name"`
	UUID          string `json:"uuid"`
	FSType        string `json:"fs_type"`
	Mounted       bool   `json:"mounted"`
	Ejected       bool   `json:"ejected"`
	ReadOnly      bool   `json:"read_only"`
	TotalBytes    uint64 `json:"total_bytes"`
	UsedBytes     uint64 `json:"used_bytes"`
	AvailBytes    uint64 `json:"avail_bytes"`
	ReservedBytes uint64 `json:"reserved_bytes"`
	UsableBytes   uint64 `json:"usable_bytes"`
	TotalSpace    string `json:"total_space"`
	UsedSpace     string `json:"used_space"`
	FreeSpace     string `json:"free_space"`
	ReservedSpace string `json:"reserved_space"`
	UsableSpace   string `json:"usable_space"`
	UsedPct       int    `json:"used_pct"`
	Vendor        string `json:"vendor"`
	Model         string `json:"model"`
	Revision      string `json:"revision"`
	Serial        string `json:"serial"`
	USBSpeedMbps  int    `json:"usb_speed_mbps"`
	USBStandard   string `json:"usb_standard"`
	MediaType     string `json:"media_type"`
	Rotational    int    `json:"rotational"`
	Removable     bool   `json:"removable"`
	ReadAheadKB   int    `json:"read_ahead_kb"`
	SectorSize    int    `json:"sector_size"`
	SizeBytes     uint64 `json:"size_bytes"`
	IOErrors      uint64 `json:"io_errors"`
	IORequests    uint64 `json:"io_requests"`
	TempC         *int   `json:"temp_c"`
	TempStatus    string `json:"temp_status"`
	HealthStatus  string `json:"health_status"`
	PowerOnHours  *int   `json:"power_on_hours"`
	MountOptions  string `json:"mount_options"`
	ShareUNC      string `json:"share_unc"`
	CanRename     bool   `json:"can_rename"`
	RenameReason  string `json:"rename_reason,omitempty"`
}

type mountTableRow struct {
	Device  string
	Mount   string
	FSType  string
	Options string
}

type blockProbeMeta struct {
	Label  string
	UUID   string
	FSType string
}

var validExternalDevRe = regexp.MustCompile(`^(sd[a-z][0-9]*|nvme[0-9]+n[0-9]+(p[0-9]+)?)$`)

func findSystemBinary(name string) string {
	if p, err := exec.LookPath(name); err == nil && p != "" {
		return p
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
		cand := filepath.Join(dir, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

func detectDriveCapabilities() (driveFormatCapabilities, driveRenameCapabilities) {
	fcap := driveFormatCapabilities{
		Ext4:     lookPathFunc("mkfs.ext4") != "" || lookPathFunc("mke2fs") != "",
		ExFAT:    lookPathFunc("mkfs.exfat") != "",
		VFAT:     lookPathFunc("mkfs.vfat") != "" || lookPathFunc("mkfs.fat") != "",
		NTFS:     lookPathFunc("mkfs.ntfs") != "",
		Smartctl: lookPathFunc("smartctl") != "",
	}
	rcap := driveRenameCapabilities{
		Ext4:  lookPathFunc("e2label") != "" || lookPathFunc("tune2fs") != "",
		ExFAT: lookPathFunc("exfatlabel") != "" || lookPathFunc("tune.exfat") != "",
		VFAT:  lookPathFunc("fatlabel") != "" || lookPathFunc("dosfslabel") != "",
		NTFS:  lookPathFunc("ntfslabel") != "",
	}
	return fcap, rcap
}

func parseProcMountsRows() []mountTableRow {
	var rows []mountTableRow
	f, err := os.Open(streamProcMountsPath)
	if err != nil {
		return rows
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		rows = append(rows, mountTableRow{
			Device:  filepath.Clean(fields[0]),
			Mount:   filepath.Clean(fields[1]),
			FSType:  fields[2],
			Options: fields[3],
		})
	}
	return rows
}

func isDirectBlockMountAt(target string) bool {
	c := filepath.Clean(target)
	for _, r := range parseProcMountsRows() {
		if r.Mount == c && strings.HasPrefix(r.Device, "/dev/") {
			return true
		}
	}
	return false
}

func listMountedContainerDrives(containerRoot string) map[string]mountTableRow {
	out := make(map[string]mountTableRow)
	prefix := filepath.Clean(containerRoot) + "/"
	for _, r := range parseProcMountsRows() {
		if strings.HasPrefix(r.Mount, prefix) && strings.HasPrefix(r.Device, "/dev/") {
			sub := strings.TrimPrefix(r.Mount, prefix)
			if sub != "" && !strings.Contains(sub, "/") {
				out[sub] = r
			}
		}
	}
	return out
}

func readSysfsTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readSysfsUint(p string) (uint64, bool) {
	s := readSysfsTrim(p)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func baseDiskForPartition(name string) string {
	if strings.HasPrefix(name, "nvme") {
		if idx := strings.LastIndexByte(name, 'p'); idx > 0 {
			tail := name[idx+1:]
			if tail != "" && isAllDigits(tail) {
				return name[:idx]
			}
		}
		return name
	}
	i := len(name)
	for i > 0 && name[i-1] >= '0' && name[i-1] <= '9' {
		i--
	}
	if i > 0 && i < len(name) {
		return name[:i]
	}
	return name
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseBlockInfoLine(line string) blockProbeMeta {
	var m blockProbeMeta
	for _, kv := range []struct {
		key string
		dst *string
	}{
		{`LABEL="`, &m.Label},
		{`UUID="`, &m.UUID},
		{`TYPE="`, &m.FSType},
	} {
		idx := strings.Index(line, kv.key)
		if idx < 0 {
			continue
		}
		rest := line[idx+len(kv.key):]
		if end := strings.IndexByte(rest, '"'); end >= 0 {
			*kv.dst = strings.TrimSpace(rest[:end])
		}
	}
	return m
}

func readSuperblockMetaFallback(devPath string) blockProbeMeta {
	var out blockProbeMeta
	f, err := os.Open(devPath)
	if err != nil {
		return out
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, err := io.ReadFull(f, buf)
	if err != nil && n < 2048 {
		return out
	}

	if n >= 1168 && binary.LittleEndian.Uint16(buf[1080:1082]) == 0xEF53 {
		out.FSType = "ext4"
		lbl := strings.TrimRight(string(buf[1144:1160]), "\x00 ")
		out.Label = strings.TrimSpace(lbl)
		u := buf[1128:1144]
		out.UUID = fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
			binary.BigEndian.Uint32(u[0:4]),
			binary.BigEndian.Uint16(u[4:6]),
			binary.BigEndian.Uint16(u[6:8]),
			binary.BigEndian.Uint16(u[8:10]),
			u[10:16])
		return out
	}
	if n >= 90 && string(buf[82:90]) == "FAT32   " {
		out.FSType = "vfat"
		lbl := strings.TrimSpace(string(buf[71:82]))
		if lbl != "" && lbl != "NO NAME" {
			out.Label = lbl
		}
		return out
	}
	if n >= 11 && string(buf[3:11]) == "EXFAT   " {
		out.FSType = "exfat"
		return out
	}
	if n >= 11 && string(buf[3:11]) == "NTFS    " {
		out.FSType = "ntfs"
		return out
	}
	return out
}

func probeBlockMeta(devPath string) blockProbeMeta {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if blockBin := lookPathFunc("block"); blockBin != "" {
		if out, err := exec.CommandContext(ctx, blockBin, "info", devPath).Output(); err == nil {
			m := parseBlockInfoLine(string(out))
			if m.FSType != "" || m.Label != "" || m.UUID != "" {
				return m
			}
		}
	}
	return readSuperblockMetaFallback(devPath)
}

func resolveUSBHardwareAttrs(baseDisk string) (vendor, model, rev, serial string, usbSpeed int, usbStd string) {
	devDir := filepath.Join(sysBlockRoot, baseDisk, "device")
	vendor = readSysfsTrim(filepath.Join(devDir, "vendor"))
	model = readSysfsTrim(filepath.Join(devDir, "model"))
	rev = readSysfsTrim(filepath.Join(devDir, "rev"))
	if strings.HasPrefix(baseDisk, "nvme") {
		usbStd = "NVMe"
	}

	resolved, err := filepath.EvalSymlinks(devDir)
	if err != nil {
		return
	}
	cur := resolved
	for i := 0; i < 8; i++ {
		if spdStr := readSysfsTrim(filepath.Join(cur, "speed")); spdStr != "" {
			if spd, err := strconv.Atoi(spdStr); err == nil && spd > 0 {
				usbSpeed = spd
				switch {
				case spd >= 10000:
					usbStd = "USB 3.2 (10 Gbps)"
				case spd >= 5000:
					usbStd = "USB 3.0 (5 Gbps)"
				case spd >= 480:
					usbStd = "USB 2.0 (480 Mbps)"
				default:
					usbStd = fmt.Sprintf("USB (%d Mbps)", spd)
				}
			}
			if serial == "" {
				serial = readSysfsTrim(filepath.Join(cur, "serial"))
			}
			if prod := readSysfsTrim(filepath.Join(cur, "product")); prod != "" && (model == "" || strings.EqualFold(model, "ProductCode")) {
				model = prod
			}
			if mfg := readSysfsTrim(filepath.Join(cur, "manufacturer")); mfg != "" && (vendor == "" || strings.EqualFold(vendor, "VendorCo")) {
				vendor = mfg
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur || parent == "/" || parent == "/sys" {
			break
		}
		cur = parent
	}
	return
}

type linuxSGIOReq struct {
	InterfaceID    int32
	DxferDirection int32
	CmdLen         uint8
	MxSbLen        uint8
	IovecCount     uint16
	DxferLen       uint32
	Dxferp         uintptr
	Cmdp           uintptr
	Sbp            uintptr
	Timeout        uint32
	Flags          uint32
	PackID         int32
	_pad           [4]byte
	UsrPtr         uintptr
	Status         uint8
	MaskedStatus   uint8
	MsgStatus      uint8
	SbLenWr        uint8
	HostStatus     uint16
	DriverStatus   uint16
	Resid          int32
	Duration       uint32
	Info           uint32
}

const (
	sgIOIoctl      = 0x2285
	sgDxferFromDev = -3
	sgInterfaceID  = 'S'
)

func probeSGThermalCelsius(devPath string) (int, bool) {
	f, err := os.OpenFile(devPath, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0, false
	}
	defer f.Close()

	// SCSI LOG SENSE (0x4D), Temperature log page (0x0D)
	cdb := [10]byte{0x4D, 0x00, 0x4D, 0x00, 0x00, 0x00, 0x00, 0x00, 64, 0x00}
	var data [64]byte
	var sense [32]byte
	hdr := linuxSGIOReq{
		InterfaceID:    sgInterfaceID,
		DxferDirection: sgDxferFromDev,
		CmdLen:         uint8(len(cdb)),
		MxSbLen:        uint8(len(sense)),
		DxferLen:       uint32(len(data)),
		Dxferp:         uintptr(unsafe.Pointer(&data[0])),
		Cmdp:           uintptr(unsafe.Pointer(&cdb[0])),
		Sbp:            uintptr(unsafe.Pointer(&sense[0])),
		Timeout:        1500,
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(sgIOIoctl), uintptr(unsafe.Pointer(&hdr)))
	if errno != 0 || hdr.Status != 0 || hdr.HostStatus != 0 || hdr.DriverStatus != 0 {
		return 0, false
	}
	if data[0]&0x3F != 0x0D {
		return 0, false
	}
	pageLen := int(binary.BigEndian.Uint16(data[2:4]))
	end := 4 + pageLen
	if end > len(data) {
		end = len(data)
	}
	off := 4
	for off+4 <= end {
		paramCode := binary.BigEndian.Uint16(data[off : off+2])
		paramLen := int(data[off+3])
		if off+4+paramLen > end || paramLen <= 0 {
			break
		}
		if paramCode == 0x0000 && paramLen >= 2 {
			t := int(int8(data[off+5]))
			if data[off+5] != 0xFF && t >= -10 && t <= 115 {
				return t, true
			}
		}
		off += 4 + paramLen
	}
	return 0, false
}

func probeDriveThermalAndHealth(baseDisk string, ioTimeouts uint64, hasSmartctl bool) (tempC *int, tempStatus string, healthStatus string, poh *int) {
	healthStatus = "Healthy (0 timeouts)"
	if ioTimeouts > 0 {
		healthStatus = fmt.Sprintf("Warning (%d I/O timeouts)", ioTimeouts)
	}
	if devState := readSysfsTrim(filepath.Join(sysBlockRoot, baseDisk, "device", "state")); devState != "" && devState != "running" {
		healthStatus = fmt.Sprintf("Warning (device %s)", devState)
	}
	tempStatus = "N/A (No thermal sensor)"

	// 1. Kernel hwmon / drivetemp under sysfs
	patterns := []string{
		filepath.Join(sysBlockRoot, baseDisk, "device", "hwmon", "hwmon*", "temp*_input"),
		filepath.Join(sysBlockRoot, baseDisk, "device", "*", "hwmon", "hwmon*", "temp*_input"),
	}
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			if milli, ok := readSysfsUint(m); ok && milli > 0 && milli < 150000 {
				v := int(milli / 1000)
				tempC = &v
				tempStatus = fmt.Sprintf("%d °C (drivetemp)", v)
				break
			}
		}
		if tempC != nil {
			break
		}
	}

	// 2. smartctl JSON probe when installed
	baseDev := filepath.Join(devRootPath, baseDisk)
	if hasSmartctl {
		smartBin := lookPathFunc("smartctl")
		if smartBin != "" {
			for _, args := range [][]string{
				{"-j", "-a", "-n", "standby", baseDev},
				{"-j", "-a", "-n", "standby", "-d", "sat", baseDev},
			} {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				out, _ := exec.CommandContext(ctx, smartBin, args...).Output()
				cancel()
				if len(out) == 0 {
					continue
				}
				var parsed struct {
					SmartStatus *struct {
						Passed *bool `json:"passed"`
					} `json:"smart_status"`
					Temperature *struct {
						Current *int `json:"current"`
					} `json:"temperature"`
					PowerOnTime *struct {
						Hours *int `json:"hours"`
					} `json:"power_on_time"`
				}
				if json.Unmarshal(out, &parsed) == nil {
					if parsed.SmartStatus != nil && parsed.SmartStatus.Passed != nil {
						if *parsed.SmartStatus.Passed {
							if ioTimeouts == 0 {
								healthStatus = "Healthy (SMART PASSED)"
							}
						} else {
							healthStatus = "Warning (SMART FAILED)"
						}
					}
					if parsed.Temperature != nil && parsed.Temperature.Current != nil {
						v := *parsed.Temperature.Current
						if v > -20 && v < 120 {
							tempC = &v
							tempStatus = fmt.Sprintf("%d °C (SMART)", v)
						}
					}
					if parsed.PowerOnTime != nil && parsed.PowerOnTime.Hours != nil && *parsed.PowerOnTime.Hours >= 0 {
						poh = parsed.PowerOnTime.Hours
					}
					if tempC != nil || (parsed.SmartStatus != nil && parsed.SmartStatus.Passed != nil) {
						break
					}
				}
			}
		}
	}

	// 3. Probe SCSI LOG SENSE thermal page only on SSD/HDD or USB 3.0+ bridges that may expose thermal telemetry
	// (avoids incrementing kernel SCSI ioerr_cnt on basic USB 2.0 flash sticks with ILLEGAL REQUEST)
	if tempC == nil && (strings.HasPrefix(baseDisk, "nvme") || !strings.HasPrefix(baseDisk, "sd") || shouldProbeSCSITemp(baseDisk)) {
		if v, ok := probeSGThermalCelsius(baseDev); ok {
			tempC = &v
			tempStatus = fmt.Sprintf("%d °C (SCSI sensor)", v)
		}
	}

	return tempC, tempStatus, healthStatus, poh
}

func shouldProbeSCSITemp(baseDisk string) bool {
	if rot, ok := readSysfsUint(filepath.Join(sysBlockRoot, baseDisk, "queue", "rotational")); ok && rot == 0 {
		return true
	}
	_, _, _, _, spd, _ := resolveUSBHardwareAttrs(baseDisk)
	return spd >= 5000
}

func supportsRenameForFS(fsType string, rcap driveRenameCapabilities) (bool, string) {
	switch strings.ToLower(strings.TrimSpace(fsType)) {
	case "ext2", "ext3", "ext4":
		if rcap.Ext4 {
			return true, ""
		}
		return false, "Requires e2fsprogs (e2label/tune2fs) in firmware"
	case "vfat", "fat", "msdos":
		if rcap.VFAT {
			return true, ""
		}
		return false, "Requires dosfstools (fatlabel) in firmware"
	case "exfat":
		if rcap.ExFAT {
			return true, ""
		}
		return false, "Requires exfatprogs (exfatlabel) in firmware"
	case "ntfs", "ntfs3", "fuseblk":
		if rcap.NTFS {
			return true, ""
		}
		return false, "Requires ntfs-3g-utils (ntfslabel) in firmware"
	default:
		return false, "Unsupported filesystem for online/offline rename"
	}
}

func collectAttachedDrives() ([]driveHardwareInfo, driveFormatCapabilities, driveRenameCapabilities) {
	fcap, rcap := detectDriveCapabilities()
	mounts := parseProcMountsRows()
	lanIP := detectRouterLANIPv4()

	mountByDev := make(map[string]mountTableRow)
	for _, r := range mounts {
		if strings.HasPrefix(r.Device, "/dev/") {
			if existing, ok := mountByDev[r.Device]; !ok || strings.HasPrefix(r.Mount, filepath.Clean(storageContainerRoot)+"/") {
				if existing.Mount == "" || strings.HasPrefix(r.Mount, filepath.Clean(storageContainerRoot)+"/") {
					mountByDev[r.Device] = r
				}
			}
		}
	}

	entries, err := os.ReadDir(sysBlockRoot)
	if err != nil {
		return nil, fcap, rcap
	}

	var diskNames []string
	for _, e := range entries {
		name := e.Name()
		if !validExternalDevRe.MatchString(name) {
			continue
		}
		diskNames = append(diskNames, name)
	}
	sort.Strings(diskNames)

	var partTargets []string
	for _, base := range diskNames {
		if !isWholeExternalDisk(base) {
			continue
		}
		baseDir := filepath.Join(sysBlockRoot, base)
		subEntries, _ := os.ReadDir(baseDir)
		var parts []string
		for _, se := range subEntries {
			pn := se.Name()
			if validExternalDevRe.MatchString(pn) && pn != base {
				if _, stErr := os.Stat(filepath.Join(baseDir, pn, "partition")); stErr == nil {
					parts = append(parts, pn)
				}
			}
		}
		sort.Strings(parts)
		if len(parts) > 0 {
			partTargets = append(partTargets, parts...)
		} else {
			partTargets = append(partTargets, base)
		}
	}

	var out []driveHardwareInfo
	for _, pname := range partTargets {
		base := baseDiskForPartition(pname)
		devPath := filepath.Join(devRootPath, pname)
		blkPath := filepath.Join(sysBlockRoot, pname)
		if pname != base {
			blkPath = filepath.Join(sysBlockRoot, base, pname)
		}
		sectors, _ := readSysfsUint(filepath.Join(blkPath, "size"))
		if sectors == 0 {
			continue
		}
		sectorSize := 512
		if ss, ok := readSysfsUint(filepath.Join(sysBlockRoot, base, "queue", "hw_sector_size")); ok && ss > 0 {
			sectorSize = int(ss)
		}
		sizeBytes := sectors * uint64(sectorSize)
		rot := 1
		if rv, ok := readSysfsUint(filepath.Join(sysBlockRoot, base, "queue", "rotational")); ok {
			rot = int(rv)
		}
		removable := false
		if rem, ok := readSysfsUint(filepath.Join(sysBlockRoot, base, "removable")); ok && rem == 1 {
			removable = true
		}
		raKB := 0
		if ra, ok := readSysfsUint(filepath.Join(sysBlockRoot, base, "queue", "read_ahead_kb")); ok {
			raKB = int(ra)
		}
		ioErrs, _ := readSysfsUint(filepath.Join(sysBlockRoot, base, "device", "ioerr_cnt"))
		ioTimeouts, _ := readSysfsUint(filepath.Join(sysBlockRoot, base, "device", "iotmo_cnt"))
		ioReqs, _ := readSysfsUint(filepath.Join(sysBlockRoot, base, "device", "iorequest_cnt"))

		vendor, model, rev, serial, usbSpd, usbStd := resolveUSBHardwareAttrs(base)
		mediaType := "USB Drive"
		if strings.HasPrefix(base, "nvme") {
			mediaType = "NVMe SSD"
		} else if removable && rot == 0 {
			mediaType = "USB Flash / SSD"
		} else if removable {
			mediaType = "USB Flash Drive"
		} else if rot == 0 {
			mediaType = "External SSD"
		} else {
			mediaType = "USB HDD"
		}

		meta := probeBlockMeta(devPath)
		mRow, isMounted := mountByDev[devPath]
		fsType := meta.FSType
		if isMounted && mRow.FSType != "" {
			fsType = mRow.FSType
		}
		if fsType == "fuseblk" && meta.FSType != "" {
			fsType = meta.FSType
		}

		var totalBytes, usedBytes, availBytes, reservedBytes, usableBytes uint64
		var usedPct int
		totalStr, usedStr, freeStr, resStr, usableStr := formatHumanStorageBytes(sizeBytes), "--", "--", "0 B", "--"

		if isMounted {
			var st syscall.Statfs_t
			if err := syscall.Statfs(mRow.Mount, &st); err == nil && st.Blocks > 0 {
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
					usedPct = int((usedBytes * 100) / usableBytes)
				}
				totalStr = formatHumanStorageBytes(totalBytes)
				usedStr = formatHumanStorageBytes(usedBytes)
				freeStr = formatHumanStorageBytes(availBytes)
				resStr = formatHumanStorageBytes(reservedBytes)
				usableStr = formatHumanStorageBytes(usableBytes)
			}
		}

		readOnly := false
		for _, opt := range strings.Split(mRow.Options, ",") {
			if strings.TrimSpace(opt) == "ro" {
				readOnly = true
				break
			}
		}

		tempC, tempStatus, healthStatus, poh := probeDriveThermalAndHealth(base, ioTimeouts, fcap.Smartctl)
		canRen, renReason := supportsRenameForFS(fsType, rcap)

		dispName := pname
		if meta.Label != "" {
			dispName = fmt.Sprintf("%s (%s)", meta.Label, pname)
		}
		shareUNC := ""
		if lanIP != "" {
			shareUNC = fmt.Sprintf(`\\%s\%s`, lanIP, pname)
		}
		ejected := false
		if !isMounted {
			if _, ejErr := os.Stat(ejectedSentinelPath(pname)); ejErr == nil {
				ejected = true
			}
		}

		out = append(out, driveHardwareInfo{
			Name:          pname,
			BaseDisk:      base,
			DevPath:       devPath,
			MountPath:     mRow.Mount,
			Label:         meta.Label,
			DisplayName:   dispName,
			UUID:          meta.UUID,
			FSType:        strings.ToUpper(fsType),
			Mounted:       isMounted,
			Ejected:       ejected,
			ReadOnly:      readOnly,
			TotalBytes:    totalBytes,
			UsedBytes:     usedBytes,
			AvailBytes:    availBytes,
			ReservedBytes: reservedBytes,
			UsableBytes:   usableBytes,
			TotalSpace:    totalStr,
			UsedSpace:     usedStr,
			FreeSpace:     freeStr,
			ReservedSpace: resStr,
			UsableSpace:   usableStr,
			UsedPct:       usedPct,
			Vendor:        vendor,
			Model:         model,
			Revision:      rev,
			Serial:        serial,
			USBSpeedMbps:  usbSpd,
			USBStandard:   usbStd,
			MediaType:     mediaType,
			Rotational:    rot,
			Removable:     removable,
			ReadAheadKB:   raKB,
			SectorSize:    sectorSize,
			SizeBytes:     sizeBytes,
			IOErrors:      ioErrs,
			IORequests:    ioReqs,
			TempC:         tempC,
			TempStatus:    tempStatus,
			HealthStatus:  healthStatus,
			PowerOnHours:  poh,
			MountOptions:  mRow.Options,
			ShareUNC:      shareUNC,
			CanRename:     canRen,
			RenameReason:  renReason,
		})
	}
	return out, fcap, rcap
}

func isWholeExternalDisk(name string) bool {
	if strings.HasPrefix(name, "sd") && len(name) == 3 && name[2] >= 'a' && name[2] <= 'z' {
		return true
	}
	if strings.HasPrefix(name, "nvme") {
		idx := strings.LastIndexByte(name, 'p')
		if idx < 0 || !isAllDigits(name[idx+1:]) {
			return true
		}
	}
	return false
}

func validateVolumeLabelForFS(fsType, raw string) (string, error) {
	clean := strings.TrimSpace(raw)
	for _, r := range clean {
		if r < 32 || r == 127 || r == '/' || r == '\\' || r == '"' || r == '\'' || r == '`' || r == '$' {
			return "", fmt.Errorf("volume name contains invalid characters")
		}
	}
	normFS := strings.ToLower(strings.TrimSpace(fsType))
	switch normFS {
	case "vfat", "fat", "msdos":
		if len(clean) > 11 {
			return "", fmt.Errorf("FAT32 volume name max length is 11 characters")
		}
		for _, r := range clean {
			if r > 127 {
				return "", fmt.Errorf("FAT32 volume name must use ASCII characters")
			}
		}
		return strings.ToUpper(clean), nil
	case "exfat":
		if len([]rune(clean)) > 15 {
			return "", fmt.Errorf("exFAT volume name max length is 15 characters")
		}
		return clean, nil
	case "ext2", "ext3", "ext4":
		if len(clean) > 16 {
			return "", fmt.Errorf("EXT4 volume name max length is 16 bytes")
		}
		return clean, nil
	case "ntfs", "ntfs3", "fuseblk":
		if len([]rune(clean)) > 32 {
			return "", fmt.Errorf("NTFS volume name max length is 32 characters")
		}
		return clean, nil
	default:
		if len(clean) > 16 {
			return "", fmt.Errorf("volume name max length is 16 characters")
		}
		return clean, nil
	}
}

func ejectedSentinelPath(devName string) string {
	return filepath.Join(diskEjectedDir, "maxnet_ejected_"+devName)
}

func findDriveByName(drives []driveHardwareInfo, devName string) *driveHardwareInfo {
	for i := range drives {
		if drives[i].Name == devName {
			return &drives[i]
		}
	}
	return nil
}

func acquireDiskBusyLock(devName string) error {
	payload := fmt.Sprintf("%d %s\n", time.Now().Unix(), devName)
	return os.WriteFile(diskBusyLockPath, []byte(payload), 0o600)
}

func releaseDiskBusyLock() {
	_ = os.Remove(diskBusyLockPath)
}

func strictUnmountDevice(devPath string) error {
	for _, row := range parseProcMountsRows() {
		if row.Device != devPath {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		out, err := exec.CommandContext(ctx, "umount", row.Mount).CombinedOutput()
		cancel()
		if err != nil {
			detail := strings.TrimSpace(string(out))
			if fuserBin := lookPathFunc("fuser"); fuserBin != "" {
				ctxF, cancelF := context.WithTimeout(context.Background(), 3*time.Second)
				fOut, _ := exec.CommandContext(ctxF, fuserBin, "-m", row.Mount).CombinedOutput()
				cancelF()
				if pids := strings.TrimSpace(string(fOut)); pids != "" {
					detail += " (busy PIDs: " + pids + ")"
				}
			}
			if detail == "" {
				detail = err.Error()
			}
			return fmt.Errorf("cannot unmount %s safely: %s", row.Mount, detail)
		}
	}
	for _, row := range parseProcMountsRows() {
		if row.Device == devPath {
			return fmt.Errorf("partition %s still mounted at %s", devPath, row.Mount)
		}
	}
	return nil
}

func mountPartitionToContainer(devPath, pname, fsType string) (string, error) {
	mountTarget := filepath.Join(storageContainerRoot, pname)
	if err := os.MkdirAll(mountTarget, 0o775); err != nil {
		return "", err
	}
	normFS := strings.ToLower(strings.TrimSpace(fsType))
	var args []string
	switch normFS {
	case "ntfs", "ntfs3":
		args = []string{"-t", "ntfs3", "-o", "rw,noatime", devPath, mountTarget}
	case "vfat", "fat", "msdos":
		args = []string{"-t", "vfat", "-o", "rw,noatime,umask=000,iocharset=utf8", devPath, mountTarget}
	case "exfat":
		args = []string{"-t", "exfat", "-o", "rw,noatime,umask=000", devPath, mountTarget}
	case "ext2", "ext3", "ext4":
		args = []string{"-t", normFS, "-o", "rw,noatime", devPath, mountTarget}
	default:
		args = []string{"-o", "rw,noatime", devPath, mountTarget}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	out, err := exec.CommandContext(ctx, "mount", args...).CombinedOutput()
	cancel()
	if err != nil && (normFS == "ntfs" || normFS == "ntfs3") {
		if ntfs3g := lookPathFunc("ntfs-3g"); ntfs3g != "" {
			ctx2, cancel2 := context.WithTimeout(context.Background(), 15*time.Second)
			out, err = exec.CommandContext(ctx2, ntfs3g, devPath, mountTarget, "-o", "rw,noatime,big_writes,allow_other,umask=000").CombinedOutput()
			cancel2()
		}
	}
	if err != nil && normFS == "vfat" {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 15*time.Second)
		out, err = exec.CommandContext(ctx2, "mount", "-t", "vfat", "-o", "rw,noatime,umask=000", devPath, mountTarget).CombinedOutput()
		cancel2()
	}
	if err != nil {
		return "", fmt.Errorf("mount failed: %s", strings.TrimSpace(string(out)))
	}
	_ = os.Chmod(mountTarget, 0o775)
	return mountTarget, nil
}

func stopStorageServicesForDiskOp() {
	if _, err := os.Stat("/etc/init.d/dufs"); err == nil {
		_ = exec.Command("/etc/init.d/dufs", "stop").Run()
	}
	if _, err := os.Stat("/etc/init.d/samba4"); err == nil {
		_ = exec.Command("/etc/init.d/samba4", "stop").Run()
	}
	time.Sleep(350 * time.Millisecond)
}

func restoreStorageServicesAfterDiskOp() {
	if _, err := os.Stat("/usr/bin/maxnet_storage_manager.sh"); err == nil {
		_ = exec.Command("/usr/bin/maxnet_storage_manager.sh", "--update").Run()
	}
	if _, err := os.Stat("/etc/init.d/dufs"); err == nil {
		_ = exec.Command("/etc/init.d/dufs", "restart").Run()
	}
}

func handleFileDrives(w http.ResponseWriter, r *http.Request) {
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

	drives, fcap, rcap := collectAttachedDrives()
	if drives == nil {
		drives = []driveHardwareInfo{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":              "ok",
		"mount_root":          storageContainerRoot,
		"capabilities":        fcap,
		"rename_capabilities": rcap,
		"drives":              drives,
	})
}

func handleFileDiskRename(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Device string `json:"device"`
		Label  string `json:"label"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	devName := strings.TrimSpace(req.Device)
	if !validExternalDevRe.MatchString(devName) {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid external drive identifier")
		return
	}

	diskOpMu.Lock()
	defer diskOpMu.Unlock()

	drives, _, rcap := collectAttachedDrives()
	var target *driveHardwareInfo
	for i := range drives {
		if drives[i].Name == devName {
			target = &drives[i]
			break
		}
	}
	if target == nil {
		writeZipJSONError(w, http.StatusNotFound, "USB drive not attached")
		return
	}
	okRen, renReason := supportsRenameForFS(target.FSType, rcap)
	if !okRen {
		writeZipJSONError(w, http.StatusBadRequest, renReason)
		return
	}
	validLabel, vErr := validateVolumeLabelForFS(target.FSType, req.Label)
	if vErr != nil {
		writeZipJSONError(w, http.StatusBadRequest, vErr.Error())
		return
	}

	fsLow := strings.ToLower(target.FSType)
	needUnmount := fsLow != "ext2" && fsLow != "ext3" && fsLow != "ext4"

	_ = acquireDiskBusyLock(devName)
	defer releaseDiskBusyLock()

	wasMounted := target.Mounted
	if needUnmount && wasMounted {
		stopStorageServicesForDiskOp()
		if err := strictUnmountDevice(target.DevPath); err != nil {
			restoreStorageServicesAfterDiskOp()
			writeZipJSONError(w, http.StatusConflict, err.Error())
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch fsLow {
	case "ext2", "ext3", "ext4":
		if bin := lookPathFunc("e2label"); bin != "" {
			cmd = exec.CommandContext(ctx, bin, target.DevPath, validLabel)
		} else {
			cmd = exec.CommandContext(ctx, lookPathFunc("tune2fs"), "-L", validLabel, target.DevPath)
		}
	case "vfat", "fat", "msdos":
		if bin := lookPathFunc("fatlabel"); bin != "" {
			cmd = exec.CommandContext(ctx, bin, target.DevPath, validLabel)
		} else {
			cmd = exec.CommandContext(ctx, lookPathFunc("dosfslabel"), target.DevPath, validLabel)
		}
	case "exfat":
		if bin := lookPathFunc("exfatlabel"); bin != "" {
			cmd = exec.CommandContext(ctx, bin, target.DevPath, validLabel)
		} else {
			cmd = exec.CommandContext(ctx, lookPathFunc("tune.exfat"), "-L", validLabel, target.DevPath)
		}
	case "ntfs", "ntfs3", "fuseblk":
		cmd = exec.CommandContext(ctx, lookPathFunc("ntfslabel"), target.DevPath, validLabel)
	}

	out, err := cmd.CombinedOutput()
	if needUnmount && wasMounted {
		_, _ = mountPartitionToContainer(target.DevPath, devName, fsLow)
		restoreStorageServicesAfterDiskOp()
	} else {
		if _, statErr := os.Stat("/usr/bin/maxnet_storage_manager.sh"); statErr == nil {
			_ = exec.Command("/usr/bin/maxnet_storage_manager.sh", "--update").Run()
		}
	}

	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		writeZipJSONError(w, http.StatusInternalServerError, "Volume rename failed: "+msg)
		return
	}

	updatedDrives, _, _ := collectAttachedDrives()
	var updated *driveHardwareInfo
	for i := range updatedDrives {
		if updatedDrives[i].Name == devName {
			updated = &updatedDrives[i]
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"label":   validLabel,
		"drive":   updated,
		"message": fmt.Sprintf("Drive %s renamed to %q", devName, validLabel),
	})
}

func handleFileDiskFormat(w http.ResponseWriter, r *http.Request) {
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

	var req struct {
		Device  string `json:"device"`
		FSType  string `json:"fs_type"`
		Label   string `json:"label"`
		Confirm string `json:"confirm"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid format payload")
		return
	}
	devName := strings.TrimSpace(req.Device)
	if !validExternalDevRe.MatchString(devName) {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid external drive identifier")
		return
	}
	if strings.TrimSpace(req.Confirm) != devName {
		writeZipJSONError(w, http.StatusBadRequest, fmt.Sprintf("Confirmation mismatch: enter %q exactly to format", devName))
		return
	}

	fsLow := strings.ToLower(strings.TrimSpace(req.FSType))
	switch fsLow {
	case "ext4", "exfat", "vfat", "ntfs":
	default:
		writeZipJSONError(w, http.StatusBadRequest, "Unsupported target filesystem (choose ext4, exfat, vfat, or ntfs)")
		return
	}

	validLabel, vErr := validateVolumeLabelForFS(fsLow, req.Label)
	if vErr != nil {
		writeZipJSONError(w, http.StatusBadRequest, vErr.Error())
		return
	}

	diskOpMu.Lock()
	defer diskOpMu.Unlock()

	drives, fcap, _ := collectAttachedDrives()
	var target *driveHardwareInfo
	for i := range drives {
		if drives[i].Name == devName {
			target = &drives[i]
			break
		}
	}
	if target == nil {
		writeZipJSONError(w, http.StatusNotFound, "USB drive not attached")
		return
	}

	var mkfsBin string
	var args []string
	switch fsLow {
	case "ext4":
		if !fcap.Ext4 {
			writeZipJSONError(w, http.StatusBadRequest, "mkfs.ext4 is not installed in current firmware")
			return
		}
		mkfsBin = lookPathFunc("mkfs.ext4")
		if mkfsBin == "" {
			mkfsBin = lookPathFunc("mke2fs")
			args = []string{"-t", "ext4", "-F", "-q", "-m", "1"}
		} else {
			args = []string{"-F", "-q", "-m", "1"}
		}
		if validLabel != "" {
			args = append(args, "-L", validLabel)
		}
		args = append(args, target.DevPath)
	case "vfat":
		if !fcap.VFAT {
			writeZipJSONError(w, http.StatusBadRequest, "mkfs.vfat (dosfstools) is not installed in current firmware")
			return
		}
		mkfsBin = lookPathFunc("mkfs.vfat")
		if mkfsBin == "" {
			mkfsBin = lookPathFunc("mkfs.fat")
		}
		args = []string{"-F", "32", "-I"}
		if validLabel != "" {
			args = append(args, "-n", validLabel)
		}
		args = append(args, target.DevPath)
	case "exfat":
		if !fcap.ExFAT {
			writeZipJSONError(w, http.StatusBadRequest, "mkfs.exfat (exfatprogs) is not installed in current firmware")
			return
		}
		mkfsBin = lookPathFunc("mkfs.exfat")
		if validLabel != "" {
			args = append(args, "-L", validLabel)
		}
		args = append(args, target.DevPath)
	case "ntfs":
		if !fcap.NTFS {
			writeZipJSONError(w, http.StatusBadRequest, "mkfs.ntfs (ntfs-3g-utils) is not installed in current firmware")
			return
		}
		mkfsBin = lookPathFunc("mkfs.ntfs")
		args = []string{"-F", "-f"}
		if validLabel != "" {
			args = append(args, "-L", validLabel)
		}
		args = append(args, target.DevPath)
	}

	_ = acquireDiskBusyLock(devName)
	defer releaseDiskBusyLock()

	stopStorageServicesForDiskOp()
	if err := strictUnmountDevice(target.DevPath); err != nil {
		restoreStorageServicesAfterDiskOp()
		writeZipJSONError(w, http.StatusConflict, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	out, fmtErr := exec.CommandContext(ctx, mkfsBin, args...).CombinedOutput()
	cancel()

	var mountErr error
	if fmtErr == nil {
		_ = os.Remove(ejectedSentinelPath(devName))
		_, mountErr = mountPartitionToContainer(target.DevPath, devName, fsLow)
	} else {
		_, _ = mountPartitionToContainer(target.DevPath, devName, strings.ToLower(target.FSType))
	}
	restoreStorageServicesAfterDiskOp()

	if fmtErr != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = fmtErr.Error()
		}
		writeZipJSONError(w, http.StatusInternalServerError, "Format failed: "+msg)
		return
	}
	if mountErr != nil {
		writeZipJSONError(w, http.StatusInternalServerError, "Formatted successfully, but remount failed: "+mountErr.Error())
		return
	}

	updatedDrives, _, _ := collectAttachedDrives()
	updated := findDriveByName(updatedDrives, devName)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"drive":   updated,
		"message": fmt.Sprintf("Formatted %s as %s cleanly", devName, strings.ToUpper(fsLow)),
	})
}

func parseDiskDevicePost(w http.ResponseWriter, r *http.Request) (string, bool) {
	applyStorageCORS(w, r, "POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return "", false
	}
	if r.Method != http.MethodPost {
		writeZipJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return "", false
	}
	if !authorizeDufsOrSessionRequest(r) {
		writeZipJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return "", false
	}
	var req struct {
		Device string `json:"device"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8*1024)).Decode(&req); err != nil {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid request body")
		return "", false
	}
	devName := strings.TrimSpace(req.Device)
	if !validExternalDevRe.MatchString(devName) {
		writeZipJSONError(w, http.StatusBadRequest, "Invalid external drive identifier")
		return "", false
	}
	return devName, true
}

// handleFileDiskEject strictly unmounts an attached external partition without lazy force,
// marks an ejected sentinel so the automounter does not immediately re-mount it before replug,
// and reloads Samba/dufs cleanly.
func handleFileDiskEject(w http.ResponseWriter, r *http.Request) {
	devName, ok := parseDiskDevicePost(w, r)
	if !ok {
		return
	}

	diskOpMu.Lock()
	defer diskOpMu.Unlock()

	drives, _, _ := collectAttachedDrives()
	target := findDriveByName(drives, devName)
	if target == nil {
		writeZipJSONError(w, http.StatusNotFound, "USB drive not attached")
		return
	}

	_ = acquireDiskBusyLock(devName)
	defer releaseDiskBusyLock()

	if err := os.MkdirAll(diskEjectedDir, 0o755); err != nil {
		writeZipJSONError(w, http.StatusInternalServerError, "Failed to record eject state")
		return
	}
	_ = os.WriteFile(ejectedSentinelPath(devName), []byte(fmt.Sprintf("%d %s\n", time.Now().Unix(), target.DevPath)), 0o600)

	if target.Mounted {
		stopStorageServicesForDiskOp()
		if err := strictUnmountDevice(target.DevPath); err != nil {
			_ = os.Remove(ejectedSentinelPath(devName))
			restoreStorageServicesAfterDiskOp()
			writeZipJSONError(w, http.StatusConflict, err.Error())
			return
		}
		_ = os.Remove(filepath.Join(storageContainerRoot, devName))
		restoreStorageServicesAfterDiskOp()
	}

	updatedDrives, _, _ := collectAttachedDrives()
	updated := findDriveByName(updatedDrives, devName)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"drive":   updated,
		"message": fmt.Sprintf("Safely ejected /%s — safe to unplug USB drive", devName),
	})
}

// handleFileDiskMount mounts an attached (e.g. safely ejected) external partition back under /mnt/storage/<dev>.
func handleFileDiskMount(w http.ResponseWriter, r *http.Request) {
	devName, ok := parseDiskDevicePost(w, r)
	if !ok {
		return
	}

	diskOpMu.Lock()
	defer diskOpMu.Unlock()

	drives, _, _ := collectAttachedDrives()
	target := findDriveByName(drives, devName)
	if target == nil {
		writeZipJSONError(w, http.StatusNotFound, "USB drive not attached")
		return
	}

	_ = acquireDiskBusyLock(devName)
	defer releaseDiskBusyLock()
	_ = os.Remove(ejectedSentinelPath(devName))

	if !target.Mounted {
		if _, err := mountPartitionToContainer(target.DevPath, devName, strings.ToLower(target.FSType)); err != nil {
			writeZipJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	restoreStorageServicesAfterDiskOp()

	updatedDrives, _, _ := collectAttachedDrives()
	updated := findDriveByName(updatedDrives, devName)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"drive":   updated,
		"message": fmt.Sprintf("Mounted /%s cleanly", devName),
	})
}

func isContainerStorageRoot(root string) bool {
	return filepath.Clean(root) == filepath.Clean(storageContainerRoot) && !isDirectBlockMountAt(storageContainerRoot)
}

func splitContainerDriveRel(normRel string) (drv, sub string, ok bool) {
	cleaned := strings.Trim(strings.ReplaceAll(strings.TrimSpace(normRel), "\\", "/"), "/")
	if cleaned == "" {
		return "", "", false
	}
	parts := strings.SplitN(cleaned, "/", 2)
	drv = parts[0]
	if drv == "" || drv == "." || drv == ".." || drv == maxnetTrashDirName {
		return "", "", false
	}
	if len(parts) == 2 {
		sub = parts[1]
	}
	return drv, sub, true
}

func parseCleanURLSegments(rawPath string) ([]string, bool) {
	decoded := rawPath
	if unesc, err := url.PathUnescape(rawPath); err == nil {
		decoded = unesc
	}
	decoded = strings.ReplaceAll(decoded, "\\", "/")
	var segs []string
	for _, s := range strings.Split(decoded, "/") {
		if s == "" || s == "." {
			continue
		}
		if s == ".." {
			return nil, false
		}
		segs = append(segs, s)
	}
	return segs, true
}

func checkContainerRootMutationBlocked(r *http.Request, root string) (string, bool) {
	if !isContainerStorageRoot(root) {
		return "", false
	}
	switch strings.ToUpper(strings.TrimSpace(r.Method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions, "PROPFIND":
		return "", false
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/files/") || strings.HasPrefix(p, "/_auth/") || strings.HasPrefix(p, "/s/") || p == "/logout" || p == "/favicon.ico" {
		return "", false
	}
	mountedDrives := listMountedContainerDrives(root)
	segs, ok := parseCleanURLSegments(p)
	if !ok || len(segs) < 2 {
		return "Changes at storage root (/) are blocked to protect router flash; open a USB drive folder (e.g. /sda) first.", true
	}
	if _, mounted := mountedDrives[segs[0]]; !mounted {
		return fmt.Sprintf("Drive %q is not an active mounted USB partition.", segs[0]), true
	}
	mUp := strings.ToUpper(strings.TrimSpace(r.Method))
	if mUp == "MOVE" || mUp == "COPY" {
		if dstHdr := strings.TrimSpace(r.Header.Get("Destination")); dstHdr != "" {
			u, err := url.Parse(dstHdr)
			if err != nil {
				return "Invalid Destination header", true
			}
			dstSegs, dOk := parseCleanURLSegments(u.Path)
			if !dOk || len(dstSegs) < 2 {
				return "Destination at storage root (/) is blocked; select a folder inside a mounted USB drive.", true
			}
			if _, mounted := mountedDrives[dstSegs[0]]; !mounted {
				return fmt.Sprintf("Destination drive %q is not an active mounted USB partition.", dstSegs[0]), true
			}
		}
	}
	return "", false
}
