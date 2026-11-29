// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The scenarios that need a component under a second configuration, or real
// waiting (phase 0072): the uid lease refused, the fleet configuration round
// trip, and the stream-unhealthy hint.

// secondConfig writes deploy/<dir>/<name> from deploy/<dir>/<from> with edit
// applied, so the second configuration differs from the first in exactly what
// the scenario changes and cannot drift from it. `make e2e-down` removes it.
func secondConfig(t *testing.T, dir, from, name string, edit func(string) string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(deployDir(), dir, from))
	if err != nil {
		t.Fatal(err)
	}
	edited := edit(string(raw))
	if edited == string(raw) {
		t.Fatalf("the second configuration %s is the same as %s", name, from)
	}
	if err := os.WriteFile(filepath.Join(deployDir(), dir, name), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
}

// recreate recreates one service under env (NAME=value, empty to restore its
// default configuration), leaving every other service as it is.
func recreate(t *testing.T, service string, env ...string) {
	t.Helper()
	cmd := []string{"compose", "up", "-d", "--no-deps", "--force-recreate", "--wait", "--wait-timeout", "120", service}
	r, err := runEnv(env, "docker", cmd...)
	if err != nil || r.code != 0 {
		t.Fatalf("recreate %s with %v: %v\n%s", service, env, err, r)
	}
}

// insertAfter puts lines after the first line equal to anchor.
func insertAfter(doc, anchor, lines string) string {
	i := strings.Index(doc, "\n"+anchor+"\n")
	if i < 0 {
		return doc
	}
	at := i + len(anchor) + 2
	return doc[:at] + lines + doc[at:]
}

// testUIDLeaseRefused: a Control that cannot lease uids for a target refuses
// ephemeral-user as an OUTAGE — the user is told it is a service problem and
// given a session id, never "access denied" (M11) — while a brokered-key
// session over the same topology still succeeds; and once the range is back,
// the next uid is still above every one before it.
//
// The range is exhausted from the PROXY's side. The real proxy states its own
// range on every lease (its defaults, 2000000–2999999, when its file names
// none), and a stated range overrides this server's `uids.range_*`
// (internal/fleet/uidlease.go), so a narrower configuration of this server
// would change nothing the real proxy sees. A narrower proxy range whose top
// is below the target's cursor is what "a block's range runs out" is.
func testUIDLeaseRefused(t *testing.T, uids *uidLedger) {
	// The cursor is past every uid issued, so a range topped at the last one
	// is exhausted however the run got here.
	r := ssh(t, session{who: "alice", target: "target", command: "id -u"})
	wantExit(t, r, "an ephemeral session before the range runs out", 0)
	uids.observe(t, "target", r)
	top := uids.last("target")
	if top <= 2000000 {
		top = 2000001
	}
	waitFor(t, 30*time.Second, "the session's records to be delivered before the proxy is replaced", func() bool {
		return provisioned(t, sessionIDOf(t, r))
	})

	const narrow = "proxy-edge.e2e-narrow-uids.yaml"
	secondConfig(t, "proxy", "proxy-edge.yaml", narrow, func(doc string) string {
		return insertAfter(doc, "    ephemeral_user:", fmt.Sprintf("      uid_min: 2000000\n      uid_max: %d\n", top))
	})
	recreate(t, "proxy-edge", "E2E_PROXY_EDGE_CONFIG="+narrow)
	defer func() {
		recreate(t, "proxy-edge")
		waitForProxies(t)
	}()
	waitForProxies(t)

	refused := ssh(t, session{who: "alice", target: "target", command: "id -u"})
	wantContains(t, refused, "ephemeral-user with no uid to lease", textOutage)
	wantNotContains(t, refused, "ephemeral-user with no uid to lease", textDenied)
	if refused.code == 0 {
		t.Fatalf("an ephemeral session opened with the range exhausted:\n%s", refused)
	}
	sid := sessionIDOf(t, refused)

	b := ssh(t, session{who: "alice", target: "appliance", command: "id -un"})
	wantExit(t, b, "brokered-key beside the exhausted range", 0)
	if strings.TrimSpace(b.stdout) != "netadmin" {
		t.Fatalf("brokered-key logged in as %q", b.stdout)
	}
	// It was decided allow: the refusal is the lease's, not policy's.
	if ds := decisionsOf(t, sid); len(ds) != 1 || ds[0].Effect != "allow" {
		t.Fatalf("the refused ephemeral session's decision: %+v, want the allow it was refused after", ds)
	}
	waitFor(t, 30*time.Second, "the refused session's records to be delivered before the proxy is replaced", func() bool {
		return len(recordsOf(t, sid)) > 1
	})

	recreate(t, "proxy-edge")
	waitForProxies(t)
	again := ssh(t, session{who: "alice", target: "target", command: "id -u"})
	wantExit(t, again, "ephemeral-user once the range is back", 0)
	before := uids.last("target")
	uids.observe(t, "target", again)
	if uids.last("target") <= before {
		t.Fatalf("after the exhausted range: uid %d is not above %d", uids.last("target"), before)
	}
}

// provisioned reports whether a session's provisioning record is stored.
func provisioned(t *testing.T, sid string) bool {
	t.Helper()
	for _, rec := range recordsOf(t, sid) {
		if rec.Kind == "provisioning" {
			return true
		}
	}
	return false
}

// rollout is one proxy's row in the fleet's configuration rollout.
type rollout struct {
	ProxyID         string   `json:"proxy_id"`
	DesiredVersion  string   `json:"desired_version"`
	RunningVersion  string   `json:"running_version"`
	State           string   `json:"state"`
	RestartRequired []string `json:"restart_required"`
	CaughtUp        bool     `json:"caught_up"`
}

func rolloutOf(t *testing.T, proxyID string) rollout {
	t.Helper()
	var out struct {
		Rollouts []rollout `json:"rollouts"`
	}
	north(t, "/fleet/config/rollouts?limit=50", &out)
	for _, r := range out.Rollouts {
		if r.ProxyID == proxyID {
			return r
		}
	}
	return rollout{}
}

// waitForRollout waits until proxy-edge reports what want accepts.
func waitForRollout(t *testing.T, what string, want func(rollout) bool) rollout {
	t.Helper()
	var r rollout
	waitFor(t, 90*time.Second, what, func() bool {
		r = rolloutOf(t, edgeProxy)
		return want(r)
	})
	return r
}

// testFleetConfigRoundTrip: the fleet configuration round trip (proxy D18;
// 0019), asserted on what the REAL proxy reports, not on the publish answer.
//
// The live setting is published at proxy-edge's bootstrap value
// (deploy/proxy/proxy-edge.yaml). The startup-only one cannot be: the real
// proxy reports a startup-only key equal to what it runs as `applied`, because
// nothing needs a restart, so `pending_restart` is only seen for a value it
// does not run — 16 against a bootstrap of 8, as the proxy's own scenario
// does. The last step puts the bootstrap values back, so the rest of the
// suite runs on them.
func testFleetConfigRoundTrip(t *testing.T) {
	const zone = "core"
	live := map[string]any{"control.cache.max_ttl": "0s"}
	startup := map[string]any{"control.cache.max_ttl": "0s", "logging.batch_size": 16}

	// A live setting is applied, running what was published.
	v := publishZoneVersion(t, zone, live)
	waitForRollout(t, "a live setting to be applied", func(r rollout) bool {
		return r.State == "applied" && r.RunningVersion == v && r.DesiredVersion == v && r.CaughtUp
	})
	running := v

	// A startup-only setting is pending a restart, naming it, never shown as
	// caught up — and a session opened mid-rollout succeeds, because
	// configuration is not on the data path.
	v = publishZoneVersion(t, zone, startup)
	pending := waitForRollout(t, "a startup-only setting to be pending a restart", func(r rollout) bool {
		return r.State == "pending_restart" && r.DesiredVersion == v
	})
	if pending.CaughtUp || pending.RunningVersion != running || len(pending.RestartRequired) != 1 ||
		pending.RestartRequired[0] != "logging.batch_size" {
		t.Fatalf("a pending restart: %+v, want only logging.batch_size named, still running %s, not caught up", pending, running)
	}
	mid := ssh(t, session{who: "alice", target: "appliance", command: "echo mid-rollout"})
	wantContains(t, mid, "a session mid-rollout", "mid-rollout")
	compose(t, "restart", edgeProxy)
	waitForProxies(t)
	waitForRollout(t, "the restarted proxy to apply it", func(r rollout) bool {
		return r.State == "applied" && r.RunningVersion == v && r.CaughtUp
	})

	// A proxy that could not be reached when a change was published fetches
	// it on its next stream connect, with no second publish. The change is
	// the empty document, which is the bootstrap values back.
	compose(t, "stop", edgeProxy)
	stopped := true
	defer func() {
		if stopped {
			compose(t, "start", edgeProxy)
			waitForProxies(t)
		}
	}()
	v = publishZoneVersion(t, zone, map[string]any{})
	if r := rolloutOf(t, edgeProxy); r.RunningVersion == v || r.CaughtUp {
		t.Fatalf("a stopped proxy reports %+v for a version published while it was down", r)
	}
	compose(t, "start", edgeProxy)
	stopped = false
	waitForProxies(t)
	waitForRollout(t, "the proxy to fetch on reconnect what was published while it was down", func(r rollout) bool {
		return r.State == "applied" && r.RunningVersion == v && r.CaughtUp
	})
}

// publishZoneVersion publishes and returns the version this server assigned.
func publishZoneVersion(t *testing.T, zone string, settings map[string]any) string {
	t.Helper()
	before := rolloutOf(t, edgeProxy).DesiredVersion
	code, b, err := northDo(http.MethodPut, "/fleet/config/zone/"+url.PathEscape(zone), map[string]any{"settings": settings})
	if err != nil || code != http.StatusOK {
		t.Fatalf("publish %s: %d %s %v", zone, code, b, err)
	}
	var r rollout
	waitFor(t, 30*time.Second, "the published version to be the desired one", func() bool {
		r = rolloutOf(t, edgeProxy)
		return r.DesiredVersion != "" && r.DesiredVersion != before
	})
	return r.DesiredVersion
}

// testStreamUnhealthyNoHint: a proxy whose event stream is unhealthy is
// issued no cache hint (M9, PLAN §5.4), and what it is told instead is an
// outage, never a deny (M11). `cached` is the route whose rule authors a
// lifetime, so with the stream healthy the second of two connections is
// served from the proxy's cache and the decision names its hint
// (`explanation.cache_key`).
//
// The stream is broken and nothing else is: proxy-edge is recreated pointed at
// control-gate (test/e2e/gate), which passes every south-bound call through
// except the one that opens the revocation stream.
//
// WHAT THE REAL SYSTEM DOES THEN is not what PLAN §5.4 says, and this scenario
// asserts what it does. The plan reads "stop issuing hints to it", so the
// proxy would be decided on every connection. But a proxy is live only while
// it holds its stream: the contract has no proxy heartbeat, so nothing writes
// the other half of liveness (fleet.Registry.Heartbeat has no production
// caller), and the router refuses a proxy that is not live as the entry of
// its own route (`entry-not-live`). So the hint gate is never what decides:
// every authorize from that proxy is a 500, which the user is told is a
// service problem. Raised in the 0072 learnings; until it is settled this
// proves the M9 invariant — no hint without a stream that could withdraw it —
// and M11, and that the hint returns with the stream.
func testStreamUnhealthyNoHint(t *testing.T) {
	freshDecision := func(what string) string {
		northPost(t, "/revocations", map[string]any{"type": "cache_invalidate", "all": true},
			http.StatusOK, http.StatusAccepted)
		var sid string
		waitFor(t, 60*time.Second, what, func() bool {
			r, _ := sshE(session{who: "alice", target: "cached", command: "true"})
			if r.code != 0 {
				return false
			}
			sid = sessionIDOf(t, r)
			return decided(t, sid)
		})
		return sid
	}

	// Healthy first, so the claim below is the stream's and not the route's.
	first := freshDecision("a connection decided with the stream healthy")
	if hint := cacheKeyOf(t, first); hint == "" {
		t.Fatalf("with the stream healthy, %s's decision names no hint: the scenario would prove nothing", first)
	}
	second := ssh(t, session{who: "alice", target: "cached", command: "true"})
	wantExit(t, second, "a second connection with the stream healthy", 0)
	if decided(t, sessionIDOf(t, second)) {
		t.Fatalf("with the stream healthy, %s was decided again: the hint was not honoured", sessionIDOf(t, second))
	}

	// Break the stream, and only the stream.
	const gated = "proxy-edge.e2e-gated.yaml"
	secondConfig(t, "proxy", "proxy-edge.yaml", gated, func(doc string) string {
		return strings.Replace(doc, `base_url: "https://control:8080"`, `base_url: "https://control-gate:8080"`, 1)
	})
	compose(t, "--profile", "gate", "up", "-d", "--wait", "control-gate")
	recreate(t, edgeProxy, "E2E_PROXY_EDGE_CONFIG="+gated)
	restored := false
	restore := func() {
		if !restored {
			restored = true
			recreate(t, edgeProxy)
			compose(t, "--profile", "gate", "rm", "-sf", "control-gate")
			waitForProxies(t)
		}
	}
	defer restore()
	waitFor(t, 150*time.Second, "proxy-edge to hold no subscription", func() bool {
		p := proxyRow(t, edgeProxy)
		return p["subscription_seen_at"] == nil && p["live"] == false
	})
	if logs := compose(t, "--profile", "gate", "logs", "control-gate"); !strings.Contains(logs.output(), "refused the event stream") {
		t.Fatalf("the gate refused no event stream:\n%s", logs.output())
	}

	// The fleet view above reads the store, but the decision path routes from
	// a graph it holds for up to decision.DefaultRefreshInterval (5s;
	// internal/decision/graph.go). So for a few seconds after the view says
	// proxy-edge is not live, authorize can still route through it and the
	// connection succeeds. That is what failed main at 476b63b and
	// control#198: the stream dropped at 22:03:18.3, the view agreed at
	// 22:03:19.1, and a connection at 22:03:19.3 was decided from the held
	// graph. So wait for the decision path as well, until a connection is
	// told it is an outage. Every connection in that window is still held to
	// what this scenario is about: no hint without a stream, and never a deny.
	northPost(t, "/revocations", map[string]any{"type": "cache_invalidate", "all": true},
		http.StatusOK, http.StatusAccepted)
	waitFor(t, 30*time.Second, "the decision path to stop routing through proxy-edge", func() bool {
		r := ssh(t, session{who: "alice", target: "cached", command: "true"})
		wantNotContains(t, r, "a connection while the held graph catches up", textDenied)
		if sid := sessionIDOf(t, r); decided(t, sid) {
			if hint := cacheKeyOf(t, sid); hint != "" {
				t.Fatalf("with the stream unhealthy, %s was issued the hint %s", sid, hint)
			}
		}
		return strings.Contains(r.output(), textOutage)
	})

	// No hint, and no deny: every connection is told it is an outage.
	for i := 0; i < 3; i++ {
		r := ssh(t, session{who: "alice", target: "cached", command: "true"})
		wantContains(t, r, "a connection with the stream unhealthy", textOutage)
		wantNotContains(t, r, "a connection with the stream unhealthy", textDenied)
		if sid := sessionIDOf(t, r); decided(t, sid) {
			if hint := cacheKeyOf(t, sid); hint != "" {
				t.Fatalf("with the stream unhealthy, %s was issued the hint %s", sid, hint)
			}
		}
	}

	// The stream back, the hint back.
	restore()
	if hint := cacheKeyOf(t, freshDecision("a connection decided with the stream back")); hint == "" {
		t.Fatal("with the stream back, the decision names no hint")
	}
}

// cacheKeyOf is the hint a session's decision was issued under, "" for none.
func cacheKeyOf(t *testing.T, sid string) string {
	t.Helper()
	ds := decisionsOf(t, sid)
	if len(ds) != 1 {
		t.Fatalf("explain %s: want one decision, got %d", sid, len(ds))
	}
	k, _ := ds[0].Explanation["cache_key"].(string)
	return k
}

// proxyRow is one proxy's row in the fleet listing.
func proxyRow(t *testing.T, id string) map[string]any {
	t.Helper()
	var out struct {
		Proxies []map[string]any `json:"proxies"`
	}
	north(t, "/proxies?limit=50", &out)
	for _, p := range out.Proxies {
		if p["proxy_id"] == id {
			return p
		}
	}
	t.Fatalf("no fleet row for %s", id)
	return nil
}

// decided reports whether this server took a decision for the session:
// explain answers its record, or 404 for a session a proxy served from its
// cache (as brokered_certificate shows). Decision records are written when the
// decision is taken, so this needs no wait for the proxy's log delivery.
func decided(t *testing.T, sid string) bool {
	t.Helper()
	code, body, err := northDo(http.MethodGet, "/sessions/"+url.PathEscape(sid)+"/decisions", nil)
	if err != nil {
		t.Fatal(err)
	}
	switch code {
	case http.StatusOK:
		return true
	case http.StatusNotFound:
		return false
	}
	t.Fatalf("explain %s: %d %s", sid, code, body)
	return false
}
