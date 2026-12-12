# 0078 — Approval rules in the policy bundle

## Read first
- `docs/PROTOCOL.md`: the session workflow. Read §3 on `ext/` as a
  compatibility promise (this phase adds to `ext`, deliberately). Read it also
  on a phase that answers an upstream request owing a sync to the repository
  that asked.
- `docs/PLAN.md` §2:
  - **M10** (grants are policy inputs; "Governance is a seam, not a fork"; a
    pending request is never a decision input). Read it whole: this phase
    revises it in place.
  - **M3** (a closed vocabulary, checked exhaustively at authoring time: a
    group outside `groups:` is a compile error).
  - **M4** (every decision explainable).
  - **M15** (the line is governance and scale, not capability: who may ask and
    who must approve is Enterprise's, and Control states the seam).
  - **M16**: the paragraph on a bundle's `scopes:` section, the declaration
    this phase extends.
  - **M11** (an answer that could not be read is an outage, never a "no").
  - **M5** (nothing here may touch the decision path).
  - **M18** (a bundle is one tenant's).
  - **M21** and **M26** (codes and parameters, never prose; a finding sized by
    the bundle).
  - **M23** (every phase is a release; an addition to `ext` is a MINOR with no
    `### Breaking`).
- `docs/PLAN.md` §3: the `ext`, `internal/policy`, `internal/authoring`,
  `internal/access` and `internal/httpapi/north` bullets. §5.6 (validation, the
  publish-time report and its severities, diff). §6: the `requester` role,
  which holds `grant:request` and no read set. §10's 0012, 0013, 0016, 0019
  and 0065 rows.
- `docs/API-VERSIONING.md`: "What 'additive' means". A new member, a new
  rejection code and a new finding code each move `versions.north_api`.
- Code:
  - `ext/access.go` (whole). `GrantRequest`, `GrantWorkflow`'s doc comment, and
    `ext/policy.go`'s `PolicyBundleRef`, which this phase reuses.
  - `internal/policy/model/bundle.go` (`Bundle.Scopes`, `ScopeDecl`) and
    `parse.go` (`Validate`'s scope checks, `attachScopeLines`). `reject.go`
    (the scope-declaration codes and the English catalogue). `kind.go`
    (`Unanswered`, the model for a closed vocabulary that decodes itself).
    `output.go` (`Duration`).
  - `internal/policy/compile/compile.go`: `checkGroup`.
  - `internal/access/workflow.go`: `request` and `workflowRequest`.
  - `internal/store/types.go`: `GrantRequest`. The `grant_requests` table:
    `internal/store/migrations/0008_access_grants.sql`.
  - `internal/authoring/report.go` (Control's finding codes) and `service.go`
    (`Options`).
  - `internal/httpapi/north/grants.go`: `requestView`, `viewRequest` and both
    doors' handlers.
- `docs/learnings/`: read the summaries. Open these **in full**:
  - `0012-access-grants` (requests, polling, resubmission under one id);
  - `0013-external-access-context` (how `scopes:` was added: its lines, its
    codes);
  - `0016-self-service-grant-requests` (`BreakGlass` copied from the stored
    request, the model this phase follows).

  Read the summaries of `0019`, `0053`, `0065` and `0066`: the console renders
  every policy code from a catalogue, and the visual editor edits the source in
  place.
- In **`hoplock/enterprise`**, read only one section:
  https://github.com/Hoplock/enterprise/pull/101, `## Upstream request`,
  item 1. It is the need this phase answers. Cite its decision by id, never
  restated: **E8**. Item 2 of the same section is a separate request
  (`enterprise-PR#101-asker-groups-on-a-grant-request.md`) and is **not this
  phase**: it is 0077, which runs before this one (see "Out of scope").

## Why this phase exists
`hoplock/enterprise` asked for it, in enterprise#101 (Enterprise's 0003,
approval workflows and JIT access). It is queued as Enterprise's
`prompts/upstream/queued/enterprise-PR#101-approver-rules-in-policy.md`.

Enterprise's `ext.GrantWorkflow` decides each grant request by a rule for its
scope:
- who may ask;
- how many people from which groups must agree;
- how many "no"s deny it;
- whether the holder may answer their own request;
- the longest window an approval grants;
- what a break-glass request gets.

E8 wants those rules authored in the tenant's policy, beside who may reach
what. Control's bundle cannot carry them:
- A scope declaration (`scopes:`) takes `description`, `privileged` and
  `unanswered`, and nothing else.
- The `require-approval` obligation, with `approver_groups`, gates a session,
  not a grant request.
- Nothing hands a workflow the active bundle.

**What downstream cannot do until this lands.** Enterprise reads the rules
from its own configuration section, `enterprise.approvals.rules`, behind one
seam, `approval.RuleSource`. It records on each request which rule decided it
and where that rule came from. So today Enterprise's approval rules:
- are per deployment, not per tenant;
- are not versioned, validated, diffed or activated with the bundle;
- are invisible to anyone reading Control's policy;
- take a restart to change.

## Objective
**A tenant's policy declares, per grant scope, how a registered approval
workflow decides a request for that scope. Control validates the declaration
at publish, versions, diffs and activates it with the bundle, and hands it to
the workflow on `ext.GrantRequest`. The rule comes from the bundle that was
active when Control received the request, named by its version. A
resubmission carries the same rule, so the workflow never reads policy itself.
Control evaluates none of it: deciding is the workflow's (M15).**

The authored shape, in the bundle's own syntax:

```yaml
groups: [sre, dba, payments-leads]
scopes:
  prod-db:
    privileged: true
    approval:
      requesters:            # who may ask, through either door; absent: anyone Control lets ask
        groups: [sre, dba]
        subjects: [u-alice]
      approvals:             # every entry must be met
        - from: {groups: [dba]}
          count: 1
        - from: {groups: [payments-leads], subjects: [u-bob]}
          count: 1
      rejections: 1          # "no"s that deny; absent: 1
      self_approval: false   # absent: false
      max_window: 30m        # longest approved window, from its start; absent: as asked
      break_glass: decide    # decide | approve; absent: decide
```

The shape handed over, in `ext/access.go`:

```go
// GrantRequest gains two members:

	// Policy names the bundle that was active in Tenant when Control
	// received the request (RequestedAt). Version is empty when the tenant
	// had none. It is read from the request Control stored, so a
	// resubmission names the same bundle whatever is active since.
	Policy PolicyBundleRef
	// Approval is the rule Policy declares for Scope.Name: nil when that
	// bundle declares none, or when no bundle was active. Copied from the
	// stored request, like Policy. Control evaluates none of it, and a
	// workflow decides what a nil rule means.
	Approval *GrantApprovalRule

// GrantApprovalRule is what a tenant's policy says about deciding a request
// for one grant scope (the `approval` of a `scopes:` declaration). Control
// validates it when the bundle is published and evaluates none of it: who may
// ask and who must approve is the workflow's to decide (M15). These are the
// meanings a workflow honours, so that one policy reads the same under any
// workflow.
type GrantApprovalRule struct {
	// Requesters may raise a request for the scope, through either door.
	// They are matched against RequestedBy, by its ID or by one of its
	// Groups. An empty one names anyone Control let ask.
	Requesters GrantPrincipals
	// Approvals must all be met. Each needs Count distinct approvers who
	// match its From, and one person fills one seat across all of them,
	// however many From they match. It is never empty.
	Approvals []GrantApprovalRequirement
	// Rejections is how many "no"s deny the request. It is at least 1.
	Rejections int
	// SelfApproval lets the request's Subject, or its RequestedBy, answer
	// it. Without it, such an answer does not count.
	SelfApproval bool
	// MaxWindow is the longest window an approval grants, measured from the
	// requested window's start. Zero approves the window as asked. (Control
	// already clamps any approval to the window asked for.)
	MaxWindow time.Duration
	// BreakGlass is what a request whose BreakGlass is true meets.
	BreakGlass GrantBreakGlass
}

// GrantPrincipals names people by group or by subject ID. Either matches.
type GrantPrincipals struct {
	Groups   []string
	Subjects []string
}

// GrantApprovalRequirement is Count distinct approvers from From.
type GrantApprovalRequirement struct {
	From  GrantPrincipals
	Count int
}

// GrantBreakGlass is a closed enum, with String() rendering `decide` and
// `approve`.
type GrantBreakGlass int

const (
	// GrantBreakGlassDecide decides a break-glass request like any other.
	GrantBreakGlassDecide GrantBreakGlass = iota
	// GrantBreakGlassApprove approves it without waiting for approvers. The
	// workflow records that it did, so it can be reviewed afterwards.
	GrantBreakGlassApprove
)
```

These are additions to a struct and new types, so `apidiff` must see them as
compatible. If it does not, stop and say so: that would be a MINOR with
`### Breaking`, and it needs the user.

### What placing it settled, that the request could not see
1. **It is a scope declaration, not a new section and not an obligation.** M16
   made `scopes:` "what the policy holds about a grant scope beyond the rules
   that match it". A request is a request for a scope (M10), so the rule for
   deciding one belongs on the same declaration. The `require-approval`
   obligation is unchanged: it gates a session, at decision time. The two never
   meet.
2. **Simulation and explain see decisions, and an approval rule decides no
   decision.** A pending request is never a decision input (M10). The grant an
   approval produces is read like any other (`PolicyGrant` has no branch on
   origin). So dry-run, replay and explain stay exactly as they are, and this
   is **not** a gap in them. What this phase makes visible instead:
   - the rule is validated, reported, diffed and activated with the bundle;
   - each request records the bundle version and the rule it was raised
     under, on the administrator's read and on its audit record.

   Evaluating a candidate's rule against a request ("who could approve
   this?") would be Control deciding governance (M15). It is out of scope. If
   Enterprise needs it, that is a request of its own.
3. **The version is the bundle's, and the rule is a snapshot.**
   - `ext.PolicyBundleRef` already names a bundle version as a string: the
     stored `int64`, rendered as `strconv.FormatInt` renders it for a
     validator. It is reused here, not a second type.
   - The request row keeps the rule it was raised under as JSON. It never
     re-parses an old version, because a later compiler may refuse a source an
     earlier one accepted, and the rule a pending request is decided under
     must not be lost to that.
4. **The rule is read in the request's own transaction, not from the decision
   path's cache.** `internal/decision`'s program cache is up to
   `DefaultRefreshInterval` stale, and it is the hot path (M5). A request is
   human-scale. So `internal/access` reads the active bundle in the transaction
   that inserts the request, which makes "active when Control received it"
   exact.
5. **A source that cannot be read is an outage, never "no rule" (M11).** If the
   active bundle does not parse, the request is refused as an outage, `5xx`,
   and nothing is stored. A nil `Approval` would let a workflow fall back to a
   laxer rule.
6. **Without a registered workflow the declaration is inert, and the author is
   told.** With no workflow, an administrator creates grants directly (M10), so
   nothing reads the rule. The publish-time report says so as **advice**, one
   finding per scope that declares an approval. That way nobody publishes
   rules believing they are enforced.
7. **Groups are vocabulary.** A group named in `requesters` or `from` that is
   not in the bundle's `groups:` list is a compile error, exactly as in a rule
   (M3): a typo would otherwise be an approver who can never approve.
8. **Per tenant, and without a restart, by construction.** A bundle is one
   tenant's (M18). Activating one moves the pointer. The next request reads
   the new rule, and a request already raised keeps the rule it was raised
   under.
9. **The requester's own door does not show the rule.** The `requester` role
   holds `grant:request` and no read set (§6), and the policy is
   `policy:read`'s. So `policy_version` and `approval` appear on the
   administrator's request reads (`grant:read`), and the `…/me/grant-requests`
   views leave both out.

## In scope
- **`internal/policy/model`:**
  - `ScopeDecl.Approval *ApprovalDecl` (`yaml:"approval,omitempty"`), with
    `ApprovalDecl`, `Principals` and `ApprovalRequirement` as authored above.
    `max_window` is the model's `Duration`.
  - `BreakGlass`: a string kind decoding the closed vocabulary `decide` |
    `approve`, as `Unanswered` does. Add a `VocabularyBreakGlass`, so a value
    outside it is `policy.value_unknown` naming that vocabulary, and the
    console's generated vocabulary file carries it.
  - The scope's `line` is the line every rejection about its approval is
    placed at, with no rule.
- **Rejections (M21).** New scope-declaration codes, each with typed parameters
  and an English entry in `reject.go`'s catalogue:
  - `scope.approval_approvals_missing` `{scope}`: an `approval` with no
    `approvals` entry. Nobody could approve under it, so it would deny every
    request. The fix is to omit `approval`.
  - `scope.approval_count_invalid` `{scope, index}`: a `count` below 1.
  - `scope.approval_from_empty` `{scope, index}`: a `from` naming nobody.
  - `scope.approval_count_unreachable` `{scope, index, count, subjects}`: a
    `from` naming subjects only, and fewer distinct subjects than `count`.
  - `scope.approval_rejections_invalid` `{scope}`: a `rejections` below 0.
    Absent and `0` both mean 1.
  - `scope.approval_max_window_invalid` `{scope}`: a negative `max_window`.
  - `scope.approval_unknown_group` `{scope, group}`: a group outside `groups:`,
    checked in the compiler beside `checkGroup`, so groups are checked in one
    place.

  The shape codes sit in `(*Bundle).Validate`, beside the two scope checks
  already there.
- **`ext`:** `GrantRequest.Policy`, `GrantRequest.Approval`,
  `GrantApprovalRule`, `GrantPrincipals`, `GrantApprovalRequirement` and
  `GrantBreakGlass`, exactly as above. `GrantWorkflow`'s doc comment gains one
  paragraph: where the rule comes from, that a resubmission carries the same
  one, and that Control evaluates none of it.
- **Store.**
  - Migration `0028_grant_request_policy.sql` (the next number; 0077 adds
    `0027`). It adds three NULL columns to `grant_requests`:
    - `policy_version bigint`: NULL when no bundle was active;
    - `policy_digest text`;
    - `approval_rule jsonb`: NULL when the bundle declared none.
  - It is forward-only, and nothing is backfilled: a request raised before it
    names no bundle, which is true.
  - `store.GrantRequest` gains `PolicyVersion int64`, `PolicyDigest string`
    and `Approval *GrantApprovalRule`. That is a store-side type with JSON
    tags, as every row has its own, converted in `internal/access`.
- **`internal/access`:**
  - `request` reads `tx.PolicyBundles().GetActive` in the transaction that
    inserts the request. Not found is a zero ref and a nil rule.
  - It parses the source with `model.Parse` and takes
    `Scopes[spec.Scope.Name].Approval`.
  - It resolves the defaults (`rejections` 1, `break_glass` decide) and stores
    the result on the row.
  - A parse failure is an outage (point 5).
  - `workflowRequest` copies `Policy` (with `Tenant`) and `Approval` from the
    stored row, as it copies `BreakGlass`.
- **Audit.** The `grant.requested` operator record gains the attribute
  `grant_request_policy_version`, absent when no bundle was active. A new
  attribute key moves nothing (`docs/API-VERSIONING.md`).
- **`internal/authoring`:**
  - `Options` gains `GrantWorkflow bool`, which `internal/daemon` sets from the
    sealed registry.
  - Control's own checks add the advice `grant.approval_without_workflow`
    `{scope}`, one per scope declaring an approval while no workflow is
    registered. Its id is the code and the scope, it names no rule, and it is
    placed at no line.
  - The diff needs no change: it already lists `scopes` under `document` when
    a declaration differs. A test holds that an approval-only change is
    listed.
- **North-bound.**
  - `requestView` gains `policy_version` (absent when none) and `approval` (the
    rule in the bundle's own key names, absent when none), each `since` the
    next version.
  - Both are left out of every `…/me/grant-requests` answer (point 9).
  - `versions.north_api` moves by one, to `10` today, for the two members, the
    seven rejection codes and the finding. `north_api_min` stays.
  - A client of an older version is served as `docs/API-VERSIONING.md` says:
    - a request without either member exactly as before, and one carrying
      either `500 api_version_unexpressible`;
    - the new codes as they stand, which is why the version moves (version
      6's precedent). A client of `7` or older gets them as
      `internal/httpapi/north/policycodes.go` serves every code to it.
  - Add the version's row to `docs/API-VERSIONING.md`'s table.
- **Console catalogue only.**
  - Add a sentence per new code to `ui/src/locales/en.json` and
    `ui/src/screens/policyCodes.ts`.
  - Regenerate `ui/test/policy-codes.json` and
    `ui/src/screens/policyVocabulary.json` with the two commands in
    `internal/authoring`'s console tests, and rebuild the embedded console as
    the Makefile does.
  - No screen changes. The visual editor reads a `scopes:` declaration by its
    name only (`visualOf`, `ui/src/screens/policyDocument.ts`) and edits the
    source in place, so an `approval` inside one is kept. A rejection with no
    rule heads its document-level list.
    Per `docs/PROTOCOL.md` §8, the PR shows the policy screen with one approval
    rejection, light and dark.

## Out of scope
- **The asker's groups** (`RequestedBy.Groups`). That is the other request
  from enterprise#101, and 0077 fills them before this phase runs: the groups
  Control held for the person who asked, snapshotted on the request, and none
  for a machine token. So a group in `requesters` matches through either door
  from this phase's first release, and the `ext` comment's "by one of its
  Groups" is true as written. Nothing here changes how they are read.
- **A default rule** for every scope the bundle declares no approval for.
  Enterprise's configuration has one (`*`). A nil `Approval` is the workflow's
  to answer (E8), and a bundle's scopes are keyed by name. If Enterprise needs
  a policy-side default, it raises it.
- **Rules conditional on a scope's selector** (hostnames, labels, zones). A
  rule is per scope name, as `grant.scopes` matches.
- **Control evaluating any of it**: refusing a request whose asker
  `requesters` does not name, counting approvals, or simulating a request
  against a candidate. That is the workflow's job (M15, point 2).
- **Explain, dry-run and replay.** They are unchanged (point 2).
- **The `require-approval` obligation.** It is unchanged.
- Any change to the contract. None is needed: this is north-bound and `ext`
  only.

## Acceptance criteria
- A bundle with the example above uploads, activates and diffs. Removing
  `approval` from it, or changing one `count`, lists `scopes` under the diff's
  `document`.
- Each rejection code is produced by a source that has exactly that fault. It
  sits at the scope's line, with no rule, its parameters as listed, and
  `policy.value_unknown` naming `break_glass` for `break_glass: always`.
- An administrator's create and a requester's own request, in a tenant whose
  active bundle declares the example for `prod-db`, each reach the workflow
  with `Policy.Version` equal to that version, `Policy.Digest` its digest,
  `Policy.Tenant` the tenant, and `Approval` equal to the rule with
  `Rejections: 1` and `MaxWindow: 30*time.Minute`.
- A scope the bundle does not declare, a declaration without `approval`, and
  a tenant with no active bundle each reach the workflow with a nil `Approval`.
  The first two carry the version, and the third an empty one.
- **The snapshot holds.** Raise a request whose `Submit` fails as an outage.
  Activate a bundle that changes the rule. When the poller resubmits under the
  same `RequestID`, the resubmission carries the **first** version and rule.
- **An active bundle that does not parse** (written to the store directly)
  makes a create answer `5xx`. It stores no request and calls no workflow.
- **The publish-time report.** With no workflow registered, it lists
  `grant.approval_without_workflow` once per declaring scope, as advice: it
  blocks nothing and needs no acceptance. With one registered, it lists none.
- **`GET …/grant-requests/{id}`** (`grant:read`) answers `policy_version` and
  `approval` at the new version.
  - A client declaring `9` reading such a request is `500
    api_version_unexpressible`.
  - A client declaring `9` reading a request with neither member is served
    byte-for-byte as before.
  - `GET …/me/grant-requests/{id}` answers neither, at any version.
- The `grant.requested` record carries `grant_request_policy_version` when a
  bundle was active.
- `make release-check` reports compatible additions to `ext` and no
  `### Breaking`. `make contract-check` passes, with the contract untouched.
- The console's codes and vocabulary tests pass on the regenerated files, and
  `ui`'s own tests pass.
- `go build ./...`, `go vet ./...`, `go test ./...` (with `HOPLOCK_TEST_DSN`),
  `golangci-lint run` and `make conform` pass. The import-graph tests (M15) are
  unchanged and pass.

## Definition of Done & hand-off
Follow `docs/PROTOCOL.md`. Move this prompt to `implemented/` and add
`docs/learnings/0078-approval-rules-in-policy-learnings.md`. Its summary says:
- `scopes.<name>.approval` is validated at publish, and is inert without a
  workflow, which the report says;
- a request records the active bundle's version and the rule, snapshotted,
  read in its own transaction;
- `ext.GrantRequest.Policy` and `.Approval` carry them, and a resubmission
  carries the same;
- `north_api` moved by one.

**Plan.** Revise in place:
- M10's "Governance is a seam" paragraph: the policy declares the rule, and
  Control hands it over and evaluates none of it;
- M16's sentence listing what a `scopes:` declaration takes;
- §5.6 (the new codes and the advice);
- §3's `ext`, `internal/policy`, `internal/access` and `internal/authoring`
  bullets;
- this phase's §10 row, marked built.

No decision is added, amended or withdrawn. If you find this needs one, stop
and ask.

**Release.** Every phase is a release (M23): the next MINOR after the latest
tag, which `make release-check` names. The entry says what a host can now do:
- read, on every `ext.GrantRequest`, the bundle version active when Control
  received it, and the approval rule that bundle declares for the scope;
- rely on a resubmission carrying the same.

It also says that a tenant's policy can now declare those rules, validated at
publish, and that `north_api` moved, and why.

**Cross-repo.** This phase answers an upstream request and changes `ext`, a
shared surface. So it **owes a downstream sync to every consuming repository
once merged, including `hoplock/enterprise`, the one that raised the
request**. That one is the easiest to forget, because it is already waiting
(`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5, "The PR that answers an upstream
request is not a sync").

Under `## Cross-repo impact` the PR states the obligations below for
`hoplock/enterprise`, and its queued `prompts/downstream/queued/control-PR#<n>-….md`
carries them. They take effect from the release this phase cuts, never from
`main`:

1. **The pin, and the shape:**
   - `ext.GrantRequest.Policy` and `.Approval`;
   - `ext.GrantApprovalRule` and its meanings;
   - that a nil rule is the workflow's to answer;
   - that Control evaluates none of it;
   - that the requester's own door does not show the rule.
2. **Text that says Control's policy cannot carry approval rules is
   rewritten** to say it can from this release:
   - E8's paragraph on `approval.RuleSource`;
   - `RuleSource`'s doc comment, and the `enterprise.approvals.rules` section's
     description.

   Then land, in the Enterprise prompt that will implement it, the obligation
   to add a policy-backed `RuleSource` reading `GrantRequest.Approval`, which
   records the bundle version as the rule's source. That prompt decides what
   becomes of `enterprise.approvals.rules` when a request carries no rule. It
   is Enterprise's governance (E8), and the sync only names it. The sync
   changes no behaviour (§3.1).
3. **References to
   `prompts/upstream/queued/enterprise-PR#101-approver-rules-in-policy.md`**
   point at `prompts/upstream/implemented/`, where the file is by then.

`hoplock/proxy`: none. No contract change, and the proxy cites none of
Control's queued phases.
