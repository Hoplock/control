# 0075 — a host's screen declares its API version through the kit — Learnings

## Summary
- **Shipped (`v0.62.0`, MINOR; no migration; `ext`/`server`/contract untouched; north-bound version NOT moved — still `9`, min `1`):** `Call.apiVersion?: number` on the console's API client; a host's screen declares, per call, the version it reads, and every `kit.api` path sends it — `call`, `tenant`, `crossTenant` and `client.download` — as `Hoplock-Api-Version`. A call that declares nothing sends none.
- **Key files:** `ui/src/api/client.ts` (`callHeaders`, the one place `send` and `download` build their headers), `ui/src/host/kit.ts` (comment only), `ui/e2e/fixture/host/screens/reviews.js` (declares `1`).
- **Validation:** not an integer ≥ 1 (`0`, negative, fraction, `NaN`, `Infinity`) throws before any fetch (an async method, so a rejected promise). The range is the server's: `400 api_version_unsupported` is a `refused` answer like any other and never signs the operator out.
- **A host's routes negotiate the header exactly as Control's** — `withAPIVersion` wraps the router they are registered in, so an out-of-range version is refused before authentication and before the host's handler, and the host's body is never projected. Held now by `TestAHostRouteNegotiatesADeclaredAPIVersionAsControlsRoutesDo`; no server code changed.
- **Control's own console declares none**, held by a source check in `ui/test/consistency.test.ts` over `src/screens/` and `src/shell/`.
- **Kit:** no member added or changed; `KIT_VERSION` still `1`.
- **Decisions:** none added or amended; register unchanged. PLAN §3 (`ui`) and §10 (0075 row) revised in place; `docs/API-VERSIONING.md` "Negotiation" now says a host's screens declare.
- **Deviation:** one comment in `internal/httpapi/north/apiversion.go` changed (it named "a host's own" among the clients that may rely on undeclared). No behaviour change.
- **NEXT:** nothing queued here. Enterprise's sync wires its 0016 seam to `apiVersion` (queued in `prompts/downstream/queued/`).

## Details

### Why per call, and why no new kit member

The prompt settled this; the build confirmed it. `HostApi.call` takes `Call`,
`tenant` `Omit<Call, "params">`, `crossTenant` `Omit<Call, "params" | "body">`,
and `HostScreen.tsx` passes each through unchanged, so `apiVersion` reached
every path the moment `Call` had it. `HostScreen.tsx` was not touched. A unit
test asserts `Object.keys(kit.api)` is still exactly `call`, `client`,
`crossTenant`, `tenant`, so a later phase that adds a member there trips a
test as well as the promise.

### The header builder

`callHeaders(call)` (private) returns the declared version and `Content-Type`
when there is a body; `send` spreads it after `Accept`, `download` uses it
alone (it sent no `Accept` before and still does not). The two used to build
headers separately — one inline object each — which is the drift the prompt
named. `API_VERSION_HEADER` is a module constant, not exported: the tests
assert the wire name literally, which is the stronger check.

### What the version means on a host's route

The number is Control's. On `/api/v1/hosts/<host>/…` it versions what Control
writes there — the envelope, the middleware's refusals — and the host's own
answer body is written as the handler wrote it. The Go test's handler writes
`{"since":"10",…}` with no trailing newline, and asserts the bytes come back
exactly, for every version from `MinAPIVersion` to `APIVersion`, in both route
classes (M24). Refusals (`APIVersion+1`, `MinAPIVersion-1`, `one`, `1.5`) are
`400` with `declared`, `min`, `max` and a correlation id, and the handler's
call count does not move.

Noticed, not changed: the version middleware runs before authentication, so a
request with an out-of-range version and no credential is `400`, not `401`.
That is true of Control's routes too and was so before this phase; nothing
here depends on it.

### The browser check

`e2e/host-screens.spec.ts` opens `host-reviews`, records every request under
`/api/v1/`, reads the version the module declares from the module's own
source (`const REPORTS_API_VERSION = N;`), and asserts exactly one reports
listing read, carrying that version and answered in it (the response's
`Hoplock-Api-Version`), and that every other `/api/v1/` request — the shell's
session, instance, health and supervisors reads — carries none. Request
headers are read with `allHeaders()`, since `headers()` may omit some.

No baseline image moves: the fixture's screen renders the same answer (the
reports listing has no `since` member, so version `1` is served exactly as `9`
would be).

### Why the fixture declares `1`

The reports listing and every member `reviews.js` reads (`providers[].provider`,
`.reports[].report`, `.formats`, `.error`) predate version `1` (0044 served the
listing, before 0046 froze the surface as `1`), and none carries a `since` tag
(`grep 'since:"' internal/httpapi/north/*.go` names only `group_map` and
`contract_version_unsupported`). So `1` is the version it was written against.

### Did any version move?

No. Checked against "What additive means": the server is unchanged, no
member, route, code or closed-set value is added, and `Hoplock-Api-Version`
has been a request header since `1`. `versions.north_api` stays `9`,
`north_api_min` `1` (`TestTheAPIVersionIsNegotiated` still asserts both).

### Tests

- UI unit: `test/client.test.ts` +12 (four ways × sends/omits, rejects bad
  values before fetch, version refusal is `refused` without sign-out),
  `test/hostScreens.test.tsx` +6 (four kit paths, the kit's shape, the refusal
  rendered through `ScreenFrame` as `data-kind="refused"` with the code's
  sentence, never `host` or `outage`), `test/consistency.test.ts` +1 per file
  under `screens/` and `shell/` (and one asserting it found both).
- Mutations seen failing: `download` building its own headers (two client
  tests fail); a file under `src/shell/` setting `apiVersion` (the source
  check fails).
- Go: `internal/httpapi/north/host_test.go`, one test, two subtests.
- Browser: one test in `e2e/host-screens.spec.ts`.

### Cross-repo

This phase answers `Hoplock/enterprise#97`'s upstream request (item 1), so it
owes Enterprise a sync (`docs/CROSS-REPO-PROTOCOL.md` §5): queued in
`prompts/downstream/queued/` and named in the PR's `## Cross-repo impact`.
Proxy: none.
