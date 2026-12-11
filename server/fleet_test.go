// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/config/listentest"
	"github.com/hoplock/control/internal/identity"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/store/storetest"
	"github.com/hoplock/control/server"
)

// A host reads how many proxies are enrolled (0076): inside its routes and a
// report provider's calls for the tenants the request covers, on the daemon
// from Options.Started for every tenant, and nowhere else.

// fleetRead is one call of server.ReadFleetSize, as a host saw it.
type fleetRead struct {
	Size server.FleetSize
	Err  error
}

// fleetAnswer is what the test host's routes answer: their read, and whether
// it was the refusal.
type fleetAnswer struct {
	Total       int                `json:"total"`
	ByTenant    map[ext.Tenant]int `json:"by_tenant"`
	NilByTenant bool               `json:"nil_by_tenant"`
	Error       string             `json:"error"`
	NoFleetSize bool               `json:"no_fleet_size"`
}

var answerFleet = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	size, err := server.ReadFleetSize(r.Context())
	a := fleetAnswer{Total: size.Total, ByTenant: size.ByTenant, NilByTenant: size.ByTenant == nil}
	if err != nil {
		a.Error, a.NoFleetSize = err.Error(), errors.Is(err, server.ErrNoFleetSize)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(a)
})

// fleetHost is a host that reads the fleet's size everywhere it can be read,
// and everywhere it cannot.
type fleetHost struct {
	registry *ext.Registry

	mu             sync.Mutex
	inConfig       []error
	started        int
	startedCtx     context.Context
	sealedAtStart  error
	dialedAtStart  []error
	fromStarted    fleetRead
	fromDerived    chan fleetRead
	generated      []fleetRead
	listenersAtRun []string
}

func newFleetHost(t *testing.T) *fleetHost {
	t.Helper()
	h := &fleetHost{registry: ext.NewRegistry(), fromDerived: make(chan fleetRead, 1)}
	if err := h.registry.RegisterReportProvider(ext.Registration{Provider: "github.com/example/fleet", Version: "1.0.0"}, fleetPack{h}); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *fleetHost) options() server.Options { return h.optionsWith(h.registry) }

// optionsWith is the host's options over registry: a subcommand run beside the
// daemon seals a registry of its own.
func (h *fleetHost) optionsWith(registry *ext.Registry) server.Options {
	return server.Options{
		Provider:     hostProvider,
		Registry:     registry,
		HostSections: []string{"enterprise"},
		HostConfig: func(string, []byte) error {
			_, err := server.ReadFleetSize(context.Background())
			h.mu.Lock()
			h.inConfig = append(h.inConfig, err)
			h.mu.Unlock()
			return nil
		},
		Routes: []server.Route{
			{Method: "GET", Pattern: "fleet", Permission: "license:read", Summary: "the fleet's size", Handler: answerFleet},
			{Method: "GET", Pattern: "fleet", Permission: "audit:read", Access: server.AccessCrossTenant,
				Summary: "the fleet's size, across tenants", Handler: answerFleet},
		},
		Started: h.start,
	}
}

// start is the host's Started: it records what it could see, reads the
// fleet's size on its context, and starts a goroutine of its own on a context
// derived from it, as a host's daily reminder would.
func (h *fleetHost) start(ctx context.Context) {
	sealed := h.registry.RegisterReportProvider(ext.Registration{Provider: "github.com/example/late", Version: "1.0.0"}, fleetPack{h})
	var dialed []error
	for _, addr := range h.listenersAtRun {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = c.Close()
		}
		dialed = append(dialed, err)
	}
	size, err := server.ReadFleetSize(ctx)
	h.mu.Lock()
	h.started++
	h.startedCtx, h.sealedAtStart, h.dialedAtStart = ctx, sealed, dialed
	h.fromStarted = fleetRead{size, err}
	h.mu.Unlock()

	derived, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	go func() {
		defer cancel()
		size, err := server.ReadFleetSize(derived)
		h.fromDerived <- fleetRead{size, err}
	}()
}

// fleetPack is a report provider that reads the fleet's size in Generate.
type fleetPack struct{ h *fleetHost }

func (fleetPack) Reports(context.Context, ext.Tenant) ([]ext.ReportDescriptor, error) {
	return []ext.ReportDescriptor{{ReportID: "fleet", Formats: []ext.ReportFormat{ext.ReportFormatJSON}}}, nil
}

func (p fleetPack) Generate(ctx context.Context, req ext.ReportRequest) (ext.Report, error) {
	size, err := server.ReadFleetSize(ctx)
	p.h.mu.Lock()
	p.h.generated = append(p.h.generated, fleetRead{size, err})
	p.h.mu.Unlock()
	return ext.Report{ReportID: req.ReportID, Format: req.Format, ContentType: "application/json",
		Body: io.NopCloser(strings.NewReader(`{}`))}, nil
}

// runningFleetHost is the test host started through Main over a fleet of two
// tenants: a with three enrolled proxies, one pending and one revoked; b with
// two enrolled.
type runningFleetHost struct {
	base       string
	path       string
	st         *store.Store
	federation *identity.Federation
	stop       func()
}

func startFleetHost(t *testing.T, h *fleetHost, extra string) runningFleetHost {
	t.Helper()
	dsn := testDatabase(t)
	south, north := listentest.Pair(t)
	h.listenersAtRun = []string{south, north}
	path := writeFile(t, configDoc(south, north, dsn)+hostSection+extra)
	migrate(t, path, h.options())

	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(st.Close)
	for tenant, proxies := range map[store.Tenant]map[string]store.EnrollmentState{
		"a": {"p-1": store.EnrollmentEnrolled, "p-2": store.EnrollmentEnrolled, "p-3": store.EnrollmentEnrolled,
			"p-4": store.EnrollmentPending, "p-5": store.EnrollmentRevoked},
		"b": {"p-1": store.EnrollmentEnrolled, "p-2": store.EnrollmentEnrolled},
	} {
		for id, state := range proxies {
			p := storetest.Proxy(id, "region")
			p.State = state
			if err := st.Proxies().Upsert(context.Background(), tenant, p); err != nil {
				t.Fatalf("enrol %s/%s: %v", tenant, id, err)
			}
		}
	}
	federation, err := identity.NewFederation(st)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	logs := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- server.Main(ctx, []string{"--config", path}, io.Discard, logs, h.options()) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Main: %v", err)
				}
			case <-time.After(30 * time.Second):
				t.Error("Main did not return after its context ended")
			}
		})
	}
	t.Cleanup(stop)
	base := "http://" + north
	waitServing(t, base+"/api/v1/session/methods", done, logs)
	return runningFleetHost{base: base, path: path, st: st, federation: federation, stop: stop}
}

func readFleet(t *testing.T, url, token string) fleetAnswer {
	t.Helper()
	resp := get(t, url, token)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s answered %d %s", url, resp.StatusCode, raw)
	}
	var a fleetAnswer
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
		t.Fatal(err)
	}
	return a
}

// generate asks Control for the test pack's report in tenant, which calls
// Generate.
func generate(t *testing.T, base, tenant, token string) {
	t.Helper()
	body := `{"provider":"github.com/example/fleet","report":"fleet","format":"json",` +
		`"from":"2026-01-01T00:00:00Z","to":"2026-01-02T00:00:00Z"}`
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/tenants/"+tenant+"/reports/generate", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate in %s = %d %s", tenant, resp.StatusCode, raw)
	}
}

func TestAHostReadsTheFleetsSizeForWhatEachPlaceCovers(t *testing.T) {
	h := newFleetHost(t)
	run := startFleetHost(t, h, "")
	both := issue(t, run.federation, "a", map[store.Tenant]identity.RoleSet{
		"a": {identity.RoleAuditor}, "b": {identity.RoleAuditor},
	})

	want := func(where string, got fleetAnswer, total int, by map[ext.Tenant]int) {
		t.Helper()
		if got.Error != "" || got.Total != total || got.NilByTenant || !maps.Equal(got.ByTenant, by) {
			t.Errorf("%s read %+v, want Total %d, ByTenant %v and no error", where, got, total, by)
		}
	}
	// A tenant route reads its tenant's fleet; a cross-tenant read the set
	// Control resolved, narrowed by its selector and never widened.
	want("a tenant route as a", readFleet(t, hostAPI(run.base, "a", "fleet"), both), 3, map[ext.Tenant]int{"a": 3})
	want("a cross-tenant read covering a and b", readFleet(t, hostCrossAPI(run.base, "fleet"), both), 5, map[ext.Tenant]int{"a": 3, "b": 2})
	want("a cross-tenant read narrowed to b", readFleet(t, hostCrossAPI(run.base, "fleet?tenant=b"), both), 2, map[ext.Tenant]int{"b": 2})

	// A tenant with no proxies reads none: an empty, non-nil count.
	c := issue(t, run.federation, "c", map[store.Tenant]identity.RoleSet{"c": {identity.RoleAuditor}})
	want("a tenant route as c", readFleet(t, hostAPI(run.base, "c", "fleet"), c), 0, map[ext.Tenant]int{})

	// A report provider's Generate reads its request's tenant.
	generate(t, run.base, "b", both)
	h.mu.Lock()
	generated := h.generated
	h.mu.Unlock()
	if len(generated) != 1 || generated[0].Err != nil || generated[0].Size.Total != 2 ||
		!maps.Equal(generated[0].Size.ByTenant, map[ext.Tenant]int{"b": 2}) {
		t.Errorf("Generate for b read %+v, want b's two", generated)
	}

	// Started was called once, after the registry was sealed and before
	// either listener accepted a connection, and reads every tenant on its
	// context and on one derived from it.
	h.mu.Lock()
	started, sealed, dialed, fromStarted, startedCtx := h.started, h.sealedAtStart, h.dialedAtStart, h.fromStarted, h.startedCtx
	inConfig := h.inConfig
	h.mu.Unlock()
	if started != 1 {
		t.Fatalf("Started was called %d times, want once", started)
	}
	if !errors.Is(sealed, ext.ErrConflict) {
		t.Errorf("registering inside Started = %v, want the sealed registry's refusal", sealed)
	}
	for i, err := range dialed {
		if err == nil {
			t.Errorf("listener %s accepted a connection while Started ran", h.listenersAtRun[i])
		}
	}
	everyTenant := map[ext.Tenant]int{"a": 3, "b": 2}
	if fromStarted.Err != nil || fromStarted.Size.Total != 5 || !maps.Equal(fromStarted.Size.ByTenant, everyTenant) {
		t.Errorf("ReadFleetSize on Started's context = %+v, want every tenant's", fromStarted)
	}
	if fromStarted.Size.ObservedAt.IsZero() {
		t.Error("the count names no time it was made")
	}
	select {
	case d := <-h.fromDerived:
		if d.Err != nil || d.Size.Total != 5 || !maps.Equal(d.Size.ByTenant, everyTenant) {
			t.Errorf("ReadFleetSize on a context derived from Started's = %+v, want every tenant's", d)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the host's goroutine never read")
	}

	// Nowhere else: in HostConfig (the daemon's and migrate's), and on a
	// context Control did not hand out.
	if len(inConfig) == 0 {
		t.Fatal("HostConfig was never called")
	}
	for _, err := range inConfig {
		if !errors.Is(err, server.ErrNoFleetSize) {
			t.Errorf("ReadFleetSize in HostConfig = %v, want ErrNoFleetSize", err)
		}
	}
	if _, err := server.ReadFleetSize(context.Background()); !errors.Is(err, server.ErrNoFleetSize) {
		t.Errorf("ReadFleetSize on context.Background() = %v, want ErrNoFleetSize", err)
	}

	// A subcommand that calls HostConfig hands no read out, and never calls
	// Started.
	var out, errOut bytes.Buffer
	if err := server.Main(context.Background(), []string{"audit-verify", "--config", run.path}, &out, &errOut, h.optionsWith(ext.NewRegistry())); err != nil {
		t.Fatalf("audit-verify: %v\n%s", err, errOut.String())
	}
	h.mu.Lock()
	inVerify := h.inConfig[len(inConfig):]
	started = h.started
	h.mu.Unlock()
	if len(inVerify) == 0 || !errors.Is(inVerify[0], server.ErrNoFleetSize) || started != 1 {
		t.Errorf("audit-verify: HostConfig read %v and Started was called %d times; want ErrNoFleetSize and once in all, by the daemon",
			inVerify, started)
	}

	// Once the daemon has stopped, Started's context reads nothing.
	run.stop()
	if _, err := server.ReadFleetSize(startedCtx); !errors.Is(err, server.ErrNoFleetSize) {
		t.Errorf("ReadFleetSize on Started's context after the daemon stopped = %v, want ErrNoFleetSize", err)
	}
}

// A count that cannot be made is an error wherever the read answers, never a
// zero count, and never the refusal that says the read does not answer here.
func TestAFleetSizeThatCannotBeCountedIsAnErrorEverywhere(t *testing.T) {
	h := newFleetHost(t)
	// Counted afresh on every read, so the next read finds the table gone.
	run := startFleetHost(t, h, "instance:\n  health_interval: 1ms\n")
	both := issue(t, run.federation, "a", map[store.Tenant]identity.RoleSet{
		"a": {identity.RoleAuditor}, "b": {identity.RoleAuditor},
	})
	if _, err := run.st.Pool().Exec(context.Background(), `ALTER TABLE proxies RENAME TO proxies_away`); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)

	for where, url := range map[string]string{
		"a tenant route":      hostAPI(run.base, "a", "fleet"),
		"a cross-tenant read": hostCrossAPI(run.base, "fleet"),
	} {
		got := readFleet(t, url, both)
		if got.Error == "" || got.NoFleetSize || got.Total != 0 || got.ByTenant != nil {
			t.Errorf("%s read %+v, want an error that is not ErrNoFleetSize and no count", where, got)
		}
	}
	generate(t, run.base, "a", both)
	h.mu.Lock()
	generated, startedCtx := h.generated, h.startedCtx
	h.mu.Unlock()
	if len(generated) != 1 || generated[0].Err == nil || errors.Is(generated[0].Err, server.ErrNoFleetSize) || generated[0].Size.ByTenant != nil {
		t.Errorf("Generate read %+v, want an error that is not ErrNoFleetSize and no count", generated)
	}
	size, err := server.ReadFleetSize(startedCtx)
	if err == nil || errors.Is(err, server.ErrNoFleetSize) || size.ByTenant != nil {
		t.Errorf("ReadFleetSize on Started's context = %+v, %v; want an error that is not ErrNoFleetSize and no count", size, err)
	}
	if err != nil && !strings.Contains(err.Error(), "proxies") {
		t.Errorf("the error %q does not say why", err)
	}
}
