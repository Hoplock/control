// The fixture host's one screen in Control's shell (0073): what a host's
// screen is — a module served under the host's own /host-console/<host>/,
// whose default export is a React component the shell renders with its kit
// (ui/src/host/kit.ts). It carries no React and no components of its own,
// and no build: everything it renders is Control's, handed over by the kit,
// and every word is the host's catalogue's (console.go), named by its code
// where the catalogue gives none (M21).
//
// It lists the reviews the deployment's report packs can generate, read
// through Control's own route as the operator (M2), names each in the
// host's words, links to Control's Reports screen under /console/ (a link
// to the other console names its prefix, DESIGN.md §4), and names a pack
// that could not list its reports as a gap.
//
// It declares the north-bound version its read was written against, as a
// host's screen should (0075, M19, docs/API-VERSIONING.md): it is served by
// whichever release of Control its host pins, not the one it was written
// against, and a declared version is answered in that version or refused
// `400 api_version_unsupported` — never silently in a newer one. The reports
// listing and every member read here are version 1's.

const HOST = "hoplock/e2e-fixture";
const key = (k) => `${HOST}:${k}`;

/** The north-bound version the reports listing was written against. */
const REPORTS_API_VERSION = 1;

/** Every report every pack lists, a row each. */
const rowsOf = (listing) => listing.providers.flatMap((p) => p.reports.map((r) => ({ pack: p.provider, report: r })));

export default function Reviews({ kit }) {
  const { React, components: c, load, i18n } = kit;
  const h = React.createElement;
  const [listing, refresh] = load.useLoad(kit.tenant ? `reviews|${kit.tenant}` : null, (signal) =>
    kit.api.call("reports", { params: { tenant: kit.tenant }, signal, apiVersion: REPORTS_API_VERSION }),
  );
  const named = (row) => kit.hostText(`${HOST}:reports.${row.pack}.${row.report.report}`);
  const headers = [kit.text(key("reviews.column.review")), kit.text(key("reviews.column.pack")), kit.text(key("reviews.column.formats")), kit.text(key("reviews.column.open"))];
  const columns = [
    {
      id: "review",
      header: headers[0],
      cell: (row) => named(row) ?? h(c.Ident, { value: row.report.report }),
      sortValue: (row) => named(row) ?? row.report.report,
    },
    { id: "pack", header: headers[1], cell: (row) => h(c.Ident, { value: row.pack }) },
    {
      id: "formats",
      header: headers[2],
      cell: (row) => h(c.Ident, { value: i18n.f.list(row.report.formats, "unit") }),
    },
    {
      id: "open",
      header: headers[3],
      cell: (row) =>
        h(
          c.ButtonLink,
          { to: "reports", query: { provider: row.pack, report: row.report.report }, variant: "ghost", "data-review-open": row.report.report },
          kit.text(key("reviews.open")),
        ),
    },
  ];
  const gaps =
    listing.state === "ok"
      ? listing.data.providers.filter((p) => p.error).map((p) => kit.text(key("reviews.gap.pack"), { pack: `⁨${p.provider}⁩` }))
      : [];
  return h(
    React.Fragment,
    null,
    h(c.PageHeader, { title: kit.text(key("reviews.title")), lede: kit.text(key("reviews.lede")) }),
    h(
      c.ScreenFrame,
      {
        load: listing,
        onRetry: refresh,
        gaps,
        isEmpty: (data) => rowsOf(data).length === 0,
        loading: h(c.TableSkeleton, { headers }),
        empty: h(c.EmptyState, { title: kit.text(key("reviews.empty.title")), body: kit.text(key("reviews.empty.body")) }),
      },
      (data) =>
        h(c.DataTable, {
          caption: kit.text(key("reviews.caption")),
          columns,
          rows: rowsOf(data),
          rowKey: (row) => `${row.pack} ${row.report.report}`,
          rowLabel: (row) => named(row) ?? row.report.report,
          rowData: (row) => ({ "data-review": row.report.report }),
        }),
    ),
  );
}
