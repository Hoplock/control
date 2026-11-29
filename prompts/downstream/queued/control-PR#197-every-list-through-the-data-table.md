# control-PR#197 — every list through the data table

Queued by [control#197](https://github.com/Hoplock/control/pull/197), Control's
phase 0071, released as `v0.58.0`. It draws the console's last seven
screen-local tables as the data table and gives the data table three members a
host's screens may use. `ext`, `server`, the contract, the north-bound API
version and the cross-repo protocol are untouched. The obligations are its
`## Cross-repo impact` section's, for `hoplock/enterprise`.

```
Read docs/CROSS-REPO-PROTOCOL.md and follow it. You are doing a downstream
sync following https://github.com/Hoplock/control/pull/197. Do not implement any queued prompt in this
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
section: for hoplock/enterprise, every one from v0.58.0 and never from main —
(1) its pin, and what its binary now serves: Control's console draws the
Deployment view's nodes, Fleet's algorithms levels and each build's profiles,
a floor finding's targets and a ban's proxies, a policy replay's flips and
the runbook's sessions as the data table, in the operator's density, with
the sticky header and pinned first column; what each lists is unchanged. No
migration, no route, north-bound API version unchanged, `ext` and `server`
untouched;
(2) Enterprise's screens build from Control's component set (Control's M20,
0050), and the data table's contract (ui/src/components/DataTable.tsx,
Control's ui/DESIGN.md §7) gains three optional members: `rowData(row)`, a
row's own data-* attributes beside the data-row key every row carries (it
never replaces the key), for the checks that select a row; `inset`, the
form with no toolbar for a list set inside a card or a panel, which takes
neither `partialNote` nor `onHidden` (a type error); and a column's `wrap`,
for long values that wrap rather than widen the table. A table that names
none is unchanged. Control's consistency check (DESIGN.md §10.10) now allows
no <table> outside the set but its one chart, so where Enterprise's plan or
prompts have a screen draw a table of its own — inside a card or anywhere —
they should name the data table (`inset` inside a card) and select its rows
through `rowData`, and its own check over its registry should hold the same.
No citation of Control's numbers moves; nothing was renumbered.

Work on the branch this session was given, whatever it is named — if the name
is yours to choose, claude/sync-<short-description>. Commit with the `sync`
scope, and open one PR whose body names the upstream PR, confirms it is merged,
names the request file this sync answers, and says how you searched for stale
references — the actual grep, not "I looked carefully".
```
