# 0075 — A host's screen declares its `Hoplock-Api-Version` through the kit

## Read first
- `docs/PROTOCOL.md` — session workflow; §3 on `ext/` and `server/` as a
  compatibility promise (this phase changes neither) and on a phase that
  answers an upstream request owing a sync to the repository that asked;
  §8's "A console phase shows what it built" (this phase changes no screen's
  look, and says so rather than shooting images).
- `docs/PLAN.md` — §2: **M19** (the north-bound API is a compatibility
  promise with a version of its own, negotiated on `policy_version`'s
  principle: the client names what it reads, the server never answers
  outside it — read its "The north-bound version" bullet in full), **M2**
  (the console calls as the operator, with the session cookie and nothing
  else), **M11** (a refusal and an outage are kept apart; `400
  api_version_unsupported` is a refusal, `500 api_version_unexpressible` an
  outage), **M15** (Enterprise extends Control and builds against a pinned
  release), **M20** (a host's screens build from Control's set, handed to
  them in the kit), **M21** (a code's sentence is the console's), **M23**
  (every phase is a release) and **M27** (a host's API is its own namespace,
  `/api/v1/hosts/<host>/`, on the same listener); §3 at the `ui` bullet (the
  shell renders a host's screen with a kit; `kit.ts` is a promise to a host's
  screens as `server` is to its Go) and at `internal/httpapi/north` (one
  middleware chain, `withAPIVersion` in it, wraps every route, a host's
  included); §10's 0073 row.
- `docs/API-VERSIONING.md` — "Negotiation" and "What additive means", in
  full. This phase revises one sentence of "Negotiation".
- `ui/src/host/kit.ts` and `ui/src/api/client.ts` — whole; both are short.
  `ui/src/host/HostScreen.tsx` — where the kit's `api` is built (it passes
  each `Call` through to `ApiClient` unchanged).
- `internal/httpapi/north/apiversion.go` — `withAPIVersion` and its comment;
  `internal/httpapi/north/host_test.go` — how a test registers a host route.
- `docs/learnings/` — read summaries; open **in full** `0073-host-screens-in-the-shell`
  (the kit is a compatibility promise, `KIT_VERSION` 1; a kit member changed
  or removed is a break the changelog names) and, in
  `0049-console-shell`, the bullet on `ApiClient.call` ("It sends no
  `Hoplock-Api-Version` header … A host's screens are not in lockstep and
  should declare theirs") — the finding this phase makes true. Read the
  summaries of `0046` (the version and its negotiation) and `0069` (a host's
  console handed to the shell).
- In **`hoplock/enterprise`**: https://github.com/Hoplock/enterprise/pull/97,
  `## Upstream request`, item 1 — the need this phase answers. Read only that
  section. Its requester's decisions are cited by id, never restated: **E2**
  (Control's public surfaces are the only way a host extends it, so its
  screens call through the kit and not around it) and **E3** (Enterprise
  builds against a pinned release, so what this phase adds reaches it only
  with the release this phase cuts).

## Why this phase exists
`hoplock/enterprise` asked for it (enterprise#97, queued as its
`prompts/upstream/queued/enterprise-PR#97-host-screen-api-version.md`).

From `v0.60.0` (0073) a host's screen calls the north-bound API through the
kit the shell hands it: `kit.api.call` for Control's routes by name,
`kit.api.tenant` and `kit.api.crossTenant` for the host's own routes under
`/api/v1/hosts/<host>/` (M27), and `kit.api.client` — the `ApiClient`
itself — for a file the API streams (`download`). **None of them can send
`Hoplock-Api-Version`.** Their `Call` is `{params, query, body, signal}`,
and `ApiClient.send` and `ApiClient.download` set `Accept` and
`Content-Type` and nothing else.

Control's own console is right to declare nothing: it ships in the same
binary as the API it calls, so "undeclared is current" is always what it
read (0049). A host's screens are not in that position. They are written
against one release of Control and served by whichever release their host
pins (E3), so a pin bump that moves the north-bound version changes the
answers under every one of them at once — with no `400
api_version_unsupported`, no test failure, nothing that says so. That is
exactly the skew M19's negotiation exists to make visible, and the 0049
learnings already say a host's screens should declare. They cannot, so
Enterprise's console (its 0016) has to choose between calling undeclared
and routing around the kit's client with a `fetch` of its own — which would
lose what the client keeps (an answer on its side of M11, the sign-out on
`401`) for a header, and which E2 rules out.

**What downstream cannot do until this lands.** Enterprise's 0016 routes
every call its screens make through one function of its own that names the
version the call reads — the seam — and that function can pass the version
nowhere. Every call is served the pin's current version (`9` at
`v0.60.0`), 0016's criterion that each call declares its version can be
checked only as what each call *names*, never as what is *sent*, and its PR
and learnings must say the seam is unwired.

## Objective
**A host's screen can declare, per call, the north-bound version it reads,
through the kit, and every call made through `kit.api` sends it.** Control's
own console keeps declaring nothing.

The shape, in this repository's vocabulary — **met as asked**:

```ts
// ui/src/api/client.ts
export interface Call {
  /** The route's wildcards. */
  params?: Record<string, string>;
  /** A query string, such as a tenant selector or a callback's parameters. */
  query?: URLSearchParams | Record<string, string>;
  /** A JSON body. */
  body?: unknown;
  signal?: AbortSignal;
  /**
   * The north-bound version this call reads (M19), sent as
   * Hoplock-Api-Version. Absent: none is sent, and the server answers in its
   * current version — right for Control's own console, which ships with the
   * API it calls, and for no screen shipped apart from it. A host's screen
   * declares (docs/API-VERSIONING.md). Honoured from the release 0075 cuts.
   */
  apiVersion?: number;
}
```

- `ApiClient.send` — and so `call` and `hostCall` — and `ApiClient.download`
  set `Hoplock-Api-Version: <apiVersion>` when `apiVersion` is present, and
  send no such header when it is absent. `download` is not optional here:
  it is reached through `kit.api.client`, and without it the one call a
  screen makes for a file would be the one it cannot declare.
- `apiVersion` must be an integer of at least `1`. Anything else —
  `0`, a negative, a fraction, `NaN` — is a programming error in the module,
  and the client **throws** before any request, as `ApiClient.hostURL`
  throws for a path outside the host's routes. Whether an integer is in the
  server's range is the server's to say, and it says it: `400
  api_version_unsupported` with `min` and `max`, which the client returns as
  `refused` like any other refusal (M11). The client never checks a range
  it does not know.
- **The kit gains it with no new member.** `HostApi.call` takes `Call`,
  `HostApi.tenant` `Omit<Call, "params">` and `HostApi.crossTenant`
  `Omit<Call, "params" | "body">`, so each carries `apiVersion` as soon as
  `Call` does, and `HostScreen.tsx` already passes each `Call` through
  unchanged. `KIT_VERSION` stays `1`: the kit's comment promises that a
  member is never removed or changed in passing, and an optional member
  added deliberately is neither. `kit.ts`'s header comment gains one line
  saying a screen declares its version per call through `Call.apiVersion`,
  from this phase's release.

### What placing it settled, that the request could not see

1. **The header already works on a host's own routes; only the kit could not
   send it.** `withAPIVersion` wraps the router, and a host's routes are
   registered in that router (`registerTable`), so a declared version on
   `/api/v1/hosts/<host>/…` is negotiated exactly as on Control's routes: an
   out-of-range one is `400 api_version_unsupported` in Control's envelope
   before the host's handler runs, and an in-range one is answered and named
   in the answer's `Hoplock-Api-Version`. The number is Control's — it
   versions what Control writes on that route (its envelope, its refusals) —
   and a host's own answer bodies are the host's, never projected. **No Go
   code changes**; this phase holds that with a test, because nothing did.
2. **The alternatives the requester named are not taken.** A version per
   module (an export the shell reads) or per manifest entry (a member of
   `screens.json`) would each add a member to a documented shape — the
   module's, or `server.Console`'s manifest and the shell's parser — and
   force one version on every call a screen makes, when one screen reads
   several routes added at several versions (Enterprise's 0016 already names
   `4`, `5`, `8` and `9` for different calls). Per call is the smallest shape
   and the one the requester's seam is already built to fill.
3. **No north-bound version moves.** The server is unchanged, and
   `Hoplock-Api-Version` has been a request header since version `1`. This
   phase's expectation is that `versions.north_api` stays `9` and
   `north_api_min` `1`; confirm it against "What additive means" and record
   the answer in the learnings.

## In scope
- `ui/src/api/client.ts` — `Call.apiVersion` as above; one private helper
  that builds a request's headers from a `Call` (the declared version, and
  `Content-Type` when there is a body), used by `send` and `download` alike,
  so the two cannot drift; the throw for a value that is not an integer of at
  least `1`. The file's head comment says what a call sends, and that only
  a caller that declares sends the version.
- `ui/src/host/kit.ts` — the header comment's line on declaring (above).
  No member, type or `KIT_VERSION` change.
- `ui/e2e/fixture/host/screens/reviews.js` — its one call,
  `kit.api.call("reports", …)`, declares the version the reports listing
  was written against, as a host's screen should. Take it from
  `docs/API-VERSIONING.md`'s history (`1` unless a member of that answer is
  tagged later) and say in the module's head comment that it declares, and
  why. Nothing the screen renders changes.
- `docs/API-VERSIONING.md`, "Negotiation" — the bullet on clients that
  declare nothing names Control's own console and `policyctl`, and says that
  a host's screens are written against one release and served by the one
  their host pins, so they **declare**, per call, through the kit's
  `Call.apiVersion`. Today the bullet lists "a host's own" among the clients
  that may rely on "undeclared", which is the opposite of the 0049 finding.
- `docs/PLAN.md`, revised in place (`docs/PROTOCOL.md` §3): §3's `ui` bullet
  (the kit's API client sends the version a host's screen declares, per call;
  Control's own console declares none) and 0075's §10 row. M19's
  "north-bound version" bullet only if it says who declares; no decision is
  added, amended or withdrawn, and the register is unchanged.
- `CHANGELOG.md` — the release's entry (below).

## Out of scope
- **Any Go change.** `server/`, `ext/`, `internal/httpapi/north` and the
  vendored contract are untouched; the server test below holds behaviour that
  already exists. If it finds that a host's route does *not* negotiate the
  header, stop and say so in the PR: that is a server change this prompt did
  not plan.
- **Control's own console declaring a version.** It ships with the API it
  calls (0049); no file under `ui/src/screens/` or `ui/src/shell/` sets
  `apiVersion`.
- A version per module or per manifest entry (above), a kit-wide default
  version, and any change to `screens.json` or `server.Console`.
- Exposing the version an answer was served in on `Answer` or `Download`.
  Nothing asked for it; a later phase that needs it owns that shape.
- A host's handler reading the version its caller declared, or a host
  versioning its own routes' answers by Control's number.
- A sentence for `api_version_unexpressible` in `ERROR_MESSAGES`. It is a
  `500`, so a screen shows it as an outage with the fallback sentence and the
  correlation id, as today; `api_version_unsupported` already has its
  sentence (`error.api_version_unsupported`), and its words do not change.

## Acceptance criteria

**The client** (`ui/test/client.test.ts`)
- `call`, `hostCall` for a tenant route, `hostCall` for a cross-tenant read,
  and `download` each send `Hoplock-Api-Version: <n>` when the call carries
  `apiVersion: n`, beside whatever else they sent before, and each sends no
  `Hoplock-Api-Version` when it carries none. The existing assertions — the
  method, `credentials: "same-origin"`, no `Authorization` — still pass, so
  the header is the only difference.
- A call with `apiVersion` `0`, `-1`, `1.5` or `NaN` throws before the fetch
  is called, from each of the four.
- A `400 {"code": "api_version_unsupported", "parameters": {…}}` answer is
  `refused` with that code from `call` and `hostCall`, and `refused` from
  `download`; it does not sign the shell out.

**The kit** (`ui/test/hostScreens.test.tsx`)
- A module rendered with the kit and a fake fetch: `kit.api.call`,
  `kit.api.tenant`, `kit.api.crossTenant` and `kit.api.client.download`,
  each given `apiVersion`, reach the fetch with the header; given none,
  without it. A refusal of the version is what the screen's own read returns:
  `fromAnswer` makes it a `refused` load carrying `api_version_unsupported`,
  and the kit's `ErrorState` shows it as a refusal with that code's sentence
  — never the host's module error state, and never Control's outage.

**The server** (`internal/httpapi/north/host_test.go`)
- A request to a registered host route declaring an in-range version is
  answered by the host's handler, and the answer's `Hoplock-Api-Version`
  names the declared version; its body is exactly what the handler wrote.
- One declaring a version above `APIVersion`, below `MinAPIVersion`, or not
  a number is `400 api_version_unsupported` with `declared`, `min` and `max`,
  and the host's handler is not called.
- Both for a tenant route and a cross-tenant read (M24).

**In a browser** (`ui/e2e/host-screens.spec.ts`)
- Opening the fixture's Access reviews screen, the request for the reports
  listing carries the `Hoplock-Api-Version` the module declares, and its
  answer names the same version. Every other request the page makes to
  `/api/v1/` — Control's own console's — carries none.
- The screen's registry entries (`host-reviews`, `host-reviews-refused`)
  pass unchanged, and no baseline image moves.

**Everything else**
- No file under `ui/src/screens/` or `ui/src/shell/` sets `apiVersion`, and a
  test says so (beside the other source checks in
  `ui/test/consistency.test.ts`).
- `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run`, the
  console's unit tests, lint and browser checks, and `make release-check`
  pass.

## Definition of Done & hand-off
Per `docs/PROTOCOL.md`. Move this prompt to `implemented/`; add
`docs/learnings/0075-host-screen-api-version-learnings.md`. Its summary says
that a host's screen declares its version per call through `Call.apiVersion`,
that every `kit.api` path (and `download`) sends it, that a host's own routes
negotiate it exactly as Control's, that Control's own console still declares
none, and whether any version moved (expected: none).

The PR shows no screenshots: no screen's look or states change, and the PR
says so in one line (§8 asks for images of what a phase builds or changes).

**Release.** Every phase is a release (M23): the next MINOR after the latest
tag, which `make release-check` names. `ext/` and `server/` are unchanged, so
`apidiff` sees nothing and there is no `### Breaking`; the kit is TypeScript,
which no check diffs, so the entry names the change itself. It says what a
host's screen can now do: declare `Hoplock-Api-Version` per call through
`Call.apiVersion` — on `kit.api.call`, `tenant`, `crossTenant` and
`client.download` — and be answered in that version, or refused `400
api_version_unsupported` outside the range; that the kit's `KIT_VERSION` is
still `1`; and that the north-bound version is unchanged.

**Cross-repo.** This phase answers an upstream request, so it is itself a
change a consumer must catch up with, and it **owes a downstream sync to
every consuming repository once merged — including `hoplock/enterprise`, the
one that raised the request**, which is the easiest to forget because it is
already waiting (`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5, "The PR that answers
an upstream request is not a sync"). Under `## Cross-repo impact` the PR
states, and its queued `prompts/downstream/queued/control-PR#<n>-….md`
carries, for `hoplock/enterprise`, from the release this phase cuts and never
from `main`:

1. the pin, and what the kit now does: `Call.apiVersion` on every `kit.api`
   path and on `client.download`, sent as `Hoplock-Api-Version`; a version
   outside the range is the screen's own refusal, `400
   api_version_unsupported`; a host's routes negotiate it as Control's do;
   `KIT_VERSION` is still `1`;
2. its PLAN §3 (the version bullet, which says the kit cannot declare) and its
   0016 ("Every call declares `Hoplock-Api-Version`", the acceptance
   criterion on what each call names, and the DoD's "whether the kit at the
   pin sends it") rewritten to say that from this release the seam is wired:
   it passes the version as `apiVersion`, the test asserts the header each
   call **sends**, and the "unwired" wording and the instruction to report
   the header unsent go — while the rule against a `fetch` of its own stands,
   now because the kit sends what it needed;
3. where they point at `prompts/upstream/queued/enterprise-PR#97-host-screen-api-version.md`,
   point at `prompts/upstream/implemented/`, where it is by then.

`hoplock/proxy`: none — no contract change, and the proxy cites none of
Control's queued phases.
