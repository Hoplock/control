# control-PR#209 — a host's screen declares its API version through the kit

Queued by [control#209](https://github.com/Hoplock/control/pull/209), Control's
phase 0075. It answers `Hoplock/enterprise#97`'s upstream request (item 1), so
it is the sync owed to the repository that asked
(`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5). The obligations are control#209's
`## Cross-repo impact` section's, for `hoplock/enterprise`. Nothing is owed to
`hoplock/proxy`.

```
Read docs/CROSS-REPO-PROTOCOL.md and follow it. You are doing a downstream
sync following https://github.com/Hoplock/control/pull/209. Do not implement any queued prompt in this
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
section: for hoplock/enterprise, from Control's release v0.62.0 — the release
control#209 cuts — and never from Control's main:
(1) The pin, and what the kit now does. Call (ui/src/api/client.ts) gains
apiVersion?: number, sent as Hoplock-Api-Version on every kit.api path —
kit.api.call, kit.api.tenant, kit.api.crossTenant — and on
kit.api.client.download; a call that declares nothing sends none, and a
value that is not an integer of at least 1 throws before any request. A
version outside the server's range is the screen's own refusal, 400
api_version_unsupported with min and max, returned as refused (M11) and
shown by the component set with that code's sentence. Enterprise's own
routes under /api/v1/hosts/hoplock/enterprise/ negotiate the header in the
same middleware as Control's, before its handler runs; the number versions
what Control writes there (its envelope, its refusals), never Enterprise's
own answer body. KIT_VERSION is still 1, and the north-bound version is
still 9 (north_api_min 1).
(2) Its PLAN §3 (the version bullet, which says the kit cannot declare) and
its 0016 ("Every call declares Hoplock-Api-Version", the acceptance
criterion on what each call names, and the DoD's "whether the kit at the
pin sends it") rewritten to say that from this release the seam is wired:
it passes the version as apiVersion, the test asserts the header each call
SENDS, and the "unwired" wording and the instruction to report the header
unsent go — while the rule against a fetch of its own stands, now because
the kit sends what it needed.
(3) Where they point at
prompts/upstream/queued/enterprise-PR#97-host-screen-api-version.md, point
at prompts/upstream/implemented/, where it is by then.

Work on the branch this session was given, whatever it is named — if the name
is yours to choose, claude/sync-<short-description>. Commit with the `sync`
scope, and open one PR whose body names the upstream PR, confirms it is merged,
names the request file this sync answers
(prompts/upstream/queued/enterprise-PR#97-host-screen-api-version.md, in this
repository), and says how you searched for stale references — the actual
grep, not "I looked carefully".
```
