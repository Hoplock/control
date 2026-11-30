// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hoplock/control/internal/contract"
)

// AN ASSERTION THAT CANNOT FAIL GRADES NOTHING. Each relay case is run against
// a server that gets its one thing wrong, and the test asserts the suite FAILS
// it — the only way to know the case is load-bearing.

const (
	relayHub       = "proxy-hub"
	relayOther     = "proxy-other"
	relayBound     = "bound-to-other"
	relayShared    = "shared"
	caseRelaySet   = "a set, and then []"
	caseRelay400   = "each answer 400"
	caseRelay404   = "404 not_enrolled"
	caseRelayRule5 = "rule 5"
)

// fakeRelay serves the relay report as a conformant server would, unless told
// to get one thing wrong.
type fakeRelay struct {
	// nullIsEmpty reads a null set as `[]`, the confusion the contract's
	// "required and never null" exists to prevent.
	nullIsEmpty bool
	// unknownIs401 answers an unenrolled id as a deny.
	unknownIs401 bool
	// ignoreBinding attributes a report by its path alone, whatever the
	// credential names.
	ignoreBinding bool
	// after is report_after_seconds; nil omits it.
	after *int32
}

func (f *fakeRelay) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+contract.PathRelayRegistrationReport, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("proxy_id")
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == relayBound && id != relayOther && !f.ignoreBinding {
			writeFakeError(w, http.StatusUnauthorized, contract.ErrCodeUnauthorized)
			return
		}
		if id != relayHub && id != relayOther {
			if f.unknownIs401 {
				writeFakeError(w, http.StatusUnauthorized, contract.ErrCodeUnauthorized)
				return
			}
			writeFakeError(w, http.StatusNotFound, contract.ErrCodeNotEnrolled)
			return
		}
		var rep contract.RelayRegistrationReport
		if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
			writeFakeError(w, http.StatusBadRequest, contract.ErrCodeInvalidRequest)
			return
		}
		if rep.RegisteredProxyIDs == nil && !f.nullIsEmpty {
			writeFakeError(w, http.StatusBadRequest, contract.ErrCodeInvalidRequest)
			return
		}
		seen := map[string]bool{}
		if rep.RegisteredProxyIDs != nil {
			for _, pid := range *rep.RegisteredProxyIDs {
				if pid == "" || seen[pid] {
					writeFakeError(w, http.StatusBadRequest, contract.ErrCodeInvalidRequest)
					return
				}
				seen[pid] = true
			}
		}
		ack := map[string]any{"accepted": true}
		if f.after != nil {
			ack["report_after_seconds"] = *f.after
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ack)
	})
	return mux
}

func writeFakeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(contract.ErrorResponse{Error: contract.ErrorBody{Code: code, Message: "fake"}})
}

func runRelayChecks(t *testing.T, f *fakeRelay, boundToken string) map[string]Result {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)

	e := &Expectations{}
	e.Config.UnknownProxyID = "proxy-nobody"
	e.Relay.ProxyID = relayHub
	e.Relay.RegisteredProxyIDs = []string{"proxy-zone"}
	e.Relay.BoundToken = boundToken

	s := NewSuite(srv.URL, relayShared, e, 5*time.Second)
	s.CheckRelay()

	out := make(map[string]Result, len(s.results))
	for _, r := range s.results {
		out[r.Name] = r
	}
	return out
}

func after(n int32) *int32 { return &n }

// A conformant server passes every case, with or without the value.
func TestTheRelayCasesPassAConformantServer(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]*fakeRelay{
		"report_after_seconds absent": {},
		"report_after_seconds 5":      {after: after(5)},
		"report_after_seconds 20":     {after: after(20)},
		"a third of a long TTL":       {after: after(1200)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			results := runRelayChecks(t, f, relayBound)
			if len(results) != 4 {
				t.Fatalf("%d cases ran, want 4", len(results))
			}
			for _, r := range results {
				if r.Status != StatusPass {
					t.Errorf("%q failed against a conformant server: %v", r.Name, r.Details)
				}
			}
		})
	}
}

// 0 is what the proxy reads as unset: a server answering it asked for nothing.
func TestTheRelaySetCaseFailsAZeroReportAfter(t *testing.T) {
	t.Parallel()
	results := runRelayChecks(t, &fakeRelay{after: after(0)}, "")
	if r := result(t, results, caseRelaySet); r.Status != StatusFail {
		t.Fatalf("the set case passed report_after_seconds 0: %v", r.Details)
	}
}

func TestTheRelay400CaseFailsAServerThatReadsNullAsEmpty(t *testing.T) {
	t.Parallel()
	results := runRelayChecks(t, &fakeRelay{nullIsEmpty: true}, "")
	if r := result(t, results, caseRelay400); r.Status != StatusFail {
		t.Fatalf("the 400 case passed a server that read null as []: %v", r.Details)
	}
}

func TestTheRelay404CaseFailsAServerThatDenies(t *testing.T) {
	t.Parallel()
	results := runRelayChecks(t, &fakeRelay{unknownIs401: true}, "")
	if r := result(t, results, caseRelay404); r.Status != StatusFail {
		t.Fatalf("the 404 case passed a server answering 401: %v", r.Details)
	}
}

func TestTheRule5CaseFailsAServerThatIgnoresTheBinding(t *testing.T) {
	t.Parallel()
	results := runRelayChecks(t, &fakeRelay{ignoreBinding: true}, relayBound)
	if r := result(t, results, caseRelayRule5); r.Status != StatusFail {
		t.Fatalf("the rule 5 case passed a server that ignores the credential's proxy: %v", r.Details)
	}
}

// Without a bound credential the rule 5 case is not run, rather than run and
// passed on nothing.
func TestTheRule5CaseIsNotRunWithoutABoundToken(t *testing.T) {
	t.Parallel()
	results := runRelayChecks(t, &fakeRelay{ignoreBinding: true}, "")
	for name := range results {
		if strings.Contains(name, caseRelayRule5) {
			t.Fatalf("%q ran with no relay.bound_token", name)
		}
	}
	if len(results) != 3 {
		t.Errorf("%d cases ran, want 3", len(results))
	}
}
