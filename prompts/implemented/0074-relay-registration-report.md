# 0074 — The relay-registration report: re-vendor at 4.8.0 and serve it

## Read first
- `docs/PROTOCOL.md`: session workflow; §3 on never editing `contract/` (M1),
  on `401` being a decision (M11), and on the debug-endpoint rule. This phase
  needs no debug path.
- `docs/PLAN.md`:
  - §2: **M6** (the fleet is a graph; its paragraph on how this server learns
    live registrations, and why a report is not a liveness signal), **M1**
    (vendoring and `make contract-sync`), **M11**, **M22** (a south-bound
    credential carries its tenant and names its proxy), **M18** (every write
    names its tenant), **M23** (every phase is a release).
  - §4: the endpoint table, the version note ("The vocabulary is `6`, and the
    vendored document is …"), and **"Relay registrations (proxy D11)"**, which
    is this phase's architecture. Read it in full.
  - §3 at `internal/fleet` (the graph, the registry and the staleness rule),
    and §9 (the test topology).
- `docs/learnings/`: every summary. Open in full `0061-e2e-topology-and-ci`
  (the topology, finding 2 and the seeded registration), `0072-e2e-scenarios-
  through-a-test-host` (the scenarios that now follow 0061's, restarting a
  component under a second configuration, and its found 3: a proxy is live
  only while subscribed), `0006-fleet-registry-
  and-config-distribution` (registrations, liveness and the graph), `0019-
  northbound-api-and-policy-lifecycle` (the last re-vendor, and the
  `/config/report` handler this one follows) and `0064-single-contract-version`
  (`internal/contract/version.go` and the tests that hold it).
- `contract/control.yaml`, **once re-vendored**: only
  `POST /v1/proxies/{proxy_id}/relay-registrations/report`
  (`reportRelayRegistrations`, the `relay` tag) and the schemas
  `RelayRegistrationReport` and `RelayRegistrationReportResponse`. The
  endpoint's description numbers its rules 1–7. They are the specification,
  and this prompt does not restate them.
- In the **Hoplock Proxy repository**, at the commit you vendor:
  `docs/learnings/0049-relay-registration-report-learnings.md`,
  `internal/control/relayreport.go` (when the hub reports and what it does
  with the answer) and `cmd/mock-control/relayreport.go` (what the mock
  refuses, and why it cannot enforce rule 5).

## Objective
A `relay` route works against a real proxy for as long as the registration
under it is live, and stops working when the registration drops.

Today that cannot happen. The only writer of `relay_registrations` is `seed`,
so a relay route works for `fleet.relay_registration_ttl` after a seed and
then never again. The e2e topology keeps its one registration believed with a
TTL of a year.

`Hoplock/proxy#83` (contract `4.8.0`, `policy_version` still `6`) answered the
request 0061 raised from this repository (`Hoplock/control#162`). It added a
report: the proxy that **accepts** registrations sends the complete set
registered with it, as a replacement, at start, on every change and at least
every 20s, and `[]` on an orderly stop. This phase vendors that contract,
serves the report, and retires the topology's workaround.

## In scope

### 1. Re-vendor at `4.8.0` (M1)
- Run `make contract-sync REF=0dd808aa4585f0fb12a0f87ce14060b26fdd59d3`. That
  is the merge of `Hoplock/proxy#83`, and `api/control.yaml` there has sha256
  `f52e7f71…bdfc63`. If upstream has moved since, take the newest commit whose
  contract changes nothing else, and say which in the learnings.
  `git log 976faaa..0dd808a -- api/` is one commit, proxy#83's.
- `policy_version` stays `6`. Only `DocumentVersion` moves in
  `internal/contract/version.go`. `TestTheNumbersAreTheVendoredDocuments`
  checks it, and `TestNoSecondVersionLiteral` keeps it spelled once.
- In `internal/contract`, add `PathRelayRegistrationReport` beside
  `PathProxyConfigReport` in `enums.go`, add it to `TestPathsMatchContract`'s
  list, and add the request and response types.
- The request type must tell `null` and an absent field from `[]`. A plain
  `[]string` cannot: all three decode to nil. Use a pointer, or
  `json.RawMessage` checked before decoding.
- The re-vendor and the route land together.
  `TestTheListenerServesExactlyTheContractPaths` fails on a constant this
  listener does not route, which is how an endpoint added upstream shows up as
  a missing route.

### 2. Serve it south-bound (`internal/httpapi/south`)
- Add a `relay.go` beside `config.go`, and route it in `server.go`'s mux and
  `servedPaths`.
- Authenticate and resolve the tenant exactly as `/config/report` does, through
  `configCaller`:
  - The tenant comes from the credential (M22).
  - A credential that does not authorise the path's `proxy_id` gets `401`
    (M11, contract rule 5), logged through `logDeny` as the config routes are.
- An id the registry does not hold in the caller's tenant gets
  `404 not_enrolled` (`notEnrolled`, `fleet.ErrNotEnrolled`). Never `401`.
- `400 invalid_request` refuses a missing or `null` `registered_proxy_ids`, an
  empty id, and a duplicate id.
- `[]` is valid: it is the hub saying it holds none, and what an orderly stop
  sends.
- An id that names no enrolled proxy, or a pair that no authored edge joins,
  is **accepted and stored**. The contract lists no refusal for it, and §3
  below makes it change nothing.
- A store failure is `5xx`, never `400` or `401`.
- Answer `{"accepted": true, "report_after_seconds": N}` only once the
  replacement has committed.

### 3. Record the report (`internal/fleet`)
- Add `Registry.ReportRelayRegistrations(ctx, tenant, upstreamProxyID string,
  downstream []string) error`, beside `RecordConfigReport`.
- In one transaction:
  - Check that the upstream is enrolled in the tenant. Return
    `ErrNotEnrolled` if it is not, and write nothing.
    `RelayRegistrations().ReplaceForUpstream` checks nothing about the
    upstream, and `relay_registrations` has no foreign key.
  - Call `ReplaceForUpstream(ctx, tenant, upstreamProxyID, downstream,
    r.now())`.
- Do **not** call `Registry.Heartbeat`. Its `RecordHealth` stamps
  `last_heartbeat_at`, and with an otherwise-empty `HeartbeatReport` it writes
  `session_count = 0` and `last_error = ''` over the proxy's health row. A
  relay report is not a heartbeat and not a liveness signal (M6). The report
  touches no `proxies` column.
- `HeartbeatReport.RelayRegistrations`, and the `ReplaceForUpstream` inside
  `Heartbeat`, are the shape this report replaces. `Heartbeat` still has no
  production caller. Either remove the field and that call, or keep them and
  rewrite the doc comment that says a heartbeat carries the registrations.
  Say in the learnings which you chose.

### 4. `report_after_seconds`
- Answer at most a third of `fleet.relay_registration_ttl`, in whole seconds,
  so that three reports fit inside the window the server ages registrations
  by (contract rule 4). That is `20` at the default 60s, and `5` at 15s.
- The value is **never `0`**. `0`, like an absent field, leaves the proxy on
  20s, which ages every registration out between reports under a TTL below
  60s.
- `FleetConfig.validate` (`internal/config/config.go`) accepts any positive
  TTL today. Either refuse a TTL under 3s there, with a `FieldError` naming
  `fleet.relay_registration_ttl`, or answer `1`. Choose one and test it.
- The proxy ignores a value above 20s, so a long TTL changes nothing on the
  wire. Answer the third anyway: the contract makes the ceiling the proxy's.
- Thread the TTL from the `fleet.Liveness` the registry already holds.

### 5. The edge rule (contract rule 4)
A report only makes an operator-authored relay edge usable, and never creates
one. `internal/fleet/graph.go` already holds this: a relay edge is viable only
while its `next_proxy_id` is in the upstream node's `Relays`, and a
registration that no edge names is on no path. Prove it rather than restate
it:
- In `internal/fleet/graph_test.go`, add a reported pair with no authored relay
  edge between them. There is no path through it, and no `relay` hop to that
  proxy.
- In `internal/fleet/registry_test.go`, report through `Registry` and load the
  graph. A dropped id leaves `Relays` at once, and an empty report leaves the
  upstream with none.

### 6. Conformance (`cmd/pdpconform`)
- Add a `checks_relay.go` group with its expectations block (`relay:`) in
  `expectations.go`, and inputs in both
  `cmd/pdpconform/testdata/control-expectations.yaml` and
  `mock-expectations.yaml`. The mock job builds the proxy's
  `cmd/mock-control` at `contract/UPSTREAM`'s commit, so after §1 it serves
  this endpoint. Its fixture key is `relay_registrations.report_after_seconds`,
  and a hub outside `fleet_config.enrolled` gets `404`.
- The cases:
  - a report of a set, and then of `[]`, each answered `200` with
    `accepted: true` and a `report_after_seconds` between 1 and 20, or absent;
  - `400` for a missing set, a `null` set, an empty id and a duplicate id;
  - `404 not_enrolled`, never `401`, for an id neither enrolls (reuse
    `config.unknown_proxy_id`, or add `relay.unknown_proxy_id`).
- **Rule 5's `401`** needs a credential bound to one proxy, and the suite's
  token is unbound. It is an optional input (`relay.bound_token`, and the
  proxy it does not authorise), and the case is skipped when the input is
  absent, as the mock's must be: its one shared token names no proxy.
  `internal/httpapi/south` tests it regardless, in the way
  `TestABoundTokenCannotLeaseForAnotherProxy` tests the uid lease.

### 7. Retire the e2e workaround (`deploy/`, `test/e2e/`)
- **Move `deploy/PROXY_REVISION`** to the commit §1 vendored. `deploy/build.sh`
  refuses a proxy whose `api/control.yaml` differs from the vendored one, so
  the pin and the re-vendor move together (`deploy/README.md`, "Moving the
  pin"). From `97e97de` to `0dd808a` the proxy's only behaviour change is
  proxy#83. `#80`, `#81` and `#82` are docs.
- **Delete the workaround:**
  - `relays: [proxy-relay]` and its comment in
    `deploy/control/seed.template.yaml`;
  - `fleet.relay_registration_ttl: 8760h` and its comment in
    `deploy/control/control.yaml`;
  - the first bullet of `deploy/README.md`'s "What this topology cannot prove".
- **Choose the topology's TTL.** Set one under 60s in
  `deploy/control/control.yaml`, which keeps §7's second scenario short, and
  say why there. Alternatively, keep the default and give only that scenario
  a shorter TTL, through the second-configuration mechanism 0072 added
  (`E2E_CONTROL_CONFIG`; `deploy/README.md`).
- **Who reports.** `proxy-edge` is the hub (`chain.accept`), so it sends the
  reports with its own credential. `proxy-relay` registers with it and reports
  nothing.
- **The existing relayed-session scenario now passes with nothing seeded.**
  What routes it is `proxy-edge`'s report. Assert first that the fleet view
  shows `proxy-relay` under `proxy-edge`'s `relay_registrations`, so a failure
  names the missing report rather than the route.
- **Two new scenarios, in `TestTopology`'s ordered run:**
  1. *The registrant stops.* Stop `proxy-relay`. `proxy-edge`'s next report
     drops it from `proxy-edge`'s `relay_registrations`, well inside the TTL.
     Start it again, and it is back.
  2. *The hub dies.* Kill `proxy-edge` with `docker kill`, never `stop`: an
     orderly stop sends `[]`, which is scenario 1's path again. Its
     registration ages out of the fleet view after the TTL with no report
     saying so. Start it again, and its start-up report restores it.
- Assert both on the north-bound fleet view (`GET …/proxies`), which applies
  the TTL, and **not** on routing. Whichever proxy stops, its own event
  subscription drops with it and takes the route away regardless, so a routing
  assertion would pass without the report.
- Leave every proxy running and registered before the suite's closing
  assertions (no uid issued twice, nothing leaked, no refused `logging.gap`,
  `audit-verify`). The scenarios that follow these two must not notice they
  happened.

### 8. The records
- `docs/PLAN.md`:
  - §4's endpoint row loses "not served yet";
  - the version note says the vendored document is `4.8.0`, at the commit you
    took;
  - "Relay registrations" is revised in place to state what is built, not
    what is owed;
  - §9 and §10's 0061 row no longer call the registration seeded;
  - §10's 0074 row says **Built** and names the release.
- `deploy/README.md`: the scenario table gains the two scenarios.
- `config.example.yaml`: the `relay_registration_ttl` comment says the hub's
  report keeps a registration believed, and states §4's floor if you add one.

## Out of scope
- Anything in the proxy. If the contract turns out wrong, raise it under
  `## Upstream request` (`docs/CROSS-REPO-PROTOCOL.md` §3.2, §4.2). Never
  approximate it here.
- Chain-leg session correlation, the other gap 0061 found.
- 0072's six scenarios. They stay as they are and stay green across the pin
  move. Place §7's two scenarios after them and before the closing four, and
  have each proxy §7 stopped or killed back and subscribed before the closing
  four run.
- Showing a registration's age or source in the console. Fleet already shows
  live registrations, and its fixture (`ui/e2e/fixture/`) seeds its own.

## Acceptance criteria
- `contract/UPSTREAM` names the commit §1 took, and `make contract-check`
  passes. `DocumentVersion` is `4.8.0` and `PolicyVersion` is `6`.
- The listener serves the new path and nothing else new.
  `TestTheListenerServesExactlyTheContractPaths` and `TestPathsMatchContract`
  pass with it added.
- Each refusal in §2 answers the status the contract names, in the contract's
  `ErrorResponse` envelope. No refusal is a `401` except rule 5's.
- A report changes no `proxies` row. A test reads the row before and after a
  report and finds `last_heartbeat_at`, `session_count` and `last_error`
  unchanged.
- `report_after_seconds` is a third of the TTL, at least 1 and never 0, for
  the default, a 15s TTL and the TTL floor §4 chose.
- `make conform` passes against this server and against the proxy's mock at
  the new pin.
- `make e2e` passes with no seeded registration and the two new scenarios,
  locally or in CI's `e2e` job.

## Required tests
- `internal/httpapi/south`: the handler table:
  - `200` for a set and for `[]`;
  - `400` for each malformed set;
  - `404` for an unknown proxy;
  - `401` for a bound token naming another proxy;
  - `5xx` when the store fails.
- `internal/fleet`: `ReportRelayRegistrations`:
  - an unenrolled upstream is `ErrNotEnrolled` and writes no row;
  - a replacement drops what it omits;
  - the `proxies` row is untouched;
  - the edge-rule case from §5.
- `internal/config`: §4's floor, whichever way §4 settled it.
- `cmd/pdpconform`: the new group's own unit tests, in the way
  `checks_events_test.go` tests its group.
- `test/e2e`: §7's scenarios.

## Cross-repo
- **Upstream:** nothing is owed unless the contract is wrong (Out of scope).
- **Downstream (`hoplock/enterprise`):** check it under `## Cross-repo impact`
  (`docs/CROSS-REPO-PROTOCOL.md` §4.1). The report is south-bound and nothing
  in Enterprise talks to a proxy, so expect "None".
  - If this phase changes `ext/` or `server/`, or anything else Enterprise
    consumes, the sync is owed. Queue it as §4.1 says.
  - Removing `HeartbeatReport.RelayRegistrations` (§3) is not such a change:
    `internal/fleet` is not public.

## Definition of Done & hand-off
Follow `docs/PROTOCOL.md` §4. `CHANGELOG.md` names this phase's release (M23).
Move this prompt to `implemented/`, and add
`docs/learnings/0074-relay-registration-report-learnings.md`. Its summary
says:
- which commit was vendored;
- §4's choice for a TTL under 3s;
- §3's choice for `HeartbeatReport`;
- the topology's TTL, and how long scenario 2 waits.
