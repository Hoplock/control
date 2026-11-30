// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package south_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hoplock/control/internal/contract"
	"github.com/hoplock/control/internal/store"
)

func relayReportPath(proxyID string) string {
	return strings.Replace(contract.PathRelayRegistrationReport, "{proxy_id}", proxyID, 1)
}

// The report through the whole stack: each answer the contract names, in its
// envelope, and no refusal a 401 but rule 5's.
func TestTheRelayRegistrationReportOverTheWire(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()

	stored := func(t *testing.T) []string {
		t.Helper()
		regs, err := h.store.RelayRegistrations().List(ctx, testTenant)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		var ids []string
		for _, reg := range regs {
			if reg.UpstreamProxyID == "proxy-2" {
				ids = append(ids, reg.DownstreamProxyID)
			}
		}
		slices.Sort(ids)
		return ids
	}

	t.Run("a set is 200, accepted, with a third of the TTL", func(t *testing.T) {
		// One id names no enrolled proxy. It is stored as reported: the
		// contract lists no refusal for it, and it is on no route.
		res := h.do(http.MethodPost, relayReportPath("proxy-2"),
			[]byte(`{"registered_proxy_ids":["proxy-3","proxy-unknown"]}`), h.token())
		if res.Code != http.StatusOK {
			t.Fatalf("report = %d, want 200: %s", res.Code, res.Body)
		}
		var ack contract.RelayRegistrationReportResponse
		decode(t, res, &ack)
		if !ack.Accepted {
			t.Error("accepted is false on a recorded report")
		}
		if ack.ReportAfterSeconds != 20 {
			t.Errorf("report_after_seconds = %d, want 20 at the default 60s TTL", ack.ReportAfterSeconds)
		}
		if got := stored(t); !slices.Equal(got, []string{"proxy-3", "proxy-unknown"}) {
			t.Errorf("stored %v, want the reported set", got)
		}
	})

	t.Run("[] is 200 and leaves the hub with none", func(t *testing.T) {
		res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(`{"registered_proxy_ids":[]}`), h.token())
		if res.Code != http.StatusOK {
			t.Fatalf("report [] = %d, want 200: %s", res.Code, res.Body)
		}
		var ack contract.RelayRegistrationReportResponse
		decode(t, res, &ack)
		if !ack.Accepted || ack.ReportAfterSeconds < 1 {
			t.Errorf("ack = %+v, want accepted with report_after_seconds of at least 1", ack)
		}
		if got := stored(t); len(got) != 0 {
			t.Errorf("stored %v after [], want none", got)
		}
	})

	// Seed a set, so that each refusal can be seen to change nothing.
	if res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(`{"registered_proxy_ids":["proxy-3"]}`), h.token()); res.Code != http.StatusOK {
		t.Fatalf("seed report = %d: %s", res.Code, res.Body)
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"a missing set", `{}`},
		{"a null set", `{"registered_proxy_ids":null}`},
		{"an empty id", `{"registered_proxy_ids":["proxy-3",""]}`},
		{"a duplicate id", `{"registered_proxy_ids":["proxy-3","proxy-3"]}`},
		{"not a list", `{"registered_proxy_ids":"proxy-3"}`},
		{"not JSON", `{"registered_proxy_ids":[`},
	} {
		t.Run(tc.name+" is 400", func(t *testing.T) {
			res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(tc.body), h.token())
			if res.Code != http.StatusBadRequest {
				t.Fatalf("%s = %d, want 400: %s", tc.name, res.Code, res.Body)
			}
			h.requireEnvelope(t, res)
			var env contract.ErrorResponse
			decode(t, res, &env)
			if env.Error.Code != contract.ErrCodeInvalidRequest {
				t.Errorf("code = %q, want invalid_request", env.Error.Code)
			}
			// A refused report is not a report: it blanks nothing.
			if got := stored(t); !slices.Equal(got, []string{"proxy-3"}) {
				t.Errorf("stored %v after a refused report, want the last good set", got)
			}
		})
	}

	t.Run("an id this tenant does not hold is 404 not_enrolled, never 401", func(t *testing.T) {
		if err := h.store.Proxies().Upsert(ctx, "globex", store.Proxy{
			ID: "p-elsewhere", Zone: "deep", PublicKey: []byte("k"), State: store.EnrollmentEnrolled,
		}); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"p-nobody", "p-elsewhere"} {
			res := h.do(http.MethodPost, relayReportPath(id), []byte(`{"registered_proxy_ids":[]}`), h.token())
			if res.Code != http.StatusNotFound {
				t.Fatalf("%s = %d, want 404: %s", id, res.Code, res.Body)
			}
			h.requireEnvelope(t, res)
			var env contract.ErrorResponse
			decode(t, res, &env)
			if env.Error.Code != contract.ErrCodeNotEnrolled {
				t.Errorf("%s code = %q, want not_enrolled", id, env.Error.Code)
			}
		}
		if regs, err := h.store.RelayRegistrations().List(ctx, "globex"); err != nil || len(regs) != 0 {
			t.Errorf("globex relay_registrations = %v, %v; want none", regs, err)
		}
	})
}

// Rule 5: a credential that names a proxy speaks for that proxy only. Without
// it one hub could withdraw another hub's relays.
func TestABoundTokenCannotReportAnotherProxysRelays(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := t.Context()

	if res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(`{"registered_proxy_ids":["proxy-3"]}`), h.token()); res.Code != http.StatusOK {
		t.Fatalf("seed report = %d: %s", res.Code, res.Body)
	}
	token, _, err := h.fleet.IssueProxyToken(ctx, testTenant, "proxy-1", "bound", time.Time{})
	if err != nil {
		t.Fatalf("IssueProxyToken: %v", err)
	}

	res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(`{"registered_proxy_ids":[]}`), token.String())
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("a bound token reporting for another proxy = %d, want 401: %s", res.Code, res.Body)
	}
	h.requireEnvelope(t, res)
	if !containsAll(h.logs.String(), "southbound_deny", contract.PathRelayRegistrationReport, "proxy-2") {
		t.Errorf("the refusal was not logged as a deny naming the path and the proxy:\n%s", h.logs)
	}
	regs, err := h.store.RelayRegistrations().List(ctx, testTenant)
	if err != nil || len(regs) != 1 || regs[0].DownstreamProxyID != "proxy-3" {
		t.Errorf("relay_registrations = %v, %v; another proxy's credential withdrew proxy-2's relays", regs, err)
	}

	// The same credential speaks for its own proxy. proxy-1 is not a row in
	// the harness, so its own report is a registry fact: 404, not 401.
	res = h.do(http.MethodPost, relayReportPath("proxy-1"), []byte(`{"registered_proxy_ids":[]}`), token.String())
	if res.Code != http.StatusNotFound {
		t.Fatalf("a bound token reporting for itself = %d, want 404 (proxy-1 is not enrolled here): %s", res.Code, res.Body)
	}
}

// A store failure is an outage: never a 400 the proxy would read as its own
// fault, and never a 401 (M11).
func TestAStoreFailureOnTheRelayReportIsA5xx(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.store.Pool().Exec(t.Context(), `ALTER TABLE relay_registrations RENAME TO relay_registrations_gone`); err != nil {
		t.Fatal(err)
	}
	res := h.do(http.MethodPost, relayReportPath("proxy-2"), []byte(`{"registered_proxy_ids":["proxy-3"]}`), h.token())
	if res.Code < 500 {
		t.Fatalf("report with the store failing = %d, want a 5xx: %s", res.Code, res.Body)
	}
	h.requireEnvelope(t, res)
}
