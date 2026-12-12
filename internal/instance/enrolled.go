// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package instance

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/hoplock/control/internal/store"
)

// How many proxies are enrolled with the deployment (0076): the number a
// host reads through server.ReadFleetSize, counted here because health is
// counted here. It reads through the health pool (Options.Store), at most once
// per MinInterval on each node however often it is asked, so a host that asks
// on every request costs one grouped count per node per interval, on
// connections the decision path never waits for (M5).
//
// "Enrolled" is the fleet summary's Enrolled (fleet.FleetSummary): the
// enrollment state, never liveness (M6). The count covers every tenant. It is
// never handed to a handler as it is: the north-bound transport projects it
// onto the tenants a request covers (M18, M24), and only the daemon's own
// hand-over to a host, server.Options.Started, reads it whole.

// EnrolledCount is how many proxies are enrolled, per tenant, across the
// deployment.
type EnrolledCount struct {
	// ByTenant holds each tenant with at least one enrolled proxy; a tenant
	// it does not hold has none. It is never nil.
	ByTenant map[store.Tenant]int
	// ObservedAt is when the count was made.
	ObservedAt time.Time
}

// EnrolledCounter is what the rest of the daemon reads the count through.
// *Service is the one implementation.
type EnrolledCounter interface {
	CountEnrolled(ctx context.Context) (EnrolledCount, error)
}

// enrolledFlight is one count in progress, shared by every caller that asks
// while it runs.
type enrolledFlight struct {
	done chan struct{}
	c    EnrolledCount
	err  error
}

// CountEnrolled returns the enrolled proxies per tenant, counted at most once
// per MinInterval.
//
// A count younger than MinInterval is served as it is. Otherwise one count is
// made, on a context of its own bounded by computeTimeout, and every caller
// asking meanwhile waits for that one: a caller that hangs up stops waiting
// and leaves the count running for the others. A failure is returned to the
// callers of that count and never kept: the next caller counts again. It
// never returns a count it did not make.
func (s *Service) CountEnrolled(ctx context.Context) (EnrolledCount, error) {
	s.countMu.Lock()
	if c := s.counted; c != nil && s.o.Now().Sub(c.ObservedAt) < s.o.MinInterval {
		out := cloneCount(*c)
		s.countMu.Unlock()
		return out, nil
	}
	f := s.counting
	if f == nil {
		f = &enrolledFlight{done: make(chan struct{})}
		s.counting = f
		go s.count(context.WithoutCancel(ctx), f)
	}
	s.countMu.Unlock()

	select {
	case <-f.done:
		if f.err != nil {
			return EnrolledCount{}, f.err
		}
		return cloneCount(f.c), nil
	case <-ctx.Done():
		return EnrolledCount{}, fmt.Errorf("instance: stopped waiting for the enrolled proxies to be counted: %w", context.Cause(ctx))
	}
}

// count makes one count for f and every caller waiting on it.
func (s *Service) count(ctx context.Context, f *enrolledFlight) {
	ctx, cancel := context.WithTimeout(ctx, computeTimeout)
	defer cancel()
	by, err := s.countEnrolled(ctx)

	s.countMu.Lock()
	if err != nil {
		f.err = fmt.Errorf("instance: counting the enrolled proxies: %w", err)
	} else {
		if by == nil {
			by = map[store.Tenant]int{}
		}
		f.c = EnrolledCount{ByTenant: by, ObservedAt: s.o.Now().UTC()}
		kept := cloneCount(f.c)
		s.counted = &kept
	}
	s.counting = nil
	s.countMu.Unlock()
	close(f.done)
}

func cloneCount(c EnrolledCount) EnrolledCount {
	c.ByTenant = maps.Clone(c.ByTenant)
	return c
}
