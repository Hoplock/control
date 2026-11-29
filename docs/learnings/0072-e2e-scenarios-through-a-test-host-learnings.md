# 0072 — E2E scenarios through a test host's extensions — Learnings

## Summary
- **Shipped (`v0.59.0`, MINOR; no product change, no migration; `ext`/`server`/contract/north API untouched):** six scenarios in `TestTopology` after `algorithm_floor`, before the closing four: `inbound_action`, `directory_deprovisions`, `two_directories`, `uid_lease_refused`, `fleet_config_round_trip`, `stream_unhealthy_no_hint`. What each proves: `deploy/README.md`'s table.
- **How the suite drives the fakes:** `test/e2e/host` registers an `ext.ActionHandler` (`hoplock/e2e-soar`) and an `ext.IdentitySync` (`hoplock/e2e-directory`) sharing one driver, which answers a **spool directory in the container** (`/var/lib/hoplock-e2e/spool`). The suite runs `docker compose exec -T control hoplock-control e2e-fake <execute|upsert_subject|upsert_group|deactivate_subject|delete_group>` with JSON on stdin; it prints `{"result":…}` or `{"error_kind":…}`. No port, no route, e2e tag only (`test/e2e/host/fakes.go`; helpers in `test/e2e/fakes_test.go`).
- **New containers:** `idp` (`test/e2e/idp`, an OIDC provider: ES256, PKCE S256, users by login hint from `deploy/idp/users.json`; issuer `http://idp:8090`, authorize on `127.0.0.1:18090`) and `control-gate` (`test/e2e/gate`, profile `gate`: every south-bound call through except the event stream). `deploy/build.sh` builds both; `make e2e-up` builds the gate's image.
- **Second configurations** are written by the scenario from the committed file (`deploy/proxy/proxy-edge.e2e-*.yaml`, gitignored, deleted by `e2e-down`) and selected by `E2E_PROXY_EDGE_CONFIG` / `E2E_CONTROL_CONFIG` on a `--force-recreate`.
- **Found 1 — no SSH key for a directory subject.** `subject_keys`' only writer is `seed`. The suite writes the key via `psql` as `seed` would (`registerKey`). A provisioned person can reach the console and cannot open a session.
- **Found 2 — the proxy states its own uid range** (2000000–2999999 by default), overriding `uids.range_*`; the scenario narrows the *proxy's* range. Startup-only config keys equal to the running value report `applied`, so `pending_restart` needs `logging.batch_size: 16`.
- **Found 3 — no stream, no decision.** A proxy is live only while subscribed (nothing writes `LastHeartbeatAt`), so with its stream down authorize is `500 entry-not-live`, not "decided without a hint" (PLAN §5.4, now saying so). The scenario asserts the surviving invariant: no hint, outage never deny.
- **NEXT:** found 1 and found 3 each need a design choice (asked in the PR). When either is fixed, its scenario's assertion changes: `registerKey` goes; `stream_unhealthy_no_hint` asserts every connection decided, no `cache_key`, `countDecisions` +N.

## Details

### Why a spool directory, and not a socket or a route
The prompt fixed the bounds (no route on either listener, nothing matching
`/debug/`, e2e tag only) and suggested a file or socket. A unix socket is a
listener in all but name and would need its own story under PROTOCOL §3's
debug-endpoint rule; a directory binds nothing at all. The cost is polling
(100 ms) and a client: the client is the host binary itself (`e2e-fake`,
intercepted in `main` before `daemon.Main`), so the container needs no shell
tools and the write is atomic (`.tmp` → rename `.req`; the answer `.res` the
same way). One goroutine serves both fakes, so requests apply in the order
written. Each sink call is stamped `UpdatedAt: now`, so the suite's calls are
ordered as it makes them — which is also what makes a re-run re-activate a
person an earlier run deactivated. `prepareExtensions` never calls `Start`,
so a CLI subcommand in the container (`identity connector-put
--directory-claim`) sees the sync registered without competing for the spool.

Action ids are idempotent per tenant for ever, so every id carries `runID`
(`e2e-<unix>`): a second run against a topology left up would otherwise be
handed the first run's results and kill nothing.

### Facts the scenarios rely on (each found by running, not reading)
- An extension's records carry the actor in `attributes.principal_id`
  (`action-handler:<provider>`, `identity-sync:<provider>`); the record's
  `subject` is what was acted on, not who acted.
- A standing denial's explain: `effect: deny`, `rule: ""`,
  `explanation.standing: [<code>]`, and `inputs.standing[0]` whole —
  `code`, `placed_by.principal`, `action_id`, `external_ref`, `reason_code`,
  and `source` on a deactivation.
- The OIDC callback answers `{credential, session: {subject, …}}` and sets
  `hoplock_session`; a refusal is `401` with `parameters.reason`.
- Decision records are written at decide time, so `GET …/sessions/{id}/decisions`
  (200 decided, 404 served from the proxy's cache) needs no wait; `authorize`
  audit records arrive with the proxy's log delivery, so a count is read only
  after a later session's `session_start` has landed (`delivered`).
- `explanation.cache_key` is present exactly when a hint was issued.
- A restart of this server is not a resync: the proxy keeps decisions it
  cached. Invalidate before asserting a fresh decision.
- Recreating proxy-edge loses its log buffer (`/var/lib/hoplock/logbuf` is in
  the container), so `uid_lease_refused` waits for the sessions it reads to be
  delivered before each recreate.

### The console half of the directory scenarios
Proven with a real IdP container rather than another way, because the
property is the federation path's (`f.linked`: a tied connector reaches the
provisioned subject or nobody), and only a real authorization-code round trip
exercises it. The IdP accepts any client id and redirect URI — it is a fixture
— but it does enforce PKCE S256, one-time codes and the redirect URI the code
was issued for, so Control's broker is held to what a real IdP checks.

### Found 3, in full
`fleet.Registry.isLive` is `ProxyIsLive(LastHeartbeatAt within heartbeat_ttl)
OR subscription seen within heartbeat_ttl`. Nothing in production calls
`Registry.Heartbeat` (0061 noted this for relay registrations), so liveness is
the subscription alone, and `EventStreamHealthy` reads that same subscription
with the same TTL. Hence `isLive(entry) ⇔ EventStreamHealthy(entry)`, and
`graph.go` refuses a non-live entry (`NoPathEntryNotLive`). Observed: with
control-gate refusing only `/v1/proxies/proxy-edge/events`, proxy-edge shows
`live: false` within seconds and every authorize is `500`, logged `decision:
no route (entry-not-live)`. M11 holds (outage, never `401`); M9 holds
vacuously. Two ways out, neither this phase's: count the caller's own
authorize as hearing from it (a routing decision: the entry is evidently
alive, but nothing could revoke what it is answered), or a proxy heartbeat in
the contract (upstream, alongside the relay-registration report already
requested). A first attempt that set `fleet.heartbeat_ttl` below the stream's
heartbeat interval hit the same `entry-not-live` — the one TTL bounds both
halves — which is why the gate exists.

### Found 2's consequence for 0061's claim
0061's prompt said "a second, narrower configuration the scenario restarts
this server with". Against the real proxy that is a no-op
(`internal/fleet/uidlease.go`: `RangeMin == 0 && RangeMax == 0` is the only
case that reads the configuration). `deploy/control/control.yaml`'s
`uids.block_size: 8` does apply (the proxy asks no particular count).

### Running it here
This sandbox had no `ssh-keygen` (installed `openssh-client` from Ubuntu's
mirror) and blocked the Debian mirror, so it ran with
`E2E_BASE_IMAGE=ubuntu:26.04`, as 0061's did; CI runs the default. `dockerd`
had to be started by hand.

### Follow-ups
- A key path for directory-provisioned subjects (found 1).
- Whether a proxy without a stream is decided without a hint (found 3), and
  then this scenario's stronger assertion.
