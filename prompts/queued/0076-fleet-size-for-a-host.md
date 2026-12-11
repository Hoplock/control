# 0076 — A host reads how many proxies are enrolled

## Read first
- `docs/PROTOCOL.md` — session workflow; §3 on `ext/` and `server/` as a
  compatibility promise (this phase adds to `server`, deliberately) and on a
  phase that answers an upstream request owing a sync to the repository that
  asked.
- `docs/PLAN.md` — §2: **M15** (a host extends Control through `server` and
  `ext` and nothing else; Control never imports it), **M18** (tenancy is
  resolved from the caller, never asserted or widened — read its closing
  paragraph on "a seam that hands another module the job of filtering
  correctly"), **M24** (a cross-tenant read's set is resolved by the
  middleware and handed to the handler, which never chooses it), **M19**
  (the deployment's identity filters `tenants` to what the caller may read,
  and health's fleet summary is the path tenant's — read "The shapes, as
  they stand", Identity and Health), **M5** (nothing a poller does may reach
  a connection the decision path needs), **M14** (no licence check,
  entitlement gate or "upgrade to unlock" path belongs here), **M6** (the
  fleet; enrolment is an operator's act, liveness a separate fact) and
  **M23** (every phase is a release; an addition to a public package is a
  MINOR with no `### Breaking`); §3 at the `server`, `internal/daemon`,
  `internal/instance` and `internal/fleet` bullets; §10's 0015, 0018 and
  0046 rows.
- `server/caller.go` (whole: `CallerFrom` is the model this read follows)
  and `server/server.go` (`Options`, and the package comment's list of what
  a host gets).
- `internal/instance/service.go` — `Health` (computed at most once per
  `MinInterval`, through the pool `internal/daemon/instance.go` opens) and
  `computeFleet`; `internal/fleet/summary.go` — `FleetSummary.Enrolled` and
  `add`, the one definition of "enrolled" this phase reuses;
  `internal/daemon/serve.go` — where the action handler and the identity
  sync are started, after the registry is sealed and before either listener
  opens; `internal/httpapi/north/host.go` — `HostCallerFrom` and how a host
  request's context is built.
- `docs/learnings/` — read summaries; open **in full** `0015-public-server-package-and-host-routes`
  (what `server` promises and how it forwards) and
  `0046-instance-identity-and-supervisory-registration` (the health pool,
  the interval, the per-tenant fleet summary). Read the summaries of `0018`
  (the cross-tenant class), `0040` (a `Start` Control calls on the daemon,
  and its 30-second rule) and `0038` (a host's namespace).
- In **`hoplock/enterprise`**: https://github.com/Hoplock/enterprise/pull/100,
  `## Upstream request` — the need this phase answers. Read only that
  section. Its requester's decisions are cited by id, never restated:
  **E2** (Control's `server` and `ext` are the only way a host extends an
  instance, and calling Control's own north-bound API from inside one is
  the client E14 permits only for the plane above many instances), **E5**
  (a licence warns and reports, and never enforces), **E11** (tenancy's
  mechanism is Control's, its governance Enterprise's) and **E14**.

## Why this phase exists
`hoplock/enterprise` asked for it (enterprise#100, Enterprise's 0002, queued
as its `prompts/upstream/queued/enterprise-PR#100-fleet-count-for-a-host.md`).

Enterprise's licence bounds the number of proxies enrolled with a deployment
(a `proxies` limit, scoped to the deployment). By E5 that limit warns and
reports and never enforces. **Nothing in `server` or `ext` lets a host read
how many proxies are enrolled.** Control counts them already — the
`enrolled` member of each tenant's fleet summary on `GET …/instance/health`
(0046) — but only north-bound. A host calling its own instance's north-bound
API is the client E2 reserves for the plane above many instances (E14), and
a host may not reach into `internal/` (M15, E2).

**What downstream cannot do until this lands.** Enterprise built the seam,
`licence.Counter`, and left it unwired. Its `Gate.Usage` reports every
limit's usage as `"used": null` with the reason, never `0`, on its licence
route (`GET /api/v1/hosts/hoplock/enterprise/tenants/{tenant}/license`,
under `license:read`) and in its daemon's daily `enterprise_licence_reminder`
log line. **A deployment over its `proxies` limit is never warned.** Nothing
is enforced either way, so no user's access changes; what is lost is the
warning.

## Objective
**A host reads how many proxies are enrolled with this deployment, per
tenant and in total: inside its own routes, for the tenants the caller
covers, and on the daemon after start-up, for every tenant. It reads them
in-process, with no outbound call, from the same count the fleet summary
shows.**

The shape, in this repository's vocabulary:

```go
// server/fleet.go

// FleetSize is how many proxies are enrolled with this deployment, for the
// tenants one read covers (see ReadFleetSize).
//
// Enrolled is the enrollment state and nothing else. A proxy pending
// enrollment or revoked is not counted. A proxy that is stale, or has never
// reported, is counted: enrollment is an operator's act, and liveness is a
// different question (M6). It is the number GET …/instance/health calls a
// fleet's `enrolled` (M19), never a second definition of it.
type FleetSize struct {
	// Total is the sum of ByTenant.
	Total int
	// ByTenant holds each tenant the read covers that has at least one
	// enrolled proxy. A tenant the read covers and ByTenant does not hold
	// has none enrolled. ByTenant is never nil.
	ByTenant map[ext.Tenant]int
	// ObservedAt is when Control counted. A count is never older than
	// instance.health_interval when it is returned.
	ObservedAt time.Time
}

// ErrNoFleetSize is ReadFleetSize's answer anywhere it does not answer.
var ErrNoFleetSize = errors.New("server: ReadFleetSize answers inside a host route or a report provider's call, and on the context Options.Started is handed, and nowhere else")

// ReadFleetSize counts the proxies enrolled with this deployment, in-process.
//
// Where it answers, and for which tenants:
//
//   - wherever CallerFrom answers — inside a host route, and inside Control's
//     calls into a registered ext.ReportProvider — for exactly the tenants
//     that request covers: Caller.Tenant, or Caller.Tenants on a cross-tenant
//     read. Never another tenant, and never a total over tenants the caller
//     does not cover (M18, M24);
//   - on the context Options.Started is handed, and every context derived
//     from it, for every tenant. Nothing is asking there: it is the
//     deployment's own code, so nothing is filtered.
//
// Everywhere else — in HostConfig, in a subcommand, on a context Control
// did not hand out — it returns ErrNoFleetSize. A count that cannot be made
// now is an error wrapping why. It never returns a zero count with a nil
// error that it did not observe.
func ReadFleetSize(ctx context.Context) (FleetSize, error)
```

and one member of `Options`:

```go
	// Started, when set, is called once by the daemon, never by a
	// subcommand. It runs after the registry is sealed and the registered
	// action handler and identity sync are started, and before either
	// listener opens.
	//
	// ctx is the server's lifetime. It is cancelled when the daemon stops,
	// and ReadFleetSize answers on it, and on every context derived from
	// it, for every tenant. Started must return promptly: a host that keeps
	// running starts its own goroutines on ctx.
	//
	// A Started that panics or has not returned within 30 seconds is
	// logged at ERROR, and Control serves regardless. Access must not
	// depend on a host's start-up work.
	Started func(ctx context.Context)
```

### What placing it settled, that the request could not see

1. **The sketch names a function and a type alike.** `func FleetSize(ctx)
   (server.FleetSize, error)` cannot compile: one package cannot declare both.
   The type keeps the requester's name and its two members. The function is
   `ReadFleetSize`, as `server.ReadList` returns a `server.List`.
2. **"As `CallerFrom` does" cannot reach the daemon.** `CallerFrom` reads
   what Control put into a request's context, and that is why it can answer
   only inside a route or a provider's call. Enterprise's daily reminder runs
   on a goroutine its own `run` starts before calling `server.Main`, on a
   context Control never saw. Its `run` tells the daemon from a subcommand by
   reading the command line itself. No `server` member hands a host anything
   once the daemon is up; only an `ext` point's `Start` is called there, and
   a reminder is not an extension. `Options.Started` is that hand-over. It follows the rule 0040 gave an
   `ext.IdentitySync`'s `Start`: called once, after the seal, before the
   listeners, for the server's lifetime, and Control serves whatever it
   does. `ReadFleetSize` answers on the context it hands out, so the
   requester's one function serves both places.
3. **Inside a request the count covers the caller's tenants, not the
   deployment.** This is the one place the ask is narrowed. The request
   asked for "per tenant and in total" inside a host route. Control never
   hands a handler a fact about a tenant its caller does not cover:
   - M18 and M24: the handler is handed its set, and never chooses or widens
     it.
   - M19: `GET …/instance` filters `tenants` to what the caller may read, so
     that "a tenant-scoped supervisor does not learn another tenant exists".
   - `…/instance/health` reports the path tenant's fleet alone.

   A deployment total handed to a tenant route would let a host answer what
   Control refuses to. The route that would carry it is under
   `license:read`. That permission is in every auditor's and every
   administrator's read set, because a licence "is not data about anyone"
   (`internal/identity/rbac.go`). Another tenant's fleet is data about
   someone.

   So inside a request the read covers `Caller`'s set. The deployment-wide
   count is read in two places: on the daemon (point 2), and on a
   cross-tenant read whose set is every tenant (M24).
   - **In a single-tenant deployment, Control's default, all three are the
     same number.**
   - What a host shows a tenant about a deployment-scoped limit is its own
     governance (E11). Control hands it nothing it could leak.
4. **A host can poll it as often as it likes, and the decision path does
   not pay (M5).** The count is made in `internal/instance`, through the
   store pool 0046 opened for health (`instance.health_connections`), at most
   once per `instance.health_interval` on each node, and shared by every
   reader inside the interval. A licence route answering on every request
   costs one grouped count per node per interval, on connections the decision
   path never waits for.
5. **"Enrolled" already has one definition, and it is kept.** It is the
   enrollment state, exactly as `fleet.FleetSummary.Enrolled` counts it.
   Pending and revoked proxies are not counted, and liveness is irrelevant.
   The request said the same: "enrolment is what a licence counts". The
   count is one query over `proxies`, grouped by tenant, and a test holds it
   equal to the summary's `Enrolled` over the same rows. The summary's
   `MaxSummaryProxies` cap does not apply: a count that stopped would be a
   low number, the one answer worse than none.
6. **Control has no licence, and this read does not give it one (M14).** It
   names no limit, compares nothing, and logs nothing about a size. Its doc
   comments say what it counts and where it answers, never what a host
   bounds with it. A host that warns over a limit does so in its own code,
   with its own words.

## In scope
- `server/fleet.go` (new): `FleetSize`, `ErrNoFleetSize` and
  `ReadFleetSize`, exactly as above. Like the rest of `server`, it is a
  façade: it forwards to what `internal/httpapi/north` put on a request's
  context and what `internal/daemon` put on `Started`'s, and carries no logic
  a host could fail.
- `server/server.go`: `Options.Started` as above, forwarded in `host()`
  to `daemon.Host`. The package comment's "A host gets five things" becomes
  six, the sixth being a count of its fleet, read in its routes and on the
  daemon.
- `internal/store/proxies.go`: one read, the enrolled proxies counted per
  tenant (`enrollment_state = 'enrolled'`, `GROUP BY tenant`), across every
  tenant. No migration: `proxies` is keyed `(tenant, proxy_id)`. If the
  query plan says a 100 000-row fleet needs an index, record why in the
  learnings rather than adding one here.
- `internal/instance`: the count, made through `Options.Store` (the
  health pool) and cached for `MinInterval` under the same rule as
  `Health`. The computation is shared by every caller inside the interval,
  on a context of its own, so one caller hanging up does not cache a
  failure for the others. A failure is returned, never cached as a count.
  The type the rest of the daemon uses to ask for it is defined here.
- `internal/httpapi/north`: a host route's request context, and a
  provider call's, carry a reader of the count, which `ReadFleetSize`
  projects onto that request's tenants. The handler is never handed the
  unprojected count.
- `internal/daemon/serve.go`: call `Host.Started` once, after the identity
  sync is started and before either listener opens, on a context that
  carries the deployment-wide reader. Guard it like a `Start`: recover a
  panic, and stop waiting after 30 seconds. Either one is logged at ERROR
  with the event `host_started_failed` and the provider, and the daemon goes
  on to serve. No subcommand calls it.
- `docs/PLAN.md`, revised in place (`docs/PROTOCOL.md` §3):
  - §3's `server` bullet: the façade list gains `ReadFleetSize`,
    `FleetSize`, `ErrNoFleetSize` and `Options.Started`, and the "A host
    gets" sentence gains the count and where it answers;
  - §3's `internal/daemon` bullet: `Started` beside the action handler's
    and identity sync's start;
  - §3's `internal/instance` bullet: the count beside the fleet summary,
    through the same pool and interval;
  - M15's paragraph that lists what `server.Options` hands over, if it
    names the members;
  - 0076's §10 row.

  No decision is added, amended or withdrawn: this renders M15 and holds
  M18, M24, M5 and M14. The register is unchanged.
- `CHANGELOG.md` — the release's entry (below).

## Out of scope
- **Any north-bound change.** No route, member or header is added. The
  north-bound version (`north.APIVersion`, `9` at `v0.62.0`) does not move,
  and `…/instance/health` is unchanged.
- **Any `ext` change.** This is a read Control offers, not a point a host
  implements. No `Point`, interface or `PointInfo` row is added.
- **A count of anything but enrolled proxies**: live, stale, pending,
  revoked, per zone, per contract version. The fleet summary already reports
  those north-bound, and nobody asked for them in-process. A later phase
  that needs one owns that shape.
- **A deployment-wide count inside a tenant route**, by any member, flag or
  option (point 3). A host that wants one serves a cross-tenant read.
- Anything that names a licence, a limit or an entitlement in Control's
  code, configuration, logs or documentation (M14).
- `Started` handing anything but its context: no registry, no
  configuration, no handle. What a host needs on the daemon it reads
  through `server`'s functions on that context.
- Enterprise's wiring of `licence.Counter`, its reminder's move onto
  `Started`, and what its licence route shows a tenant. Those are its own
  phases' work, told to it by the sync this phase owes (below).

## Acceptance criteria

**The read** (`server/fleet_test.go`, a daemon started through
`server.Main` with a host route of each class and a report provider
registered, as `server_test.go` and `report_test.go` start one)
- Two tenants, `a` with three enrolled proxies, one pending and one
  revoked, and `b` with two enrolled. Results:
  - a host tenant route as `a` reads `{Total: 3, ByTenant: {a: 3}}`;
  - a cross-tenant read whose caller covers both reads
    `{Total: 5, ByTenant: {a: 3, b: 2}}`;
  - one narrowed by a selector to `b` reads `{Total: 2, ByTenant: {b: 2}}`;
  - a report provider's `Generate` for `b` reads `{b: 2}`.
- A tenant route as a tenant with no proxies reads `Total: 0` and an empty,
  non-nil `ByTenant`, with a nil error.
- **No request reads a tenant it does not cover.** The table tests that
  enumerate the router for the isolation class (M18, M24) gain a case for
  each host route: the `ByTenant` it reads has keys only in its caller's
  set.
- `Started` is called once on the daemon, after the registry is sealed and
  before either listener accepts a connection. `ReadFleetSize` on its
  context, and on a goroutine's context derived from it, reads
  `{Total: 5, ByTenant: {a: 3, b: 2}}`.
- `ReadFleetSize` returns `ErrNoFleetSize` in each of these places:
  - in `HostConfig`;
  - on `context.Background()`;
  - in a subcommand that calls `HostConfig` (`audit-verify`);
  - on `Started`'s context once the daemon has stopped.
- With the store unreachable, every place it answers returns a non-nil error
  that is not `ErrNoFleetSize`, and never a zero count with a nil error.

**Its cost** (`internal/instance`)
- Many concurrent readers inside one `MinInterval` cause one count query.
  The next interval causes another. A reader whose context is cancelled
  mid-count does not make the others fail.
- The count reads through the store `instance.Options` was given (the health
  pool) and never through the daemon's main pool. A test holds which pool it
  reads, as 0046's tests hold health's.
- Over the same rows, including several thousand proxies in mixed states,
  the count per tenant equals `fleet.Registry.Summary`'s `Enrolled`. It is
  not capped at `MaxSummaryProxies`.

**`Started`** (`internal/daemon`)
- A `Started` that panics, and one that blocks past 30 seconds (with a
  test-shortened bound), each leave the daemon serving both listeners. Each
  logs one ERROR line, `host_started_failed`, naming the provider.
- `hoplock-control` (zero `Options`) starts and serves exactly as before.
  No subcommand calls `Started`, and a test says so for each subcommand that
  calls `HostConfig`.

**Everything else**
- `make release-check` passes: `apidiff` sees only additions to `server`, so
  there is no `### Breaking`.
- A source test fails the build if `internal/httpapi/north` or `server`
  hands a handler the unprojected count (beside M24's source test that only
  the middleware asks a principal for its set).
- `go build ./...`, `go vet ./...`, `go test ./...`, `golangci-lint run` and
  `make conform` pass. The import-graph tests (M15) are unchanged and pass.
- No Go identifier, doc comment, log event or configuration key this phase
  adds names a licence, a limit or an entitlement (M14). The PR says how it
  checked: the grep over the diff, not "none".

## Definition of Done & hand-off
Per `docs/PROTOCOL.md`. Move this prompt to `implemented/` and add
`docs/learnings/0076-fleet-size-for-a-host-learnings.md`. Its summary says:
- `ReadFleetSize` and `FleetSize` answer wherever `CallerFrom` does, for the
  caller's tenants, and on `Options.Started`'s context, for every tenant;
- the count is the fleet summary's `enrolled`, through the health pool, at
  most once per `instance.health_interval`;
- `Started` is called once on the daemon, and Control serves whatever it
  does;
- the north-bound version did not move.

**Release.** Every phase is a release (M23): the next MINOR after the latest
tag, which `make release-check` names. The entry says what a host can now
do:
- read the proxies enrolled with the deployment, per tenant and in total,
  through `server.ReadFleetSize`, inside its routes and a report provider's
  calls, for the tenants the request covers;
- read the same on the daemon, for every tenant, through the context
  `server.Options.Started` hands it;
- expect `ErrNoFleetSize` anywhere else.

It also says the count is never more than `instance.health_interval` old,
that `ext/` and the north-bound version are unchanged, and that nothing is
listed under `### Breaking`.

**Cross-repo.** This phase answers an upstream request and changes `server`,
a shared surface. So it **owes a downstream sync to every consuming
repository once merged, including `hoplock/enterprise`, the one that raised
the request**. That one is the easiest to forget, because it is already
waiting (`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5, "The PR that answers an
upstream request is not a sync"). Under `## Cross-repo impact` the PR states
the obligations below for `hoplock/enterprise`, and its queued
`prompts/downstream/queued/control-PR#<n>-….md` carries them. They take
effect from the release this phase cuts, never from `main`:

1. **The pin, and the shape.** `server.ReadFleetSize`, `server.FleetSize`,
   `server.ErrNoFleetSize` and `server.Options.Started`: where each answers,
   and for which tenants.
   - On a tenant route the count is the caller's tenant's, never the
     deployment's (point 3).
   - So a deployment-scoped limit's usage shown on that route is the
     tenant's share unless Enterprise chooses otherwise. That choice is its
     governance (E11), and Control hands it nothing to make it with.
   - The deployment-wide count is read on `Started`'s context, or on a
     cross-tenant read covering every tenant.
2. **Text that says Control exposes no count is rewritten** to say the seam
   can be wired from this release:
   - its PLAN §5 "Entitlements" bullet ("Usage is read through
     `licence.Counter`, which nothing implements until Control gives a host
     a count of its fleet");
   - `docs/LICENSING.md` ("Today the binary cannot count proxies…");
   - the obligation to wire `licence.Counter` through `ReadFleetSize`, and to
     start the daily reminder from `Options.Started` rather than from its
     own reading of the command line, landed in the Enterprise prompt that
     will implement it.

   The sync changes no behaviour (§3.1).
3. **Where its text points at
   `prompts/upstream/queued/enterprise-PR#100-fleet-count-for-a-host.md`**,
   it points at `prompts/upstream/implemented/`, where the file is by then.

`hoplock/proxy`: none. No contract change, and the proxy cites none of
Control's queued phases.
