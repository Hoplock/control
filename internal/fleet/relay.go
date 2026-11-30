// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/hoplock/control/internal/store"
)

// Relay registrations (proxy D11, M6; PLAN §4, "Relay registrations").
//
// The proxy that ACCEPTS registrations — D11's upstream, the hub — reports the
// complete set of proxy ids registered with it, and each report replaces the
// last. That is how this server learns which relay registrations are live, and
// it is the only thing the report tells it. It is not a heartbeat and not a
// liveness signal: it stamps no health, and it makes neither the hub nor any
// proxy it names live. A relay hop needs both facts at once — the upstream
// live by its own signals, and the registration live by its report — and the
// graph checks each separately.

// ReportRelayRegistrations records a hub's report: downstream becomes the
// complete set of proxies holding a relay registration with upstreamProxyID,
// replacing what it reported before. An empty set is the hub holding none.
//
// The upstream must be a proxy the registry holds in tenant, or the answer is
// [ErrNotEnrolled] and nothing is written. relay_registrations has no foreign
// key and ReplaceForUpstream checks nothing about the upstream, so this is
// the only thing standing between an unknown id and a stored row.
//
// The ids in downstream are NOT checked. One that names no enrolled proxy, or
// a pair no authored relay edge joins, is stored as reported and changes no
// route: a relay edge is viable only while its next_proxy_id is among the
// upstream node's Relays (graph.go), so a registration no edge names is on no
// path (contract rule 4). A report makes an authored edge usable; it never
// creates one.
//
// It touches no proxies column. [Registry.Heartbeat] would stamp
// last_heartbeat_at and write the health row over, which is exactly what a
// report must not do (M6).
func (r *Registry) ReportRelayRegistrations(ctx context.Context, tenant store.Tenant, upstreamProxyID string, downstream []string) error {
	if upstreamProxyID == "" {
		return fmt.Errorf("fleet.ReportRelayRegistrations: upstream proxy id is required")
	}
	now := r.now()
	return r.st.InTx(ctx, func(ctx context.Context, tx *store.Store) error {
		if _, err := tx.Proxies().Get(ctx, tenant, upstreamProxyID); err != nil {
			if store.IsNotFound(err) {
				return ErrNotEnrolled
			}
			return err
		}
		return tx.RelayRegistrations().ReplaceForUpstream(ctx, tenant, upstreamProxyID, downstream, now)
	})
}

// RelayReportAfter is the report_after_seconds this server answers a relay
// report with: a third of the relay-registration TTL, in whole seconds,
// rounded down, so that three reports fit inside the window registrations are
// aged by (contract rule 4) and one lost report is not a dropped relay.
//
// It is never 0. The proxy reads 0, like an absent field, as "unset" and stays
// on its own 20-second interval, which under a TTL below 60s ages every
// registration out between two reports. config refuses a TTL under
// [MinRelayRegistrationTTL], so a configured server never reaches the floor
// here; a Liveness built in code can, and gets 1.
//
// The proxy ignores a value above 20 seconds, so a long TTL changes nothing on
// the wire. The third is answered anyway: the contract makes the ceiling the
// proxy's, and a server that capped it would be restating a rule it does not
// own.
func (r *Registry) RelayReportAfter() int32 {
	return relayReportAfter(r.liveness.RelayRegistrationTTL)
}

// MinRelayRegistrationTTL is the shortest relay-registration TTL a
// configuration may name: the least whose third is a whole second.
const MinRelayRegistrationTTL = 3 * time.Second

func relayReportAfter(ttl time.Duration) int32 {
	s := int64(ttl / 3 / time.Second)
	switch {
	case s < 1:
		return 1
	case s > math.MaxInt32:
		return math.MaxInt32
	}
	return int32(s)
}
