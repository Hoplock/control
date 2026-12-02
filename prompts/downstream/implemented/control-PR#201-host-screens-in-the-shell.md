# control-PR#201 — a host's screens in Control's shell

Queued by [control#201](https://github.com/Hoplock/control/pull/201), Control's
phase 0073. It answers no request: it is the sync a release owes its consumer
when it adds to `server/` (`docs/CROSS-REPO-PROTOCOL.md` §4.1). The
obligations are control#201's `## Cross-repo impact` section's, for
`hoplock/enterprise`. Nothing is owed to `hoplock/proxy`.

```
Read docs/CROSS-REPO-PROTOCOL.md and follow it. You are doing a downstream
sync following https://github.com/Hoplock/control/pull/201. Do not implement any queued prompt in this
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
section: for hoplock/enterprise, from Control's release v0.60.0 — the release
control#201 cuts — and never from Control's main:
(1) The fields. server.Console gains Screens bool: the host's console offers
screens in Control's shell, listed in a manifest it serves as JSON at
/host-console/hoplock/enterprise/screens.json. Refused when Main or Run is
called, before the configuration is read: Screens set and no pattern serving
screens.json. server gains ServeShell(w, r): it answers a request with
Control's shell page, and works only inside the Console.Handler Control
mounted (404 anywhere else) — so Enterprise's history fallback serves it for
each path one of its screens matches, and its own 404 for any other.
(2) The manifest. {"screens": [{"path", "nav", "permission", "module",
"density"}]}: path is under /host-console/hoplock/enterprise/, each segment a
literal or a :param; nav is the screen's navigation entry's catalogue key,
hoplock/enterprise:<key>, optional (a path with a :param has none); permission
is one of Control's (as a host route names one, M15), and an operator who
does not hold it in the tenant in scope is offered no entry and shown the
refusal without the module being loaded; module is a .js/.mjs under the same
prefix, served as text/javascript; density is "compact" or "comfortable"
(default). Control's shell judges each entry and drops one it cannot accept
(outside the prefix, a key not Enterprise's, a permission Control does not
define, a nav entry on a path with a :param), naming the count in its
navigation; a manifest that cannot be loaded lists nothing and is a gap,
never an error page. Entries are not checked at start-up.
(3) The module. Its default export is a React component, which Control's
shell renders in its own chrome with {kit, params}. The kit
(ui/src/host/kit.ts in Control at the pinned version, KIT_VERSION 1) hands it
Control's React and JSX runtime, the component set (ui/src/components/, STATUS
included), useLoad/fromAnswer, the host's catalogue (text/hostText, with ICU
values), Control's locale helpers, the API client (Control's routes by name;
Enterprise's own under /api/v1/hosts/hoplock/enterprise/tenants/{tenant}/ and
/cross-tenant/), the tenant in scope, holds(permission), and links under
either console's prefix. A module carries no React and no components of its
own (M20: one React and one component set on the page); it is built against
the kit's types and gets the implementations at runtime. A module that cannot
be loaded, exports no component or throws is the screen's error state naming
the host, with a retry — never Control's outage. The screen waits for
Enterprise's catalogue, which is a gap above the screen when it fails.
(4) What Enterprise's screens are held to. DESIGN.md §10's checks, over a
registry of Enterprise's own run against its own binary (Control's registry
holds its fixture host's screen the same way: ui/e2e/screens.ts,
host-reviews). Where this repository's plan or prompts describe Enterprise's
screens as unreachable from Control's console, or name Control's 0073 as not
done, they say this, and the phase that builds Enterprise's first screen
declares it in a manifest and builds it against the kit.

Work on the branch this session was given, whatever it is named — if the name
is yours to choose, claude/sync-<short-description>. Commit with the `sync`
scope, and open one PR whose body names the upstream PR, confirms it is merged,
names the request file this sync answers (none: this is a release's sync), and
says how you searched for stale references — the actual grep, not "I looked
carefully".
```
