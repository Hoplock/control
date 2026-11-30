// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package north

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hostWithFallback is a host's console as 0073 shapes one: its catalogue, its
// manifest, a module, and a history fallback that answers its one screen's
// deep links with Control's shell and anything else with its own 404.
func hostWithFallback() Console {
	root := HostConsoleRoot(testProvider)
	return Console{
		Provider:  testProvider,
		Patterns:  []string{HostCatalogueDefault(testProvider), HostScreensManifest(testProvider), root + "screens/", root + "{path...}"},
		Catalogue: []string{testProvider + ":nav.approvals"},
		Screens:   true,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch rest := strings.TrimPrefix(r.URL.Path, root); {
			case rest == "approvals" || strings.HasPrefix(rest, "approvals/"):
				ServeShell(w, r)
			case rest == "screens.json":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"screens":[]}`))
			default:
				http.NotFound(w, r)
			}
		}),
	}
}

// A deep link to a host's screen is Control's page, with Control's policy,
// because the host's fallback hands it over; nothing else under the host's
// prefix is Control's, and no handler Control did not mount can serve the
// page (0073).
func TestAHostsFallbackServesControlsShellAndNothingElseDoes(t *testing.T) {
	s := consoleServer(t, nil, []Console{realConsole(), hostWithFallback()})
	root := HostConsoleRoot(testProvider)
	for _, path := range []string{root + "approvals", root + "approvals/42?tab=history"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div id="root">`) {
			t.Fatalf("%s answered %d %q, want Control's shell", path, rec.Code, rec.Body.String())
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Errorf("%s was served without the shell's policy: %q", path, csp)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", root+"approvals", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST to a deep link answered %d, Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", root+"elsewhere", nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), `<div id="root">`) {
		t.Errorf("a path no screen matches answered %d with the shell", rec.Code)
	}

	// The host's handler called anywhere but Control's mount, or under a
	// mount with no console of Control's, has no shell to serve.
	rec = httptest.NewRecorder()
	hostWithFallback().Handler.ServeHTTP(rec, httptest.NewRequest("GET", root+"approvals", nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), `<div id="root">`) {
		t.Errorf("the handler outside Control's mount answered %d", rec.Code)
	}
	alone := consoleServer(t, nil, []Console{hostWithFallback()})
	rec = httptest.NewRecorder()
	alone.ServeHTTP(rec, httptest.NewRequest("GET", root+"approvals", nil))
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), `<div id="root">`) {
		t.Errorf("with no console of Control's the deep link answered %d", rec.Code)
	}
}
