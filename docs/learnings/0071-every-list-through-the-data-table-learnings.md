# 0071 — every list through the data table — Learnings

## Summary
- **Shipped (`v0.58.0`, MINOR; no migration; north-bound API unchanged; `ext`/`server`/contract untouched; no Go change):** 0060's seven screen-local tables are `DataTable` — Deployment's nodes, Fleet's algorithms levels and each build's profiles, a floor finding's targets and a ban's proxies, a replay's flips, the runbook's sessions — and `Screen.module.css .table`, `Algorithms.module.css .table`, `Policy.module.css .flipTable` are gone.
- **`DataTable` gained three members** (DESIGN.md §7; `ui/test/dataTable.test.tsx`): `rowData?(row): RowData` (`data-*` attributes, spread before `data-row`, so it never replaces the key); `inset`, the toolbar-less form for a table inside a card or panel (gallery `data` → "data table, inset"), a union arm that takes neither `partialNote` nor `onHidden` (a type error); `Column.wrap`, for long values (Deployment's version strings), since every other cell is `nowrap`.
- **Selectors kept:** `tr[data-level][data-posture]`, `tr[data-offer]`, `tr[data-target]`, `tr[data-proxy]`, `tr[data-flip]`, `tr[data-session]`; every row also carries `data-row` now.
- **Check:** `TABLES` in `ui/test/consistency.test.ts` is `{ "screens/AuditCounts.tsx": 1 }`; a `<table>` put back on Deployment fails it (Details).
- **Baseline retaken:** 16 images of 5 screens (Details). The whole baseline was regenerated from nothing and pixel-compared to `main`'s, because a small table's change hides under the 1% tolerance.
- **Decisions:** none added or amended; register unchanged. PLAN §10 (0060's and 0071's rows) revised in place; **`ui/DESIGN.md` §7 and §10.10 changed**.
- **Gotchas:** a baseline image within tolerance is not rewritten by `--update-snapshots=all`; delete it, then `--update-snapshots`. Pillow's `getbbox()` on RGBA reads only alpha: compare as RGB. A data table centres cells vertically; a multi-line row centres its one-line cells (kept: Details).
- **NEXT:** a list inside a card is `<DataTable inset …>`; a check selects its rows through `rowData`. Enterprise's screens may use all three (a downstream sync is queued).

## Details

### What moved, and where each one sits

| Table | File | Rows carry | Set inside |
| --- | --- | --- | --- |
| a node per row | `screens/Deployment.tsx` (`HealthSection`) | `data-row` = node id | the health panel |
| floor levels | `screens/FleetAlgorithms.tsx` (`Posture`) | `data-level`, `data-posture` | the levels panel |
| a build's profiles | `screens/FleetAlgorithms.tsx` (`ProfileTable`) | `data-offer` | a build's facts |
| targets a floor breaks | `screens/AlgorithmFindings.tsx` (`belowColumns`) | `data-target` | the finding card |
| proxies a ban empties an axis on | `screens/AlgorithmFindings.tsx` | `data-proxy` | the finding card |
| a replay's flips | `screens/PolicyParts.tsx` (`FlipGroups`) | `data-flip` | the flip group |
| sessions step 3 ends | `screens/Runbook.tsx` | `data-session` | step 3's panel |

All are `inset`. Captions are what the old `<caption>`s or region labels said;
Deployment's nodes had none and are captioned with the section's own heading
(`deployment.nodes`). The flips' first column was a `<td>`; it is now the
row's `<th scope="row">`, as every data table's is.

### Choices

- **`inset` rather than "a toolbar only when it holds something".** The
  default table still renders its (possibly empty) toolbar row, so no other
  screen's layout moves; and a table inside a card is a form DESIGN.md can
  name, which the prompt asked for.
- **`wrap` is the third member, and it was found by eye.** The prompt named
  two. Moved as it was, Deployment's nodes table could not wrap the version
  string (`hoplock-control v… (<commit>, <time>) go… linux/amd64`), so at
  1280px the table scrolled and `Reported` sat out of view — the old table
  wrapped it. Overriding `white-space` from the screen would have been a
  screen restyling the set's cell; a column property is the set's own, named
  in §7. No other moved column needed it: an `Idents` list is a flex-wrap
  list, which wraps inside a `nowrap` cell by itself.
- **One maximum height.** The runbook's sessions scrolled at
  `--list-max-height` (320px); as a data table they take
  `--table-max-height` (70dvh), as every list does.
- **Vertical alignment kept at the data table's `middle`.** The old algorithm
  tables were `top`. Changing the default moves every list's baseline, and a
  column option for it is a member for a by-eye preference. If an operator
  finds the centred first column of a tall row (Fleet's levels) hard to read,
  the fix is one rule in `DataTable.module.css` and a baseline run.
- **`Algorithms.module.css .visuallyHidden`** was only used by the old
  captions, so it went with them.

### The mutation

`<table><tbody /></table>` added after the nodes heading in `Deployment.tsx`:

```
FAIL test/consistency.test.ts > one component per job (item 1) > renders a list through the data table, but for the audit view's counts
AssertionError: screens/Deployment.tsx: a <table> of its own; use DataTable: expected 1 to be less than or equal to 0
```

Restored, 75/75 pass. `ui/test/dataTable.test.tsx` holds the members; its
two `@ts-expect-error` lines hold `inset`'s refusal of a note and a column
menu, under `npm run typecheck`.

### Baseline

Retaken (`ui/e2e/baseline/`), each because a moved table is on it:

| Screen | Images | What changed |
| --- | --- | --- |
| `deployment` | light/dark × compact/comfortable | the nodes table; it also carried `main`'s stale "North-bound API 7" (the API is `9` since 0068, a change under the tolerance) |
| `fleet-algorithms` | light, dark, `partial` light and dark | the levels and every build's profiles |
| `policy-candidate-floor` | light, dark | a floor's targets and the bans' proxies |
| `policy-version-simulate` | light, dark | the flips (its `prepare` runs a replay) |
| `gallery-data` | light/dark × compact/comfortable | "data table, inset" added |

How: the whole baseline was deleted and written again by
`npx playwright test design.spec.ts identity.spec.ts --project=checks -g "baseline|deployments" --update-snapshots`,
then each image compared with `main`'s by pixel (as RGB); every image whose
pixels were equal was restored byte for byte. The first try missed
Deployment twice: its change is under the 1% tolerance, so the baseline job
passed and `--update-snapshots=all` left the image alone, and a Pillow
`getbbox()` over RGBA differences reads only the alpha channel. The runbook's
sessions are in no baseline state (step 3 needs steps 1 and 2 run), so the PR
shows them from a walk of the runbook, `main`'s build beside this one.

### Noticed, not changed

Regenerating the whole baseline showed **86 other images that differ from
the committed ones** by pixel and that no phase retook, because each change
is under the job's tolerance (1% of pixels, colour threshold 0.2). None is
this phase's, and all were restored. The larger ones: Fleet's loading, empty
and error states still show the summary before 0064's "Unsupported contract"
(1.4–3%); the claim mapping's loading state (39% of pixels, faint);
the policy version's header buttons; the audit records' rows (0.1–0.2%);
the Deployment view's empty and partial states say "North-bound API 7".
The rest are a handful of anti-aliased pixels. A phase that wants the
baseline exact retakes it whole, as here, and reviews the drift; until then
the job holds each screen to within 1% of a slightly older picture of it.

### Cross-repo

`ui/` is not a Go package, so `make release-check` sees nothing; but
Enterprise's screens build from this component set (M20, 0050), and the data
table's contract gained three members they may use. A downstream sync for
`hoplock/enterprise` is queued in
`prompts/downstream/queued/control-PR#197-every-list-through-the-data-table.md`.
Proxy: none.
