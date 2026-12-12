# 0077 — The asker's groups on a grant request

> **Where it sits.** First in the queue, before 0078 (approval rules in the
> policy bundle). It depends only on built phases: 0011 (subjects, groups, the
> north-bound principal), 0012 (requests and the workflow seam), 0016 (the
> requester's own door, and `BreakGlass` copied from the stored request, the
> model this phase follows) and 0018 (a session covers the one tenant it signed
> in through). 0078 defines its `requesters` rule as matching `RequestedBy`
> "by its ID or by one of its Groups", and this phase is what fills those
> groups. Landing it first means that rule works through both doors from its
> first release. Both phases answer `hoplock/enterprise`, which is waiting on
> each, and this one is small.

## Read first
- `docs/PROTOCOL.md`: the session workflow. Read §3 on `ext/` as a
  compatibility promise. This phase changes what an `ext` field carries, and
  no signature. Read it also on a phase that answers an upstream request owing
  a sync to the repository that asked.
- `docs/PLAN.md` §2:
  - **M10** (grants are policy inputs). Read "Governance is a seam, not a
    fork" whole: the two doors, and what the workflow is told about who asked.
    This phase revises that paragraph in place.
  - **M7** (identity is federated): a subject's groups are read from this
    server's store and never from a credential, and break-glass is asserted,
    never inferred.
  - **M15** (who may ask is Enterprise's to decide; Control states the seam
    and evaluates none of it).
  - **M18** (tenancy is resolved from the caller): the groups are the request
    tenant's, never another's.
  - **M11** (a read that fails is an outage, never "no groups").
  - **M23** (every phase is a release). A change to what an `ext` field
    carries, with no signature change, is a MINOR with no `### Breaking`.
- `docs/PLAN.md` §3: the `internal/access` bullet. §6: "Users, groups, roles
  and RBAC (M7, M18)". Read it for the `AccessSelf` class and why a machine
  token has no own records. §10's 0011, 0012, 0016 and 0018 rows.
- Code:
  - `ext/access.go`: `GrantRequest` (`RequestedBy`, `BreakGlass`), and
    `GrantWorkflow`'s doc comment on the two doors. `ext/types.go`: `Subject`.
  - `internal/access/workflow.go`: `request` (the transaction that inserts a
    request) and `workflowRequest` (how `Subject`'s groups are read, and how
    `RequestedBy` is built today). `internal/access/events.go`: `Actor` and
    `grantActor`.
  - `internal/store/types.go`: `GrantRequest`, `GrantActor` and `Subject`.
    `internal/store/grants.go`: a request's insert and scan. The table:
    `internal/store/migrations/0008_access_grants.sql`.
  - `internal/identity/federation.go`: `Authenticate`. A session's groups are
    read there from the subject row, never from the credential.
  - `internal/httpapi/north/grants.go`: `actorFrom` and `selfActor`.
- `docs/learnings/`: read the summaries. Open these **in full**:
  - `0012-access-grants` (the workflow contract, and resubmission under one
    id);
  - `0016-self-service-grant-requests` (`BreakGlass` copied from the stored
    request, the model this phase follows).
- In **`hoplock/enterprise`**, read only one section:
  https://github.com/Hoplock/enterprise/pull/101, `## Upstream request`,
  item 2. It is the need this phase answers. Cite its decision by id, never
  restated: **E8**. Item 1 of the same section is a separate request
  (`enterprise-PR#101-approver-rules-in-policy.md`) and is **not this phase**:
  it is 0078, which runs after this one.

## Why this phase exists
`hoplock/enterprise` asked for it, in enterprise#101 (Enterprise's 0003,
approval workflows and JIT access). It is queued as Enterprise's
`prompts/upstream/queued/enterprise-PR#101-asker-groups-on-a-grant-request.md`.

Enterprise's `ext.GrantWorkflow` applies a rule for "who may ask" to every
request, through both of Control's doors (E8). It matches the asker by
subject ID or by group. Control cannot give it the groups:
- `workflowRequest` builds `RequestedBy` from an ID alone: the subject's for a
  person, the credential's for a machine token. Its `Groups` is always empty.
- `Subject` does carry groups: `workflowRequest` reads the holder's subject
  row each time it submits.
- Through the requester's own door the asker is the holder, so Enterprise
  matches on `Subject` and gets the groups that way.
- Through an administrator's create, the asker is somebody else, and nothing
  carries their groups.

**What downstream cannot do until this lands.** A rule that names groups
refuses every request raised on someone's behalf, failing closed. Only an
asker named by subject or token ID may raise one. So a rule cannot say "the
on-call administrators may raise requests for others": each administrator has
to be named one by one, and kept in step with the group by hand.

## Objective
**For a request raised with a credential that has a person behind it,
`ext.GrantRequest.RequestedBy.Groups` carries the groups Control held for that
person, in the request's tenant, when the request was raised. Control reads
them from its own store in the transaction that inserts the request, and keeps
them on the request. Every submission of the request, a resubmission
included, carries those same groups. For a machine token they are empty.
Control evaluates none of it: who may ask is the workflow's to decide (M15).**

No `ext` signature changes: `RequestedBy` is already an `ext.Subject`, which
has `Groups`. What changes is what the field carries, and its doc comment says
so. In `ext/access.go`, `RequestedBy`'s comment becomes:

```go
	// RequestedBy is the subject that submitted the request, which is not
	// always Subject: an operator may request on someone's behalf. When a
	// requester asked for themselves, the two are one person.
	//
	// For a credential with a person behind it, ID is that person's subject
	// ID, and Groups are the groups Control held for them in Tenant when it
	// received the request. They are read from Control's own store, never
	// from the credential (M7), and copied from the request Control stored,
	// so a resubmission carries the same groups whatever has changed since.
	// A machine token has no person behind it: ID is the credential's, and
	// Groups is empty.
	//
	// Subject's Groups, by contrast, are read each time the request is
	// submitted. Through the requester's own door the two describe one
	// person, and they differ only when that person's groups changed between
	// the request and a resubmission.
	RequestedBy Subject
```

`GrantWorkflow`'s doc comment on the two doors gains one sentence: through
either door, `RequestedBy.Groups` are the asker's groups when the request was
raised, so a workflow can apply one "who may ask" rule to both. The sentence
"A workflow tells the two apart by comparing Subject and RequestedBy, never by
another field" stays exactly as it is.

### What placing it settled, that the request could not see
1. **The groups come from the subject row, not from the credential or the
   actor.** `request` reads the asker's row in the request's tenant inside the
   transaction that inserts the request. It is the same row two other reads
   already use: `Authenticate` gives a session its groups from it, and
   `workflowRequest` gives `Subject` its groups from it (M7). So "the groups
   Control holds" has one source. It is not taken from the authenticated
   principal: `access.Actor` stays as it is, and no caller of the grant
   service gains a member to fill.
2. **A snapshot, as asked.** "Who may ask" is a fact about the moment of
   asking. When the poller resubmits a request after an outage, it has no
   actor. And `Submit` is idempotent on `RequestID`, so what it is handed must
   not drift between submissions. So the groups are kept on the request row
   and copied on every submission, as `BreakGlass` is (0016).

   `Subject`'s groups stay read at each submission. Changing that was not
   asked, and it would change what every workflow sees today. The `ext`
   comment states the difference, so that nobody has to discover it.
3. **The request's tenant (M18).** A session covers the one tenant it signed
   in through (0018). So the row read is the one that session's groups came
   from, and a group from another tenant's vocabulary never reaches a
   workflow.
4. **No person, no groups.** A machine token has no subject, so its
   `RequestedBy.Groups` is empty. That holds for a supervisor's token that
   names a supervising operator too (0048): `Actor.ActingOperator` is written
   on the records and is never matched or decided on, so no row is read for
   it.
5. **A subject with no row has no groups. A read that fails is an outage
   (M11).**
   - No row is what `workflowRequest` already does for a holder who never
     signed in. A workflow matching on a group then finds no match, which
     fails closed.
   - Any other error from the read fails the transaction. Nothing is stored,
     the workflow is not called, and the create answers `5xx`, as every store
     failure on that path does. A request handed over with empty groups
     because a read failed would look like an asker who belongs to nothing.
6. **Nothing is backfilled.** A request raised before this phase's migration
   carries no groups, and is resubmitted exactly as it was first submitted,
   so a workflow's answer to it does not change. Backfilling would write
   today's groups as though they were the groups held then.
7. **Only the workflow is handed them.** Nothing outside `ext` changes:
   - the north-bound request reads, on both doors;
   - the notification attributes;
   - the `grant.requested` audit record.

   So `versions.north_api` does not move. A workflow is handed the request as
   Control submitted it, so the evidence of what its rule matched can live
   with whatever decided. If an operator needs to see an asker's groups on
   Control's read, that is a request of its own.

## In scope
- **`ext`:** `RequestedBy`'s doc comment as above, and the one sentence in
  `GrantWorkflow`'s doc comment. No type, field or signature changes.
- **Store:**
  - Migration `0027_grant_request_requested_by_groups.sql`, the next number.
    It adds one column to `grant_requests`:
    `requested_by_groups text[] NOT NULL DEFAULT '{}'`. It is forward-only, and
    its comment says why nothing is backfilled (point 6).
  - `store.GrantRequest` gains `RequestedByGroups []string`, written by the
    request's insert and read by every scan of a request.
  - It goes on `GrantRequest` and **not** on `GrantActor`. `GrantActor` is
    also a grant's creator and revoker, and neither needs groups. Adding them
    there would add columns to `grants` for nothing.
- **`internal/access`:**
  - `request`: inside the `InTx` that inserts the request, and before the
    insert, when `req.RequestedBy.Subject` is not empty, read
    `tx.Subjects().Get(ctx, tenant, req.RequestedBy.Subject)`.
    - Found: `req.RequestedByGroups` is a copy of the row's `Groups`.
    - Not found: none.
    - Any other error is returned from the transaction (point 5).
  - `workflowRequest`: `RequestedBy.Groups` is the stored row's
    `RequestedByGroups`, set only when `req.RequestedBy.Subject` is not empty.
    So a machine token's request carries none by construction, whatever the
    row holds.
- **Tests:**
  - Tests that compare a whole `RequestedBy` now include its `Groups`.
  - The store fixture (`internal/store/storetest`) writes and reads the column.

## Out of scope
- **Approval rules in the policy bundle** (`ext.GrantRequest.Policy`,
  `.Approval`). That is enterprise#101's other request: 0078, which runs next.
- **Snapshotting `Subject`'s groups.** They stay read at each submission
  (point 2).
- **`RequestedBy`'s `Username` and `ExternalID`.** They stay unset, as today.
- **Showing the asker's groups** on a north-bound read, in a notification or
  on the audit record (point 7).
- **Control evaluating any of it**, such as refusing a request whose asker is
  not in some group. That is the workflow's job (M15).
- Any change to the contract. None is needed: this is `ext` and the store
  only.

## Acceptance criteria
- **An administrator's create, by a session.** The session's subject holds
  `dba` and `sre` in the tenant. The workflow receives `RequestedBy` with `ID`
  that subject and `Groups` `[dba sre]`. `Subject` is the holder, with the
  holder's own groups.
- **An administrator's create, by a machine token.** The workflow receives
  `RequestedBy.ID` equal to the token's principal ID and empty `Groups`. The
  same holds for a supervisor's token whose call names a supervising operator
  who has a subject row with groups.
- **A requester's own request.** `RequestedBy.Groups` equals the person's
  groups, and on the first submission `Subject.Groups` equals them too.
- **The snapshot holds.**
  - Raise a request whose `Submit` fails as an outage (`ext.KindUnavailable`).
  - Change the asker's groups, and the holder's, in the store.
  - Let `Poll` resubmit under the same `RequestID`.
  - The resubmission's `RequestedBy.Groups` are the **first** groups, and its
    `Subject.Groups` are the changed ones.
- **Tenants stay apart (M18).** The same subject ID holds different groups in
  two tenants. A request raised in each carries that tenant's groups.
- **A session whose subject has no row.** The request is stored, and reaches
  the workflow with empty `RequestedBy.Groups`.
- **The column.**
  - A stored request's `requested_by_groups` holds the groups.
  - A row written with the column at its default, as a request raised before
    the migration is, reads back with none, and its resubmission carries none.
- **A failed read is an outage.** An error reading the asker's row fails the
  create as an outage: no request is stored, and the workflow is not called.
  Test it if the store offers a way to fail that one read without a new seam.
  If it does not, add no seam: say in the learnings how it was checked, and
  why the transaction makes it so.
- **Nothing north-bound moves.**
  - `GET …/grant-requests/{id}` and `GET …/me/grant-requests/{id}` answer
    byte-for-byte as before, at every version.
  - `versions.north_api` is unchanged.
- `make release-check` reports no change to `ext`'s API and no
  `### Breaking`. `make contract-check` passes, with the contract untouched.
- `go build ./...`, `go vet ./...`, `go test ./...` (with `HOPLOCK_TEST_DSN`),
  `golangci-lint run` and `make conform` pass. The import-graph tests (M15) are
  unchanged and pass.

## Definition of Done & hand-off
Follow `docs/PROTOCOL.md`. Move this prompt to `implemented/` and add
`docs/learnings/0077-asker-groups-on-a-grant-request-learnings.md`. Its summary
says:
- `ext.GrantRequest.RequestedBy.Groups` carries the asker's groups, through
  either door. They are read from the subject row in the request's tenant, in
  the transaction that inserts the request, and kept on
  `grant_requests.requested_by_groups`, so a resubmission carries the same.
  They are empty for a machine token;
- `Subject`'s groups are still read at each submission;
- nothing north-bound moved, and `ext` changed by doc comments alone.

**Plan.** Revise in place:
- M10's "Governance is a seam" paragraph. Beside "the workflow is told whether
  the credential that raised a request was minted on the break-glass path", it
  says the workflow is also told the groups Control held for the person who
  raised it, as kept on the request;
- this phase's §10 row, marked built.

No decision is added, amended or withdrawn. If you find this needs one, stop
and ask.

**Release.** Every phase is a release (M23): the next MINOR after the latest
tag, which `make release-check` names. The entry says what a host can now do:
read, on every `ext.GrantRequest`, the groups of the person who asked, through
either door, the same on every resubmission, and none for a machine token. It
says that no signature changed, so a workflow that already matches on
`RequestedBy.Groups` starts matching from the release its host pins.

**Cross-repo.** This phase answers an upstream request and changes what an
`ext` field carries. `ext` is a shared surface. So the phase **owes a
downstream sync to every consuming repository once merged, including
`hoplock/enterprise`, the one that raised the request**. That one is the
easiest to forget, because it is already waiting
(`docs/CROSS-REPO-PROTOCOL.md` §4.1, §5, "The PR that answers an upstream
request is not a sync").

Under `## Cross-repo impact` the PR states the obligations below for
`hoplock/enterprise`, and its queued
`prompts/downstream/queued/control-PR#<n>-….md` carries them. They take
effect from the release this phase cuts, never from `main`:

1. **The pin, and the shape:**
   - `RequestedBy.Groups` and its meanings: the request's tenant, when the
     request was raised, read from Control's store, copied on every
     resubmission, and empty for a machine token, including a supervisor's;
   - that `Subject.Groups` are still read at each submission, so through the
     self door the two can differ after a group change;
   - that no signature changed.
2. **Text that says Control passes no groups for the asker** is rewritten to
   say what is true at each version: none at the current pin, carried from
   this release. That text is E8's sentence on who may ask on someone's
   behalf, in Enterprise's `docs/PLAN.md`.

   Code comments that describe behaviour at the pin change with the pin, in
   the Enterprise prompt that moves it, and not in the sync. These are the
   `asker` comment in `internal/approval`, and the configuration comments on
   `requesters`. The sync lands in that prompt the obligation:
   - to match a request raised on someone's behalf by `RequestedBy`'s groups
     as well as its ID;
   - to change the tests that hold today's fail-closed answer;
   - to rewrite those comments.

   Whether the self door then matches through `RequestedBy` rather than
   `Subject` is Enterprise's governance (E8), and the sync only names the
   choice. The sync changes no behaviour (`docs/CROSS-REPO-PROTOCOL.md`
   §3.1).
3. **References to
   `prompts/upstream/queued/enterprise-PR#101-asker-groups-on-a-grant-request.md`**
   point at `prompts/upstream/implemented/`, where the file is by then.

`hoplock/proxy`: none. No contract change, and the proxy cites none of
Control's queued phases.
