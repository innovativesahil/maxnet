package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestParseSockaddrIn(t *testing.T) {
	buf := make([]byte, 16)
	binary.LittleEndian.PutUint16(buf[0:2], syscall.AF_INET)
	binary.BigEndian.PutUint16(buf[2:4], 5555)
	copy(buf[4:8], []byte{10, 200, 0, 3})

	ip, port, err := parseSockaddrIn(buf)
	if err != nil {
		t.Fatalf("parseSockaddrIn failed: %v", err)
	}
	if ip.String() != "10.200.0.3" || port != 5555 {
		t.Fatalf("got (%s, %d), want (10.200.0.3, 5555)", ip, port)
	}

	// Wrong family must error
	binary.LittleEndian.PutUint16(buf[0:2], syscall.AF_INET6)
	if _, _, err := parseSockaddrIn(buf); err == nil {
		t.Fatal("expected error for non-AF_INET family")
	}
}

func TestUSBSlotDirectoryLookup(t *testing.T) {
	tmp := t.TempDir()
	slotFile := filepath.Join(tmp, "usb_slot_map.json")
	devFile := filepath.Join(tmp, "usb_devices.json")

	// Fallback array format (usb_devices.json)
	if err := os.WriteFile(devFile, []byte(`[
		{"serial":"DISK01","virtual_ip":"10.0.0.1","device_type":"storage"},
		{"serial":"PHONE1","virtual_ip":"10.200.0.1","device_type":"phone"},
		{"serial":"PHONE2","virtual_ip":"10.200.0.2","device_type":"phone"}
	]`), 0644); err != nil {
		t.Fatal(err)
	}

	dir := NewUSBSlotDirectory(slotFile, devFile)
	if ser, ok := dir.LookupSerial("10.200.0.2"); !ok || ser != "PHONE2" {
		t.Fatalf("fallback lookup got (%q, %v), want (PHONE2, true)", ser, ok)
	}
	if _, ok := dir.LookupSerial("10.0.0.1"); ok {
		t.Fatal("storage device should not be mapped for ADB proxying")
	}

	// Primary slot map format overrides fallback dynamically
	if err := os.WriteFile(slotFile, []byte(`{
		"slots": {
			"10.200.0.1": {"serial":"NEW_SAMSUNG","slot":1,"virtual_ip":"10.200.0.1","adb_enabled":true,"port":1},
			"10.200.0.5": {"serial":"PIXEL_HUB5","slot":5,"virtual_ip":"10.200.0.5","adb_enabled":true,"port":2}
		}
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	if ser, ok := dir.LookupSerial("10.200.0.1"); !ok || ser != "NEW_SAMSUNG" {
		t.Fatalf("slot map lookup got (%q, %v), want (NEW_SAMSUNG, true)", ser, ok)
	}
	if ser, ok := dir.LookupSerial("10.200.0.5"); !ok || ser != "PIXEL_HUB5" {
		t.Fatalf("slot 5 lookup got (%q, %v), want (PIXEL_HUB5, true)", ser, ok)
	}
}

func startMockADBServer(t *testing.T, openPorts map[string]bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	readFrame := func(c net.Conn) (string, error) {
		var hdr [4]byte
		if _, err := io.ReadFull(c, hdr[:]); err != nil {
			return "", err
		}
		var n int
		if _, err := fmt.Sscanf(string(hdr[:]), "%04x", &n); err != nil {
			return "", err
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(c, buf); err != nil {
			return "", err
		}
		return string(buf), nil
	}

	writeFail := func(c net.Conn, msg string) {
		_, _ = c.Write([]byte(fmt.Sprintf("FAIL%04x%s", len(msg), msg)))
	}

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				cmd1, err := readFrame(conn)
				if err != nil {
					return
				}
				if !strings.HasPrefix(cmd1, "host:transport:") {
					writeFail(conn, "bad transport")
					return
				}
				serial := strings.TrimPrefix(cmd1, "host:transport:")
				_, _ = conn.Write([]byte("OKAY"))

				cmd2, err := readFrame(conn)
				if err != nil {
					return
				}
				if cmd2 == "tcpip:5555" {
					openPorts[serial+"/tcp:5555"] = true
					_, _ = conn.Write([]byte("OKAY"))
					return
				}
				key := serial + "/" + cmd2
				if !openPorts[key] {
					writeFail(conn, "connection refused")
					return
				}
				_, _ = conn.Write([]byte("OKAY"))

				// Echo back service banner + client payload cleanly
				buf := make([]byte, 256)
				for {
					n, err := conn.Read(buf)
					if n > 0 {
						reply := fmt.Sprintf("[%s]%s", key, string(buf[:n]))
						_, _ = conn.Write([]byte(reply))
					}
					if err != nil {
						return
					}
				}
			}(c)
		}
	}()

	return ln.Addr().String()
}

func TestUSBADBProxyEndToEndMux(t *testing.T) {
	adbAddr := startMockADBServer(t, map[string]bool{
		"SER_ONE/tcp:5555": true,
		"SER_TWO/tcp:8080": true,
	})

	tmp := t.TempDir()
	slotFile := filepath.Join(tmp, "usb_slot_map.json")
	if err := os.WriteFile(slotFile, []byte(`{
		"slots": {
			"10.200.0.1": {"serial":"SER_ONE","slot":1,"virtual_ip":"10.200.0.1","adb_enabled":true,"port":1},
			"10.200.0.2": {"serial":"SER_TWO","slot":2,"virtual_ip":"10.200.0.2","adb_enabled":true,"port":2}
		}
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	dir := NewUSBSlotDirectory(slotFile, "")
	proxy := NewUSBADBProxy(adbAddr, dir)

	testCall := func(vip string, port uint16, payload string) (string, error) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		defer ln.Close()

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			srvConn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			proxy.handleConnWithTarget(srvConn, func(net.Conn) (net.IP, uint16, error) {
				return net.ParseIP(vip).To4(), port, nil
			})
		}()

		cli, err := net.DialTimeout("tcp4", ln.Addr().String(), 2*time.Second)
		if err != nil {
			wg.Wait()
			return "", err
		}
		_ = cli.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = cli.Write([]byte(payload))
		if tcp, ok := cli.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		out, readErr := io.ReadAll(cli)
		_ = cli.Close()
		wg.Wait()
		if len(out) == 0 && readErr != nil {
			return "", readErr
		}
		return string(bytes.TrimSpace(out)), readErr
	}

	res1, err := testCall("10.200.0.1", 5555, "CNXN")
	if err != nil || res1 != "[SER_ONE/tcp:5555]CNXN" {
		t.Fatalf("slot 1 mux failed: res=%q err=%v", res1, err)
	}

	res2, err := testCall("10.200.0.2", 8080, "GET / HTTP/1.1")
	if err != nil || res2 != "[SER_TWO/tcp:8080]GET / HTTP/1.1" {
		t.Fatalf("slot 2 mux failed: res=%q err=%v", res2, err)
	}

	// Unopened non-5555 port must close promptly without hanging
	resClosed, err := testCall("10.200.0.1", 9999, "PING")
	if resClosed != "" {
		t.Fatalf("closed port returned unexpected body %q (err=%v)", resClosed, err)
	}
	_ = err
}

func TestUSBADBProxyAutoRearmsTCPIP5555(t *testing.T) {
	openMap := map[string]bool{}
	adbAddr := startMockADBServer(t, openMap)

	tmp := t.TempDir()
	slotFile := filepath.Join(tmp, "usb_slot_map.json")
	if err := os.WriteFile(slotFile, []byte(`{
		"slots": {
			"10.200.0.1": {"serial":"SER_NOTETHER","slot":1,"virtual_ip":"10.200.0.1","adb_enabled":true,"port":1}
		}
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	proxy := NewUSBADBProxy(adbAddr, NewUSBSlotDirectory(slotFile, ""))
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		srvConn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		proxy.handleConnWithTarget(srvConn, func(net.Conn) (net.IP, uint16, error) {
			return net.ParseIP("10.200.0.1").To4(), 5555, nil
		})
	}()

	cli, err := net.DialTimeout("tcp4", ln.Addr().String(), 3*time.Second)
	if err != nil {
		wg.Wait()
		t.Fatal(err)
	}
	_ = cli.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = cli.Write([]byte("CNXN_AFTER_DISABLE"))
	if tcp, ok := cli.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	out, _ := io.ReadAll(cli)
	_ = cli.Close()
	wg.Wait()

	if got := string(bytes.TrimSpace(out)); got != "[SER_NOTETHER/tcp:5555]CNXN_AFTER_DISABLE" {
		t.Fatalf("expected auto-rearm tcpip:5555 proxy output, got %q", got)
	}
}
