# 0073 — a host's screens in Control's shell — Learnings

## Summary
- **Shipped (`v0.60.0`, MINOR; no migration; north-bound API unchanged; `ext`/contract untouched; `server` additive):** `server.Console.Screens bool` (a manifest at `/host-console/<p>/screens.json`) and `server.ServeShell(w, r)` (a host's fallback answers a deep link to one of its screens with Control's page). The shell lists, gates and renders a host's screens.
- **Server:** `north.Console` gains `Screens` and `Shell`; the mount hands a host's handler Control's shell in its request context (`north.ServeShell` reads it; anywhere else 404). Start-up refuses `Screens` with no pattern serving `screens.json`. `console.Host.Screens` → `data-host-screens` on `<html>`, only when offered.
- **Decision recorded:** start-up checks the manifest is *served*, never its *entries* — the shell judges each entry and drops one alone (Details).
- **Shell (`ui/src/host/`):** `screens.ts` (declare, parse, load, resolve), `HostScreensProvider`, `HostScreen.tsx` (permission → refusal without the module; catalogue + module → loading; failure → the host's error state with retry; an error boundary), `kit.ts` (**a compatibility promise**, `KIT_VERSION` 1), `components.ts`, `links.tsx`. Router: `Location.host`, `ShellLink`, `go()`/`safeReturn` accept a host's prefix. `api/permissions.ts` is Control's permission list, held to the server's.
- **Nav:** a host's entries after Control's, behind a rule, only for a holder of the entry's permission; waits for manifest *and* catalogue (`nav[data-host-screens]`); a failed manifest or refused entries is a gap note in the nav.
- **Fixture:** `ui/e2e/fixture/host/console.go` offers Access reviews (`grant:approve`), module `screens/reviews.js` (plain JS, no build, embedded). Registry: `host-reviews`, `host-reviews-refused`; spec `e2e/host-screens.spec.ts` (new CI job "host screens").
- **Decisions:** none added or amended; register unchanged. PLAN M15's text, §3 (console mount, `server`, `ui`) and §10 (0073 row) revised in place; DESIGN.md §4, §7, §9, §10 revised.
- **Gotchas:** every console baseline image changed by under 1% (the nav entry), so `--update-snapshots` kept them — they were deleted and retaken. `open.ts` waits for the nav *attached* (below 1024px it is a closed drawer). `v0.59.0` is untagged on `main` (its e2e job fails); `release-check` here used a local-only tag.
- **NEXT:** Enterprise builds its screens against `kit.ts` at its pinned version (downstream sync queued). A kit member changed or removed is a break to name in the changelog, as `server`'s are — nothing checks it mechanically yet (Details).

## Details

### The shape a host hands over, and why

**`Screens bool` + a fixed location, not a URL and not a Go list.** The
acceptance criterion "a host console that declares no screens makes nothing
beyond the catalogue request" means the page must know, before any request,
whether a manifest exists — so the server must, so a field is needed. A probe
of the host's patterns cannot answer it: a host's history fallback
(`{path...}`) matches `screens.json` whatever it serves. A fixed location
mirrors the catalogue's (`locales/en.json`) and leaves nothing to validate but
one boolean. A `[]ConsoleScreen` in Go would have let Control judge every entry
at start-up, but a host's manifest is its UI build's output (hashed module
names), so it would be declared twice and drift — and a newer Control refusing
one entry (a permission renamed) would refuse the whole binary at start-up
where the shell drops one entry and names it. So: start-up checks the manifest
is served (`north.HostScreensManifest`, `serves()`), the shell judges entries.

**`ServeShell` through the request context, not a handler handed over.** A
host builds `server.Console` before `Main` is called, and Control's page (its
stripe, the `data-host*` attributes) exists only once the daemon has read its
configuration. So the mount wraps the host's handler (`withShell`) and puts
Control's `console.Console.Shell()` in each request's context;
`server.ServeShell` forwards to `north.ServeShell`, which serves it or 404s.
The host keeps its own fallback and decides which paths are its screens' deep
links; Control's page is never served outside `/console/` or the host's own
prefix, and `north.Console.Shell` set on a host's console is refused. The
fixture serves `ServeShell` for exactly its manifest's paths and 404 for the
rest; a host could serve it for its whole subtree and let the shell's
not-found page answer.

### The manifest's entries (`ui/src/host/screens.ts`)

`{"screens":[{path, nav?, permission, module, density?}]}`. Refused, each for
a named reason (`RefusalReason`): not an object (`shape`), a path not a clean
literal-or-`:param` path strictly under the host's root (`path`), a second
entry for a path (`duplicate`), a `nav` not `<host>:<key>` (`nav`), a `nav` on
a path with a `:param` (`navWithParams` — an entry nobody could follow), a
permission not in `PERMISSIONS` (`permission`), a module not a clean `.js`/
`.mjs` under the host's root (`module`), a density neither value (`density`).
Unknown fields are ignored (forward compatible). A body that is not
`{screens: [...]}` is the manifest failing. The reasons are `console.warn`ed
for the host's developer; the operator sees the count in the nav.

`PERMISSIONS` (`ui/src/api/permissions.ts`) is new: the console had no list of
Control's permissions, only routes'. `test/permissions.test.ts` holds it equal
to the administrator's set in `test/north-routes.json`, which the Go side
regenerates — so a permission added in `identity.AllPermissions` fails the UI
test until the list follows.

### Rendering (`ui/src/host/HostScreen.tsx`)

- The module is `import()`ed with `/* @vite-ignore */`; the built bundle keeps
  a native `import(e)`. Each URL is imported once per page (`modules`), and a
  loaded one is kept (`loaded`) so going back renders it with no loading
  state. A failed import is forgotten, and a retry asks for
  `<module>?attempt=<n>` — the browser remembers a module that failed and
  would not fetch the same URL again.
- The refusal is decided before the import: an operator without the entry's
  permission in the tenant in scope is shown `ErrorState` `forbidden` and the
  module is never requested (asserted in the browser). RBAC is still the
  API's; this is the same courtesy `permit.ts` is.
- The screen waits for the host's catalogue as for its module, so nothing is
  named by its key and then renamed. A catalogue that failed is a
  `PartialNotice` above the screen; `kit.text` then returns each key.
- Failures: `import` (no load, wrong MIME, 5xx), `export` (no function
  default), `render` (an error boundary). Each is `data-state=error
  data-kind=host`, `STATUS.unavailable` (as a report pack that cannot list is,
  0056), a sentence naming the host and a Retry — never `ErrorState`'s outage
  heading, which says the *server* is unavailable (M11).
- The shell wraps the module's output in `Screen.module.css`'s `.screen`, so a
  host's screen has Control's column, gap and max width without importing CSS.

### The kit (`ui/src/host/kit.ts`) — a promise

Props `{kit, params}`. Members: `version`, `host`, `React`, `jsx`
(`jsx`/`jsxs`/`Fragment`), `components` (every export of
`ui/src/components/`, `STATUS` included), `load` (`useLoad`, `fromAnswer`),
`catalogue` (`ok`/`failed`), `text(key, values)` (key where unnamed),
`hostText` (undefined where unnamed), `i18n` (`locale`, `dir`, `t`, `f`),
`api` (`call` by route name, `tenant(method, path)`, `crossTenant(path)`,
`client`), `tenant`, `holds`, `href`/`navigate`/`Link` (host prefix),
`consoleHref`/`ConsoleLink` (Control's). A module carries no React: two Reacts
on one page cannot share hooks or context, and M20 wants one component set.
A host builds against the types at the Control version it pins and gets the
implementations at runtime. **Nothing mechanical holds this promise yet** —
`make release-check` reads Go only. A changed member must be listed under
`### Breaking` by hand; a later phase could snapshot the kit's type surface
the way `release-check` diffs Go.

`ApiClient.hostCall`/`hostURL` build a host route's URL under
`/api/v1/hosts/<host>/tenants/<tenant>/` or `/cross-tenant/` and refuse any
path that leaves it. The fixture registers no host route, so that path is
unit-tested only; the RBAC harness would reject a call to a route not in
Control's table (`north-routes.json` lists Control's routes alone).

`hostText` now formats with values (0069's catalogue had none); Control still
passes none where it names something of the host's.

### Router and sign-in

`Location.host` is the pathname when it is under `/host-console/<o>/<n>/`
(`insideHostConsole`); `path` is then `""` and the Shell's "go home on `""`"
effect skips it. `safeReturn` accepts a host's prefix, so a signed-out deep
link returns there (`App` now uses `here()`, the page's own path + search).
`ShellLink`/`go()` navigate to either prefix without a reload; the palette
lists a host's offered screens too.

### Tests

- Go: `internal/console` (the manifest attribute only when set; six refused
  manifest URLs; `Shell()` at any path with the shell's headers, 405 on
  DELETE), `internal/httpapi/north` (four refusals: no manifest served, under
  another name, Control's console with `Screens`, a host's with `Shell`;
  `TestAHostsFallbackServesControlsShellAndNothingElseDoes`; the walk's stub
  host now `Screens: true`), `internal/daemon` (forwarding, the attribute,
  the refusal), `server` (one more start-up refusal; the real start-up serves
  the manifest and a deep link as Control's shell with its CSP).
- UI unit: `test/hostScreens.test.tsx` (44), `test/permissions.test.ts` (3).
- Browser: `e2e/host-screens.spec.ts` (15), the registry's two entries through
  every check, and 0069's request assertion now expects the manifest beside
  the catalogue.

### The baseline

Every console image changed (the nav entry for an administrator), each by
less than the 1% tolerance, so `--update-snapshots` left them as they were.
They were deleted and retaken (0071's gotcha), so the committed images show
the nav as it is; gallery, sign-in and identity images are unchanged.

### Noticed, not changed

- `main`'s `v0.59.0` is untagged: 0072's merge commit failed CI's end-to-end
  job twice (`TestTopology/stream_unhealthy_no_hint`), so the release job was
  skipped. This PR's `release check` job will refuse two pending versions
  until `v0.59.0` is tagged — re-running the release job on `476b63b` once the
  e2e job passes, or a fix to that scenario.
- `Nav` lists Control's own entries regardless of permission; a host's are
  gated. The prompt asked for the second; whether Control's should follow is
  a console question for a later phase.

### Cross-repo

`server` changed (additively) and what a host's console may serve changed, so
a downstream sync for `hoplock/enterprise` is queued in
`prompts/downstream/queued/` (the PR's `## Cross-repo impact` names it).
Proxy: none.
