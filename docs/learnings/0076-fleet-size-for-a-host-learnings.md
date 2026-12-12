# 0076 — fleet size for a host — Learnings

## Summary
- What shipped (`v0.63.0`, MINOR, no `### Breaking`, no migration): `server.ReadFleetSize`/`FleetSize`/`ErrNoFleetSize` and `server.Options.Started`. `ext/`, the contract and the north-bound version (`9`) did not move.
- Where it answers: wherever `CallerFrom` does (host routes, report provider calls), for the caller's tenants only (`Caller.Tenant` or `Caller.Tenants`); on `Started`'s context and contexts derived from it, for every tenant, until the daemon stops. `ErrNoFleetSize` everywhere else.
- The count is the fleet summary's `enrolled`, never capped: `store.EnrolledProxiesByTenant` → `instance.Service.CountEnrolled`, through the health pool, at most once per `instance.health_interval` per node, single-flight, a failure never kept.
- `Started` runs once on the daemon, after everything Control starts and before either listener opens. A panic, or no return within 30 s (`startedTimeout`), logs `host_started_failed` at ERROR and Control serves. It needs `Provider`. No subcommand calls it.
- Key files: `server/fleet.go`, `internal/httpapi/north/fleetsize.go`, `internal/instance/enrolled.go`, `internal/daemon/started.go`, `internal/store/proxies.go`.
- Decisions: none added. M12 revised in place to name the one tenantless read of tenant rows (the user's ruling, see Details). M15, §3 (`server`, `internal/daemon`, `internal/instance`) and §10 revised. Register unchanged.
- Gotcha: a method on `*store.Store` sits outside `repositoryInterfaces`, so `TestRepositoryMethodsTakeATenant` cannot see it. `TestTheStoreReadsAcrossTenantsOnceOnly` now lists every non-accessor `Store` method with its reason.
- Gotcha: three names have fixed callers, held by `TestTheFleetsSizeReachesAHostProjectedOnly`: `EnrolledProxiesByTenant` (`internal/instance`), `CountEnrolled` (north's `fleetsize.go`) and `WithDeploymentFleetSize` (`internal/daemon/serve.go`).
- NEXT: a downstream sync for `hoplock/enterprise` is queued (see the PR); it wires `licence.Counter` and moves its reminder onto `Started`. Proxy: none.

## Details

### The conflict the prompt did not see, and the ruling

The prompt asked for "one query over `proxies`, grouped by tenant", across
every tenant. Three things in the repository forbade that:

- M12 said every query filters on the tenant column.
- M12 said `DeploymentRepository` is the only repository that names no tenant,
  and that it reads no tenant's rows.
- `TestRepositoryMethodsTakeATenant` fails any repository method whose second
  parameter is not a `store.Tenant`.

Counting tenant by tenant over the deployment's tenant set would have
satisfied all three, but `deployment_tenants` holds only tenants the
deployment has *served*. A fleet seeded or enrolled before its tenant's first
request would be missed: a low number, which the prompt rules out as worse
than none.

The user chose the narrow, guarded exception:

- The read is a method on `*Store` in `proxies.go`, not on `ProxyRepository`.
- It returns `map[Tenant]int` and never a row.
- `TestTheStoreReadsAcrossTenantsOnceOnly` (in `tenancy_test.go`) lists every
  `*Store` method that is not a repository accessor, each with its reason. Any
  new one fails the build until it is listed.
- An architecture source test allows only `internal/instance` to call it.
- M12's text names it, in place, as 0046 named the deployment tables.

### The query plan

Measured against a copy of the `proxies` table (primary key and zone index,
no other indexes) holding 100,000 rows across 20 tenants in mixed states:
a sequential scan plus HashAggregate, about 16 ms and 1,334 shared buffers.

It runs at most once per `instance.health_interval` (1 s by default) per node,
on the health pool. No index on `enrollment_state` is worth its write cost on
the enrolment path at that rate, so none was added.

### How the projection is kept honest

The context carries a `*fleetReader`, never the count. A request's reader holds
its covered tenants. Only `WithDeploymentFleetSize` builds the deployment-wide
reader, and the daemon is its one caller.

`HostFleetSizeFrom` is the only place that calls `CountEnrolled`. It projects
before returning, so a handler cannot receive a key outside its caller's set.

`TestEveryHostRouteReadsTheFleetOfItsCallersTenantsOnly` (in north) enumerates
every host route in the table against a credential whose scope includes a
second tenant, and asserts each read is that caller's tenant alone. The
existing `answerCaller` test helper now reports the read in a response header,
`X-Test-Fleet-Size`, so the bodies other tests decode did not change.

The deployment-wide reader checks the lifetime it was built with, not the
caller's context. So a goroutine on `context.WithoutCancel(startedCtx)` still
reads `ErrNoFleetSize` once the daemon has stopped.

### The cache

`CountEnrolled` is a single flight under its own mutex, so it never waits on
health's `computeMu` and health never waits on it.

- The count runs on a goroutine under `context.WithoutCancel` with
  `computeTimeout` (5 s).
- A caller whose context ends stops waiting with its own cause. The flight
  goes on, and the other callers still get its count.
- A failure goes to that flight's callers and is not kept, so the next caller
  counts again.
- `ObservedAt` is stamped when the count completes, so a count served from
  the cache is never older than the interval.

### Deviations and small decisions

- `Options.Started` now requires `Provider`: the ERROR line has to name the
  host. `daemon.Host.Validate` refuses it at start-up, like a route without a
  provider. This is a behaviour change only for a host that sets `Started`, a
  field that did not exist before this release, so no `### Breaking`.
- `Started` is called after the archive feed and sink delivery start too, not
  only after the action handler and identity sync. That is still before
  either listener opens. The doc comment's "after the registry is sealed and
  the registered action handler and identity sync are started" stays true.
- "Holds which pool it reads" is tested at the instance level:
  `TestTheCountReadsThroughTheStoreItWasGiven` builds two stores (health and
  main) holding different fleets, and the count is the health store's. The
  daemon already wires `instance.Options.Store` to the health pool in
  `buildInstance`, which 0046's `TestHealthTakesNothingTheDecisionPathNeeds`
  covers.
- The prompt asked for the unreachable-store case "with the store
  unreachable". The test renames `proxies` underneath a running daemon with
  `instance.health_interval: 1ms`: a count that cannot be made, which every
  place that answers must return as an error that is not `ErrNoFleetSize`.

### M14 check

Grep over every line this PR adds to Go files:

```
git diff origin/main -- '*.go' | grep '^+' | grep -inE 'licen[cs]e|entitle|limit\b|quota|upgrade'
```

It matches two things, neither of them this phase's naming:

- the per-file `SPDX-License-Identifier` header (`docs/LICENSE-HEADER.md`);
- `license:read`, a permission that already exists, which the test host's
  tenant route names because Enterprise's licence route will.

No identifier, doc comment, log event or configuration key this phase adds
matches. A test first named `…AtTheSummarysLimit`, after `MaxSummaryProxies`,
was renamed so that even that word is absent.

### Tests worth knowing

- `server/fleet_test.go` runs a real host through `Main`:
  - every place the read answers and every place it does not;
  - `Started` called once, with the registry sealed and neither listener
    accepting;
  - `audit-verify` handing out no read and not calling `Started`;
  - the unreachable store.
- `internal/daemon/started_test.go`:
  - a `Started` that panics, and one that does not return, each leave both
    listeners serving and log one line;
  - Control alone is unchanged;
  - all eight subcommand paths that call `HostConfig` never call `Started`.
- `internal/instance/enrolled_test.go`: the cache's rules, and equality with
  `fleet.Registry.Summary` over thousands of mixed rows.
- `internal/store/enrolled_test.go`: the states, and a fleet above
  `MaxSummaryProxies` counted whole.
