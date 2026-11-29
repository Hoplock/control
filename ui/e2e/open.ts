// Opening a registered screen the way every check does: as its role, in a
// theme and a density, in one of its states, from the console's own build or
// a pseudolocale's or the gallery's.

import type { Browser, BrowserContext, Page } from "@playwright/test";
import { forceStates, NORTH, serveBuild, stateFile, substitute, useDensity, type Density, type Theme } from "./harness";
import type { E2EScreen, StateName } from "./screens";

export interface OpenOptions {
  theme?: Theme;
  density?: Density;
  state?: StateName;
  /** A build to serve in place of the console's or gallery's files: "en-XA", "en-XB". */
  locale?: "en-XA" | "en-XB";
  reducedMotion?: boolean;
  /**
   * Turns kerning and ligatures off: text set right-to-left kerns different
   * pairs, so content-sized columns drift a pixel or two from their mirror.
   */
  noKerning?: boolean;
  /** The viewport's width in CSS pixels (1280 otherwise, as the baseline is). */
  width?: number;
  /** Device pixels per CSS pixel, for a check that reads a small shape's pixels (1 otherwise, as the baseline is). */
  scale?: number;
  /** Called with the context before anything loads (to watch or block requests). */
  before?(context: BrowserContext): Promise<void>;
}

export async function openScreen(browser: Browser, screen: E2EScreen, o: OpenOptions = {}): Promise<Page> {
  const context = await browser.newContext({
    baseURL: NORTH,
    viewport: { width: o.width ?? 1280, height: 800 },
    deviceScaleFactor: o.scale ?? 1,
    locale: "en-US",
    timezoneId: "UTC",
    colorScheme: o.theme ?? "light",
    reducedMotion: o.reducedMotion ? "reduce" : "no-preference",
    storageState: screen.kind === "console" ? stateFile(screen.role ?? "admin") : undefined,
    bypassCSP: o.noKerning ?? false,
  });
  if (o.before) await o.before(context);
  const page = await context.newPage();
  if (screen.kind === "gallery") {
    await serveBuild(page, o.locale ? `build/gallery-${o.locale}` : "build/gallery");
  } else if (o.locale) {
    await serveBuild(page, `build/${o.locale}`);
  }
  if (screen.kind !== "gallery") await useDensity(page, o.density ?? "screen");
  const state = o.state ? screen.states[o.state] : undefined;
  for (const [path, s] of state?.substitute ?? []) await substitute(page, path, s);
  const url = screen.kind === "gallery" && o.density === "compact" ? `${screen.path}&density=compact` : screen.path;
  await page.goto(url);
  await (state ? state.ready(page) : screen.ready(page));
  // The navigation lists a host's screens once its manifest and catalogue
  // have answered (0073): every signed-in screen waits for them, or its
  // image would hold the navigation before or after, by chance.
  // Attached, not visible: below 1024px the navigation is a closed drawer.
  if (screen.kind === "console") await page.locator('nav#console-nav:not([data-host-screens="loading"])').waitFor({ state: "attached" });
  if (screen.prepare) await screen.prepare(page);
  if (o.noKerning) {
    await page.addStyleTag({ content: "* { font-kerning: none !important; font-variant-ligatures: none !important; }" });
  }
  // A gallery cell's forced pseudo-class starts its own transition, so it is
  // forced before the wait below and not after it: forced last, axe read a
  // button's colour mid-transition and failed it on contrast, now and then.
  if (screen.kind === "gallery") await forceStates(page);
  await page.evaluate(() => document.fonts.ready);
  // An overlay fades in (DESIGN.md §3.6): a check that reads colours or
  // pixels mid-fade reads a colour that is not the design's. Loops (a busy
  // indicator) never finish, so only finite animations are awaited.
  await page.evaluate(() =>
    Promise.all(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
        .map((a) => a.finished.catch(() => undefined)),
    ),
  );
  return page;
}

/** Every state a screen defines a way to produce, besides its loaded one. */
export function statesOf(screen: E2EScreen): StateName[] {
  return (["loading", "empty", "error", "partial"] as const).filter((s) => screen.states[s] && !screen.states[s]?.seeded);
}
