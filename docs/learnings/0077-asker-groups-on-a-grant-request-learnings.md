# 0077 — the asker's groups on a grant request — Learnings

## Summary
- What shipped (`v0.64.0`, MINOR, no `### Breaking`): `ext.GrantRequest.RequestedBy.Groups` carries the asker's groups, through either door. They are read from the subject row in the request's tenant, in the transaction that inserts the request, and kept on `grant_requests.requested_by_groups`, so a resubmission carries the same. They are empty for a machine token, a supervisor's included, and for a subject with no row.
- `Subject`'s groups are still read at each submission; through the self door the two differ only after a group change.
- Nothing north-bound moved (`north_api` still `9`), and `ext` changed by doc comments alone. Answers `Hoplock/enterprise#101`, item 2.
- Key files: `internal/access/workflow.go` (`askerGroups`, `workflowRequest`), `internal/store/{types,grants}.go`, `ext/access.go`, migration `0027_grant_request_requested_by_groups.sql`.
- Types: `store.GrantRequest.RequestedByGroups []string`, on the request and not on `GrantActor` (a grant's creator and revoker need none).
- Decisions: none added, amended or withdrawn. M10's "Governance is a seam" paragraph revised in place; §10's 0077 row marked built.
- Gotcha: a read that fails is an outage and stores nothing (M11). It is tested by the store's own `WithQueryTracer`, with no new seam (Details).
- NEXT: 0078 snapshots its rule beside these groups, as this phase did. The downstream sync for `hoplock/enterprise` is queued (see the PR). Proxy: none.

## Details

### Where the read sits, and why there

`request` calls `askerGroups(ctx, tx, tenant, req.RequestedBy)` inside the
`InTx` that inserts the request, before the insert. It reads
`tx.Subjects().Get` only when `RequestedBy.Subject` is set, which is exactly
when `actorFrom` found a subject on the principal: a session. A token,
`tok-` or `sup-`, has none, so no row is read for it, and a supervisor's
`ActingOperator` never reaches the read (0048: it is written, never matched).

The row is the one `Authenticate` gives a session its groups from and
`workflowRequest` gives `Subject` its groups from, so "the groups Control
holds" has one source. `access.Actor` is unchanged, and no caller of the grant
service fills anything new.

Reading inside the transaction rather than from the actor matters for one
reason beyond the single source: a failed read fails the transaction. So
there is no state in which a request is stored but its asker's groups were
not read.

### What the workflow is handed

`workflowRequest` sets `RequestedBy.Groups` from the stored
`RequestedByGroups`, and only when `RequestedBy.Subject` is set. A token's
request is handed none by construction, whatever its row holds:
`TestATokensRequestIsHandedNoGroupsWhateverItsRowHolds` seeds such a row and
resubmits it. An empty slice is handed as nil, so "no groups" has one form
whichever way it came about.

`Subject.Groups` are still read at every submission, as the prompt required.
The `ext` comment states the difference, and
`TestTheAskersGroupsAreASnapshotAResubmissionKeeps` holds both halves through
both doors.

### The migration

One column, `text[] NOT NULL DEFAULT '{}'`. The default is kept rather than
dropped after the add (as 0023 did for `source`). Here it means something: a
request with no person behind it holds `{}`. The store still writes the column
on every insert (`nonNilStrings`). Nothing is backfilled, and the file's
comment says why. A pre-migration row is simulated in tests by an `INSERT`
that leaves the column out (`TestARequestRaisedBeforeTheColumnIsResubmittedWithNoGroups`,
`TestAGrantRequestKeepsTheAskersGroups`).

### Testing the failed read without a new seam

The prompt allowed a test only if the store already offers a way to fail that
one read. It does: `store.WithQueryTracer`, added for counting round trips. A
tracer whose `TraceQueryStart` returns an already-cancelled context makes pgx
refuse the statement before sending it. `failingSubjectRead` does that only
for a `FROM subjects` statement whose second argument is the asker's ID, so
the holder's row and everything else read normally. The test asserts:
- the read was attempted;
- the create returned an error that is neither a `ValidationError` nor
  not-found;
- no request row, no `grant.requested` record and no notification exist;
- the workflow was never called.

A mutation that treated every error as "no groups" fails it.

To build the harness over that store, `newHarness` now delegates to
`newHarnessOn(t, st, opts...)`. That is test code only.

### Nothing north-bound moves

The request views are built from `GrantActor`, which did not change. That is
held by a test rather than by inspection:
`TestTheAskersGroupsReachTheWorkflowAndNoNorthBoundRead` approves a request
raised by a session with groups. It reads `GET …/grant-requests/{id}` and
`GET …/me/grant-requests/{id}` at every served version (1 to 9). It then
clears the column, reads again, and requires byte-identical bodies. The same
test checks the session's and a token's `RequestedBy` over the wire. Audit
records and notifications are untouched: `Event` carries the actor and the
request, and nothing renders the new field.

### Cross-repo

This phase answers an upstream request and changes what an `ext` field
carries, so it owes `hoplock/enterprise` a downstream sync from `v0.64.0`. The
PR's `## Cross-repo impact` lists the obligations, and the queued file in
`prompts/downstream/queued/` carries them. `hoplock/proxy`: none.
