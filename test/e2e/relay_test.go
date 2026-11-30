// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package e2e

import (
	"slices"
	"testing"
	"time"
)

// Relay registrations (phase 0074; PLAN §4, "Relay registrations"). proxy-edge
// is the hub (`chain.accept`): it reports the complete set of proxies
// registered with it, at start, on every change and every report_after_seconds
// (10 under this topology's 30s TTL), and `[]` on an orderly stop.
// proxy-relay registers with it and reports nothing.
//
// Both scenarios assert on the north-bound fleet view, which applies the TTL,
// and NOT on routing: whichever proxy stops, its own event subscription drops
// with it and takes the route away regardless, so a routing assertion would
// pass without the report.

const (
	relayProxy = "proxy-relay"
	// relayTTL is deploy/control/control.yaml's fleet.relay_registration_ttl.
	relayTTL = 30 * time.Second
	// relayReportEvery is the third of it the hub is asked to report at.
	relayReportEvery = relayTTL / 3
)

// relaysOf is the fleet view's live relay registrations for one hub.
func relaysOf(t *testing.T, hub string) []string {
	t.Helper()
	raw, _ := proxyRow(t, hub)["relay_registrations"].([]any)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func registeredWithEdge(t *testing.T) bool {
	t.Helper()
	return slices.Contains(relaysOf(t, edgeProxy), relayProxy)
}

// requireRelayReported is the multi-hop scenario's precondition: the route it
// takes is made usable by proxy-edge's report, so a failure names the missing
// report rather than the route.
func requireRelayReported(t *testing.T) {
	t.Helper()
	waitFor(t, relayTTL, "proxy-edge to report proxy-relay's registration", func() bool {
		return registeredWithEdge(t)
	})
}

// testRegistrantStops: proxy-relay stops, its registration with proxy-edge
// goes, and proxy-edge's next report drops it from the fleet view — at once,
// well inside the TTL, which is how a report is told apart from ageing. Started
// again, it registers and is reported back.
func testRegistrantStops(t *testing.T) {
	requireRelayReported(t)

	compose(t, "stop", relayProxy)
	stopped := time.Now()
	// Had nothing reported the drop, the row would age out no sooner than
	// TTL minus one report interval after the last report, and that report
	// was at most one interval before the stop.
	within := relayTTL - relayReportEvery - 5*time.Second
	waitFor(t, within, "proxy-edge's report to drop proxy-relay, well inside the TTL", func() bool {
		return !registeredWithEdge(t)
	})
	t.Logf("proxy-relay dropped from proxy-edge's registrations %s after it stopped", time.Since(stopped).Round(time.Second))

	compose(t, "start", relayProxy)
	waitFor(t, 90*time.Second, "proxy-relay to register again and be reported", func() bool {
		return registeredWithEdge(t)
	})
	waitForProxies(t)
}

// testHubDies: proxy-edge is killed, never stopped — an orderly stop sends
// `[]`, which is testRegistrantStops's path again — so no report says the
// registration has gone. It ages out of the fleet view after the TTL. Started
// again, proxy-edge's start-up report, once proxy-relay has registered with
// the new process, restores it.
func testHubDies(t *testing.T) {
	requireRelayReported(t)

	compose(t, "kill", edgeProxy)
	killed := time.Now()
	// Nothing was sent: the registration is still believed.
	if !registeredWithEdge(t) {
		t.Fatal("proxy-relay left proxy-edge's registrations the moment proxy-edge was killed; " +
			"a killed hub reports nothing, so something other than ageing removed it")
	}
	waitFor(t, relayTTL+20*time.Second, "proxy-relay's registration to age out after the TTL", func() bool {
		return !registeredWithEdge(t)
	})
	aged := time.Since(killed)
	// The last report was at most one interval before the kill, so ageing
	// cannot have taken less than the TTL minus that interval.
	if floor := relayTTL - relayReportEvery - 5*time.Second; aged < floor {
		t.Fatalf("the registration left %s after the kill, under %s: that is not ageing", aged.Round(time.Second), floor)
	}
	t.Logf("proxy-relay aged out of proxy-edge's registrations %s after the kill", aged.Round(time.Second))

	compose(t, "start", edgeProxy)
	waitFor(t, 90*time.Second, "proxy-edge's start-up report to restore proxy-relay", func() bool {
		return registeredWithEdge(t)
	})
	waitForProxies(t)
}
