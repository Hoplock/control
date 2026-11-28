// The data table's members for a list set inside something else (0071,
// DESIGN.md §7): a row's own data attributes, which a screen's checks select
// it by; the inset form, which has no toolbar; and a column of long values
// that wraps. Held without a browser; the look is the baseline's (§10.4).

import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { DataTable, type Column } from "../src/components/DataTable";
import { I18nProvider } from "../src/i18n/I18n";

interface Row {
  id: string;
  state: string;
}

const ROWS: Row[] = [
  { id: "modern-kex", state: "inProgress" },
  { id: "pq-hybrid-kex", state: "declared" },
];
const COLUMNS: Column<Row>[] = [
  { id: "id", header: "Level", cell: (r) => r.id },
  { id: "state", header: "State", cell: (r) => r.state },
];

const render = (node: React.ReactNode) => renderToStaticMarkup(<I18nProvider locale="en">{node}</I18nProvider>);
/** The table's wrapper and what it opens with: the toolbar, or the scrolling region itself. */
const opening = (html: string) => /^<div[^>]*>(<div[^>]*>)/.exec(html)?.[1] ?? "";

describe("rowData", () => {
  it("puts a row's own data attributes on its <tr>, beside its key", () => {
    const html = render(
      <DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} rowData={(r) => ({ "data-level": r.id, "data-posture": r.state })} />,
    );
    expect(html).toContain('<tr data-level="modern-kex" data-posture="inProgress" data-row="modern-kex">');
    expect(html).toContain('<tr data-level="pq-hybrid-kex" data-posture="declared" data-row="pq-hybrid-kex">');
  });

  it("never replaces the data-row key every row carries", () => {
    const html = render(<DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} rowData={() => ({ "data-row": "other" })} />);
    expect(html).toContain('data-row="modern-kex"');
    expect(html).not.toContain('data-row="other"');
  });

  it("leaves a table that names none as it was", () => {
    const html = render(<DataTable caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} />);
    expect(html).toContain('<tr data-row="modern-kex">');
  });
});

describe("inset", () => {
  it("opens with the scrolling region: there is no toolbar", () => {
    const html = render(<DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} />);
    expect(opening(html)).toContain('role="region"');
    expect(html).toContain('aria-label="Levels"');
    expect(html).toContain("<caption");
  });

  it("is still the one table: the first column is each row's header", () => {
    const html = render(<DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} />);
    expect(html.match(/<th scope="row"/g)).toHaveLength(ROWS.length);
  });

  it("is not the default: a table that is not inset opens with its toolbar", () => {
    const html = render(<DataTable caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} partialNote="One page" />);
    expect(opening(html)).not.toContain('role="region"');
    expect(html).toContain("data-partial-note");
  });

  it("takes neither a cut-page note nor a column menu (a type error, held by npm run typecheck)", () => {
    const html = render(
      // @ts-expect-error an inset table's card says what the list needs said
      <DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} partialNote="One page" />,
    );
    expect(html).not.toContain("data-partial-note");
    // @ts-expect-error nothing in an inset table is hidden
    void (<DataTable inset caption="Levels" columns={COLUMNS} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} onHidden={() => {}} />);
  });
});

describe("wrap", () => {
  it("marks only the wrapping column's cells, header included", () => {
    const columns: Column<Row>[] = [COLUMNS[0]!, { ...COLUMNS[1]!, wrap: true }];
    const html = render(<DataTable inset caption="Levels" columns={columns} rows={ROWS} rowKey={(r) => r.id} rowLabel={(r) => r.id} />);
    expect(html.match(/data-wrap/g)).toHaveLength(1 + ROWS.length);
    expect(html).toMatch(/<th scope="col"[^>]*data-wrap="true"[^>]*data-column="state"/);
    expect(html).not.toMatch(/<th scope="row"[^>]*data-wrap/);
  });
});
