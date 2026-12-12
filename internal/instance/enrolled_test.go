// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package instance

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/fleet"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/store/storetest"
)

// countingService is a Service whose store read is replaced by read, over a
// store nothing opens: what these tests watch is the cache, not the query.
func countingService(t *testing.T, clk *clock, read func(context.Context) (map[store.Tenant]int, error)) *Service {
	t.Helper()
	st := &store.Store{}
	svc, err := New(Options{
		Store: st, Coordinator: nodeCoord{self: ext.Node{ID: "node-a"}, m: &membership{}},
		Fleet:       fleet.New(st),
		MinInterval: time.Second,
		Logger:      slog.New(slog.DiscardHandler),
		Now:         clk.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.countEnrolled = read
	return svc
}

// Many readers inside one interval cause one count; the next interval causes
// another.
func TestManyReadersInsideOneIntervalCountOnce(t *testing.T) {
	t.Parallel()
	clk := newClock()
	var queries atomic.Int64
	release := make(chan struct{})
	svc := countingService(t, clk, func(context.Context) (map[store.Tenant]int, error) {
		queries.Add(1)
		<-release
		return map[store.Tenant]int{"a": 3, "b": 2}, nil
	})

	const readers = 32
	var wg sync.WaitGroup
	results := make(chan EnrolledCount, readers)
	for range readers {
		wg.Go(func() {
			c, err := svc.CountEnrolled(t.Context())
			if err != nil {
				t.Errorf("CountEnrolled: %v", err)
				return
			}
			results <- c
		})
	}
	waitFor(t, func() bool { return queries.Load() == 1 })
	close(release)
	wg.Wait()
	close(results)
	for c := range results {
		if !maps.Equal(c.ByTenant, map[store.Tenant]int{"a": 3, "b": 2}) || !c.ObservedAt.Equal(clk.Now()) {
			t.Fatalf("a reader got %+v", c)
		}
	}
	// Inside the interval the count is served as it is.
	clk.Advance(999 * time.Millisecond)
	for range 50 {
		if _, err := svc.CountEnrolled(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := queries.Load(); got != 1 {
		t.Fatalf("%d count queries inside one interval, want 1", got)
	}
	// The next interval counts again.
	clk.Advance(time.Millisecond)
	if _, err := svc.CountEnrolled(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := queries.Load(); got != 2 {
		t.Fatalf("%d count queries over two intervals, want 2", got)
	}
}

// A reader that hangs up mid-count stops waiting, and the count goes on for
// everyone else.
func TestAReaderHangingUpDoesNotFailTheOthers(t *testing.T) {
	t.Parallel()
	clk := newClock()
	var queries atomic.Int64
	started, release := make(chan struct{}), make(chan struct{})
	svc := countingService(t, clk, func(ctx context.Context) (map[store.Tenant]int, error) {
		queries.Add(1)
		close(started)
		select {
		case <-release:
			return map[store.Tenant]int{"a": 1}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	hangs, hangUp := context.WithCancel(t.Context())
	hungUp := make(chan error, 1)
	go func() {
		_, err := svc.CountEnrolled(hangs)
		hungUp <- err
	}()
	<-started
	waits := make(chan EnrolledCount, 1)
	go func() {
		c, err := svc.CountEnrolled(t.Context())
		if err != nil {
			t.Errorf("the reader that stayed: %v", err)
		}
		waits <- c
	}()
	hangUp()
	if err := <-hungUp; !errors.Is(err, context.Canceled) {
		t.Fatalf("the reader that hung up = %v, want its own cancellation", err)
	}
	close(release)
	if c := <-waits; c.ByTenant["a"] != 1 {
		t.Fatalf("the reader that stayed got %+v", c)
	}
	if got := queries.Load(); got != 1 {
		t.Fatalf("%d count queries, want 1: the hang-up must not restart or fail the count", got)
	}
}

// A failure is returned, never a zero count, and never kept: the next reader,
// inside the same interval, counts again.
func TestAFailedCountIsReturnedAndNotKept(t *testing.T) {
	t.Parallel()
	clk := newClock()
	var queries atomic.Int64
	down := errors.New("the database is unreachable")
	svc := countingService(t, clk, func(context.Context) (map[store.Tenant]int, error) {
		if queries.Add(1) == 1 {
			return nil, down
		}
		return map[store.Tenant]int{}, nil
	})
	c, err := svc.CountEnrolled(t.Context())
	if !errors.Is(err, down) || c.ByTenant != nil {
		t.Fatalf("a failed count = %+v, %v; want no count and the failure", c, err)
	}
	c, err = svc.CountEnrolled(t.Context())
	if err != nil || c.ByTenant == nil || len(c.ByTenant) != 0 {
		t.Fatalf("the next count = %+v, %v; want an empty, non-nil count", c, err)
	}
	if got := queries.Load(); got != 2 {
		t.Fatalf("%d queries, want 2: a failure is not kept", got)
	}
}

// A count handed out is the reader's own: changing it changes nothing kept.
func TestACountHandedOutIsTheReadersOwn(t *testing.T) {
	t.Parallel()
	svc := countingService(t, newClock(), func(context.Context) (map[store.Tenant]int, error) {
		return map[store.Tenant]int{"a": 3}, nil
	})
	c, err := svc.CountEnrolled(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.ByTenant["a"] = 99
	c.ByTenant["b"] = 1
	again, err := svc.CountEnrolled(t.Context())
	if err != nil || !maps.Equal(again.ByTenant, map[store.Tenant]int{"a": 3}) {
		t.Fatalf("after a reader changed its copy: %+v, %v", again, err)
	}
}

// The count reads through the store Options was given — the health pool — and
// nothing else: a second store, standing for the daemon's main pool, holds a
// different fleet, and the count is the first store's.
func TestTheCountReadsThroughTheStoreItWasGiven(t *testing.T) {
	t.Parallel()
	health, main := storetest.New(t), storetest.New(t)
	ctx := t.Context()
	for _, id := range []string{"p-1", "p-2"} {
		if err := health.Proxies().Upsert(ctx, "a", storetest.Proxy(id, "region")); err != nil {
			t.Fatal(err)
		}
	}
	if err := main.Proxies().Upsert(ctx, "b", storetest.Proxy("p-1", "region")); err != nil {
		t.Fatal(err)
	}
	clk := newClock()
	svc, err := New(Options{
		Store: health, Coordinator: nodeCoord{self: ext.Node{ID: "node-a"}, m: &membership{}},
		Fleet: fleet.New(health), Logger: slog.New(slog.DiscardHandler), Now: clk.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.CountEnrolled(ctx)
	if err != nil || !maps.Equal(c.ByTenant, map[store.Tenant]int{"a": 2}) {
		t.Fatalf("CountEnrolled = %+v, %v; want the health store's fleet alone", c, err)
	}
}

// Over the same rows — several thousand proxies, three tenants, every
// enrollment state, live, stale and never reported — the count per tenant is
// the fleet summary's Enrolled: one definition of "enrolled", not two.
func TestTheCountIsTheFleetSummarysEnrolled(t *testing.T) {
	t.Parallel()
	st := storetest.New(t)
	ctx := t.Context()
	clk := newClock()
	for i, tenant := range []string{"a", "b", "c"} {
		// States cycle enrolled, enrolled, pending, enrolled, revoked; one
		// enrolled proxy in three has reported recently, one in three long
		// ago, and the rest never.
		if _, err := st.Pool().Exec(ctx, `
			INSERT INTO proxies (tenant, proxy_id, zone, public_key, enrollment_state, last_heartbeat_at)
			SELECT $1, 'p-' || g, 'region', '\x00'::bytea,
			       (ARRAY['enrolled','enrolled','pending','enrolled','revoked'])[1 + g % 5],
			       CASE g % 3 WHEN 0 THEN $3::timestamptz WHEN 1 THEN $3::timestamptz - interval '1 day' END
			FROM generate_series(1, $2) AS g`, tenant, 1000+700*i, clk.Now()); err != nil {
			t.Fatalf("seed %s: %v", tenant, err)
		}
	}
	reg := fleet.New(st, fleet.WithClock(clk.Now))
	svc, err := New(Options{
		Store: st, Coordinator: nodeCoord{self: ext.Node{ID: "node-a"}, m: &membership{}},
		Fleet: reg, Logger: slog.New(slog.DiscardHandler), Now: clk.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.CountEnrolled(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tenant := range []store.Tenant{"a", "b", "c"} {
		sum, err := reg.Summary(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		if sum.Truncated || sum.Enrolled == 0 || sum.Live == 0 || sum.Stale+sum.Unreachable == 0 || sum.Pending == 0 || sum.Revoked == 0 {
			t.Fatalf("tenant %s's rows are not the mixed fleet this test means: %+v", tenant, sum)
		}
		if c.ByTenant[tenant] != sum.Enrolled {
			t.Errorf("tenant %s: count %d, fleet summary's Enrolled %d", tenant, c.ByTenant[tenant], sum.Enrolled)
		}
	}
	if len(c.ByTenant) != 3 {
		t.Errorf("the count names %v, want three tenants", c.ByTenant)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(time.Millisecond)
	}
}
