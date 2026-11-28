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
package listentest

import (
	"net"
	"testing"
)

// Pair returns two loopback addresses, one for each listener, that nothing is
// listening on and that are never the same port.
//
// Both listeners are held open until both ports are known, and only then
// closed: two open sockets never share a port, so the addresses cannot be
// equal. Measured on one quiet machine over 200 000 pairs, closing the first
// before opening the second collided 40 times; holding both collided none.
//
// A port is still free only until it is closed here, so another process could
// take one before Control binds it. That is far rarer, and closing that gap
// would mean handing Control listeners rather than addresses.
func Pair(t testing.TB) (south, north string) {
	t.Helper()
	listeners := make([]net.Listener, 0, 2)
	for range 2 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		listeners = append(listeners, l)
	}
	south, north = listeners[0].Addr().String(), listeners[1].Addr().String()
	for _, l := range listeners {
		if err := l.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	return south, north
}
