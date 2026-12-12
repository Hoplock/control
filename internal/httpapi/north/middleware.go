// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package north

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/hoplock/control/internal/identity"
	"github.com/hoplock/control/internal/store"
)

// The north-bound middleware chain.
//
// It is this listener's OWN chain and shares nothing with the south-bound one
// (M2). The two never share a port, a chain, or a credential type, because a
// proxy token that can reach a policy-authoring endpoint is privilege escalation
// from "can ask about decisions" to "can author them".
//
// THE TENANT IS RESOLVED HERE AND NOWHERE ELSE (M18) — and so is the set a
// cross-tenant read covers (M24). A handler reads either from the context or not
// at all.

// CorrelationHeader is the request header a caller may set to tie its own logs
// to this server's. The value is echoed on every response, including errors.
const CorrelationHeader = "X-Correlation-Id"

// Defaults for the chain.
const (
	// DefaultMaxBodyBytes caps a request body. A policy bundle is the
	// largest thing this surface will ever accept (0019); this is generous
	// for it and finite for everything else.
	DefaultMaxBodyBytes int64 = 4 << 20
	// DefaultMaxPushBytes caps an external-context push (0013): a window
	// assertion is a small JSON object, and an integration that sends a
	// megabyte of one is broken or something worse.
	DefaultMaxPushBytes int64 = 64 << 10
	// DefaultRequestTimeout bounds a single request. A server-side timeout
	// that ANSWERS beats a slow answer that looks like an outage.
	DefaultRequestTimeout = 30 * time.Second
	// DefaultReportTimeout bounds a report generation (0044), the one route
	// whose work cannot fit DefaultRequestTimeout: a compliance pack over a
	// year of a large estate.
	DefaultReportTimeout = 10 * time.Minute
	correlationIDBytes   = 9
)

type ctxKey int

const (
	ctxKeyCorrelationID ctxKey = iota
	ctxKeyPrincipal
	ctxKeyTenant
	ctxKeyFacts
	ctxKeyHost
	ctxKeySubject
	ctxKeyTenants
	ctxKeyProviderCaller
	ctxKeyActingOperator
	ctxKeyFleetSize
)

// requestFacts is what the access log learns from a middleware INSIDE it.
//
// It exists because the principal and the tenant are resolved below the logging
// middleware, on a child context the log line cannot see. A mutable holder
// placed on the way down and filled on the way through is the alternative to
// either logging before the answer is known (no principal, no tenant) or moving
// authentication above the log (no line at all for a request that fails it).
//
// A request fills tenant or tenants, never both: a cross-tenant read resolves
// a set and no one tenant (M24).
type requestFacts struct {
	principal *identity.Principal
	// actingOperator is the supervising operator a supervisor's call named
	// (0048), decoded: the supervisor's word, logged beside the principal
	// it was verified as.
	actingOperator string
	tenant         store.Tenant
	tenants        []store.Tenant
	// report is what a report generation adds to the line (0044): what was
	// asked for, how it ended and how much of it was written.
	report *reportFacts
}

// reportFacts is a generation's half of the access log line. Every field is
// safe to write down: the provider and report names and the format are the
// caller's own selection, the period is two instants, and nothing of the body
// or the parameters is here.
type reportFacts struct {
	provider string
	report   string
	format   string
	from     string
	to       string
	// outcome is `complete`, `aborted` (a body that failed, or the bound
	// that ran out, after the status was written), or the code the request
	// was answered with.
	outcome string
	bytes   int64
}

func factsFrom(ctx context.Context) *requestFacts {
	f, _ := ctx.Value(ctxKeyFacts).(*requestFacts)
	return f
}

// CorrelationIDFrom returns the id this request is logged under.
func CorrelationIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyCorrelationID).(string)
	return id
}

// PrincipalFrom returns the authenticated caller.
//
// It is the ONLY thing a handler may consult about who is calling. A handler
// never asks it "which tenants could this caller reach" — one that needs a
// tenant uses [TenantFrom], and one on a cross-tenant read uses [TenantsFrom]:
// what the middleware resolved, never what the handler would choose.
func PrincipalFrom(ctx context.Context) (*identity.Principal, bool) {
	p, ok := ctx.Value(ctxKeyPrincipal).(*identity.Principal)
	return p, ok && p != nil
}

// TenantFrom returns the ONE tenant this request resolved to.
//
// A request on an AccessTenant or AccessSelf route resolves exactly one, so an
// audit record never has to say "some of them" (M18), and its handler can rely
// on it. On any other class it is empty, and that is deliberate — a route that
// needs a tenant is a route that declares it needs one. That includes
// AccessCrossTenant, which resolves a set rather than one: [TenantsFrom].
func TenantFrom(ctx context.Context) (store.Tenant, bool) {
	t, ok := ctx.Value(ctxKeyTenant).(store.Tenant)
	return t, ok && t != ""
}

// TenantsFrom returns the set of tenants an AccessCrossTenant route resolved:
// sorted, never empty, each one in the caller's scope with the route's
// permission (M24). It returns a copy, so a handler cannot change what the
// request covers by changing what it was handed.
//
// It is the ONLY way a handler reads that set, mirroring [TenantFrom]. On any
// other class it is false.
func TenantsFrom(ctx context.Context) ([]store.Tenant, bool) {
	ts, ok := ctx.Value(ctxKeyTenants).([]store.Tenant)
	if !ok || len(ts) == 0 {
		return nil, false
	}
	return slices.Clone(ts), true
}

// SubjectFrom returns the subject an AccessSelf route resolved: the person
// behind the credential, and so whose own records the request is about.
//
// It is the ONLY way a handler on a self route reads that subject, mirroring
// [TenantFrom]. No path, query or body on such a route carries one, so there is
// nowhere else to read it from — which is the point (M18's rule for the tenant,
// applied to the subject). On any other class it is empty.
func SubjectFrom(ctx context.Context) (string, bool) {
	s, ok := ctx.Value(ctxKeySubject).(string)
	return s, ok && s != ""
}

// Authenticator resolves a presented north-bound credential.
//
// The three-way return is M11's: an error is an OUTAGE, `ok == false` is the
// only thing that becomes a 401, and there is no path by which a database
// failure answers "not recognised".
type Authenticator interface {
	Authenticate(ctx context.Context, presented string) (*identity.Principal, bool, error)
}

// enforce is the single implementation of every access class.
//
// It is the function the router's wrap resolves to, and it is the whole of
// M18's north-bound half. Read it top to bottom: correlation, credential,
// tenant, permission, and on a self route the subject — or, on a cross-tenant
// read, the set of tenants in place of the one (M24) — and note that each
// step's failure has its own code, because "you are not signed in", "you
// cannot do that here", "that is not your tenant" and "there is nobody behind
// this credential" are four different operator problems.
//
// Between the credential and the tenant, the supervising operator a
// supervisor's call names (0048, acting.go) is checked and put beside the
// principal. It is the supervisor's word, recorded and logged, and nothing
// after it reads it to decide anything.
func (s *Server) enforce(route Route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := CorrelationIDFrom(ctx)

		if route.Access == AccessAnonymous {
			// No credential, so no supervisor: nobody here can name
			// who they act for.
			if _, _, present := actingOperator(r); present {
				refuseActingOperator(w, r, ProblemNotSupervisor)
				return
			}
			route.Handler(w, r)
			return
		}

		presented, ok := bearerToken(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, Error{
				Code: CodeUnauthenticated, CorrelationID: id,
				Message: "this request carried no credential",
			})
			return
		}
		principal, ok, err := s.auth.Authenticate(ctx, presented)
		if err != nil {
			s.fail(w, r, "authenticate", err)
			return
		}
		if !ok {
			// A missing, malformed, expired and revoked credential all
			// answer the same thing. Telling them apart would make this
			// listener an oracle.
			writeError(w, http.StatusUnauthorized, Error{
				Code: CodeUnauthenticated, CorrelationID: id,
				Message: "that credential was not accepted",
			})
			return
		}
		ctx = context.WithValue(ctx, ctxKeyPrincipal, principal)
		if facts := factsFrom(ctx); facts != nil {
			facts.principal = principal
		}

		// THE NAME IS CHECKED AFTER THE CREDENTIAL, so a bad one is a 401
		// whatever the header says, and before anything the request could
		// change. Only a supervisor may send it: an ordinary credential
		// naming somebody would be a caller writing a name of its choosing
		// into the trail.
		if name, problem, present := actingOperator(r); present {
			if !identity.IsSupervisor(principal.ID) {
				problem = ProblemNotSupervisor
			}
			if problem != "" {
				refuseActingOperator(w, r, problem)
				return
			}
			ctx = context.WithValue(ctx, ctxKeyActingOperator, name)
			if facts := factsFrom(ctx); facts != nil {
				facts.actingOperator = name
			}
		}

		if route.Access == AccessAuthenticated {
			route.Handler(w, r.WithContext(ctx))
			return
		}

		// A CROSS-TENANT READ RESOLVES A SET, by the same rule a tenant
		// route resolves one: from the principal's scope, with any tenant
		// the request names a selector within it and never a widening.
		if route.Access == AccessCrossTenant {
			tenants, ok := s.resolveTenantSet(ctx, w, r, principal, route.Permission)
			if !ok {
				return
			}
			ctx = context.WithValue(ctx, ctxKeyTenants, tenants)
			if facts := factsFrom(ctx); facts != nil {
				facts.tenants = tenants
			}
			route.Handler(w, r.WithContext(ctx))
			return
		}

		tenant, selected := selectedTenant(r)
		if !selected {
			sole, ok := principal.SoleTenant()
			if !ok {
				// A principal scoped to several tenants making a
				// request that named none. Never defaulted: a
				// default would silently pick one.
				writeError(w, http.StatusBadRequest, Error{
					Code: CodeTenantAmbiguous, CorrelationID: id,
					Message:    "this credential can act in several tenants, so the request must name one",
					Parameters: map[string]any{"tenants": tenantStrings(principal.ScopedTenants())},
				})
				return
			}
			tenant = sole
		}

		// THE REFUSAL M18 EXISTS FOR. A tenant named in a path, a header
		// or a query is a SELECTOR within the principal's scope, never a
		// widening of it — and it is refused here, before the handler
		// runs, because the failure mode is one handler that forgot.
		if !principal.MayActIn(tenant) {
			s.logRefusal(ctx, r, principal, tenant, CodeTenantOutOfScope)
			writeError(w, http.StatusForbidden, Error{
				Code: CodeTenantOutOfScope, CorrelationID: id,
				Message:    "this credential cannot act in that tenant",
				Parameters: map[string]any{"tenant": tenant.String()},
			})
			return
		}
		if !principal.Can(tenant, route.Permission) {
			s.logRefusal(ctx, r, principal, tenant, CodeForbidden)
			writeError(w, http.StatusForbidden, Error{
				Code: CodeForbidden, CorrelationID: id,
				Message: "this credential does not hold the permission this route needs",
				Parameters: map[string]any{
					"tenant":     tenant.String(),
					"permission": string(route.Permission),
				},
			})
			return
		}

		ctx = context.WithValue(ctx, ctxKeyTenant, tenant)
		if facts := factsFrom(ctx); facts != nil {
			facts.tenant = tenant
		}

		// "OWN" IS RESOLVED HERE TOO, after the tenant and the permission,
		// and from the credential alone. A machine token has no person
		// behind it, so it has no own records, and a request it raised for
		// "itself" would name nobody.
		if route.Access == AccessSelf {
			if principal.Subject == "" {
				s.logRefusal(ctx, r, principal, tenant, CodeSubjectRequired)
				writeError(w, http.StatusForbidden, Error{
					Code: CodeSubjectRequired, CorrelationID: id,
					Message:    "this route acts on the caller's own records, and this credential has no person behind it",
					Parameters: map[string]any{"tenant": tenant.String()},
				})
				return
			}
			ctx = context.WithValue(ctx, ctxKeySubject, principal.Subject)
		}
		route.Handler(w, r.WithContext(ctx))
	})
}

// resolveTenantSet is the cross-tenant half of enforce (M24): the set of
// tenants a cross-tenant read covers, or a refusal written and false.
//
// With no selector the set is every tenant in the principal's scope where it
// holds perm, and none is a refusal: the handler never runs on an empty set.
// With a selector, each named tenant is checked in sorted order and the first
// that fails is refused — never dropped, because dropping it would answer a
// report that covers fewer tenants than were asked for and looks complete. The
// refusals are this surface's existing ones, because they are the same operator
// problems as on a tenant route.
func (s *Server) resolveTenantSet(ctx context.Context, w http.ResponseWriter, r *http.Request, principal *identity.Principal, perm identity.Permission) ([]store.Tenant, bool) {
	id := CorrelationIDFrom(ctx)
	named := selectedTenants(r)
	if len(named) == 0 {
		tenants := principal.TenantsWith(perm)
		if len(tenants) == 0 {
			s.logRefusal(ctx, r, principal, "", CodeForbidden)
			writeError(w, http.StatusForbidden, Error{
				Code: CodeForbidden, CorrelationID: id,
				Message:    "this credential does not hold the permission this route needs in any tenant",
				Parameters: map[string]any{"permission": string(perm)},
			})
			return nil, false
		}
		return tenants, true
	}
	for _, tenant := range named {
		if !principal.MayActIn(tenant) {
			s.logRefusal(ctx, r, principal, tenant, CodeTenantOutOfScope)
			writeError(w, http.StatusForbidden, Error{
				Code: CodeTenantOutOfScope, CorrelationID: id,
				Message:    "this credential cannot act in that tenant",
				Parameters: map[string]any{"tenant": tenant.String()},
			})
			return nil, false
		}
		if !principal.Can(tenant, perm) {
			s.logRefusal(ctx, r, principal, tenant, CodeForbidden)
			writeError(w, http.StatusForbidden, Error{
				Code: CodeForbidden, CorrelationID: id,
				Message: "this credential does not hold the permission this route needs",
				Parameters: map[string]any{
					"tenant":     tenant.String(),
					"permission": string(perm),
				},
			})
			return nil, false
		}
	}
	return named, true
}

// selectedTenants reads a cross-tenant read's selector: every non-empty
// `tenant` query value and every X-Hoplock-Tenant header value, trimmed,
// de-duplicated and sorted. A path never carries one — a cross-tenant pattern
// may not name {tenant} — and every value is read, because a value this
// function skipped would be a named tenant dropped rather than checked.
func selectedTenants(r *http.Request) []store.Tenant {
	var out []store.Tenant
	for _, v := range append(r.URL.Query()[TenantQueryParam], r.Header.Values(TenantHeader)...) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, store.Tenant(v))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// selectedTenant reads the selector, in the order a caller would expect.
//
// Three ways rather than one, because M18 requires single-tenant deployments to
// look untouched: a route may carry `{tenant}`, a machine client may set a
// header, and a browser that can set neither may use a query parameter. None of
// them is trusted — all three are selectors checked against the principal's
// scope immediately above.
func selectedTenant(r *http.Request) (store.Tenant, bool) {
	if v := strings.TrimSpace(r.PathValue(TenantPathParam)); v != "" {
		return store.Tenant(v), true
	}
	if v := strings.TrimSpace(r.Header.Get(TenantHeader)); v != "" {
		return store.Tenant(v), true
	}
	if v := strings.TrimSpace(r.URL.Query().Get(TenantQueryParam)); v != "" {
		return store.Tenant(v), true
	}
	return "", false
}

func tenantStrings(tenants []store.Tenant) []string {
	out := make([]string, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, t.String())
	}
	return out
}

// withCorrelationID stamps every request with an id, taking the caller's where
// one was offered.
func (s *Server) withCorrelationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := sanitiseCorrelationID(r.Header.Get(CorrelationHeader))
		if id == "" {
			id = newCorrelationID()
		}
		w.Header().Set(CorrelationHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyCorrelationID, id)))
	})
}

// sanitiseCorrelationID bounds and filters a caller-supplied id. It goes into
// log lines and into an error body, so a caller must not be able to put a
// newline, a control character or a kilobyte of text in either.
func sanitiseCorrelationID(v string) string {
	const maxLen = 64
	if len(v) == 0 || len(v) > maxLen {
		return ""
	}
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.', r == ':':
		default:
			return ""
		}
	}
	return v
}

func newCorrelationID() string {
	buf := make([]byte, correlationIDBytes)
	if _, err := rand.Read(buf); err != nil {
		return "no-correlation-id"
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

// withLogging writes one line per request.
//
// WHAT IT DOES NOT LOG IS THE POINT. No body, no header values, no query
// string: the login route carries a password and every authenticated route
// carries a credential in a header (0007's rule on the other listener, and the
// same reason). The fields below are all safe to write down. One is read from
// a header, and only once enforce has checked it: the supervising operator a
// supervisor named (0048), a name and never a secret, written here because
// the trail carries it and an operator reading logs should see what it sees.
func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		rec := &statusRecorder{ResponseWriter: w}
		facts := &requestFacts{}
		r = r.WithContext(context.WithValue(r.Context(), ctxKeyFacts, facts))
		// A RESPONSE ABORTED MID-STREAM IS STILL A LINE. withRecovery lets
		// exactly one panic through, http.ErrAbortHandler — a report whose
		// body failed after its status was written (0044) — and the line
		// is written on the way past it, then the panic goes on to
		// net/http, which breaks the connection.
		defer func() {
			aborted := recover()
			s.logRequest(r, rec, facts, start, aborted != nil)
			if aborted != nil {
				panic(aborted)
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// logRequest writes withLogging's line.
func (s *Server) logRequest(r *http.Request, rec *statusRecorder, facts *requestFacts, start time.Time, aborted bool) {
	attrs := []any{
		"event", "northbound_request",
		"method", r.Method,
		"path", r.URL.Path,
		"status", rec.status,
		"duration_ms", s.now().Sub(start).Milliseconds(),
		"correlation_id", CorrelationIDFrom(r.Context()),
	}
	if p := facts.principal; p != nil {
		attrs = append(attrs,
			"principal_id", p.ID,
			"principal_kind", string(p.Kind),
			"subject", p.Subject,
			// A break-glass request is visible in the access log
			// as well as in the audit record, because the access
			// log is what an operator is already reading (M7).
			"break_glass", p.BreakGlass,
		)
	}
	if facts.actingOperator != "" {
		attrs = append(attrs, "acting_operator", facts.actingOperator)
	}
	if facts.tenant != "" {
		attrs = append(attrs, "tenant", facts.tenant.String())
	}
	if len(facts.tenants) > 0 {
		attrs = append(attrs, "tenants", tenantStrings(facts.tenants))
	}
	if rf := facts.report; rf != nil {
		attrs = append(attrs,
			"report_provider", rf.provider,
			"report_id", rf.report,
			"report_format", rf.format,
			"report_from", rf.from,
			"report_to", rf.to,
			"report_outcome", rf.outcome,
			"report_bytes", rf.bytes,
		)
	}
	if aborted {
		attrs = append(attrs, "aborted", true)
		s.log.ErrorContext(r.Context(), "north-bound response aborted", attrs...)
		return
	}
	if rec.status >= http.StatusInternalServerError {
		s.log.ErrorContext(r.Context(), "north-bound request failed", attrs...)
		return
	}
	s.log.InfoContext(r.Context(), "north-bound request", attrs...)
}

// withRecovery turns a panic into a 5xx with a correlation id. A panic is an
// OUTAGE and must never surface as a 401 (M11).
//
// ONE PANIC IS NOT ITS TO ANSWER: http.ErrAbortHandler, which a report
// generation raises when its body fails after the status was written (0044).
// That response is already a 200 on its way to the client; an envelope written
// into it would read as the end of the report. So it is re-panicked untouched,
// and net/http ends the response broken — HTTP/1.1 without its terminating
// chunk, HTTP/2 with a reset stream — which a client cannot mistake for a
// complete one.
func (s *Server) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(rec)
			}
			id := CorrelationIDFrom(r.Context())
			s.log.ErrorContext(r.Context(), "north-bound handler panicked",
				"event", "northbound_panic",
				"path", r.URL.Path,
				"correlation_id", id,
				"panic", rec,
			)
			writeError(w, http.StatusInternalServerError, Error{
				Code: CodeInternal, CorrelationID: id,
				Message: "this server could not complete the request; quote the correlation id",
			})
		}()
		next.ServeHTTP(w, r)
	})
}

// withLimits bounds the body and the time a request may take.
//
// The time is the listener's request timeout for every request, except one
// whose route carries a Timeout of its own (0044: generating a report), which
// takes that instead. The route is learned from the router, which matches the
// request exactly as it will dispatch it, so the bound is chosen here — before
// authentication, as it always was — and no other route's bound moves. The
// body limit is the same for every request.
func (s *Server) withLimits(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)
		timeout := s.requestTimeout
		if bound, ok := s.router.boundFor(r); ok {
			timeout = bound
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// bearerToken reads the Authorization header, or the session cookie a browser
// carries. A missing and a malformed credential are indistinguishable from a
// wrong one to the caller, on purpose.
func bearerToken(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	v := r.Header.Get("Authorization")
	if len(v) > len(prefix) && strings.EqualFold(v[:len(prefix)], prefix) {
		token := strings.TrimSpace(v[len(prefix):])
		if token != "" {
			return token, true
		}
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		return c.Value, true
	}
	return "", false
}

// statusRecorder captures the status code for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap is what lets http.ResponseController reach the real writer.
func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// logRefusal records an authorization refusal with the detail the caller is not
// told.
//
// The code and the tenant are written HERE rather than disclosed in full,
// because a precise refusal on this surface is an enumeration oracle for which
// tenants exist.
func (s *Server) logRefusal(ctx context.Context, r *http.Request, p *identity.Principal, tenant store.Tenant, code string) {
	attrs := []any{
		"event", "northbound_refused",
		"code", code,
		"path", r.URL.Path,
		"method", r.Method,
		"principal_id", p.ID,
		"subject", p.Subject,
	}
	if name, ok := ActingOperatorFrom(ctx); ok {
		attrs = append(attrs, "acting_operator", name)
	}
	attrs = append(attrs,
		"requested_tenant", tenant.String(),
		"scoped_tenants", tenantStrings(p.ScopedTenants()),
		"correlation_id", CorrelationIDFrom(ctx),
	)
	s.log.WarnContext(ctx, "north-bound request refused", attrs...)
}
