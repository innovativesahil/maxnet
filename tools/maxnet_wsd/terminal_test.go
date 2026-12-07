package main

import (
	"bufio"
	"bytes"
	"net/http"
	"testing"
	"time"
)

func TestComputeTrafficRateMbpsGuardsSpikesAndBaseline(t *testing.T) {
	now := time.Now()

	// First call / empty previous interface must return 0 (baseline sample)
	rx, tx := computeTrafficRateMbps("", "usb0", time.Time{}, now, 0, 3_600_000_000, 0, 1_000_000_000)
	if rx != 0 || tx != 0 {
		t.Fatalf("expected 0 baseline rate on initial sample, got rx=%v tx=%v", rx, tx)
	}

	// Interface switch must reset baseline
	rx, tx = computeTrafficRateMbps("eth0", "usb0", now.Add(-1*time.Second), now, 1000, 3_600_000_000, 500, 1_000_000_000)
	if rx != 0 || tx != 0 {
		t.Fatalf("expected 0 on interface switch, got rx=%v tx=%v", rx, tx)
	}

	// Stale idle gap (>10s) must reset baseline cleanly instead of dividing huge accumulated bytes
	rx, tx = computeTrafficRateMbps("usb0", "usb0", now.Add(-120*time.Second), now, 1_000_000, 3_600_000_000, 500_000, 50_000_000)
	if rx != 0 || tx != 0 {
		t.Fatalf("expected 0 after idle gap >10s, got rx=%v tx=%v", rx, tx)
	}

	// Impossible spike > 5000 Mbps in 1s (e.g. 27.96 Gbps = 3.495 GB delta in 1s) must clamp to 0
	rx, tx = computeTrafficRateMbps("usb0", "usb0", now.Add(-1*time.Second), now, 0, 3_495_000_000, 0, 100_000)
	if rx != 0 || tx != 0 {
		t.Fatalf("expected 0 on impossible 27.96 Gbps spike, got rx=%v tx=%v", rx, tx)
	}

	// Normal 10 Mbps download, 2 Mbps upload over 1 second
	rx, tx = computeTrafficRateMbps("usb0", "usb0", now.Add(-1*time.Second), now, 10_000_000, 11_250_000, 5_000_000, 5_250_000)
	if rx != 10.0 || tx != 2.0 {
		t.Fatalf("expected rx=10 tx=2, got rx=%v tx=%v", rx, tx)
	}
}

func TestParseTerminalControlMessage(t *testing.T) {
	kind, _, _, _, tok := parseTerminalControlMessage([]byte(`{"AuthToken":"abcdef1234567890abcdef1234567890"}`))
	if kind != "auth" || tok != "abcdef1234567890abcdef1234567890" {
		t.Fatalf("unexpected auth parse: kind=%s tok=%s", kind, tok)
	}

	kind, data, _, _, _ := parseTerminalControlMessage([]byte("0ls -la\r"))
	if kind != "input" || string(data) != "ls -la\r" {
		t.Fatalf("unexpected input parse: kind=%s data=%q", kind, string(data))
	}

	kind, _, cols, rows, _ := parseTerminalControlMessage([]byte(`1{"columns":120,"rows":36}`))
	if kind != "resize" || cols != 120 || rows != 36 {
		t.Fatalf("unexpected resize parse: kind=%s cols=%d rows=%d", kind, cols, rows)
	}
}

func TestReadAndFrameRoundTrip(t *testing.T) {
	// Client masked binary frame: FIN|BIN (0x82), MASK|len (0x86), mask, masked "0hello"
	raw := []byte{0x82, 0x86, 0x11, 0x22, 0x33, 0x44, '0' ^ 0x11, 'h' ^ 0x22, 'e' ^ 0x33, 'l' ^ 0x44, 'l' ^ 0x11, 'o' ^ 0x22}
	op, pl, err := readWSFrame(bufio.NewReader(bytes.NewReader(raw)), 1024)
	if err != nil {
		t.Fatalf("readWSFrame failed: %v", err)
	}
	if op != 0x02 || string(pl) != "0hello" {
		t.Fatalf("unexpected frame op=%d payload=%q", op, string(pl))
	}
}

func TestExtractRequestToken(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://10.0.0.1:7681/ws?token=tok123", nil)
	if got := extractRequestToken(req); got != "tok123" {
		t.Fatalf("expected tok123, got %q", got)
	}
}
