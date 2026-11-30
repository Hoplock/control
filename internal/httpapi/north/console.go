// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package north

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// A CONSOLE IS MOUNTED INSIDE ITS OWN PREFIX AND NOWHERE ELSE (M27, M20, M21).
//
// Control's console (0049–0060) and a host's screens are served from this listener,
// and each is a single-page app whose history fallback answers a deep link it
// does not know with its index. Served at "/", that fallback would be a
// catch-all over the whole listener, and an API typo would come back as HTML.
// So each console is mounted under its own prefix, the mount refuses any
// pattern outside it, and outside every prefix a path is Control's 404
// envelope. The bare "/" redirects to Control's console once there is one;
// nothing else redirects.
//
// A console is a north-bound API client with no privilege of its own (M2): its
// paths are files and a fallback, never routes, so they carry no access class
// and are not in the route listing. They are listed by [Server.Consoles].

// Console is one console's mount on this listener: Control's, or a host's
// screens.
type Console struct {
	// Provider is empty for Control's console, and the server's host
	// provider for a host's screens.
	Provider string
	// Patterns are what the console serves, as ServeMux patterns without a
	// method: its shell, its assets, its catalogue and the subtree its
	// history fallback answers. Each is absolute and inside the console's own
	// prefix — [ConsolePrefix], or the provider's [HostConsoleRoot].
	Patterns []string
	// Catalogue is its string catalogue's keys (M21). Control's carry no
	// ":"; a host's are its provider, ":", and a key of its own, and none is
	// one of Control's.
	Catalogue []string
	// Screens says a host's console offers screens in Control's shell, listed
	// in the manifest it serves at [HostScreensManifest] (0073). Control's
	// console offers none.
	Screens bool
	// Handler serves every pattern.
	Handler http.Handler
	// Shell is Control's shell page alone, whatever the path: Control's
	// console sets it, and a host's handler answers a deep link to one of its
	// screens with it through [ServeShell]. A host's console sets none.
	Shell http.Handler
}

// shellKey carries Control's shell to a host's console's handler.
type shellKey struct{}

// ServeShell answers a request with Control's shell page (0073): what a host
// console's history fallback serves for a deep link to one of its screens,
// so that the page is Control's and its shell opens on that screen. It works
// inside a host console's handler, under the host's own prefix, and nowhere
// else: anywhere else — a handler Control did not mount, or no console of
// Control's mounted — it is a 404, never a page of the host's.
func ServeShell(w http.ResponseWriter, r *http.Request) {
	if shell, ok := r.Context().Value(shellKey{}).(http.Handler); ok {
		shell.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

// ConsoleInfo is one mounted console pattern, as [Server.Consoles] lists it.
type ConsoleInfo struct {
	// Provider is empty for Control's console.
	Provider string `json:"provider,omitempty"`
	Pattern  string `json:"pattern"`
}

// consolePrefix is where a console of provider is mounted.
func consolePrefix(provider string) string {
	if provider == "" {
		return ConsolePrefix
	}
	return HostConsoleRoot(provider)
}

// CheckConsoles refuses consoles that [Options.Consoles] would refuse,
// mounting them on a router nothing serves: so that a host's console that can
// never be mounted is refused before any file is read, any database is
// opened or any port is bound, by the same checks the mount makes.
func CheckConsoles(host string, consoles []Console) error {
	return NewRouter(func(Route) http.Handler { return http.NotFoundHandler() }).mountConsoles(host, consoles)
}

// mountConsoles mounts every console, Control's first so that a host's
// catalogue is judged against it, refusing one that is not inside its own
// prefix. host is the server's host provider: a host's screens are its.
func (r *Router) mountConsoles(host string, consoles []Console) error {
	ordered := slices.Clone(consoles)
	slices.SortStableFunc(ordered, func(a, b Console) int {
		return strings.Compare(a.Provider, b.Provider)
	})
	var control []string
	var shell http.Handler
	for _, c := range ordered {
		if err := r.mountConsole(host, c, control, shell); err != nil {
			return err
		}
		if c.Provider == "" {
			control, shell = c.Catalogue, c.Shell
		}
	}
	if !slices.ContainsFunc(ordered, func(c Console) bool { return c.Provider == "" }) {
		return nil
	}
	return r.handle("/{$}", http.RedirectHandler(ConsolePrefix, http.StatusFound))
}

// mountConsole mounts one console. A host's handler is given Control's shell,
// for [ServeShell].
func (r *Router) mountConsole(host string, c Console, control []string, shell http.Handler) error {
	prefix := consolePrefix(c.Provider)
	name := "Control's console"
	if c.Provider != "" {
		name = c.Provider + "'s console"
	}
	switch {
	case c.Provider != "" && c.Provider != host:
		return fmt.Errorf("httpapi/north: %s is not this server's host, %q", name, host)
	case c.Provider != "":
		if err := checkProvider(c.Provider); err != nil {
			return err
		}
	case slices.ContainsFunc(r.consoles, func(i ConsoleInfo) bool { return i.Provider == "" }):
		return fmt.Errorf("httpapi/north: Control's console is mounted twice")
	}
	switch {
	case c.Handler == nil:
		return fmt.Errorf("httpapi/north: %s has no handler", name)
	case len(c.Patterns) == 0:
		return fmt.Errorf("httpapi/north: %s mounts nothing", name)
	case c.Provider == "" && c.Screens:
		return fmt.Errorf("httpapi/north: %s lists its screens in its own registry, not a manifest", name)
	case c.Provider != "" && c.Shell != nil:
		return fmt.Errorf("httpapi/north: %s cannot bring a shell; Control's shell is the one page", name)
	}
	handler := c.Handler
	if c.Provider != "" && shell != nil {
		handler = withShell(c.Handler, shell)
	}
	if err := checkCatalogue(c.Provider, c.Catalogue, control); err != nil {
		return fmt.Errorf("httpapi/north: %s: %w", name, err)
	}
	own := http.NewServeMux()
	for _, pattern := range c.Patterns {
		switch {
		case strings.ContainsAny(pattern, " \t"):
			return fmt.Errorf("httpapi/north: %s pattern %q carries a method or a space", name, pattern)
		case unclean(pattern) != "":
			return fmt.Errorf("httpapi/north: %s pattern %q has %s", name, pattern, unclean(pattern))
		case !inside(pattern, prefix):
			return fmt.Errorf("httpapi/north: %s pattern %q is outside %s", name, pattern, prefix)
		}
		if err := r.handle(pattern, handler); err != nil {
			return fmt.Errorf("httpapi/north: %s pattern %q: %w", name, pattern, err)
		}
		own.Handle(pattern, c.Handler)
		r.consoles = append(r.consoles, ConsoleInfo{Provider: c.Provider, Pattern: pattern})
	}
	if c.Provider == "" {
		return nil
	}
	// Control's shell requests the host's catalogue whenever the host's
	// console is mounted. A console whose patterns do not serve it would
	// leave every name the host registered a gap for good, and say so to
	// nobody but the operator who opens a screen.
	want := HostCatalogueDefault(c.Provider)
	if !serves(own, want) {
		return fmt.Errorf("httpapi/north: %s does not serve its catalogue at %s, which Control's shell requests", name, want)
	}
	// A console that says it offers screens is asked for its manifest by
	// every page of Control's shell; one none of whose patterns serves it
	// would list nothing, for good.
	if manifest := HostScreensManifest(c.Provider); c.Screens && !serves(own, manifest) {
		return fmt.Errorf("httpapi/north: %s offers screens but does not serve their manifest at %s, which Control's shell requests", name, manifest)
	}
	return nil
}

// serves reports whether one of a console's own patterns routes a GET of p.
func serves(own *http.ServeMux, p string) bool {
	_, matched := own.Handler(&http.Request{Method: http.MethodGet, Host: "console", URL: &url.URL{Path: p}})
	return matched != ""
}

// withShell hands Control's shell to a host's handler, for [ServeShell].
func withShell(h, shell http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), shellKey{}, shell)))
	})
}
