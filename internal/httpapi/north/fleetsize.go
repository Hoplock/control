// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package north

import (
	"context"
	"errors"
	"time"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/instance"
	"github.com/hoplock/control/internal/store"
)

// A HOST READS HOW MANY PROXIES ARE ENROLLED, FOR WHAT IT COVERS (0076, M15,
// M18, M24).
//
// The count is the deployment's, every tenant's (instance.Service.CountEnrolled),
// and no handler is ever handed it whole. A host route's request, and a call
// into a registered report provider, carry a reader of it projected onto the
// tenants that request covers: the one tenant, or a cross-tenant read's set.
// A handler that could read another tenant's fleet would let a host answer
// what Control refuses to (M19's tenant set, M24's resolved set), so the
// projection is made here, and the reader is the only way to the count:
// architecture_test.go fails the build if anything but this file asks the
// counter, and if anything but the daemon builds the deployment-wide reader.
//
// The deployment-wide reader is the daemon's hand-over to a host
// (server.Options.Started): its own code, on which nothing is asking, so
// nothing is filtered. It answers for as long as the daemon runs.

// ErrNoFleetSize is HostFleetSizeFrom's answer on a context that carries no
// reader.
var ErrNoFleetSize = errors.New("httpapi/north: no read of the fleet's size was handed out on this context")

// errNoCounter is a reader's answer on a server built without the
// deployment's instance service: a count that cannot be made, not a place the
// read does not answer.
var errNoCounter = errors.New("httpapi/north: this server was built without the deployment's instance service, so it has nothing to count with")

// HostFleetSize is how many proxies are enrolled, for the tenants one read
// covers.
type HostFleetSize struct {
	// Total is the sum of ByTenant.
	Total int
	// ByTenant holds each covered tenant with at least one enrolled proxy.
	// Never nil.
	ByTenant map[ext.Tenant]int
	// ObservedAt is when the count was made.
	ObservedAt time.Time
}

// fleetReader is what a context carries: the counter, and what one read of it
// covers.
type fleetReader struct {
	// counter is nil on a server built without an instance service.
	counter instance.EnrolledCounter
	// covers is the set a request's read covers. It is ignored when
	// deployment is set.
	covers []ext.Tenant
	// deployment is set on the daemon's hand-over alone: every tenant.
	deployment bool
	// lifetime ends the deployment-wide reader with the daemon; nil on a
	// request's, which ends with the request.
	lifetime context.Context
}

// HostFleetSizeFrom counts the enrolled proxies for what ctx covers: a host
// route's tenant or set, a report provider call's tenant, or on the daemon's
// hand-over every tenant. ErrNoFleetSize anywhere else, and on the hand-over's
// context once the daemon has stopped. A count that cannot be made is an
// error wrapping why, never a zero count.
func HostFleetSizeFrom(ctx context.Context) (HostFleetSize, error) {
	r, ok := ctx.Value(ctxKeyFleetSize).(*fleetReader)
	if !ok {
		return HostFleetSize{}, ErrNoFleetSize
	}
	if r.lifetime != nil && r.lifetime.Err() != nil {
		return HostFleetSize{}, ErrNoFleetSize
	}
	if r.counter == nil {
		return HostFleetSize{}, errNoCounter
	}
	c, err := r.counter.CountEnrolled(ctx)
	if err != nil {
		return HostFleetSize{}, err
	}
	out := HostFleetSize{ByTenant: map[ext.Tenant]int{}, ObservedAt: c.ObservedAt}
	add := func(t ext.Tenant, n int) {
		if n > 0 {
			out.ByTenant[t] = n
			out.Total += n
		}
	}
	if r.deployment {
		for t, n := range c.ByTenant {
			add(ext.Tenant(t), n)
		}
		return out, nil
	}
	for _, t := range r.covers {
		add(t, c.ByTenant[store.Tenant(t)])
	}
	return out, nil
}

// WithDeploymentFleetSize is ctx carrying a read of every tenant's count, for
// as long as ctx lives: the context the daemon hands server.Options.Started,
// and nowhere else. architecture_test.go holds that the daemon is its one
// caller.
func WithDeploymentFleetSize(ctx context.Context, counter instance.EnrolledCounter) context.Context {
	return context.WithValue(ctx, ctxKeyFleetSize, &fleetReader{counter: counter, deployment: true, lifetime: ctx})
}

// withFleetSize is ctx carrying a read of the count projected onto what
// caller covers. A caller covering nothing gets no reader.
func (s *Server) withFleetSize(ctx context.Context, caller HostCaller) context.Context {
	covers := caller.Tenants
	if caller.Tenant != "" {
		covers = []ext.Tenant{caller.Tenant}
	}
	if len(covers) == 0 {
		return ctx
	}
	r := &fleetReader{covers: covers}
	if s.instance != nil {
		r.counter = s.instance
	}
	return context.WithValue(ctx, ctxKeyFleetSize, r)
}
