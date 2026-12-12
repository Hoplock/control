# control-PR#217 — the asker's groups on a grant request

Queued by [control#217](https://github.com/Hoplock/control/pull/217), Control's
phase 0077. It answers `Hoplock/enterprise#101`'s upstream request, item 2, so
it is the sync owed to the repository that asked
(`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5). The obligations are control#217's
`## Cross-repo impact` section's, for `hoplock/enterprise`. Nothing is owed to
`hoplock/proxy`.

```
Read docs/CROSS-REPO-PROTOCOL.md and follow it. You are doing a downstream
sync following https://github.com/Hoplock/control/pull/217. Do not implement any queued prompt in this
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
section: for hoplock/enterprise, from Control's release v0.64.0 — the release
control#217 cuts — and never from Control's main:
(1) The pin, and the shape. ext.GrantRequest.RequestedBy.Groups are the
groups Control held for the person who raised the request, in the request's
tenant, when the request was raised; read from Control's store, never from
the credential; copied from the stored request on every resubmission; and
empty for a machine token, a supervisor's included, and for a subject with
no row in the tenant. Subject.Groups are still read at each submission, so
through the self door the two can differ after a group change. A request
raised before v0.64.0 carries none, on every resubmission. No signature
changed.
(2) Text that says Control passes no groups for the asker is rewritten to
say what is true at each version: none at the current pin, carried from
v0.64.0. That text is E8's sentence on who may ask on someone's behalf, in
docs/PLAN.md. Code comments that describe behaviour at the pin — the asker
comment in internal/approval and the configuration comments on requesters —
change with the pin, in the Enterprise prompt that moves it, and not in this
sync. The sync lands in that prompt the obligations to match a request
raised on someone's behalf by RequestedBy's groups as well as its ID, to
change the tests that hold today's fail-closed answer, and to rewrite those
comments. Whether the self door then matches through RequestedBy rather than
Subject is Enterprise's governance (E8); the sync only names the choice.
(3) Where its text points at
prompts/upstream/queued/enterprise-PR#101-asker-groups-on-a-grant-request.md,
point at prompts/upstream/implemented/, where it is by then.

Work on the branch this session was given, whatever it is named — if the name
is yours to choose, claude/sync-<short-description>. Commit with the `sync`
scope, and open one PR whose body names the upstream PR, confirms it is merged,
names the request file this sync answers
(prompts/upstream/queued/enterprise-PR#101-asker-groups-on-a-grant-request.md,
in this repository), and says how you searched for stale references — the actual
grep, not "I looked carefully".
```
