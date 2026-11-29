// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/config/listentest"
	"github.com/hoplock/control/internal/identity"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/store/storetest"
	"github.com/hoplock/control/server"
)

// A test host: what Hoplock Enterprise's main does, against a real database
// and real ports, so that what is proven is the start-up path a host takes and
// not a picture of it.

const (
	hostProvider = "test/enterprise"
	hostSection  = `
enterprise:
  licence_file: /etc/hoplock/licence
  seats: 25
`
)

// lockedBuffer is a log destination the server writes from its goroutines while
// the test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func configDoc(south, north, dsn string) string {
	return fmt.Sprintf(`
listeners:
  south: %q
  north: %q
database:
  dsn: %q
log:
  level: info
`, south, north, dsn)
}

func writeFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return path
}

// testDatabase is a private, empty schema; the caller migrates it.
func testDatabase(t *testing.T) string {
	t.Helper()
	dsn := storetest.DSN(t)
	return storetest.DSNForSchema(dsn, storetest.NewSchema(t, dsn))
}

// sectionRecorder is a HostConfig that keeps what it was handed.
type sectionRecorder struct {
	mu       sync.Mutex
	sections map[string][]byte
}

func (s *sectionRecorder) config(section string, raw []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sections == nil {
		s.sections = map[string][]byte{}
	}
	s.sections[section] = slices.Clone(raw)
	return nil
}

func (s *sectionRecorder) got() map[string][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sections
}

// fakeArchive is the extension the test host registers.
type fakeArchive struct{}

func (fakeArchive) Archive(context.Context, []ext.AuditRecord) error     { return nil }
func (fakeArchive) ArchiveCaptures(context.Context, []ext.Capture) error { return nil }
func (fakeArchive) Search(context.Context, ext.ArchiveQuery) (ext.ArchivePage, error) {
	return ext.ArchivePage{}, nil
}

// answerCaller is a host handler that answers with what CallerFrom said.
var answerCaller = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	caller, ok := server.CallerFrom(r.Context())
	if !ok {
		server.WriteError(w, r, http.StatusInternalServerError, "internal", nil, "no caller")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(caller)
})

// hostRoutes are the test host's three routes: two tenant routes, the first
// written as every route was before Access existed, and one cross-tenant read.
func hostRoutes() []server.Route {
	return []server.Route{
		{
			Method: "GET", Pattern: "licence",
			Permission: "license:read",
			Summary:    "the deployment's licence",
			Handler:    answerCaller,
		},
		{
			Method: "GET", Pattern: "reports/privileged-access",
			Permission: "audit:read",
			Access:     server.AccessCrossTenant,
			Summary:    "privileged access, across tenants",
			Handler:    answerCaller,
		},
		{
			Method: "POST", Pattern: "reports/schedules",
			Permission: "report:write",
			Summary:    "schedule a report",
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				server.WriteError(w, r, http.StatusConflict, "schedule_exists", nil, "that schedule exists")
			}),
		},
	}
}

// hostAPI is where the test host's tenant route rel is served in tenant: under
// the host's own namespace, never beside Control's routes (M27).
func hostAPI(base, tenant, rel string) string {
	return base + "/api/v1/hosts/" + hostProvider + "/tenants/" + tenant + "/" + rel
}

// hostCrossAPI is where the test host's cross-tenant read rel is served.
func hostCrossAPI(base, rel string) string {
	return base + "/api/v1/hosts/" + hostProvider + "/cross-tenant/" + rel
}

// hostConsoleRoot is where the test host's console is mounted (M27).
const hostConsoleRoot = "/host-console/" + hostProvider + "/"

// hostCatalogue is the test host's catalogue: what its console serves at
// locales/en.json, and every key it declares.
var hostCatalogue = map[string]string{
	hostProvider + ":reports.example.com/pack.access-review": "Access review",
}

// hostManifest is the test host's manifest of screens (0073).
const hostManifest = `{"screens":[{"path":"` + hostConsoleRoot + `approvals","nav":"` + hostProvider + `:nav.approvals",` +
	`"permission":"grant:approve","module":"` + hostConsoleRoot + `assets/approvals.js"}]}`

// hostConsole is the test host's console, shaped as a single-page app is:
// its index, its assets, its catalogue, the manifest of the screens it
// offers in Control's shell, and a history fallback that answers a deep link
// to one of them with Control's shell (0073).
func hostConsole() *server.Console {
	keys := make([]string, 0, len(hostCatalogue))
	for k := range hostCatalogue {
		keys = append(keys, k)
	}
	return &server.Console{
		Patterns: []string{
			hostConsoleRoot + "{$}",
			hostConsoleRoot + "assets/",
			hostConsoleRoot + "locales/en.json",
			hostConsoleRoot + "{path...}",
		},
		Catalogue: keys,
		Screens:   true,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch rest := strings.TrimPrefix(r.URL.Path, hostConsoleRoot); {
			case rest == "locales/en.json":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(hostCatalogue)
			case rest == "screens.json":
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, hostManifest)
			case strings.HasPrefix(rest, "approvals"):
				server.ServeShell(w, r)
			default:
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, "<!doctype html><title>the host's console</title>")
			}
		}),
	}
}

func hostOptions(rec *sectionRecorder, registry *ext.Registry) server.Options {
	return server.Options{
		Provider:     hostProvider,
		Registry:     registry,
		HostSections: []string{"enterprise"},
		HostConfig:   rec.config,
		Routes:       hostRoutes(),
		ErrorCodes:   []string{"schedule_exists"},
		Console:      hostConsole(),
	}
}

func migrate(t *testing.T, path string, o server.Options) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := server.Main(context.Background(), []string{"migrate", "--config", path}, &stdout, &stderr, o); err != nil {
		t.Fatalf("migrate: %v\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "migration(s) applied") {
		t.Fatalf("migrate printed %q", stdout.String())
	}
}

// ---------------------------------------------------------------------------
// one start-up path
// ---------------------------------------------------------------------------

func TestAHostStartsWithItsExtensionItsSectionAndItsRoutes(t *testing.T) {
	dsn := testDatabase(t)
	south, north := listentest.Pair(t)
	path := writeFile(t, configDoc(south, north, dsn)+hostSection)

	rec := &sectionRecorder{}
	registry := ext.NewRegistry()
	if err := registry.RegisterArchiveStore(ext.Registration{Provider: hostProvider + "/archive"}, fakeArchive{}); err != nil {
		t.Fatalf("register: %v", err)
	}
	o := hostOptions(rec, registry)
	migrate(t, path, o)
	if len(rec.got()) != 0 {
		t.Fatal("migrate handed the host its section; only the daemon does")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logs := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- server.Main(ctx, []string{"--config", path}, io.Discard, logs, o) }()

	base := "http://" + north
	waitServing(t, base+"/api/v1/session/methods", done, logs)

	// Both listeners serve. The south-bound one answers the contract's
	// envelope to a caller with no credential.
	resp := get(t, "http://"+south+"/v1/authorize", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("the south-bound listener answered %d, want 401", resp.StatusCode)
	}

	// The host read its section before anything served.
	raw, ok := rec.got()["enterprise"]
	if !ok {
		t.Fatalf("HostConfig was not handed the enterprise section: %v", rec.got())
	}
	var section struct {
		LicenceFile string `yaml:"licence_file"`
		Seats       int    `yaml:"seats"`
	}
	if err := yaml.Unmarshal(raw, &section); err != nil || section.Seats != 25 || section.LicenceFile == "" {
		t.Errorf("the section came back as %+v (%v):\n%s", section, err, raw)
	}

	// The sealed set holds the host's extension AND Control's defaults, and
	// the log says which routes are not Control's.
	started := logLine(t, logs.String(), "starting")
	providers, _ := started["extension_providers"].([]any)
	for _, want := range []string{hostProvider + "/archive", ext.ProviderControl} {
		if !slices.Contains(providers, any(want)) {
			t.Errorf("extension_providers = %v, want %s among them", providers, want)
		}
	}
	if started["host"] != hostProvider {
		t.Errorf("the start-up line names host %v, want %s", started["host"], hostProvider)
	}
	if !strings.Contains(logs.String(), `"provider":"`+hostProvider+`"`) {
		t.Error("no north-bound route line names the host as its provider")
	}

	// A host route answers behind Control's middleware.
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer st.Close()
	federation, err := identity.NewFederation(st)
	if err != nil {
		t.Fatalf("federation: %v", err)
	}
	cred, principal, err := federation.IssueToken(ctx, "default", identity.TokenRequest{
		DisplayName: "auditor", Scopes: map[store.Tenant]identity.RoleSet{"default": {identity.RoleAuditor}},
	})
	if err != nil {
		t.Fatalf("token: %v", err)
	}

	resp = get(t, hostAPI(base, "default", "licence"), cred.String())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the host route answered %d", resp.StatusCode)
	}
	var caller server.Caller
	if err := json.NewDecoder(resp.Body).Decode(&caller); err != nil {
		t.Fatalf("caller: %v", err)
	}
	if caller.Tenant != "default" || caller.Principal != principal.ID || caller.CorrelationID == "" || caller.BreakGlass ||
		caller.ActingOperator != "" {
		t.Errorf("CallerFrom gave %+v", caller)
	}

	// A supervisor's call that names the operator it acts for hands the
	// host the name, decoded, beside the supervisor's principal (0048).
	supCred, supervisor, err := federation.IssueToken(ctx, "default", identity.TokenRequest{
		DisplayName: "msp", Supervisor: true,
		Scopes: map[store.Tenant]identity.RoleSet{"default": {identity.RoleAuditor}},
	})
	if err != nil {
		t.Fatalf("supervisor token: %v", err)
	}
	req, err := http.NewRequest(http.MethodGet, hostAPI(base, "default", "licence"), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+supCred.String())
	req.Header.Set("Hoplock-Acting-Operator", "Jos%C3%A9 N%C3%BA%C3%B1ez")
	named, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("named: %v", err)
	}
	defer func() { _ = named.Body.Close() }()
	caller = server.Caller{}
	if err := json.NewDecoder(named.Body).Decode(&caller); err != nil || named.StatusCode != http.StatusOK {
		t.Fatalf("named host call: %d, %v", named.StatusCode, err)
	}
	if caller.ActingOperator != "José Núñez" || caller.Principal != supervisor.ID {
		t.Errorf("a named supervisor's call gave the host %+v", caller)
	}

	// The host's console is served under its own prefix and nowhere else
	// (M27), to a caller who is not signed in, as Control's is; Control's
	// shell names the host and where its catalogue is, before its first
	// paint (0069).
	resp = get(t, base+hostConsoleRoot+"locales/en.json", "")
	var served map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&served); err != nil || resp.StatusCode != http.StatusOK ||
		served[hostProvider+":reports.example.com/pack.access-review"] != "Access review" {
		t.Errorf("the host's catalogue answered %d %v (%v)", resp.StatusCode, served, err)
	}
	resp = get(t, base+hostConsoleRoot, "")
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "the host's console") {
		t.Errorf("%s answered %d %q, want the host's console", hostConsoleRoot, resp.StatusCode, body)
	}
	resp = get(t, base+hostConsoleRoot+"screens.json", "")
	if body, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK || string(body) != hostManifest {
		t.Errorf("the host's manifest answered %d %q", resp.StatusCode, body)
	}
	// A deep link to one of the host's screens is Control's page, handed
	// over by the host's fallback, naming the host's manifest (0073).
	for _, path := range []string{hostConsoleRoot + "approvals", hostConsoleRoot + "approvals/42"} {
		resp := get(t, base+path, "")
		body, _ := io.ReadAll(resp.Body)
		if want := `data-host-screens="` + hostConsoleRoot + `screens.json"`; resp.StatusCode != http.StatusOK ||
			!strings.Contains(string(body), `<div id="root">`) || !strings.Contains(string(body), want) {
			t.Errorf("%s answered %d %q, want Control's shell naming %s", path, resp.StatusCode, body, want)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Errorf("%s was served without the shell's policy: %q", path, csp)
		}
	}
	for _, path := range []string{
		"/host-console/other/host/locales/en.json",
		"/host-console/" + hostProvider + "x/locales/en.json",
		"/api/v1/hosts/" + hostProvider + "/locales/en.json",
		"/locales/en.json",
	} {
		resp := get(t, base+path, "")
		if resp.StatusCode != http.StatusNotFound || envelopeCode(t, resp) != "not_found" {
			t.Errorf("%s answered %d, want Control's 404 envelope", path, resp.StatusCode)
		}
	}
	resp = get(t, base+"/console/reports", "")
	shell, _ := io.ReadAll(resp.Body)
	if want := `data-host="` + hostProvider + `" data-host-catalogue="` + hostConsoleRoot + `locales/"`; resp.StatusCode != http.StatusOK ||
		!strings.Contains(string(shell), want) {
		t.Errorf("Control's shell answered %d without %s:\n%s", resp.StatusCode, want, shell)
	}

	for _, c := range []struct {
		name, token string
		status      int
		code        string
	}{
		{"an auditor may not schedule a report", cred.String(), http.StatusForbidden, "forbidden"},
		{"nobody may without a credential", "", http.StatusUnauthorized, "unauthenticated"},
	} {
		resp := post(t, hostAPI(base, "default", "reports/schedules"), c.token)
		if resp.StatusCode != c.status {
			t.Errorf("%s: answered %d, want %d", c.name, resp.StatusCode, c.status)
		}
		if code := envelopeCode(t, resp); code != c.code {
			t.Errorf("%s: code %q, want %q", c.name, code, c.code)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Main returned %v after its context ended, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Main did not return after its context ended")
	}
}

func TestMigrateAcceptsAHostSectionAndStillRefusesAnUndeclaredKey(t *testing.T) {
	dsn := testDatabase(t)
	rec := &sectionRecorder{}
	o := hostOptions(rec, nil)
	doc := configDoc("127.0.0.1:0", "127.0.0.1:1", dsn)

	migrate(t, writeFile(t, doc+hostSection), o)

	var stdout, stderr bytes.Buffer
	err := server.Main(context.Background(),
		[]string{"migrate", "--config", writeFile(t, doc+hostSection+"surprise: 1\n")}, &stdout, &stderr, o)
	if err == nil || !strings.Contains(err.Error(), "field surprise not found") {
		t.Errorf("migrate with an undeclared key = %v, want the strict decoder's refusal", err)
	}

	// Control alone has no host sections, so the same file is refused.
	err = server.Main(context.Background(),
		[]string{"migrate", "--config", writeFile(t, doc+hostSection)}, &stdout, &stderr, server.Options{})
	if err == nil || !strings.Contains(err.Error(), "field enterprise not found") {
		t.Errorf("Control alone with an enterprise section = %v, want it refused", err)
	}
}

var errLicence = errors.New("the licence file names no seats")

func TestAHostConfigErrorFailsRunBeforeAnyListenerBinds(t *testing.T) {
	south, north := listentest.Pair(t)
	// The database is unreachable on purpose: reaching for it would fail
	// differently, so the error proves the host's refusal came first.
	doc := configDoc(south, north, "postgres://nobody@127.0.0.1:1/none?sslmode=disable") + hostSection

	o := hostOptions(&sectionRecorder{}, nil)
	o.HostConfig = func(string, []byte) error { return errLicence }
	err := server.Run(context.Background(), strings.NewReader(doc), o)
	if !errors.Is(err, errLicence) {
		t.Fatalf("Run = %v, want the host's own error", err)
	}

	for _, addr := range []string{south, north} {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Errorf("%s was bound by a server that refused to start: %v", addr, err)
			continue
		}
		_ = l.Close()
	}
}

func TestAHostThatShadowsListenersIsRefusedBeforeTheFileIsRead(t *testing.T) {
	o := hostOptions(&sectionRecorder{}, nil)
	o.HostSections = []string{"listeners"}

	if err := server.Run(context.Background(), unreadable{t}, o); err == nil {
		t.Fatal("Run accepted a host section named listeners")
	}
	absent := filepath.Join(t.TempDir(), "absent.yaml")
	err := server.Main(context.Background(), []string{"--config", absent}, io.Discard, io.Discard, o)
	if err == nil || strings.Contains(err.Error(), "absent.yaml") {
		t.Fatalf("Main = %v, want the section refused before the file was opened", err)
	}
}

type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Fatal("the configuration was read before the host was checked")
	return 0, io.EOF
}

// Each of these is a host that can never start, refused before anything is
// read, opened or bound — which is why each passes a configuration path that
// does not exist and still expects the host's refusal rather than the file's.
func TestAHostThatCannotStartIsRefusedAtOnce(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent.yaml")
	for name, mutate := range map[string]func(*server.Options){
		"routes with no provider":      func(o *server.Options) { o.Provider = "" },
		"Control's own provider name":  func(o *server.Options) { o.Provider = ext.ProviderControl },
		"sections with no HostConfig":  func(o *server.Options) { o.HostConfig = nil },
		"a permission Control lacks":   func(o *server.Options) { o.Routes[0].Permission = "licence:invent" },
		"a pattern naming the tenant":  func(o *server.Options) { o.Routes[0].Pattern = "{tenant}/licence" },
		"a provider of one segment":    func(o *server.Options) { o.Provider = "enterprise" },
		"a provider of three segments": func(o *server.Options) { o.Provider = "test/enterprise/x" },
		"a mux conflict between two":   func(o *server.Options) { o.Routes[0].Pattern, o.Routes[2].Pattern = "zz/{a}/end", "zz/start/{b}" },

		// A host's pattern stays inside its own namespace (M27), naming the
		// route when it would not.
		"a pattern climbing to Control's":       func(o *server.Options) { o.Routes[0].Pattern = "../../../../../tenants/{t}/grants" },
		"a pattern climbing under a wildcard":   func(o *server.Options) { o.Routes[0].Pattern = "../../../../../tenants/{t}/targets/special" },
		"a pattern climbing to another host":    func(o *server.Options) { o.Routes[0].Pattern = "../../../../other/host/tenants/{t}/x" },
		"a pattern the mux would redirect (.)":  func(o *server.Options) { o.Routes[0].Pattern = "licence/./x" },
		"a pattern the mux would redirect (//)": func(o *server.Options) { o.Routes[0].Pattern = "licence//x" },
		"a pattern that is absolute":            func(o *server.Options) { o.Routes[0].Pattern = "/api/v1/tenants/{t}/grants" },
		"a 0019 error code":                     func(o *server.Options) { o.ErrorCodes = []string{"findings_not_accepted"} },
		"an error code Control owns":            func(o *server.Options) { o.ErrorCodes = []string{"forbidden"} },
		"an error code not in snake_case":       func(o *server.Options) { o.ErrorCodes = []string{"ScheduleExists"} },

		// A host's console is mounted under its own prefix and nowhere else,
		// and its catalogue's keys are its own (M27, M21; 0069).
		"a console and no provider": func(o *server.Options) {
			*o = server.Options{Console: hostConsole()}
		},
		"a console pattern outside its prefix":   func(o *server.Options) { o.Console.Patterns[0] = "/console/enterprise/" },
		"a console pattern under another host":   func(o *server.Options) { o.Console.Patterns[0] = "/host-console/other/host/" },
		"a console pattern at the root":          func(o *server.Options) { o.Console.Patterns[0] = "/{path...}" },
		"a console pattern under the host's API": func(o *server.Options) { o.Console.Patterns[0] = "/api/v1/hosts/" + hostProvider + "/screens/" },
		"a console pattern climbing out":         func(o *server.Options) { o.Console.Patterns[0] = hostConsoleRoot + "../../../console/x" },
		"a console pattern with a method":        func(o *server.Options) { o.Console.Patterns[0] = "GET " + hostConsoleRoot },
		"a console that serves no catalogue":     func(o *server.Options) { o.Console.Patterns = o.Console.Patterns[:2] },
		"a console that offers screens and serves no manifest": func(o *server.Options) {
			o.Console.Patterns = []string{hostConsoleRoot + "{$}", hostConsoleRoot + "locales/en.json"}
		},
		"a console with no handler":                 func(o *server.Options) { o.Console.Handler = nil },
		"a console that mounts nothing":             func(o *server.Options) { o.Console.Patterns = nil },
		"a catalogue key equal to Control's":        func(o *server.Options) { o.Console.Catalogue = []string{"reports.title"} },
		"a catalogue key not the provider's":        func(o *server.Options) { o.Console.Catalogue = []string{"approvals.title"} },
		"a catalogue key under another provider":    func(o *server.Options) { o.Console.Catalogue = []string{"other/host:approvals.title"} },
		"a catalogue key that is only the provider": func(o *server.Options) { o.Console.Catalogue = []string{hostProvider + ":"} },
	} {
		t.Run(name, func(t *testing.T) {
			o := hostOptions(&sectionRecorder{}, nil)
			mutate(&o)
			err := server.Main(context.Background(), []string{"--config", absent}, io.Discard, io.Discard, o)
			if err == nil {
				t.Fatal("Main accepted the host")
			}
			if strings.Contains(err.Error(), "absent.yaml") {
				t.Fatalf("the file was read before the host was refused: %v", err)
			}
			if strings.HasPrefix(name, "a pattern") && !strings.Contains(err.Error(), o.Routes[0].Pattern) {
				p := o.Routes[0].Pattern
				t.Errorf("the refusal does not name the route %q: %v", p, err)
			}
			if strings.HasPrefix(name, "a console pattern") && !strings.Contains(err.Error(), o.Console.Patterns[0]) {
				t.Errorf("the refusal does not name the pattern %q: %v", o.Console.Patterns[0], err)
			}
			if strings.HasPrefix(name, "a catalogue key") && !strings.Contains(err.Error(), fmt.Sprintf("%q", o.Console.Catalogue[0])) {
				t.Errorf("the refusal does not name the key %q: %v", o.Console.Catalogue[0], err)
			}
			if name == "a catalogue key equal to Control's" && !strings.Contains(err.Error(), "is Control's") {
				t.Errorf("refused, but not as Control's key: %v", err)
			}
		})
	}
}

func TestControlAloneIsUnchanged(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := server.Main(context.Background(), []string{"--version"}, &stdout, &stderr, server.Options{}); err != nil {
		t.Fatalf("--version: %v", err)
	}
	if !strings.HasPrefix(stdout.String(), "hoplock-control ") {
		t.Errorf("--version printed %q", stdout.String())
	}
	err := server.Main(context.Background(), []string{"migrat"}, &stdout, &stderr, server.Options{})
	if err == nil || !strings.Contains(err.Error(), "known: migrate, seed, audit-verify, audit-retention, identity, ca") {
		t.Errorf("an unknown subcommand = %v", err)
	}
}

func TestCallerFromOutsideAHostRouteSaysSo(t *testing.T) {
	if _, ok := server.CallerFrom(context.Background()); ok {
		t.Error("CallerFrom found a caller outside a host route")
	}
}

// ---------------------------------------------------------------------------
// a cross-tenant read (M24)
// ---------------------------------------------------------------------------

// startHost migrates a fresh database, starts the test host through Main and
// waits for it to serve. It returns the north-bound base URL and a federation
// over the same database to mint credentials with.
func startHost(t *testing.T) (string, *identity.Federation) {
	t.Helper()
	base, federation, _ := startHostWith(t, hostOptions(&sectionRecorder{}, nil))
	return base, federation
}

// startHostWith is startHost for a host of the caller's options, also
// returning what the server logged.
func startHostWith(t *testing.T, o server.Options) (string, *identity.Federation, *lockedBuffer) {
	t.Helper()
	dsn := testDatabase(t)
	south, north := listentest.Pair(t)
	path := writeFile(t, configDoc(south, north, dsn)+hostSection)
	migrate(t, path, o)

	ctx, cancel := context.WithCancel(context.Background())
	logs := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- server.Main(ctx, []string{"--config", path}, io.Discard, logs, o) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("Main did not return after its context ended")
		}
	})
	base := "http://" + north
	waitServing(t, base+"/api/v1/session/methods", done, logs)

	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(st.Close)
	federation, err := identity.NewFederation(st)
	if err != nil {
		t.Fatalf("federation: %v", err)
	}
	return base, federation, logs
}

func issue(t *testing.T, federation *identity.Federation, home store.Tenant, scopes map[store.Tenant]identity.RoleSet) string {
	t.Helper()
	cred, _, err := federation.IssueToken(context.Background(), home, identity.TokenRequest{DisplayName: "test", Scopes: scopes})
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return cred.String()
}

func TestACrossTenantReadIsHandedTheSetControlResolvedAndNoMore(t *testing.T) {
	base, federation := startHost(t)
	report := hostCrossAPI(base, "reports/privileged-access")

	// audit:read in a and b; in scope in c without it; d out of scope.
	token := issue(t, federation, "a", map[store.Tenant]identity.RoleSet{
		"a": {identity.RoleAuditor}, "b": {identity.RoleAuditor}, "c": {identity.RoleIntegration},
	})

	for _, c := range []struct {
		name, query, header string
		tenants             []ext.Tenant
		code                string
		params              map[string]any
	}{
		{name: "no selector", tenants: []ext.Tenant{"a", "b"}},
		{name: "one named", query: "?tenant=b", tenants: []ext.Tenant{"b"}},
		{name: "two named", query: "?tenant=a&tenant=b", tenants: []ext.Tenant{"a", "b"}},
		{name: "a header and a query", query: "?tenant=b", header: "a", tenants: []ext.Tenant{"a", "b"}},
		{name: "named twice", query: "?tenant=b&tenant=+b", header: "b", tenants: []ext.Tenant{"b"}},
		{name: "in scope without the read", query: "?tenant=c", code: "forbidden",
			params: map[string]any{"tenant": "c", "permission": "audit:read"}},
		{name: "out of scope", query: "?tenant=d", code: "tenant_out_of_scope",
			params: map[string]any{"tenant": "d"}},
		{name: "one readable, one not", query: "?tenant=a&tenant=c", code: "forbidden",
			params: map[string]any{"tenant": "c", "permission": "audit:read"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			resp := doWith(t, http.MethodGet, report+c.query, token, c.header)
			if c.code == "" {
				if resp.StatusCode != http.StatusOK {
					t.Fatalf("answered %d, want 200", resp.StatusCode)
				}
				caller := decodeCaller(t, resp)
				if !slices.Equal(caller.Tenants, c.tenants) || caller.Tenant != "" {
					t.Errorf("the handler saw Tenants %v and Tenant %q, want %v and none", caller.Tenants, caller.Tenant, c.tenants)
				}
				return
			}
			// The handler would have answered 200 with a caller; a
			// refusal with a code is the middleware's.
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("answered %d, want 403", resp.StatusCode)
			}
			e := envelope(t, resp)
			if e.Code != c.code {
				t.Errorf("code %q, want %q", e.Code, c.code)
			}
			for k, v := range c.params {
				if e.Parameters[k] != v {
					t.Errorf("parameter %s = %v, want %v", k, e.Parameters[k], v)
				}
			}
		})
	}

	// Holding the read in no tenant is refused, and names the permission.
	none := issue(t, federation, "a", map[store.Tenant]identity.RoleSet{"a": {identity.RoleIntegration}})
	resp := get(t, report, none)
	if e := envelope(t, resp); resp.StatusCode != http.StatusForbidden || e.Code != "forbidden" || e.Parameters["permission"] != "audit:read" {
		t.Errorf("a token holding the read nowhere answered %d %+v, want 403 forbidden naming audit:read", resp.StatusCode, e)
	}

	// A single-tenant deployment never names a tenant, here either.
	single := issue(t, federation, "default", map[store.Tenant]identity.RoleSet{"default": {identity.RoleAuditor}})
	resp = get(t, report, single)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a single-tenant deployment answered %d", resp.StatusCode)
	}
	if caller := decodeCaller(t, resp); !slices.Equal(caller.Tenants, []ext.Tenant{"default"}) {
		t.Errorf("a single-tenant deployment's handler saw %v, want [default]", caller.Tenants)
	}

	// The same host's tenant route is unchanged: one tenant, and no set.
	resp = get(t, hostAPI(base, "a", "licence"), token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the tenant route answered %d", resp.StatusCode)
	}
	if caller := decodeCaller(t, resp); caller.Tenant != "a" || caller.Tenants != nil {
		t.Errorf("the tenant route saw Tenant %q and Tenants %v, want a and nil", caller.Tenant, caller.Tenants)
	}
}

// Each of these is a host that can never start, refused at start-up, naming
// the route, with both ports still free.
func TestAHostRouteThatIsNeitherClassOrACrossTenantWriteIsRefusedWithBothPortsFree(t *testing.T) {
	route := func(pattern, perm string, access server.Access) server.Route {
		return server.Route{Method: "GET", Pattern: pattern, Permission: perm, Access: access, Summary: "x", Handler: answerCaller}
	}
	for name, r := range map[string]server.Route{
		"a cross-tenant grant:write":         route("everything/grants", "grant:write", server.AccessCrossTenant),
		"a cross-tenant report:write":        route("everything/schedules", "report:write", server.AccessCrossTenant),
		"a cross-tenant access-context:push": route("everything/push", "access-context:push", server.AccessCrossTenant),
		"an Access Control does not define":  route("everything/unknown", "audit:read", server.Access(7)),
		"a cross-tenant pattern naming it":   route("{tenant}/everything", "audit:read", server.AccessCrossTenant),
	} {
		t.Run(name, func(t *testing.T) {
			south, north := listentest.Pair(t)
			doc := configDoc(south, north, "postgres://nobody@127.0.0.1:1/none?sslmode=disable") + hostSection
			o := hostOptions(&sectionRecorder{}, nil)
			o.Routes = append(o.Routes, r)

			err := server.Run(context.Background(), strings.NewReader(doc), o)
			if err == nil {
				t.Fatal("Run accepted the host")
			}
			if !strings.Contains(err.Error(), r.Pattern) || !strings.Contains(err.Error(), hostProvider) {
				t.Errorf("the refusal does not name the route and its host: %v", err)
			}
			for _, addr := range []string{south, north} {
				l, err := net.Listen("tcp", addr)
				if err != nil {
					t.Errorf("%s was bound by a host that refused to start: %v", addr, err)
					continue
				}
				_ = l.Close()
			}
		})
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// waitServing polls url until it answers 200, failing early if Main returns.
func waitServing(t *testing.T, url string, done <-chan error, logs *lockedBuffer) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("Main returned before serving: %v\n%s", err, logs.String())
		default:
		}
		if resp, err := http.Get(url); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never answered 200\n%s", url, logs.String())
}

func get(t *testing.T, url, token string) *http.Response {
	t.Helper()
	return do(t, http.MethodGet, url, token)
}

func post(t *testing.T, url, token string) *http.Response {
	t.Helper()
	return do(t, http.MethodPost, url, token)
}

func do(t *testing.T, method, url, token string) *http.Response {
	t.Helper()
	return doWith(t, method, url, token, "")
}

// doWith is do with a tenant selector in the X-Hoplock-Tenant header.
func doWith(t *testing.T, method, url, token, tenantHeader string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if tenantHeader != "" {
		req.Header.Set("X-Hoplock-Tenant", tenantHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func envelopeCode(t *testing.T, resp *http.Response) string {
	t.Helper()
	return envelope(t, resp).Code
}

type errorEnvelope struct {
	Code       string         `json:"code"`
	Parameters map[string]any `json:"parameters"`
}

func envelope(t *testing.T, resp *http.Response) errorEnvelope {
	t.Helper()
	var e errorEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	return e
}

func decodeCaller(t *testing.T, resp *http.Response) server.Caller {
	t.Helper()
	var c server.Caller
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatalf("caller: %v", err)
	}
	return c
}

// logLine returns the first JSON log line whose message is msg.
func logLine(t *testing.T, logs, msg string) map[string]any {
	t.Helper()
	scanner := bufio.NewScanner(strings.NewReader(logs))
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		var line map[string]any
		if json.Unmarshal(scanner.Bytes(), &line) == nil && line["msg"] == msg {
			return line
		}
	}
	t.Fatalf("no %q line in the log:\n%s", msg, logs)
	return nil
}

// The worked example in ext/README.md is server/example_test.go verbatim, so
// the first thing a host author reads is code that compiles (the same rule ext's
// own example is held to).
func TestTheReadmeExampleIsTheCompiledOne(t *testing.T) {
	source, err := os.ReadFile("example_test.go")
	if err != nil {
		t.Fatalf("read example_test.go: %v", err)
	}
	idx := strings.Index(string(source), "// archive is a host")
	if idx < 0 {
		t.Fatal("example_test.go no longer starts its example where this guard looks; update both together")
	}
	example := strings.TrimRight(string(source[idx:]), "\n")

	readme, err := os.ReadFile(filepath.Join("..", "ext", "README.md"))
	if err != nil {
		t.Fatalf("read ext/README.md: %v", err)
	}
	if !strings.Contains(string(readme), example) {
		t.Error("ext/README.md's host example is not server/example_test.go verbatim; " +
			"copy the compiled example into the README rather than editing the README by hand")
	}
}
