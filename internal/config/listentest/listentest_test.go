// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package listentest

import (
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Every pair is two different loopback ports, inside the band and free to
// bind once Pair returns.
func TestPairIsTwoFreePortsInTheBand(t *testing.T) {
	low, high := band()
	if high-low < minBand {
		t.Skipf("this machine's ephemeral range starts at %d, so Pair falls back to port 0", high)
	}
	for range 200 {
		south, north := Pair(t)
		if south == north {
			t.Fatalf("Pair returned %s twice", south)
		}
		for _, addr := range []string{south, north} {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				t.Fatal(err)
			}
			p, err := strconv.Atoi(port)
			if err != nil {
				t.Fatal(err)
			}
			if host != "127.0.0.1" || p < low || p >= high {
				t.Fatalf("Pair returned %s, want 127.0.0.1 and a port in [%d, %d)", addr, low, high)
			}
			l, err := net.Listen("tcp", addr)
			if err != nil {
				t.Fatalf("%s is not free once Pair returns: %v", addr, err)
			}
			_ = l.Close()
		}
	}
}

// The band ends where this machine's ephemeral range starts, when that is
// lower than the default band's end.
func TestTheBandEndsBelowTheEphemeralRange(t *testing.T) {
	b, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		t.Skip("this system does not say its ephemeral range there")
	}
	f := strings.Fields(string(b))
	if len(f) != 2 {
		t.Fatalf("unexpected ip_local_port_range %q", b)
	}
	start, err := strconv.Atoi(f[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, high := band(); high > start {
		t.Errorf("the band ends at %d, inside the ephemeral range that starts at %d", high, start)
	}
}
