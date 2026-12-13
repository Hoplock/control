// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package access_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/access"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/store/storetest"
)

// The asker's groups on a grant request (0077). A workflow's rule for who may
// ask matches the asker by subject id or by group, through both doors (M15).
// Control hands it the groups it held for the person who raised the request,
// in the request's tenant, read from their subject row when the request was
// raised and kept on it, so every submission carries the same (M7). A machine
// token has no person behind it and no groups. Control decides nothing with
// them.

// seedAdmin gives the administrator a subject row in the tenant, as signing in
// writes one.
func seedAdmin(h *harness, tenant store.Tenant, groups ...string) {
	h.t.Helper()
	storetest.Seed(h.t, h.store, storetest.Fixture{
		Tenant: tenant, Subjects: []store.Subject{storetest.Subject(admin, groups...)},
	})
}

// setGroups replaces a subject's groups, as a login or the directory would.
func setGroups(h *harness, tenant store.Tenant, id string, groups ...string) {
	h.t.Helper()
	if err := h.store.Subjects().Upsert(h.t.Context(), tenant, storetest.Subject(id, groups...)); err != nil {
		h.t.Fatalf("set %s's groups: %v", id, err)
	}
}

// storedGroups is what the request row keeps.
func storedGroups(h *harness, tenant store.Tenant, requestID string) []string {
	h.t.Helper()
	req, err := h.store.GrantRequests().Get(h.t.Context(), tenant, requestID)
	if err != nil {
		h.t.Fatalf("read request %s: %v", requestID, err)
	}
	return req.RequestedByGroups
}

func onlySubmission(t *testing.T, wf *fakeWorkflow) ext.GrantRequest {
	t.Helper()
	subs := wf.submitted()
	if len(subs) != 1 {
		t.Fatalf("the workflow saw %d submissions, want 1", len(subs))
	}
	return subs[0]
}

// THE POINT OF THE PHASE. An administrator raising a request on someone's
// behalf arrives with the groups Control holds for the administrator, and the
// holder with the holder's own.
func TestAnAdministratorsRequestCarriesTheAdministratorsGroups(t *testing.T) {
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))
	seedAdmin(h, tenant, "dba", "sre")

	out, err := h.grants.Create(t.Context(), tenant, operator, dbaFor30m())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sub := onlySubmission(t, wf)
	if sub.RequestedBy.ID != admin || !slices.Equal(sub.RequestedBy.Groups, []string{"dba", "sre"}) {
		t.Errorf("RequestedBy = %+v, want %s with [dba sre]", sub.RequestedBy, admin)
	}
	if sub.Subject.ID != alice || !slices.Equal(sub.Subject.Groups, []string{"dba"}) {
		t.Errorf("Subject = %+v, want the holder %s with her own [dba]", sub.Subject, alice)
	}
	if got := storedGroups(h, tenant, out.Request.ID); !slices.Equal(got, []string{"dba", "sre"}) {
		t.Errorf("the request keeps %q, want [dba sre]", got)
	}
}

// A machine token has no person behind it: its credential is who asked, and it
// has no groups. A supervisor's token naming a supervising operator is still a
// token: the operator is written on the records and never looked up, even when
// a subject of that name holds groups (0048).
func TestAMachineTokensRequestCarriesNoGroups(t *testing.T) {
	for name, actor := range map[string]access.Actor{
		"api token":          {Principal: "tok-ci", CorrelationID: "corr-t"},
		"supervisor's token": {Principal: "sup-desk", CorrelationID: "corr-s", ActingOperator: admin},
	} {
		t.Run(name, func(t *testing.T) {
			wf := &fakeWorkflow{decide: pending}
			h := newHarness(t, withWorkflow(wf))
			seedAdmin(h, tenant, "dba", "sre")

			out, err := h.grants.Create(t.Context(), tenant, actor, dbaFor30m())
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			sub := onlySubmission(t, wf)
			if sub.RequestedBy.ID != actor.Principal || len(sub.RequestedBy.Groups) != 0 {
				t.Errorf("RequestedBy = %+v, want %s with no groups", sub.RequestedBy, actor.Principal)
			}
			if got := storedGroups(h, tenant, out.Request.ID); len(got) != 0 {
				t.Errorf("the request keeps %q for a token, want none", got)
			}
		})
	}
}

// By construction: a request with no person behind it is handed no groups,
// whatever its row holds.
func TestATokensRequestIsHandedNoGroupsWhateverItsRowHolds(t *testing.T) {
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))
	req := storetest.GrantRequest("gr-token", alice, time.Hour)
	req.RequestedBy = store.GrantActor{Principal: "tok-ci"}
	req.RequestedByGroups = []string{"dba"}
	storetest.Seed(t, h.store, storetest.Fixture{Tenant: tenant, GrantRequests: []store.GrantRequest{req}})

	if err := h.grants.Poll(t.Context(), tenant); err != nil {
		t.Fatalf("poll: %v", err)
	}
	sub := onlySubmission(t, wf)
	if sub.RequestedBy.ID != "tok-ci" || len(sub.RequestedBy.Groups) != 0 {
		t.Errorf("RequestedBy = %+v, want tok-ci with no groups", sub.RequestedBy)
	}
}

// Through the requester's own door the asker is the holder: on the first
// submission RequestedBy and Subject carry the same groups.
func TestARequestersOwnRequestCarriesTheirGroups(t *testing.T) {
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))

	if _, err := h.grants.RequestOwn(t.Context(), tenant, requesterAlice, ownDBAFor30m()); err != nil {
		t.Fatalf("request own: %v", err)
	}
	sub := onlySubmission(t, wf)
	if sub.RequestedBy.ID != alice || !slices.Equal(sub.RequestedBy.Groups, []string{"dba"}) {
		t.Errorf("RequestedBy = %+v, want %s with [dba]", sub.RequestedBy, alice)
	}
	if !slices.Equal(sub.Subject.Groups, sub.RequestedBy.Groups) {
		t.Errorf("Subject's groups %q differ from RequestedBy's %q on the first submission",
			sub.Subject.Groups, sub.RequestedBy.Groups)
	}
}

// Who may ask is a fact about the moment of asking. A request the workflow
// could not be reached for is resubmitted by the poller, which has no actor,
// after the groups changed: RequestedBy carries the groups held when it was
// raised, and Subject the holder's groups as they are now.
func TestTheAskersGroupsAreASnapshotAResubmissionKeeps(t *testing.T) {
	unreachable := ext.Errorf(ext.PointGrantWorkflow, "example/workflow", "GrantWorkflow.Submit",
		ext.KindUnavailable, "connection refused")

	t.Run("administrator's create", func(t *testing.T) {
		wf := &fakeWorkflow{decide: pending}
		wf.failSubmits(1, unreachable)
		h := newHarness(t, withWorkflow(wf))
		seedAdmin(h, tenant, "dba", "sre")

		if _, err := h.grants.Create(t.Context(), tenant, operator, dbaFor30m()); err != nil {
			t.Fatalf("create: %v", err)
		}
		setGroups(h, tenant, admin, "auditors")
		setGroups(h, tenant, alice, "dba", "oncall")
		if err := h.grants.Poll(t.Context(), tenant); err != nil {
			t.Fatalf("poll: %v", err)
		}

		subs := wf.submitted()
		if len(subs) != 2 || subs[0].RequestID != subs[1].RequestID {
			t.Fatalf("submissions = %d, want one request submitted twice", len(subs))
		}
		if !slices.Equal(subs[1].RequestedBy.Groups, []string{"dba", "sre"}) {
			t.Errorf("the resubmission's RequestedBy.Groups = %q, want the first [dba sre]", subs[1].RequestedBy.Groups)
		}
		if !slices.Equal(subs[1].Subject.Groups, []string{"dba", "oncall"}) {
			t.Errorf("the resubmission's Subject.Groups = %q, want the changed [dba oncall]", subs[1].Subject.Groups)
		}
	})

	t.Run("self door", func(t *testing.T) {
		wf := &fakeWorkflow{decide: pending}
		wf.failSubmits(1, unreachable)
		h := newHarness(t, withWorkflow(wf))

		if _, err := h.grants.RequestOwn(t.Context(), tenant, requesterAlice, ownDBAFor30m()); err != nil {
			t.Fatalf("request own: %v", err)
		}
		setGroups(h, tenant, alice, "oncall")
		if err := h.grants.Poll(t.Context(), tenant); err != nil {
			t.Fatalf("poll: %v", err)
		}

		subs := wf.submitted()
		if len(subs) != 2 {
			t.Fatalf("submissions = %d, want 2", len(subs))
		}
		// One person, two moments: the ext comment says the two differ
		// exactly here.
		if !slices.Equal(subs[1].RequestedBy.Groups, []string{"dba"}) ||
			!slices.Equal(subs[1].Subject.Groups, []string{"oncall"}) {
			t.Errorf("resubmission: RequestedBy.Groups %q, Subject.Groups %q; want [dba] and [oncall]",
				subs[1].RequestedBy.Groups, subs[1].Subject.Groups)
		}
	})
}

// M18: the groups are the request tenant's. The same subject id holding
// different groups in two tenants raises a request in each carrying that
// tenant's.
func TestTheAskersGroupsAreTheRequestTenants(t *testing.T) {
	const other = store.Tenant("globex")
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))
	seedAdmin(h, tenant, "dba")
	seedAdmin(h, other, "finance")

	for _, tn := range []store.Tenant{tenant, other} {
		if _, err := h.grants.Create(t.Context(), tn, operator, dbaFor30m()); err != nil {
			t.Fatalf("create in %s: %v", tn, err)
		}
	}
	want := map[ext.Tenant][]string{ext.Tenant(tenant): {"dba"}, ext.Tenant(other): {"finance"}}
	subs := wf.submitted()
	if len(subs) != 2 {
		t.Fatalf("submissions = %d, want one per tenant", len(subs))
	}
	for _, sub := range subs {
		if !slices.Equal(sub.RequestedBy.Groups, want[sub.Tenant]) {
			t.Errorf("in %s RequestedBy.Groups = %q, want %q", sub.Tenant, sub.RequestedBy.Groups, want[sub.Tenant])
		}
	}
}

// A session whose subject has no row in the tenant — never signed in there —
// has no groups. The request is stored and submitted, and a workflow matching
// on a group finds none, which fails closed.
func TestAnAskerWithNoSubjectRowHasNoGroups(t *testing.T) {
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))

	// operator's subject, admin, has no row in this harness.
	out, err := h.grants.Create(t.Context(), tenant, operator, dbaFor30m())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if out.Request == nil {
		t.Fatal("no request was stored")
	}
	sub := onlySubmission(t, wf)
	if sub.RequestedBy.ID != admin || len(sub.RequestedBy.Groups) != 0 {
		t.Errorf("RequestedBy = %+v, want %s with no groups", sub.RequestedBy, admin)
	}
}

// Nothing is backfilled. A request raised before the column existed holds its
// default, and is resubmitted as it was first submitted: with no groups, though
// its asker holds some now.
func TestARequestRaisedBeforeTheColumnIsResubmittedWithNoGroups(t *testing.T) {
	wf := &fakeWorkflow{decide: pending}
	h := newHarness(t, withWorkflow(wf))
	seedAdmin(h, tenant, "dba", "sre")
	now := h.now()
	if _, err := h.store.Pool().Exec(t.Context(), `
		INSERT INTO grant_requests (tenant, request_id, subject_id, scope, scope_labels, not_before, expires_at,
		                            requested_by, requested_by_principal, requested_at, workflow_provider)
		VALUES ($1, 'gr-before', $2, 'prod-dba', '{"env": "prod"}', $3, $4, $5, 'p-admin', $3, 'example/workflow')`,
		tenant, alice, now, now.Add(30*time.Minute), admin); err != nil {
		t.Fatalf("insert a request as one raised before migration 0027: %v", err)
	}

	if got := storedGroups(h, tenant, "gr-before"); len(got) != 0 {
		t.Errorf("a request written at the column's default reads back with %q, want none", got)
	}
	if err := h.grants.Poll(t.Context(), tenant); err != nil {
		t.Fatalf("poll: %v", err)
	}
	sub := onlySubmission(t, wf)
	if sub.RequestedBy.ID != admin || len(sub.RequestedBy.Groups) != 0 {
		t.Errorf("RequestedBy = %+v, want %s with no groups: nothing is backfilled", sub.RequestedBy, admin)
	}
}

// failingSubjectRead fails the read of one subject's row once it is armed, and
// counts the reads it failed. It is the store's own statement tracer
// (store.WithQueryTracer): the context it hands back is already cancelled, so
// the statement fails before it is sent, as one that timed out would.
type failingSubjectRead struct {
	subject string
	armed   atomic.Bool
	failed  atomic.Int64
}

func (f *failingSubjectRead) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !f.armed.Load() || !strings.Contains(d.SQL, "FROM subjects") || len(d.Args) < 2 || d.Args[1] != f.subject {
		return ctx
	}
	f.failed.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (f *failingSubjectRead) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// M11: a read that fails is an outage, never "no groups". Nothing is stored,
// audited or announced, the workflow is not called, and the error is not one
// a caller could fix.
func TestAFailedReadOfTheAskersRowIsAnOutage(t *testing.T) {
	failing := &failingSubjectRead{subject: admin}
	wf := &fakeWorkflow{decide: pending}
	h := newHarnessOn(t, storetest.NewWith(t, store.WithQueryTracer(failing)), withWorkflow(wf))
	seedAdmin(h, tenant, "dba", "sre")

	failing.armed.Store(true)
	_, err := h.grants.Create(t.Context(), tenant, operator, dbaFor30m())
	failing.armed.Store(false)

	var ve *access.ValidationError
	if err == nil || errors.As(err, &ve) || store.IsNotFound(err) {
		t.Fatalf("create with the asker's row unreadable: %v, want an outage", err)
	}
	if failing.failed.Load() == 0 {
		t.Fatal("the asker's row was never read")
	}
	if subs := wf.submitted(); len(subs) != 0 {
		t.Errorf("the workflow was called %d times", len(subs))
	}
	page, err := h.store.GrantRequests().PageForSubject(t.Context(), tenant, alice, store.GrantRequestQuery{},
		store.Page{Limit: store.DefaultPageLimit})
	if err != nil || len(page.Rows) != 0 {
		t.Errorf("requests stored: %d, %v; want none", len(page.Rows), err)
	}
	if recs := h.controlRecords(access.EventGrantRequested); len(recs) != 0 {
		t.Errorf("%d grant.requested records written", len(recs))
	}
	if len(h.notes.all()) != 0 {
		t.Errorf("a failed create was announced: %+v", h.notes.all())
	}
}
