// A host's screens in Control's shell (0073; PLAN M27, M15, M20, M21, M11),
// held without a browser: the page names a manifest only inside the host's
// prefix; each entry of it is judged on its own and a refused one is dropped
// for a named reason; a manifest that cannot be loaded is `failed`, never a
// throw; the navigation offers an entry only to a holder of its permission,
// under the host's prefix and in the host's words; and a screen is rendered
// with the kit, its refusal without its module, and its failure as the
// host's. The browser checks hold the same against the fixture host.

import * as React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { ApiClient, type Fetch } from "../src/api/client";
import type { Session } from "../src/api/types";
import { COMPONENTS } from "../src/host/components";
import { HostScreenView, importScreen } from "../src/host/HostScreen";
import { HostScreensContext } from "../src/host/HostScreensProvider";
import type { HostKit, HostScreenProps } from "../src/host/kit";
import { declaredScreens, loadHostScreens, parseManifest, resolveHostScreen, type HostScreen, type HostScreens } from "../src/host/screens";
import { HostCatalogueContext, type HostCatalogue } from "../src/i18n/host";
import { I18nProvider } from "../src/i18n/I18n";
import { DeploymentContext, type DeploymentView } from "../src/shell/Shell";
import { Nav, offeredHostScreens } from "../src/shell/Nav";
import { hostConsoleHref, insideHostConsole, safeReturn } from "../src/router/paths";

const HOST = "hoplock/enterprise";
const ROOT = `/host-console/${HOST}/`;
const entry = (over: Record<string, unknown> = {}) => ({
  path: `${ROOT}approvals`,
  nav: `${HOST}:nav.approvals`,
  permission: "grant:approve",
  module: `${ROOT}screens/approvals.js`,
  ...over,
});

describe("the page names a manifest only inside the host's own prefix", () => {
  const declared = { host: HOST, catalogue: `${ROOT}locales/` };
  const root = (hostScreens?: string) => ({ dataset: (hostScreens === undefined ? {} : { hostScreens }) as DOMStringMap });
  it("reads it beside the host the page names", () => {
    expect(declaredScreens(declared, root(`${ROOT}screens.json`))).toEqual({ host: HOST, manifest: `${ROOT}screens.json` });
  });
  it("is none without a host, without the attribute, or anywhere else", () => {
    expect(declaredScreens(null, root(`${ROOT}screens.json`))).toBeNull();
    expect(declaredScreens(declared, root())).toBeNull();
    for (const elsewhere of [
      "/host-console/other/host/screens.json",
      "/console/screens.json",
      `${ROOT}../../other/host/screens.json`,
      `https://cdn.example.com${ROOT}screens.json`,
      `//cdn.example.com${ROOT}screens.json`,
      ROOT,
      `${ROOT}a//screens.json`,
    ]) {
      expect(declaredScreens(declared, root(elsewhere)), elsewhere).toBeNull();
    }
  });
});

describe("each entry of the manifest is judged on its own", () => {
  it("accepts a screen, its density defaulting to comfortable, and a link-only screen with params", () => {
    const parsed = parseManifest(HOST, {
      screens: [entry(), { path: `${ROOT}approvals/:approval`, permission: "grant:read", module: `${ROOT}screens/approval.mjs`, density: "compact" }],
      later: "a field this console does not know is ignored",
    });
    expect(parsed).toEqual({
      screens: [
        { path: `${ROOT}approvals`, nav: `${HOST}:nav.approvals`, permission: "grant:approve", module: `${ROOT}screens/approvals.js`, density: "comfortable" },
        { path: `${ROOT}approvals/:approval`, permission: "grant:read", module: `${ROOT}screens/approval.mjs`, density: "compact" },
      ],
      refused: [],
    });
  });

  const refusals: [string, unknown, string][] = [
    ["not an object", "approvals", "shape"],
    ["a list", [entry()], "shape"],
    ["no path", entry({ path: undefined }), "path"],
    ["a path in another host's console", entry({ path: "/host-console/other/host/approvals" }), "path"],
    ["a path inside Control's console", entry({ path: "/console/approvals" }), "path"],
    ["the host's root itself", entry({ path: ROOT }), "path"],
    ["a path climbing out", entry({ path: `${ROOT}../../../console/fleet` }), "path"],
    ["a path with an empty segment", entry({ path: `${ROOT}a//b` }), "path"],
    ["a path with a query", entry({ path: `${ROOT}approvals?tab=open` }), "path"],
    ["a navigation key that is Control's", entry({ nav: "nav.fleet" }), "nav"],
    ["a navigation key of another host's", entry({ nav: "other/host:nav.approvals" }), "nav"],
    ["a navigation key that is only the host", entry({ nav: `${HOST}:` }), "nav"],
    ["a navigation entry needing a parameter", entry({ path: `${ROOT}approvals/:id` }), "navWithParams"],
    ["no permission", entry({ permission: undefined }), "permission"],
    ["a permission Control does not define", entry({ permission: "approvals:read" }), "permission"],
    ["a module elsewhere", entry({ module: "/console/assets/index.js" }), "module"],
    ["a module on another origin", entry({ module: `https://cdn.example.com${ROOT}a.js` }), "module"],
    ["a module that is not a script", entry({ module: `${ROOT}screens/approvals.css` }), "module"],
    ["a module climbing out", entry({ module: `${ROOT}../x/a.js` }), "module"],
    ["a density that is neither", entry({ density: "cozy" }), "density"],
  ];
  it.each(refusals)("drops %s", (_, e, reason) => {
    expect(parseManifest(HOST, { screens: [e, entry({ path: `${ROOT}other` })] })).toEqual({
      screens: [expect.objectContaining({ path: `${ROOT}other` })],
      refused: [{ index: 0, reason }],
    });
  });

  it("drops a second entry for the same path, keeping the first", () => {
    const parsed = parseManifest(HOST, { screens: [entry(), entry({ module: `${ROOT}b.js` })] });
    expect(parsed?.screens.map((s) => s.module)).toEqual([`${ROOT}screens/approvals.js`]);
    expect(parsed?.refused).toEqual([{ index: 1, reason: "duplicate" }]);
  });

  it("is no manifest at all when it is not shaped as one", () => {
    for (const body of [null, "screens", [], {}, { screens: {} }, { screens: "a" }]) expect(parseManifest(HOST, body)).toBeNull();
  });
});

describe("loading the manifest never throws", () => {
  const declared = { host: HOST, manifest: `${ROOT}screens.json` };
  const answer = (status: number, body: string): Fetch => async () => new Response(body, { status, headers: { "Content-Type": "application/json" } });

  it("reads it from the URL the page names, as JSON, with the operator's cookie only", async () => {
    const seen: [string, RequestInit][] = [];
    const loaded = await loadHostScreens(declared, async (input, init) => {
      seen.push([input, init]);
      return new Response(JSON.stringify({ screens: [entry(), entry({ path: `${ROOT}other`, permission: "nope" })] }), { status: 200 });
    });
    expect(seen.map(([u, i]) => [u, i.method, i.credentials])).toEqual([[`${ROOT}screens.json`, "GET", "same-origin"]]);
    expect(loaded.state).toBe("ok");
    expect(loaded.screens).toHaveLength(1);
    expect(loaded.refused).toEqual([{ index: 1, reason: "permission" }]);
  });

  it("is failed when refused, broken, not JSON, not a manifest, or unanswered", async () => {
    for (const f of [
      answer(404, "{}"),
      answer(503, JSON.stringify({ screens: [entry()] })),
      answer(200, "<!doctype html>"),
      answer(200, JSON.stringify({ screen: [] })),
      (async () => {
        throw new TypeError("network");
      }) as Fetch,
    ]) {
      expect(await loadHostScreens(declared, f)).toEqual({ host: HOST, state: "failed", screens: [], refused: [] });
    }
  });

  it("rejects only when the caller aborts", async () => {
    const abort = new AbortController();
    const pending = loadHostScreens(
      declared,
      (_, init) =>
        new Promise((_, reject) => init.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")))),
      abort.signal,
    );
    abort.abort();
    await expect(pending).rejects.toThrow();
  });
});

describe("a pathname inside the host's console is one of its screens, by its path", () => {
  const screens = parseManifest(HOST, {
    screens: [entry(), { path: `${ROOT}approvals/:approval`, permission: "grant:read", module: `${ROOT}a.js` }],
  })?.screens as HostScreen[];
  it("matches literals and parameters", () => {
    expect(resolveHostScreen(screens, `${ROOT}approvals`)?.screen.path).toBe(`${ROOT}approvals`);
    expect(resolveHostScreen(screens, `${ROOT}approvals/ap%2F42`)).toEqual({ screen: screens[1], params: { approval: "ap/42" } });
    expect(resolveHostScreen(screens, `${ROOT}elsewhere`)).toBeNull();
  });
  it("is told apart from Control's paths, and returned to after a sign-in", () => {
    expect(insideHostConsole(`${ROOT}approvals`)).toBe(`${ROOT}approvals`);
    expect(insideHostConsole("/console/fleet")).toBeNull();
    expect(insideHostConsole("/host-console/hoplock")).toBeNull();
    expect(insideHostConsole("/host-console/Hoplock/Enterprise/x")).toBeNull();
    expect(insideHostConsole(`${ROOT}../../../api/v1/x`)).toBeNull();
    expect(safeReturn(`${ROOT}approvals?tab=open`)).toBe(`${ROOT}approvals?tab=open`);
    for (const bad of ["//evil.example.com/host-console/a/b/x", "/host-console/evil", "/api/v1/session", "https://evil.example.com/console/"]) {
      expect(safeReturn(bad), bad).toBe("/console/");
    }
    expect(hostConsoleHref(HOST, "approvals/42", { tab: "a b" })).toBe(`${ROOT}approvals/42?tab=a+b`);
    expect(() => hostConsoleHref(HOST, "../../../console/fleet")).toThrow();
  });
});

// --- rendering ---------------------------------------------------------------

const session: Session = {
  principal: { id: "sess-test", kind: "session" },
  scopes: {
    default: { roles: ["grant-admin"], permissions: ["grant:read", "grant:approve", "audit:read"] },
  },
} as unknown as Session;
const auditor: Session = {
  ...session,
  scopes: { default: { roles: ["auditor"], permissions: ["grant:read", "audit:read"] } },
} as unknown as Session;

function deployment(s: Session, api = new ApiClient()): DeploymentView {
  return {
    tenant: "default",
    tenants: ["default"],
    session: s,
    identity: { state: "loading" },
    health: { state: "loading" },
    supervisors: [],
    refresh: () => {},
    api,
  };
}

const catalogue = (state: HostCatalogue["state"] = "ok"): HostCatalogue => ({
  host: HOST,
  state,
  messages: state === "ok" ? { [`${HOST}:nav.approvals`]: "Approvals", [`${HOST}:approvals.count`]: "{count, plural, one {# request} other {# requests}}" } : {},
});

function render(
  node: React.ReactNode,
  o: { session?: Session; catalogue?: HostCatalogue | null; screens?: HostScreens | null; api?: ApiClient } = {},
): string {
  return renderToStaticMarkup(
    <I18nProvider locale="en">
      <HostCatalogueContext.Provider value={o.catalogue === undefined ? catalogue() : o.catalogue}>
        <HostScreensContext.Provider value={o.screens ?? null}>
          <DeploymentContext.Provider value={deployment(o.session ?? session, o.api)}>{node}</DeploymentContext.Provider>
        </HostScreensContext.Provider>
      </HostCatalogueContext.Provider>
    </I18nProvider>,
  );
}

const screens = (over: Partial<HostScreens> = {}): HostScreens => ({
  host: HOST,
  state: "ok",
  screens: parseManifest(HOST, {
    screens: [
      entry(),
      entry({ path: `${ROOT}reviews`, nav: `${HOST}:nav.reviews`, permission: "audit:read", module: `${ROOT}r.js` }),
      { path: `${ROOT}approvals/:id`, permission: "grant:read", module: `${ROOT}a.js` },
    ],
  })?.screens as HostScreen[],
  refused: [],
  ...over,
});

describe("the navigation lists a host's screens after Control's, for those who hold their permission", () => {
  it("offers an entry only with a navigation key and the permission", () => {
    const all = screens().screens;
    expect(offeredHostScreens(all, (p) => ["grant:approve", "audit:read"].includes(p)).map((s) => s.path)).toEqual([`${ROOT}approvals`, `${ROOT}reviews`]);
    expect(offeredHostScreens(all, (p) => p === "audit:read").map((s) => s.path)).toEqual([`${ROOT}reviews`]);
  });

  it("links under the host's prefix, in the host's words or by its key, after Control's entries", () => {
    const html = render(<Nav path="" host={`${ROOT}approvals`} open={false} onNavigate={() => {}} />, { screens: screens() });
    expect(html).toContain(`data-host-screens="ok"`);
    expect(html).toContain(`aria-current="page" data-host-entry="${ROOT}approvals" href="${ROOT}approvals">Approvals</a>`);
    expect(html).toContain(`href="${ROOT}reviews"><span translate="no" dir="ltr" data-named-by="code">${HOST}:nav.reviews</span>`);
    expect(html.indexOf('href="/console/reports"')).toBeLessThan(html.indexOf(`href="${ROOT}approvals"`));
    expect(html).not.toContain(`href="/console/${HOST}`);
    expect(html).not.toContain(`${ROOT}approvals/:id`);
  });

  it("hides an entry from an operator without its permission", () => {
    const html = render(<Nav path="fleet" host={null} open={false} onNavigate={() => {}} />, { session: auditor, screens: screens() });
    expect(html).not.toContain(`href="${ROOT}approvals"`);
    expect(html).toContain(`href="${ROOT}reviews"`);
  });

  it("waits for the manifest and the catalogue, so no entry is named by its code first", () => {
    for (const o of [{ screens: screens({ state: "loading", screens: [] }) }, { screens: screens(), catalogue: catalogue("loading") }]) {
      const html = render(<Nav path="" host={null} open={false} onNavigate={() => {}} />, o);
      expect(html).toContain(`data-host-screens="loading"`);
      expect(html).not.toContain("data-host-entry");
    }
  });

  it("names a manifest that failed, and entries it refused, as gaps", () => {
    const failed = render(<Nav path="" host={null} open={false} onNavigate={() => {}} />, { screens: screens({ state: "failed", screens: [] }) });
    expect(failed).toContain(`data-host-gap="manifest"`);
    expect(failed).toContain("list of screens could not be loaded");
    const refused = render(<Nav path="" host={null} open={false} onNavigate={() => {}} />, {
      screens: screens({ refused: [{ index: 3, reason: "permission" }, { index: 4, reason: "path" }] }),
    });
    expect(refused).toContain(`data-host-gap="refused"`);
    expect(refused).toContain("2 screens");
  });

  it("is what it was with no host's screens", () => {
    const html = render(<Nav path="" host={null} open={false} onNavigate={() => {}} />, { screens: null, catalogue: null });
    expect(html).not.toContain("data-host");
    expect(html).not.toContain("/host-console/");
  });
});

describe("a host's screen is rendered with the kit, and its failures are the host's", () => {
  const screen = screens().screens[0] as HostScreen;

  it("is not loaded for an operator without its permission, who is shown the refusal", async () => {
    let imported = 0;
    const html = render(
      <HostScreenView host={HOST} screen={{ ...screen, module: `${ROOT}refused.js` }} params={{}} load={async () => (imported++, {})} />,
      { session: auditor },
    );
    expect(html).toContain('data-host-screen-state="refused"');
    expect(html).toContain('data-error-code="forbidden"');
    expect(imported).toBe(0);
  });

  it("waits for its module, headed by its name", () => {
    const html = render(<HostScreenView host={HOST} screen={{ ...screen, module: `${ROOT}never.js` }} params={{}} load={() => new Promise(() => {})} />);
    expect(html).toContain('data-host-screen-state="loading"');
    expect(html).toContain(">Approvals</h1>");
  });

  it("hands the module Control's React, the component set, the host's words, the tenant and links under each prefix", async () => {
    let seen: HostKit | null = null;
    function Approvals({ kit, params }: HostScreenProps) {
      seen = kit;
      const { PageHeader } = kit.components;
      return (
        <section data-params={JSON.stringify(params)}>
          <PageHeader title={kit.text(`${HOST}:nav.approvals`)} lede={kit.text(`${HOST}:approvals.count`, { count: 3 })} />
          <p data-unnamed="">{kit.text(`${HOST}:approvals.none`)}</p>
          <kit.Link to="approvals/42">x</kit.Link>
          <kit.ConsoleLink to="inventory/grants">y</kit.ConsoleLink>
        </section>
      );
    }
    const url = `${ROOT}kit.js`;
    expect(await importScreen(url, async () => ({ default: Approvals }))).toBe(Approvals);
    const html = render(<HostScreenView host={HOST} screen={{ ...screen, module: url }} params={{ id: "42" }} />);
    expect(html).toContain('data-host-screen-state="ok"');
    expect(html).toContain(`data-params="{&quot;id&quot;:&quot;42&quot;}"`);
    expect(html).toContain(">Approvals</h1>");
    expect(html).toContain("3 requests");
    expect(html).toContain(`${HOST}:approvals.none`);
    expect(html).toContain(`href="${ROOT}approvals/42"`);
    expect(html).toContain('href="/console/inventory/grants"');
    const kit = seen as unknown as HostKit;
    expect(kit.React).toBe(React);
    expect(kit.components).toBe(COMPONENTS);
    expect(kit.components.STATUS).toBeDefined();
    expect(kit.host).toBe(HOST);
    expect(kit.tenant).toBe("default");
    expect(kit.holds("grant:approve")).toBe(true);
    expect(kit.holds("policy:publish")).toBe(false);
    expect(kit.href("approvals", { tab: "open" })).toBe(`${ROOT}approvals?tab=open`);
    expect(kit.consoleHref("fleet")).toBe("/console/fleet");
    expect(() => kit.href("../../../console/fleet")).toThrow();
    expect(kit.version).toBe(1);
  });

  it("names a catalogue that could not be loaded as a gap above the screen", async () => {
    const url = `${ROOT}gap.js`;
    await importScreen(url, async () => ({ default: ({ kit }: HostScreenProps) => <p>{kit.text(`${HOST}:nav.approvals`)}</p> }));
    const html = render(<HostScreenView host={HOST} screen={{ ...screen, module: url }} params={{}} />, { catalogue: catalogue("failed") });
    expect(html).toContain('data-notice="partial"');
    expect(html).toContain(`<p>${HOST}:nav.approvals</p>`);
  });

  it("is its error state, naming the host, when the module exports no screen or its screen throws", async () => {
    const none = `${ROOT}none.js`;
    expect(await importScreen(none, async () => ({ default: "not a component" }))).toBe("export");
    const html = render(<HostScreenView host={HOST} screen={{ ...screen, module: none }} params={{}} />);
    expect(html).toContain('data-host-failure="export"');
    expect(html).toContain('data-kind="host"');
    expect(html).toContain(HOST);
    expect(html).not.toContain('data-kind="outage"');

    const throws = `${ROOT}throws.js`;
    await importScreen(throws, async () => ({
      default: () => {
        throw new Error("the host's bug");
      },
    }));
    // A server render has no error boundary; the browser's does (e2e).
    expect(() => render(<HostScreenView host={HOST} screen={{ ...screen, module: throws }} params={{}} />)).toThrow("the host's bug");
  });

  it("asks for a module that failed again on the next attempt", async () => {
    const url = `${ROOT}flaky.js`;
    let calls = 0;
    const flaky = async () => {
      calls++;
      if (calls === 1) throw new TypeError("network");
      return { default: () => null };
    };
    await expect(importScreen(url, flaky)).rejects.toThrow();
    expect(typeof (await importScreen(url, flaky))).toBe("function");
    expect(calls).toBe(2);
  });
});

describe("a host's routes are called only under its own namespace", () => {
  it("builds tenant and cross-tenant URLs and refuses any other", () => {
    expect(ApiClient.hostURL(HOST, { kind: "tenant", tenant: "acme corp" }, "approvals/42", { a: "1" })).toBe(
      "/api/v1/hosts/hoplock/enterprise/tenants/acme%20corp/approvals/42?a=1",
    );
    expect(ApiClient.hostURL(HOST, { kind: "crossTenant" }, "reports/all")).toBe("/api/v1/hosts/hoplock/enterprise/cross-tenant/reports/all");
    for (const bad of ["", "/api/v1/tenants/default/grants", "../../../tenants/default/grants", "a//b", "a/./b", "a?b=c", "a#b"]) {
      expect(() => ApiClient.hostURL(HOST, { kind: "crossTenant" }, bad), bad).toThrow();
    }
    expect(() => ApiClient.hostURL("Hoplock", { kind: "crossTenant" }, "x")).toThrow();
  });

  it("answers as a route of Control's does: a refusal is not an outage (M11)", async () => {
    const api = new ApiClient(async () => new Response(JSON.stringify({ code: "forbidden" }), { status: 403 }));
    expect(await api.hostCall(HOST, { kind: "tenant", tenant: "default" }, "POST", "approvals/42/approve", { body: {} })).toEqual({
      kind: "refused",
      status: 403,
      error: { code: "forbidden" },
    });
    const down = new ApiClient(async () => new Response("", { status: 502 }));
    expect((await down.hostCall(HOST, { kind: "crossTenant" }, "GET", "x")).kind).toBe("outage");
  });
});

describe("a host's screen declares the version each call reads, through the kit (0075; M19, M11)", () => {
  const screen = screens().screens[0] as HostScreen;
  type Seen = { url: string; init: RequestInit };

  /** The kit a module is handed over a client whose fetch answers `answer` and records what it was sent. */
  async function kitOver(name: string, answer: () => Response): Promise<{ kit: HostKit; seen: Seen[] }> {
    const seen: Seen[] = [];
    const api = new ApiClient(async (url, init) => {
      seen.push({ url, init });
      return answer();
    });
    let kit: HostKit | null = null;
    const url = `${ROOT}${name}.js`;
    await importScreen(url, async () => ({
      default: (props: HostScreenProps) => {
        kit = props.kit;
        return null;
      },
    }));
    render(<HostScreenView host={HOST} screen={{ ...screen, module: url }} params={{}} />, { api });
    // Assigned in the module's render, which the compiler cannot see.
    const handed = kit as HostKit | null;
    if (handed === null) throw new Error("the module was not rendered");
    return { kit: handed, seen };
  }

  // Every path a screen calls the API by: Control's route by name, its own
  // tenant route and cross-tenant read, and a file the API streams.
  const paths: [string, (kit: HostKit, apiVersion?: number) => Promise<unknown>][] = [
    ["kit.api.call", (kit, apiVersion) => kit.api.call("reports", { params: { tenant: "default" }, apiVersion })],
    ["kit.api.tenant", (kit, apiVersion) => kit.api.tenant("POST", "approvals/42/approve", { body: {}, apiVersion })],
    ["kit.api.crossTenant", (kit, apiVersion) => kit.api.crossTenant("reports/all", { apiVersion })],
    ["kit.api.client.download", (kit, apiVersion) => kit.api.client.download("reportGenerate", { params: { tenant: "default" }, body: {}, apiVersion })],
  ];

  it.each(paths)("%s sends Hoplock-Api-Version when the screen declares it, and none when it does not", async (name, send) => {
    const { kit, seen } = await kitOver(`declares-${name}`, () => new Response("{}", { status: 200 }));
    await send(kit, 5);
    await send(kit);
    expect(seen).toHaveLength(2);
    const [declared, undeclared] = seen as [Seen, Seen];
    expect(new Headers(declared.init.headers).get("Hoplock-Api-Version")).toBe("5");
    expect(new Headers(undeclared.init.headers).has("Hoplock-Api-Version")).toBe(false);
    expect(declared.url).toBe(undeclared.url);
    expect(declared.init.credentials).toBe("same-origin");
  });

  it("is the kit it was: no new member, and still version 1", async () => {
    const { kit } = await kitOver("unchanged", () => new Response("{}", { status: 200 }));
    expect(kit.version).toBe(1);
    expect(Object.keys(kit.api).sort()).toEqual(["call", "client", "crossTenant", "tenant"]);
  });

  it("is the screen's own refusal when the server does not answer in the declared version — never the host's failure, never an outage", async () => {
    const { kit } = await kitOver("too-new", () =>
      new Response(JSON.stringify({ code: "api_version_unsupported", correlation_id: "c-1", parameters: { declared: "99", min: 1, max: 9 } }), {
        status: 400,
      }),
    );
    const read = kit.load.fromAnswer(await kit.api.tenant("GET", "reviews", { apiVersion: 99 }));
    expect(read).toEqual({
      state: "refused",
      status: 400,
      error: { code: "api_version_unsupported", correlation_id: "c-1", parameters: { declared: "99", min: 1, max: 9 } },
    });

    // The screen renders its read as every screen does, in the kit's frame.
    const url = `${ROOT}too-new-frame.js`;
    await importScreen(url, async () => ({
      default: ({ kit: k }: HostScreenProps) => (
        <k.components.ScreenFrame load={read} loading={null} empty={null} isEmpty={() => false} onRetry={() => {}}>
          {() => <p>never</p>}
        </k.components.ScreenFrame>
      ),
    }));
    const html = render(<HostScreenView host={HOST} screen={{ ...screen, module: url }} params={{}} />);
    expect(html).toContain('data-host-screen-state="ok"');
    expect(html).toContain('data-kind="refused"');
    expect(html).toContain('data-error-code="api_version_unsupported"');
    expect(html).toContain("This console and the server do not share an API version.");
    expect(html).not.toContain('data-kind="host"');
    expect(html).not.toContain('data-kind="outage"');
    expect(html).not.toContain("never");
  });
});
