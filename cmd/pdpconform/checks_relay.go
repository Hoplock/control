// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/hoplock/control/internal/contract"
)

const groupRelay = "relay registrations (POST /v1/proxies/{proxy_id}/relay-registrations/report)"

// relayReportCeiling is the proxy's own reporting interval (contract rule 3).
// The server may shorten it with report_after_seconds and never lengthen it.
const relayReportCeiling = 20

// CheckRelay grades the relay-registration report (proxy D11,
// Hoplock/proxy#83): a hub's complete set as a replacement, `[]` as a hub
// holding none, the four malformed sets refused, an unenrolled id a registry
// fact rather than a deny, and — when the file supplies a credential bound to
// one proxy — rule 5's 401 for another proxy's id.
//
// A report grants nothing and nothing on the contract reads one back, so the
// suite grades the ANSWERS. What a server does with a report — the edge rule,
// ageing a registration out — is its own business, tested beside it.
func (s *Suite) CheckRelay() {
	e := &s.expect.Relay
	reportPath := func(id string) string {
		return s.baseURL + strings.ReplaceAll(contract.PathRelayRegistrationReport, "{proxy_id}", url.PathEscape(id))
	}
	body := func(ids []string) []byte {
		b, err := json.Marshal(contract.RelayRegistrationReport{RegisteredProxyIDs: &ids})
		if err != nil {
			panic(err)
		}
		return b
	}

	s.run(groupRelay, "a set, and then [], each answer 200 accepted with report_after_seconds of 1 to 20 or none", func(c *Case) {
		for _, ids := range [][]string{e.RegisteredProxyIDs, {}} {
			r, err := s.do(http.MethodPost, reportPath(e.ProxyID), body(ids), s.token)
			c.must(err == nil, "request failed: %v", err)
			c.require(r.status == http.StatusOK, "a report of %v answered %d, want 200: %s", ids, r.status, snippet(r.body))
			gradeRelayAck(c, ids, r)
		}
	})

	s.run(groupRelay, "a missing set, a null set, an empty id and a duplicate id each answer 400, never 401", func(c *Case) {
		id := "pdpconform-relay"
		if len(e.RegisteredProxyIDs) > 0 {
			id = e.RegisteredProxyIDs[0]
		}
		for _, bad := range []struct{ name, body string }{
			{"a missing set", `{}`},
			{"a null set", `{"registered_proxy_ids":null}`},
			{"an empty id", `{"registered_proxy_ids":["` + id + `",""]}`},
			{"a duplicate id", `{"registered_proxy_ids":["` + id + `","` + id + `"]}`},
		} {
			r, err := s.do(http.MethodPost, reportPath(e.ProxyID), []byte(bad.body), s.token)
			c.must(err == nil, "request failed: %v", err)
			// `[]` and a malformed report must not be confused: a server
			// that read `null` as "holds none" would blank a hub's relays
			// on a broken report.
			c.require(r.status == http.StatusBadRequest, "%s answered %d, want 400: %s", bad.name, r.status, snippet(r.body))
			c.require(r.status != http.StatusUnauthorized, "%s answered 401; a malformed report is not a decision", bad.name)
			if r.status >= 400 {
				s.requireEnvelope(c, r)
				var env contract.ErrorResponse
				if r.into(&env) == nil {
					c.require(env.Error.Code == contract.ErrCodeInvalidRequest,
						"%s: code %q, want %q", bad.name, env.Error.Code, contract.ErrCodeInvalidRequest)
				}
			}
		}
	})

	s.run(groupRelay, "an id the server has not enrolled answers 404 not_enrolled, never 401", func(c *Case) {
		unknown := e.UnknownProxyID
		if unknown == "" {
			unknown = s.expect.Config.UnknownProxyID
		}
		r, err := s.do(http.MethodPost, reportPath(unknown), body([]string{}), s.token)
		c.must(err == nil, "request failed: %v", err)
		c.require(r.status == http.StatusNotFound, "a report for %s answered %d, want 404: %s", unknown, r.status, snippet(r.body))
		c.require(r.status != http.StatusUnauthorized, "an unenrolled id answered 401; it is not a decision about a user")
		var env contract.ErrorResponse
		if c.require(r.into(&env) == nil, "the 404 is not the envelope: %s", snippet(r.body)) {
			c.require(env.Error.Code == contract.ErrCodeNotEnrolled,
				"code %q, want %q", env.Error.Code, contract.ErrCodeNotEnrolled)
		}
	})

	// Rule 5 applies "where that credential names a proxy". The suite's own
	// token is unbound — it presents two proxy ids on the uid cases — so the
	// case needs a credential of its own, and a server whose only credential
	// names no proxy (the proxy's mock) has nothing for it to bite on.
	if e.BoundToken == "" {
		return
	}
	s.run(groupRelay, "a credential bound to another proxy answers 401 (rule 5)", func(c *Case) {
		target := e.UnauthorisedProxyID
		if target == "" {
			target = e.ProxyID
		}
		r, err := s.do(http.MethodPost, reportPath(target), body([]string{}), e.BoundToken)
		c.must(err == nil, "request failed: %v", err)
		c.require(r.status == http.StatusUnauthorized,
			"a report for %s on a credential bound to another proxy answered %d, want 401 — "+
				"without it one hub could withdraw another's relays: %s", target, r.status, snippet(r.body))
		if r.status >= 400 {
			s.requireEnvelope(c, r)
		}
	})
}

// gradeRelayAck grades one answer to a recorded report: accepted, and a
// report_after_seconds the proxy will act on.
//
// Absent leaves the proxy on its 20s ceiling, which is a legal answer. 0 is
// graded a failure although the schema admits it: the proxy reads it as unset,
// exactly as it reads absent, so a server that sends it believes it asked for
// something it did not — and under a TTL below 60s that is every registration
// aged out between reports. Above 20 passes with a note: the ceiling is the
// proxy's (rule 3), and a server answering a third of a long TTL is within
// the contract.
func gradeRelayAck(c *Case, ids []string, r *response) {
	var ack struct {
		Accepted           *bool  `json:"accepted"`
		ReportAfterSeconds *int32 `json:"report_after_seconds"`
	}
	if !c.require(r.into(&ack) == nil, "the answer to %v does not decode: %s", ids, snippet(r.body)) {
		return
	}
	c.require(ack.Accepted != nil && *ack.Accepted,
		"the answer to %v is not accepted: true — anything else is a contract violation (rule 6): %s", ids, snippet(r.body))
	switch after := ack.ReportAfterSeconds; {
	case after == nil:
		c.note("%v: report_after_seconds absent; the proxy stays on %ds", ids, relayReportCeiling)
	case *after <= 0:
		c.require(false, "%v: report_after_seconds = %d, which the proxy reads as unset; answer 1 or more, or omit it", ids, *after)
	case *after > relayReportCeiling:
		c.note("%v: report_after_seconds = %d, above the proxy's %ds ceiling, which it holds", ids, *after, relayReportCeiling)
	default:
		c.note("%v: report_after_seconds = %d", ids, *after)
	}
}
