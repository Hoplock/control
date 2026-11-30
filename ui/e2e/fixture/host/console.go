// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package main

// The fixture's console (0069, 0073): what a host hands Control through
// server.Options.Console — here daemon.Host.Console, which it forwards to —
// so that the Reports screen's names and a host's screen in Control's shell
// are proven through the real mount. It serves, under the host's own
// /host-console/<provider>/ (M27):
//
//   - locales/en.json, the host's catalogue for the deployment default
//     locale, whose keys name a report pack's reports the way 0056 reads
//     them and the words of the host's screen;
//   - screens.json, the manifest of the screens it offers in Control's shell:
//     one, Access reviews, offered to a holder of grant:approve;
//   - screens/, each screen's module (screens/reviews.js), as JavaScript;
//   - a history fallback that answers a deep link to one of its screens with
//     Control's shell (north.ServeShell, which server.ServeShell forwards
//     to), and anything else with its own 404.
//
// The catalogue names access-review and its scope parameter, and leaves
// privileged-sessions and the owner parameter unnamed, so Reports and the
// host's screen each show a name in the host's words and a code where the
// host gave none.

import (
	"embed"
	"encoding/json"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/hoplock/control/internal/daemon"
	"github.com/hoplock/control/internal/httpapi/north"
)

// hostCatalogue is the fixture host's English catalogue: every key it
// declares, and what it serves.
var hostCatalogue = map[string]string{
	reportKey(reportAccessReview):                       "Quarterly access review",
	reportKey(reportAccessReview) + ".parameters.scope": "Who the review covers",

	hostKey("nav.reviews"):            "Access reviews",
	hostKey("reviews.title"):          "Access reviews",
	hostKey("reviews.lede"):           "Every review this deployment's report packs can generate, each opened in Reports.",
	hostKey("reviews.caption"):        "Reviews the report packs can generate",
	hostKey("reviews.column.review"):  "Review",
	hostKey("reviews.column.pack"):    "Pack",
	hostKey("reviews.column.formats"): "Formats",
	hostKey("reviews.column.open"):    "Generate",
	hostKey("reviews.open"):           "Open in Reports",
	hostKey("reviews.empty.title"):    "No reviews to generate",
	hostKey("reviews.empty.body"):     "No report pack registered in this deployment lists a review.",
	hostKey("reviews.gap.pack"):       "The pack {pack} could not list its reviews.",
}

func reportKey(report string) string {
	return hostKey("reports." + compliancePack + "." + report)
}

func hostKey(k string) string { return hostProvider + ":" + k }

// screen is one entry of the manifest, as server.Console documents it.
type screen struct {
	Path       string `json:"path"`
	Nav        string `json:"nav,omitempty"`
	Permission string `json:"permission"`
	Module     string `json:"module"`
	Density    string `json:"density,omitempty"`
}

// hostScreens are the screens the fixture offers in Control's shell.
func hostScreens() []screen {
	root := north.HostConsoleRoot(hostProvider)
	return []screen{{
		Path:       root + "reviews",
		Nav:        hostKey("nav.reviews"),
		Permission: "grant:approve",
		Module:     root + "screens/reviews.js",
	}}
}

// modules are the screens' modules, served as written: a host's module needs
// no build of its own, because everything it renders is the kit's.
//
//go:embed screens/*.js
var modules embed.FS

// hostConsole is the fixture's console.
func hostConsole() (*daemon.HostConsole, error) {
	catalogueBody, err := json.Marshal(hostCatalogue)
	if err != nil {
		return nil, err
	}
	manifestBody, err := json.Marshal(map[string][]screen{"screens": hostScreens()})
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(hostCatalogue))
	for k := range hostCatalogue {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	root := north.HostConsoleRoot(hostProvider)
	catalogue := north.HostCatalogueDefault(hostProvider)
	manifest := north.HostScreensManifest(hostProvider)
	screens := hostScreens()
	return &daemon.HostConsole{
		Patterns:  []string{catalogue, manifest, root + "screens/", root + "{path...}"},
		Catalogue: keys,
		Screens:   true,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			switch p := r.URL.Path; {
			case p == catalogue:
				serve(w, "application/json", catalogueBody)
			case p == manifest:
				serve(w, "application/json", manifestBody)
			case strings.HasPrefix(p, root+"screens/"):
				body, err := modules.ReadFile(path.Join("screens", strings.TrimPrefix(p, root+"screens/")))
				if err != nil {
					http.NotFound(w, r)
					return
				}
				serve(w, "text/javascript; charset=utf-8", body)
			case slices.ContainsFunc(screens, func(s screen) bool { return s.Path == p }):
				// A deep link to one of its screens: Control's page, on which
				// the shell opens it (0073).
				north.ServeShell(w, r)
			default:
				http.NotFound(w, r)
			}
		}),
	}, nil
}

func serve(w http.ResponseWriter, ctype string, body []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}
