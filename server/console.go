// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"net/http"

	"github.com/hoplock/control/internal/httpapi/north"
)

// Console is a host's console: its screens, their assets and its string
// catalogue, served by one handler on the north-bound listener under the
// host's own prefix, /host-console/<Provider>/, and nowhere else (M27).
//
// Control mounts each pattern as written and serves nothing else under the
// prefix; outside it, no pattern of the host's can answer, and inside it no
// path is Control's. When a host's console is mounted, Control's shell is
// told the host's provider before its first paint and loads the host's
// catalogue for its active locale from
// /host-console/<Provider>/locales/<locale>.json, so that what the host
// registered in Control — a report pack's reports and their parameters
// (`<Provider>:reports.<pack provider>.<report>[.parameters.<name>]`) — is
// named in the host's words. The shell ignores every key in that file that
// is not <Provider>:<key>, and a catalogue that cannot be loaded leaves each
// name its code (M21); it is never an error page.
//
// # Screens in Control's shell
//
// A console that sets Screens offers screens of its own inside Control's
// shell, which lists them in its navigation after Control's own, loads each
// one's module from this console and renders it in its chrome (0073). The
// shell learns them from a manifest the handler serves as JSON at
// /host-console/<Provider>/screens.json:
//
//	{"screens": [{
//	  "path":       "/host-console/hoplock/enterprise/approvals",
//	  "nav":        "hoplock/enterprise:nav.approvals",
//	  "permission": "grant:approve",
//	  "module":     "/host-console/hoplock/enterprise/screens/approvals.js",
//	  "density":    "comfortable"
//	}]}
//
// path is where the screen is, under the host's prefix, each segment a
// literal or a :param; nav is the catalogue key of its navigation entry, or
// absent for a screen reached by a link (a path with a :param has none);
// permission is one of Control's, as a [Route] names one, and an operator
// who does not hold it in the tenant in scope is offered no entry and is
// shown the refusal rather than the module; module is a JavaScript module
// under the host's prefix, served as text/javascript; density, "compact" or
// "comfortable" (the default), is the screen's own (ui/DESIGN.md §3.7). The
// shell drops an entry it cannot accept — and names the gap in its
// navigation — rather than refuse the manifest, and a manifest that cannot
// be loaded lists nothing and is a gap, never an error page. With Screens
// unset the shell requests nothing but the catalogue.
//
// The module's default export is a React component, which the shell renders
// with two props: the screen's path parameters, and a kit — Control's React,
// its component set, the host's catalogue and Control's locale helpers, the
// API client (Control's routes by name, the host's under its own
// /api/v1/hosts/<Provider>/), the tenant in scope, and links under each
// console's prefix. ui/src/host/kit.ts names every member and is the promise
// a host's module builds against, at the version of this module the host
// pins. A module carries no React and no components of its own: there is
// one React on the page, and one component set (M20). A module that cannot
// be loaded, exports no component, or throws while it renders is the
// screen's error state, naming the host.
//
// Every URL a screen writes stays under /host-console/<Provider>/. A deep
// link to one — opened in a new tab, or reloaded — reaches this handler, and
// the handler answers it with [ServeShell], Control's page, on which the
// shell opens that screen: so the handler's history fallback (a pattern such
// as "/host-console/<Provider>/{path...}") serves ServeShell for each path a
// screen of the manifest matches, and a 404 for any other.
//
// The shell is served with a Content-Security-Policy that allows its own
// origin and nothing else, so the handler serves everything from this
// listener: the catalogue as JSON, an object of ICU messages keyed by the
// keys in Catalogue, the manifest as JSON, and each module and what it
// imports as JavaScript.
//
// Start-up fails, before the configuration file is read, a database is
// opened or a port is bound, on: a Console with no Provider; a nil Handler or
// no Patterns; a pattern carrying a method or a space, with a "." or ".."
// segment or an empty one, or outside /host-console/<Provider>/; patterns
// none of which serves locales/en.json, or, with Screens set, screens.json;
// a pattern the standard library's mux cannot mount; and a Catalogue key
// that is empty, not <Provider>:<key>, or equal to a key of Control's own
// catalogue. The manifest's entries are not read at start-up: the shell
// judges each one, and drops it alone.
type Console struct {
	// Patterns are ServeMux patterns without a method, absolute and under
	// /host-console/<Provider>/: "/host-console/hoplock/enterprise/assets/",
	// "/host-console/hoplock/enterprise/locales/en.json". One must serve
	// locales/en.json, the catalogue of the deployment default locale.
	Patterns []string
	// Catalogue is every key the host's catalogues hold, each
	// "<Provider>:<key>": "hoplock/enterprise:approvals.title".
	Catalogue []string
	// Screens says the console offers screens in Control's shell, listed in
	// the manifest it serves at /host-console/<Provider>/screens.json. One
	// of Patterns must serve that path. False is none, and the shell then
	// requests no manifest.
	Screens bool
	// Handler serves every pattern. Control's panic recovery, access log,
	// body limit and request deadline apply to it as to every path on the
	// listener; its authentication does not. A console's paths are files
	// and a history fallback, never routes: they carry no access class, are
	// not in the route listing, and are served to a caller who is not
	// signed in, because the shell signs in through the API (M2). Nothing a
	// console serves may need a credential to read.
	Handler http.Handler
}

// ServeShell answers a request with Control's shell page: what a host
// console's history fallback serves for a deep link to one of its screens
// (see [Console]), so that the page is Control's — its policy, its stripe,
// the host it names — and the shell opens on that screen. Only GET and HEAD
// are answered. It works inside the [Console.Handler] Control mounted, and
// nowhere else: called from any other handler it answers 404.
func ServeShell(w http.ResponseWriter, r *http.Request) { north.ServeShell(w, r) }
