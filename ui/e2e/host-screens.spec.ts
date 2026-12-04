// A host's screen in Control's shell (0073; PLAN M27, M15, M20, M21, M11),
// against the real mount: the fixture host's console offers one screen,
// Access reviews, to a holder of grant:approve, from its own
// /host-console/hoplock/e2e-fixture/ (fixture/host/console.go). Every rule
// below is held in a browser, through the server, with only an answer
// substituted where one server cannot produce the state (docs/PROTOCOL.md
// §8). The screen's images, axe, pseudolocale and mirror checks are the
// registry's (screens.ts: host-reviews, host-reviews-refused). From 0075 the
// screen declares the north-bound version its read was written against, and
// Control's own console declares none (M19).

import { expect, test, type Page, type Request } from "@playwright/test";
import { openScreen } from "./open";
import { FIXTURE_HOST, HOST_CATALOGUE, HOST_ROOT, HOST_SCREENS, REVIEWS, REVIEWS_MODULE, SCREENS, type E2EScreen } from "./screens";
import { NORTH, type Role } from "./harness";

const screen = (id: string): E2EScreen => {
  const s = SCREENS.find((x) => x.id === id);
  if (!s) throw new Error(`${id} is not registered`);
  return s;
};
const main = (page: Page) => page.locator("main#content");
const entry = (page: Page) => page.locator(`nav#console-nav [data-host-entry="${REVIEWS}"]`);
const settledNav = (page: Page) => page.locator('nav#console-nav:not([data-host-screens="loading"])').waitFor({ state: "attached" });

/** Every request the page makes under a prefix, by path. */
function watch(prefix: string): { asked: string[]; before: (c: import("@playwright/test").BrowserContext) => Promise<void> } {
  const asked: string[] = [];
  return {
    asked,
    before: async (context) => {
      context.on("request", (r) => {
        const path = new URL(r.url()).pathname;
        if (path.startsWith(prefix)) asked.push(path);
      });
    },
  };
}

test.describe("a host's screen in the navigation (0073)", () => {
  for (const [role, offered] of [
    ["admin", true],
    ["grant-admin", true],
    ["auditor", false],
    ["fleet-admin", false],
  ] as [Role, boolean][]) {
    test(`is offered to ${role} ${offered ? "" : "not "}— grant:approve is its permission`, async ({ browser }) => {
      const page = await openScreen(browser, { ...screen("deployment"), role });
      await expect(entry(page)).toHaveCount(offered ? 1 : 0);
      if (offered) {
        await expect(entry(page)).toHaveText("Access reviews");
        await expect(entry(page)).toHaveAttribute("href", REVIEWS);
        // After Control's own entries, in a list of the host's.
        const order = await page.locator("nav#console-nav a").evaluateAll((as) => as.map((a) => a.getAttribute("href")));
        expect(order.indexOf(REVIEWS)).toBeGreaterThan(order.indexOf("/console/reports"));
        await expect(page.locator(`nav#console-nav [data-host-nav="${FIXTURE_HOST}"] ul`)).toHaveAttribute("aria-label", `Screens from ⁨${FIXTURE_HOST}⁩`);
      }
      await expect(page.locator("nav#console-nav [data-host-gap]")).toHaveCount(0);
      await page.context().close();
    });
  }
});

test.describe("following a host's screen (0073)", () => {
  test("loads its module from the host's prefix and renders it in the shell, without a reload; every URL it writes stays under its prefix", async ({ browser }) => {
    const host = watch("/host-console/");
    const page = await openScreen(browser, screen("deployment"), { before: host.before });
    await page.evaluate(() => ((window as unknown as { __sameDocument: boolean }).__sameDocument = true));
    await entry(page).click();
    await main(page).locator('[data-host-screen-state=ok] tr[data-review="access-review"]').waitFor();
    expect(await page.evaluate(() => (window as unknown as { __sameDocument?: boolean }).__sameDocument)).toBe(true);
    expect(new URL(page.url()).pathname).toBe(REVIEWS);
    await expect(entry(page)).toHaveAttribute("aria-current", "page");
    await expect(page.locator('nav#console-nav [aria-current="page"]')).toHaveCount(1);
    expect(host.asked).toContain(REVIEWS_MODULE);
    expect(host.asked.filter((p) => p.endsWith(".js"))).toEqual([REVIEWS_MODULE]);

    // Rendered with the shell's chrome and the host's words; what the host
    // does not name is its code, and a pack that cannot list its reports a gap.
    await expect(main(page).locator("h1")).toHaveText("Access reviews");
    await expect(main(page).locator('tr[data-review="access-review"]')).toContainText("Quarterly access review");
    await expect(main(page).locator('tr[data-review="privileged-sessions"] code[translate="no"]').first()).toHaveText("privileged-sessions");
    await expect(main(page).locator("[data-notice=partial]")).toContainText("could not list its reviews");

    // Every link it writes is under one console's prefix or the other's.
    const hrefs = await main(page).locator("a[href]").evaluateAll((as) => as.map((a) => a.getAttribute("href") as string));
    expect(hrefs.length).toBeGreaterThan(0);
    for (const href of hrefs) expect(href.startsWith(HOST_ROOT) || href.startsWith("/console/"), href).toBe(true);

    // A link to Control's console names its prefix, and back is the host's screen again, at once.
    await main(page).locator('[data-review-open="access-review"]').click();
    await main(page).locator('form[data-report-form="access-review"]').waitFor();
    expect(new URL(page.url()).pathname).toBe("/console/reports");
    await page.goBack();
    await main(page).locator('[data-host-screen-state=ok] tr[data-review="access-review"]').waitFor();
    expect(new URL(page.url()).pathname).toBe(REVIEWS);
    expect(host.asked.filter((p) => p === REVIEWS_MODULE)).toHaveLength(1);
    await page.context().close();
  });

  test("a deep link opens it, and so does a reload", async ({ browser }) => {
    const page = await openScreen(browser, screen("host-reviews"));
    await expect(page.locator("html")).toHaveAttribute("data-host-screens", HOST_SCREENS);
    await expect(entry(page)).toHaveAttribute("aria-current", "page");
    await page.reload();
    await main(page).locator('[data-host-screen-state=ok] tr[data-review="access-review"]').waitFor();
    await page.context().close();
  });

  test("a deep link signed out returns to the host's screen once signed in", async ({ browser }) => {
    const context = await browser.newContext();
    const page = await context.newPage();
    await page.goto(new URL(REVIEWS, NORTH).toString());
    await page.waitForURL(/\/console\/sign-in\?/);
    expect(new URL(page.url()).searchParams.get("return")).toBe(REVIEWS);
    await context.close();
  });

  test("is refused, and its module never loaded, for an operator without its permission", async ({ browser }) => {
    const host = watch("/host-console/");
    const page = await openScreen(browser, screen("host-reviews-refused"), { before: host.before });
    await expect(main(page).locator("[data-state=error]")).toHaveAttribute("data-kind", "refused");
    expect(host.asked.filter((p) => p.endsWith(".js"))).toEqual([]);
    await page.context().close();
  });
});

test.describe("a host's screen declares the version it reads (0075; M19)", () => {
  test("its read carries the version its module declares and is answered in it; every request of Control's own console carries none", async ({ browser }) => {
    const asked: Request[] = [];
    const page = await openScreen(browser, screen("host-reviews"), {
      before: async (context) => {
        context.on("request", (r) => {
          if (new URL(r.url()).pathname.startsWith("/api/v1/")) asked.push(r);
        });
      },
    });
    // What the module says it reads, from the module the browser loaded.
    const source = await (await page.request.get(REVIEWS_MODULE)).text();
    const declared = /const REPORTS_API_VERSION = (\d+);/.exec(source)?.[1];
    expect(declared, "the fixture's screen names the version it declares").toBeDefined();

    const sent = await Promise.all(
      asked.map(async (r) => ({
        path: new URL(r.url()).pathname,
        declared: (await r.allHeaders())["hoplock-api-version"] ?? null,
        served: (await r.response())?.headers()["hoplock-api-version"] ?? null,
      })),
    );
    const reads = sent.filter((s) => s.path.endsWith("/reports"));
    expect(reads).toEqual([{ path: expect.stringMatching(/^\/api\/v1\/tenants\/[^/]+\/reports$/), declared, served: declared }]);
    const own = sent.filter((s) => !s.path.endsWith("/reports"));
    expect(own.length, "the shell's own reads were seen").toBeGreaterThan(0);
    expect(own.filter((s) => s.declared !== null)).toEqual([]);
    await page.context().close();
  });
});

test.describe("a host's screen that cannot be shown (0073)", () => {
  test("a module that fails to load is the screen's error state, naming the host, never Control's outage — and retry asks again (substituted)", async ({ browser }) => {
    const page = await openScreen(browser, screen("host-reviews"), { state: "error" });
    const failed = main(page).locator("[data-state=error][data-kind=host]");
    await expect(failed).toHaveAttribute("data-host-failure", "import");
    await expect(failed).toContainText(FIXTURE_HOST);
    await expect(main(page).locator("[data-kind=outage], [data-kind=refused]")).toHaveCount(0);
    await expect(entry(page)).toHaveCount(1);
    await page.unroute(`${NORTH}${REVIEWS_MODULE}**`);
    await failed.getByRole("button").click();
    await main(page).locator('[data-host-screen-state=ok] tr[data-review="access-review"]').waitFor();
    await page.context().close();
  });

  for (const [failure, body] of [
    ["export", "export const notTheScreen = 1;"],
    ["render", "export default function Broken() { throw new Error('the host\\'s bug'); }"],
  ] as const) {
    test(`a module whose screen ${failure === "export" ? "is not exported" : "throws"} is the same error state, ${failure} (substituted)`, async ({ browser }) => {
      const failed = (page: Page) => main(page).locator(`[data-state=error][data-kind=host][data-host-failure="${failure}"]`);
      const page = await openScreen(browser, { ...screen("host-reviews"), ready: (p) => failed(p).waitFor() }, {
        before: async (context) => {
          await context.route(`**${REVIEWS_MODULE}**`, (route) => route.fulfill({ status: 200, contentType: "text/javascript", body }));
        },
      });
      await expect(failed(page)).toContainText(FIXTURE_HOST);
      await expect(page.locator("nav#console-nav")).toBeVisible();
      await page.context().close();
    });
  }

  test("a manifest that fails to load is a named gap, never an error page (substituted)", async ({ browser }) => {
    const deployment = await openScreen(browser, screen("deployment"), { state: undefined, before: failManifest });
    await expect(deployment.locator('nav#console-nav[data-host-screens="failed"] [data-host-gap="manifest"]')).toContainText(
      "list of screens could not be loaded",
    );
    await expect(entry(deployment)).toHaveCount(0);
    await expect(main(deployment).locator("[data-state=error]")).toHaveCount(0);
    await deployment.context().close();

    const deep = await openScreen(browser, screen("host-reviews"), { state: "partial" });
    await expect(main(deep).locator("[data-state=partial][data-host-unlisted]")).toContainText(FIXTURE_HOST);
    await expect(main(deep).locator("[data-state=error]")).toHaveCount(0);
    await deep.context().close();
  });

  test("an entry outside the host's prefix, or naming a permission Control lacks, is dropped and named (substituted)", async ({ browser }) => {
    const page = await openScreen(browser, screen("deployment"), {
      before: async (context) => {
        await context.route(`**${HOST_SCREENS}`, async (route) => {
          const real = await route.fetch();
          const body = (await real.json()) as { screens: Record<string, unknown>[] };
          const good = body.screens[0] as Record<string, unknown>;
          body.screens.push(
            { ...good, path: "/console/reviews" },
            { ...good, path: "/host-console/other/host/reviews" },
            { ...good, path: `${HOST_ROOT}approvals`, permission: "approvals:read" },
            { ...good, path: `${HOST_ROOT}elsewhere`, module: "/console/assets/index.js" },
          );
          await route.fulfill({ response: real, body: JSON.stringify(body) });
        });
      },
    });
    await expect(page.locator('nav#console-nav [data-host-gap="refused"]')).toContainText("4 screens");
    await expect(entry(page)).toHaveCount(1);
    await expect(page.locator("nav#console-nav [data-host-entry]")).toHaveCount(1);
    await page.context().close();
  });
});

async function failManifest(context: import("@playwright/test").BrowserContext): Promise<void> {
  await context.route(`**${HOST_SCREENS}`, (route) =>
    route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ code: "unavailable" }) }),
  );
}

test.describe("a host that offers no screens (0073)", () => {
  test("is the shell and navigation as they were, with nothing but the catalogue requested under /host-console/", async ({ browser }) => {
    const host = watch("/host-console/");
    const page = await openScreen(browser, screen("deployment"), {
      before: async (context) => {
        await host.before(context);
        // The page as the server writes it for a host console whose
        // Screens is unset: data-host and its catalogue, no manifest.
        await context.route("**/console/deployment", async (route) => {
          const real = await route.fetch();
          const html = (await real.text()).replace(/ data-host-screens="[^"]*"/, "");
          await route.fulfill({ response: real, body: html });
        });
      },
    });
    await settledNav(page);
    await expect(page.locator("html")).not.toHaveAttribute("data-host-screens", /.*/);
    await expect(page.locator("nav#console-nav")).not.toHaveAttribute("data-host-screens", /.*/);
    await expect(page.locator("nav#console-nav [data-host-nav]")).toHaveCount(0);
    expect(host.asked).toEqual([HOST_CATALOGUE]);
    await page.context().close();
  });

  test("and with no host console at all nothing is requested under /host-console/", async ({ browser }) => {
    const host = watch("/host-console/");
    const page = await openScreen(browser, screen("deployment"), {
      before: async (context) => {
        await host.before(context);
        await context.route("**/console/deployment", async (route) => {
          const real = await route.fetch();
          const html = (await real.text()).replace(/ data-host="[^"]*" data-host-catalogue="[^"]*" data-host-screens="[^"]*"/, "");
          await route.fulfill({ response: real, body: html });
        });
      },
    });
    await expect(page.locator("html")).not.toHaveAttribute("data-host", /.*/);
    await expect(page.locator("nav#console-nav [data-host-nav]")).toHaveCount(0);
    expect(host.asked).toEqual([]);
    await page.context().close();
  });
});
