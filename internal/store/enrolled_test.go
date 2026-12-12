// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package store_test

import (
	"maps"
	"testing"

	"github.com/hoplock/control/internal/fleet"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/store/storetest"
)

// The count is the enrollment state and nothing else (0076): pending and
// revoked are not counted, a tenant with none enrolled is absent, and every
// tenant's rows are counted under its own name.
func TestEnrolledProxiesByTenantCountsTheEnrolledStateOnly(t *testing.T) {
	t.Parallel()
	st := storetest.New(t)
	ctx := t.Context()

	put := func(tenant store.Tenant, id string, state store.EnrollmentState) {
		t.Helper()
		p := storetest.Proxy(id, "region")
		p.State = state
		if err := st.Proxies().Upsert(ctx, tenant, p); err != nil {
			t.Fatalf("Upsert %s/%s: %v", tenant, id, err)
		}
	}
	empty, err := st.EnrolledProxiesByTenant(ctx)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("an empty fleet = %v, %v; want an empty, non-nil map", empty, err)
	}

	for _, id := range []string{"p-1", "p-2", "p-3"} {
		put(tenantA, id, store.EnrollmentEnrolled)
	}
	put(tenantA, "p-pending", store.EnrollmentPending)
	put(tenantA, "p-revoked", store.EnrollmentRevoked)
	// The same ids in another tenant are other proxies.
	put(tenantB, "p-1", store.EnrollmentEnrolled)
	put(tenantB, "p-2", store.EnrollmentEnrolled)
	put("tenant-c", "p-1", store.EnrollmentPending)

	got, err := st.EnrolledProxiesByTenant(ctx)
	if err != nil {
		t.Fatalf("EnrolledProxiesByTenant: %v", err)
	}
	want := map[store.Tenant]int{tenantA: 3, tenantB: 2}
	if !maps.Equal(got, want) {
		t.Fatalf("EnrolledProxiesByTenant = %v, want %v: tenant-c has none enrolled and is absent", got, want)
	}
}

// A fleet larger than the summary pages through is counted whole: a count that
// stopped would be a low number, the one answer worse than none.
func TestEnrolledProxiesByTenantIsNotCappedWhereTheSummaryStops(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("inserts more than fleet.MaxSummaryProxies rows")
	}
	st := storetest.New(t)
	ctx := t.Context()

	n := fleet.MaxSummaryProxies + 7
	if _, err := st.Pool().Exec(ctx, `
		INSERT INTO proxies (tenant, proxy_id, zone, public_key, enrollment_state)
		SELECT $1, 'p-' || g, 'region', '\x00'::bytea, 'enrolled'
		FROM generate_series(1, $2) AS g`, string(tenantA), n); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got, err := st.EnrolledProxiesByTenant(ctx)
	if err != nil {
		t.Fatalf("EnrolledProxiesByTenant: %v", err)
	}
	if got[tenantA] != n {
		t.Fatalf("EnrolledProxiesByTenant[%s] = %d, want %d", tenantA, got[tenantA], n)
	}
}
