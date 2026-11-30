// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package fleet_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hoplock/control/internal/contract"
	"github.com/hoplock/control/internal/fleet"
)

// A report from a proxy the registry does not hold is ErrNotEnrolled, and it
// writes nothing: relay_registrations has no foreign key, so this check is the
// only thing between an unknown id and a stored row.
func TestARelayReportFromAnUnenrolledUpstreamWritesNothing(t *testing.T) {
	t.Parallel()
	st, r, _ := newRegistry(t)
	ctx := t.Context()

	err := r.ReportRelayRegistrations(ctx, testTenant, "p-nobody", []string{"p-enclave"})
	if !errors.Is(err, fleet.ErrNotEnrolled) {
		t.Fatalf("ReportRelayRegistrations = %v, want ErrNotEnrolled", err)
	}
	if regs, err := st.RelayRegistrations().List(ctx, testTenant); err != nil || len(regs) != 0 {
		t.Fatalf("relay_registrations = %v, %v; want no row", regs, err)
	}

	// Another tenant's proxy is not this tenant's: the id is enrolled, the
	// tenant does not hold it.
	enrolled(t, r, testTenant, "p-region", "region", nil, fleet.Capabilities{})
	if err := r.ReportRelayRegistrations(ctx, "tenant-b", "p-region", []string{"p-enclave"}); !errors.Is(err, fleet.ErrNotEnrolled) {
		t.Fatalf("a report in the wrong tenant = %v, want ErrNotEnrolled", err)
	}
	if regs, err := st.RelayRegistrations().List(ctx, "tenant-b"); err != nil || len(regs) != 0 {
		t.Fatalf("tenant-b's relay_registrations = %v, %v; want no row", regs, err)
	}
}

// Each report is the complete set: what it omits has dropped, from the store
// and from the graph at once, and `[]` leaves the hub with none.
func TestARelayReportReplacesTheHubsSet(t *testing.T) {
	t.Parallel()
	st, r, _ := newRegistry(t)
	ctx := t.Context()
	enrolled(t, r, testTenant, "p-region", "region", nil, fleet.Capabilities{})

	relaysOf := func(id string) []string {
		t.Helper()
		g, err := r.Graph(ctx, testTenant)
		if err != nil {
			t.Fatalf("Graph: %v", err)
		}
		n, ok := g.Node(id)
		if !ok {
			t.Fatalf("the graph holds no %s", id)
		}
		return n.Relays
	}

	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{"p-a", "p-b"}); err != nil {
		t.Fatalf("report [p-a p-b]: %v", err)
	}
	if got := relaysOf("p-region"); !slices.Equal(got, []string{"p-a", "p-b"}) {
		t.Fatalf("Relays = %v, want [p-a p-b]", got)
	}

	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{"p-b"}); err != nil {
		t.Fatalf("report [p-b]: %v", err)
	}
	if got := relaysOf("p-region"); !slices.Equal(got, []string{"p-b"}) {
		t.Fatalf("Relays after dropping p-a = %v, want [p-b]", got)
	}
	regs, err := st.RelayRegistrations().List(ctx, testTenant)
	if err != nil || len(regs) != 1 || regs[0].DownstreamProxyID != "p-b" {
		t.Fatalf("relay_registrations = %v, %v; want only p-b", regs, err)
	}

	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{}); err != nil {
		t.Fatalf("report []: %v", err)
	}
	if got := relaysOf("p-region"); len(got) != 0 {
		t.Fatalf("Relays after [] = %v, want none", got)
	}
	if regs, err := st.RelayRegistrations().List(ctx, testTenant); err != nil || len(regs) != 0 {
		t.Fatalf("relay_registrations after [] = %v, %v; want none", regs, err)
	}
}

// A relay report is not a heartbeat and not a liveness signal (M6). It touches
// no proxies column: not last_heartbeat_at, and not the health a heartbeat
// with nothing else in it would write over.
func TestARelayReportLeavesTheProxiesRowAlone(t *testing.T) {
	t.Parallel()
	st, r, c := newRegistry(t)
	ctx := t.Context()
	enrolled(t, r, testTenant, "p-region", "region", nil, fleet.Capabilities{})
	if err := r.Heartbeat(ctx, testTenant, fleet.HeartbeatReport{
		ProxyID: "p-region", SessionCount: 7, LastError: "target leg refused",
	}); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	before, err := st.Proxies().Get(ctx, testTenant, "p-region")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	c.advance(time.Minute)
	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{"p-enclave"}); err != nil {
		t.Fatalf("ReportRelayRegistrations: %v", err)
	}
	after, err := st.Proxies().Get(ctx, testTenant, "p-region")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !after.LastHeartbeatAt.Equal(before.LastHeartbeatAt) {
		t.Errorf("last_heartbeat_at moved %v → %v: a report is not a heartbeat", before.LastHeartbeatAt, after.LastHeartbeatAt)
	}
	if after.SessionCount != before.SessionCount || after.LastError != before.LastError ||
		!after.LastErrorAt.Equal(before.LastErrorAt) {
		t.Errorf("health %d %q %v → %d %q %v: a report wrote the health row",
			before.SessionCount, before.LastError, before.LastErrorAt,
			after.SessionCount, after.LastError, after.LastErrorAt)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("updated_at moved %v → %v: a report wrote the proxies row", before.UpdatedAt, after.UpdatedAt)
	}

	// Nor does it make the hub live. Past the heartbeat TTL, with reports
	// still arriving, the hub is not a routing option.
	c.advance(fleet.DefaultHeartbeatTTL)
	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{"p-enclave"}); err != nil {
		t.Fatalf("ReportRelayRegistrations: %v", err)
	}
	g, err := r.Graph(ctx, testTenant)
	if err != nil {
		t.Fatalf("Graph: %v", err)
	}
	if n, _ := g.Node("p-region"); n.Live {
		t.Error("a hub that only reports relays is live")
	}
}

// Contract rule 4, through the registry: an id no authored relay edge names is
// stored as reported and is on no path.
func TestAReportedRegistrationNoEdgeNamesIsOnNoPath(t *testing.T) {
	t.Parallel()
	_, r, _ := newRegistry(t)
	ctx := t.Context()
	enrolled(t, r, testTenant, "p-edge", "edge",
		[]fleet.Edge{{ToZone: "region", Connection: contract.HopConnectionDial, Address: "gw:22", Cost: 1}},
		fleet.Capabilities{})
	enrolled(t, r, testTenant, "p-region", "region", nil, fleet.Capabilities{})
	enrolled(t, r, testTenant, "p-vault", "vault", nil, fleet.Capabilities{})

	// p-region reports p-vault, and one id that names no proxy at all. No edge
	// was authored from region to vault.
	if err := r.ReportRelayRegistrations(ctx, testTenant, "p-region", []string{"p-ghost", "p-vault"}); err != nil {
		t.Fatalf("ReportRelayRegistrations: %v", err)
	}
	_, err := r.Path(ctx, testTenant, fleet.EntryPoint{ProxyID: "p-edge"}, fleet.Destination{Zone: "vault"})
	if !fleet.IsNoPath(err) {
		t.Fatalf("a registration no edge names made a path: %v", err)
	}
}

// report_after_seconds is a third of the TTL in whole seconds, never 0.
func TestRelayReportAfterIsAThirdOfTheTTL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ttl  time.Duration
		want int32
	}{
		{"default", 0, 20},
		{"60s", time.Minute, 20},
		{"15s", 15 * time.Second, 5},
		{"the configuration floor", fleet.MinRelayRegistrationTTL, 1},
		{"rounded down", 10 * time.Second, 3},
		{"below the floor, built in code", time.Second, 1},
		{"past the proxy's ceiling", time.Hour, 1200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := fleet.New(nil, fleet.WithLiveness(fleet.Liveness{RelayRegistrationTTL: tc.ttl}))
			if got := r.RelayReportAfter(); got != tc.want {
				t.Errorf("RelayReportAfter at TTL %v = %d, want %d", tc.ttl, got, tc.want)
			}
		})
	}
}
