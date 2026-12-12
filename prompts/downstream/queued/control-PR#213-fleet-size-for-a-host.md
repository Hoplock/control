# control-PR#213 — a host reads how many proxies are enrolled

Queued by [control#213](https://github.com/Hoplock/control/pull/213), Control's
phase 0076. It answers `Hoplock/enterprise#100`'s upstream request, so it is
the sync owed to the repository that asked (`docs/CROSS-REPO-PROTOCOL.md`
§4.1, §5). The obligations are control#213's `## Cross-repo impact`
section's, for `hoplock/enterprise`. Nothing is owed to `hoplock/proxy`.

```
Read docs/CROSS-REPO-PROTOCOL.md and follow it. You are doing a downstream
sync following https://github.com/Hoplock/control/pull/213. Do not implement any queued prompt in this
session.

Before anything else, confirm that upstream change is MERGED; if it is not,
stop and say so (§2). Then update this repository's prompts, plan, and
protocol so the next session builds against what is now true.

A sync changes text, not behaviour: it implements, enforces, and vendors
nothing, hand-edits no vendored artifact, and adds, renames, or renumbers no
prompt. Land each obligation in the prompt that will implement it, not only in
the plan. If the work seems to need something the upstream repository does not
have, that is §3.2 — never approximate it, and do not stop at telling me: name
the exact shape and queue the "Upstream request" kickoff from docs/KICKOFF.md,
filled in, in this repository's prompts/upstream/queued/ (§4.3).

The obligations to land are in the upstream PR's "## Cross-repo impact"
section: for hoplock/enterprise, from Control's release v0.63.0 — the release
control#213 cuts — and never from Control's main:
(1) The pin, and the shape. server.ReadFleetSize(ctx) returns a
server.FleetSize (Total, ByTenant — never nil, a tenant with none enrolled
absent — and ObservedAt, never older than instance.health_interval).
"Enrolled" is the enrollment state, exactly the fleet summary's enrolled on
GET …/instance/health: pending and revoked are not counted, stale and
never-reporting proxies are. It answers inside a host route and inside
Control's calls into a registered ext.ReportProvider for exactly the tenants
that request covers (Caller.Tenant, or Caller.Tenants on a cross-tenant
read); and on the context server.Options.Started is handed, and every
context derived from it, for every tenant, until the daemon stops.
Everywhere else — HostConfig, a subcommand, a context Control did not hand
out, Started's context once the daemon stopped — it returns
server.ErrNoFleetSize; a count that cannot be made is an error wrapping why,
never a zero count. On a tenant route the count is the caller's tenant's,
never the deployment's, so a deployment-scoped limit's usage shown on that
route (GET /api/v1/hosts/hoplock/enterprise/tenants/{tenant}/license) is
the tenant's share unless Enterprise chooses otherwise; that choice is its
governance (E11), and Control hands it nothing to make it with. The
deployment-wide count is read on Started's context, or on a cross-tenant
read covering every tenant. Options.Started is func(ctx context.Context),
called once by the daemon and never by a subcommand, after the registry is
sealed and Control's own start-ups and before either listener opens; it
must return promptly and start its own goroutines on ctx; one that panics
or has not returned in 30 seconds is logged at ERROR (host_started_failed)
and Control serves regardless. Setting Started requires Provider. ext and
the north-bound version (9, north_api_min 1) are unchanged.
(2) Text that says Control exposes no count is rewritten to say the seam
can be wired from this release: its PLAN §5 "Entitlements" bullet ("Usage
is read through licence.Counter, which nothing implements until Control
gives a host a count of its fleet"); docs/LICENSING.md ("Today the binary
cannot count proxies…"); and the Enterprise prompt that will implement it
gains the obligations to wire licence.Counter through ReadFleetSize — so
Gate.Usage reports the proxies limit's usage rather than "used": null —
and to start the daily enterprise_licence_reminder from Options.Started
rather than from its own reading of the command line.
(3) Where its text points at
prompts/upstream/queued/enterprise-PR#100-fleet-count-for-a-host.md, point
at prompts/upstream/implemented/, where it is by then.

Work on the branch this session was given, whatever it is named — if the name
is yours to choose, claude/sync-<short-description>. Commit with the `sync`
scope, and open one PR whose body names the upstream PR, confirms it is merged,
names the request file this sync answers
(prompts/upstream/queued/enterprise-PR#100-fleet-count-for-a-host.md, in this
repository), and says how you searched for stale references — the actual
grep, not "I looked carefully".
```
