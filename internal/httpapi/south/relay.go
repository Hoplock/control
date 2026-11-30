// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package south

import (
	"context"
	"errors"
	"net/http"

	"github.com/hoplock/control/internal/contract"
	"github.com/hoplock/control/internal/fleet"
)

// Relay registrations (proxy D11, Hoplock/proxy#83; PLAN §4, "Relay
// registrations"): the hub that accepted them reports the complete set of
// proxies registered with it, and each report replaces the last. The rules are
// the contract's, numbered 1–7 in the endpoint's description.
//
// The route is authenticated and tenant-resolved exactly as the configuration
// routes are (configCaller): the tenant comes from the credential (M22), and a
// credential bound to one proxy speaks for that proxy only, so another proxy's
// id is 401 (rule 5) — without it one hub could withdraw another's relays. An
// id the registry does not hold in the caller's tenant is `404 not_enrolled`,
// a registry fact and never a deny (M11).

var _ contract.RelayRegistrationReporter = handlers{}

func (h handlers) reportRelayRegistrations(ctx context.Context, r *http.Request) (any, error) {
	proxyID, err := h.configCaller(ctx, r.PathValue("proxy_id"), contract.PathRelayRegistrationReport)
	if err != nil {
		return nil, err
	}
	var rep contract.RelayRegistrationReport
	if err := decode(r, &rep); err != nil {
		return nil, err
	}
	return h.ReportRelayRegistrations(ctx, proxyID, &rep)
}

// ReportRelayRegistrations implements contract.RelayRegistrationReporter. It
// answers `{"accepted": true}` with report_after_seconds once the replacement
// has committed, and never before.
//
// A missing or `null` set, an empty id and a repeated id are `400`. `[]` is
// valid: it is the hub holding none, and what an orderly stop sends. An id
// that names no enrolled proxy, or a pair no authored relay edge joins, is
// stored as reported — the contract lists no refusal for it, and a report
// makes an authored edge usable without ever creating one (rule 4), so it
// changes no route.
func (h handlers) ReportRelayRegistrations(ctx context.Context, proxyID string, rep *contract.RelayRegistrationReport) (*contract.RelayRegistrationReportResponse, error) {
	caller, ok := callerFrom(ctx)
	if !ok {
		return nil, errNoCaller
	}
	if rep.RegisteredProxyIDs == nil {
		return nil, invalid("registered_proxy_ids is required and must not be null; [] is a proxy holding none")
	}
	ids := *rep.RegisteredProxyIDs
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		switch {
		case id == "":
			return nil, invalid("registered_proxy_ids contains an empty id")
		case seen[id]:
			return nil, invalid("registered_proxy_ids names an id twice")
		}
		seen[id] = true
	}
	if err := h.s.fleet.ReportRelayRegistrations(ctx, caller.Tenant, proxyID, ids); err != nil {
		if errors.Is(err, fleet.ErrNotEnrolled) {
			return nil, notEnrolled(proxyID)
		}
		return nil, err
	}
	return &contract.RelayRegistrationReportResponse{
		Accepted:           true,
		ReportAfterSeconds: h.s.fleet.RelayReportAfter(),
	}, nil
}
