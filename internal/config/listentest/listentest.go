// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

// Package listentest picks the loopback addresses a test writes into a
// configuration's `listeners` block. It is the one place in the module that
// does, and the guard at the module root (listener_ports_test.go) keeps it so.
//
// It exists because the obvious helper is wrong, and has been written twice.
// "Listen on 127.0.0.1:0, read the address, close it, return it" hands back a
// port the kernel is free to give out again at once, so two calls in a row for
// the south and north listeners can return the same address. The config
// loader then refuses the pair ("listeners.north: must differ from
// listeners.south: the two surfaces never share a port"), and the test fails
// for a reason that has nothing to do with what it tests:
//
//   - server/'s freeAddr (phase 0015) failed control#117 and control#121, PRs
//     that changed no Go; control#122 replaced it with freeAddrs, which holds
//     both listeners open until both ports are known;
//   - internal/daemon's freeAddr (phase 0063) was written afresh with the old
//     pattern 18 days later, because freeAddrs lived in a _test.go file no
//     other package could import, and it failed control#193, a PR that moved
//     one Markdown file.
//
// So the helper is a package of its own, which any test in the module can
// import, and the guard refuses a second one.
//
// Holding both open stops the two ports being equal, but not another process
// taking one between Pair closing it and Control binding it, which control#122
// left as "far rarer". It is not rare in CI: `go test ./...` runs every
// package's tests at once, and each of them binds port 0 and opens connections
// all the time, all from the kernel's ephemeral range. control#196, the PR
// that made this package, failed that way: Control's bind of 127.0.0.1:34239
// was refused as in use, and the test's requests reached another package's
// server there, which answered 401. So Pair picks its ports from below the
// ephemeral range, where the kernel hands nothing out by itself.
package listentest

import (
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The band Pair picks from by default: below Linux's default ephemeral range
// (32768–60999) and macOS's and Windows' (49152–65535), and above the low
// ports services most often listen on. A port in it that is in use is skipped.
const (
	bandLow  = 10000
	bandHigh = 32768 // exclusive
	// minBand is the narrowest band worth picking from; below it, Pair falls
	// back to port 0 rather than retry its way through a few ports.
	minBand = 1000
	// attempts bounds the retries when picked ports are in use.
	attempts = 200
)

// Pair returns two loopback addresses, one for each listener, that nothing is
// listening on, that are never the same port, and that the kernel does not
// hand out to another process's bind of port 0 or outgoing connection.
//
// Both listeners are held open until both ports are known, and only then
// closed: two open sockets never share a port, so the addresses cannot be
// equal. Measured on one quiet machine over 200 000 pairs, closing the first
// before opening the second collided 40 times; holding both collided none.
//
// Each port is drawn at random from a band below the ephemeral range (band),
// and one already in use is skipped. With sixteen goroutines binding port 0
// as fast as they could, a released ephemeral port was taken before it was
// bound again 276 times in 5 000 picks; one from the band, none. A port can
// still be taken by something that binds that exact port, another Pair in a
// test running at the same time among them, which a random pick over some
// twenty thousand ports makes rare.
func Pair(t testing.TB) (south, north string) {
	t.Helper()
	low, high := band()
	listeners := make([]net.Listener, 0, 2)
	defer func() {
		for _, l := range listeners {
			if err := l.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
		}
	}()
	for try := 0; len(listeners) < 2; try++ {
		if try == attempts {
			t.Fatalf("listentest: no free port in %d tries between %d and %d", attempts, low, high)
		}
		addr := "127.0.0.1:0"
		if high-low >= minBand {
			addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(low+rand.IntN(high-low)))
		}
		l, err := net.Listen("tcp", addr)
		if err != nil {
			if addr == "127.0.0.1:0" {
				t.Fatalf("listen: %v", err)
			}
			continue // in use: try another port
		}
		listeners = append(listeners, l)
	}
	return listeners[0].Addr().String(), listeners[1].Addr().String()
}

// band is where Pair picks ports from, [low, high): the default band, ending
// where this machine's ephemeral range starts if that is lower. Linux says
// where in /proc/sys/net/ipv4/ip_local_port_range; elsewhere the default
// stands, below every other system's default range.
func band() (low, high int) {
	low, high = bandLow, bandHigh
	b, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		return low, high
	}
	if f := strings.Fields(string(b)); len(f) == 2 {
		if start, err := strconv.Atoi(f[0]); err == nil && start < high {
			high = start
		}
	}
	return low, high
}
