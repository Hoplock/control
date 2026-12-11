// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/httpapi/north"
)

// FleetSize is how many proxies are enrolled with this deployment, for the
// tenants one read covers (see ReadFleetSize).
//
// Enrolled is the enrollment state and nothing else. A proxy pending
// enrollment or revoked is not counted. A proxy that is stale, or has never
// reported, is counted: enrollment is an operator's act, and liveness is a
// different question (M6). It is the number GET …/instance/health calls a
// fleet's `enrolled` (M19), never a second definition of it.
type FleetSize struct {
	// Total is the sum of ByTenant.
	Total int
	// ByTenant holds each tenant the read covers that has at least one
	// enrolled proxy. A tenant the read covers and ByTenant does not hold
	// has none enrolled. ByTenant is never nil.
	ByTenant map[ext.Tenant]int
	// ObservedAt is when Control counted. A count is never older than
	// instance.health_interval when it is returned.
	ObservedAt time.Time
}

// ErrNoFleetSize is ReadFleetSize's answer anywhere it does not answer.
var ErrNoFleetSize = errors.New("server: ReadFleetSize answers inside a host route or a report provider's call, and on the context Options.Started is handed, and nowhere else")

// ReadFleetSize counts the proxies enrolled with this deployment, in-process.
//
// Where it answers, and for which tenants:
//
//   - wherever CallerFrom answers — inside a host route, and inside Control's
//     calls into a registered ext.ReportProvider — for exactly the tenants
//     that request covers: Caller.Tenant, or Caller.Tenants on a cross-tenant
//     read. Never another tenant, and never a total over tenants the caller
//     does not cover (M18, M24);
//   - on the context Options.Started is handed, and every context derived
//     from it, for every tenant. Nothing is asking there: it is the
//     deployment's own code, so nothing is filtered.
//
// Everywhere else — in HostConfig, in a subcommand, on a context Control
// did not hand out — it returns ErrNoFleetSize. A count that cannot be made
// now is an error wrapping why. It never returns a zero count with a nil
// error that it did not observe.
//
// Control counts at most once per instance.health_interval on each node,
// through the pool health reads (instance.health_connections), however often
// it is asked: a host may read it on every request.
func ReadFleetSize(ctx context.Context) (FleetSize, error) {
	n, err := north.HostFleetSizeFrom(ctx)
	switch {
	case errors.Is(err, north.ErrNoFleetSize):
		return FleetSize{}, ErrNoFleetSize
	case err != nil:
		return FleetSize{}, fmt.Errorf("server: the enrolled proxies could not be counted: %w", err)
	}
	return FleetSize{Total: n.Total, ByTenant: n.ByTenant, ObservedAt: n.ObservedAt}, nil
}
