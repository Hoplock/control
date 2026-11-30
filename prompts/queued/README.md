# Queued phases

The build order: numbered prompts, `NNNN-short-description.md`, each one
phase. A session takes the **lowest-numbered** one here unless the user names
another (`docs/PROTOCOL.md` §0.2), and moves it to `prompts/implemented/`,
unchanged, in the PR that implements it.

This note is not a prompt, and it is why the folder exists while the queue is
empty: git keeps no empty directory, and the rules `protocol_test.go` holds on
this folder — numbering, uniqueness, a "Read first" naming plan sections and
decision ids (`docs/PROTOCOL.md` §6, §7) — are carried by it. An empty queue
means every planned phase is built; the next one is added here, numbered after
the highest in `prompts/implemented/`, with its row in `docs/PLAN.md` §10.

Audits are not here (`prompts/audit/`), and neither are cross-repo requests
(`prompts/upstream/`, `prompts/downstream/`): neither is a point in the build
order.
