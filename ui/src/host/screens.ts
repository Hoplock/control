// A HOST'S SCREENS IN CONTROL'S SHELL (PLAN M27, M15, M20; DESIGN.md §4; 0073).
//
// A host that hands Control a console may offer screens of its own inside
// Control's shell (server.Console.Screens). It lists them in a manifest its
// console serves at /host-console/<host>/screens.json, and the server names
// that URL on <html> before the first paint (`data-host-screens`, beside
// 0069's `data-host` and `data-host-catalogue`) only when the host offers
// screens: with none named, nothing is requested but the catalogue.
//
//     {"screens": [{
//       "path":       "/host-console/<host>/approvals",       where it is; :params allowed
//       "nav":        "<host>:nav.approvals",                 its navigation entry's key (optional)
//       "permission": "grant:approve",                        one of Control's (M15)
//       "module":     "/host-console/<host>/screens/a.js",    the module the shell imports
//       "density":    "comfortable"                           or "compact" (optional)
//     }]}
//
// The shell judges each entry on its own and drops one it cannot accept,
// naming it as a gap: a path or module outside the host's own prefix, a
// navigation key that is not the host's, a permission Control does not
// define, a navigation entry for a path that needs parameters to be one.
// A manifest that cannot be loaded at all — refused, not JSON, not shaped as
// above, no answer within ten seconds — lists nothing and is a gap, never an
// error page (M21's rule for a host's catalogue, applied to its screens).

import { isPermission, type Permission } from "../api/permissions";
import { HOST_CONSOLE_PREFIX, HOST_SEPARATOR, type DeclaredHost, type HostFetch } from "../i18n/host";
import { match } from "../router/router";

/** How long the shell waits for a host's manifest before naming the gap. */
export const HOST_SCREENS_TIMEOUT_MS = 10_000;

/** A screen of a host's, as the shell accepted it from the manifest. */
export interface HostScreen {
  /** Its whole path, under /host-console/<host>/, with :params: a deep link, so stable. */
  path: string;
  /** Its navigation entry's catalogue key, `<host>:<key>`, or none for a screen reached by a link. */
  nav?: string;
  /** The permission an operator must hold in the tenant in scope to be offered it. */
  permission: Permission;
  /** The module the shell imports, under the host's prefix. */
  module: string;
  density: "compact" | "comfortable";
}

/** Why an entry of the manifest was dropped. */
export type RefusalReason = "shape" | "path" | "duplicate" | "nav" | "navWithParams" | "permission" | "module" | "density";

export interface Refusal {
  /** Its position in the manifest's list. */
  index: number;
  reason: RefusalReason;
}

export interface HostScreens {
  /** The host's `<owner>/<name>`. */
  host: string;
  /** `loading` until the manifest's request settles; `ok` once read; `failed` when it could not be. */
  state: "loading" | "ok" | "failed";
  screens: readonly HostScreen[];
  refused: readonly Refusal[];
}

/** A host's manifest, as the page names it. */
export interface DeclaredScreens {
  host: string;
  /** The manifest's URL, inside the host's own prefix. */
  manifest: string;
}

/** A path segment: a literal a URL carries as written, or a :param. */
const LITERAL = /^[A-Za-z0-9_~-][A-Za-z0-9._~-]*$/;
const PARAM = /^:[a-z][A-Za-z0-9_]*$/;

/** Whether a URL is a clean path inside the host's own prefix, beyond its root. */
function insideHost(host: string, url: string, segment: (s: string) => boolean): boolean {
  const own = `${HOST_CONSOLE_PREFIX}${host}/`;
  if (!url.startsWith(own)) return false;
  const rest = url.slice(own.length);
  return rest !== "" && rest.split("/").every((s) => s !== "." && s !== ".." && segment(s));
}

/**
 * The manifest the page names, or null: no host, none named, or one named
 * outside the host's own prefix — a shape the server never writes.
 */
export function declaredScreens(
  declared: DeclaredHost | null,
  root: { dataset: DOMStringMap } | null = typeof document === "undefined" ? null : document.documentElement,
): DeclaredScreens | null {
  const manifest = root?.dataset.hostScreens;
  if (!declared || !manifest || !insideHost(declared.host, manifest, (s) => LITERAL.test(s))) return null;
  return { host: declared.host, manifest };
}

/**
 * The manifest's screens, each entry judged on its own: what the shell lists
 * and renders, and what it dropped and why. Null is a body that is not a
 * manifest at all — the manifest failed.
 */
export function parseManifest(host: string, body: unknown): { screens: HostScreen[]; refused: Refusal[] } | null {
  if (typeof body !== "object" || body === null || Array.isArray(body)) return null;
  const list = (body as { screens?: unknown }).screens;
  if (!Array.isArray(list)) return null;
  const screens: HostScreen[] = [];
  const refused: Refusal[] = [];
  const seen = new Set<string>();
  list.forEach((entry: unknown, index) => {
    const reason = judge(host, entry, seen);
    if (typeof reason === "string") {
      refused.push({ index, reason });
      return;
    }
    seen.add(reason.path);
    screens.push(reason);
  });
  return { screens, refused };
}

function judge(host: string, entry: unknown, seen: ReadonlySet<string>): HostScreen | RefusalReason {
  if (typeof entry !== "object" || entry === null || Array.isArray(entry)) return "shape";
  const e = entry as Record<string, unknown>;
  const { path, nav, permission, module, density } = e;
  if (typeof path !== "string" || !insideHost(host, path, (s) => LITERAL.test(s) || PARAM.test(s))) return "path";
  if (seen.has(path)) return "duplicate";
  if (nav !== undefined && (typeof nav !== "string" || !nav.startsWith(host + HOST_SEPARATOR) || nav.length === host.length + 1)) return "nav";
  if (nav !== undefined && path.split("/").some((s) => PARAM.test(s))) return "navWithParams";
  if (!isPermission(permission)) return "permission";
  if (typeof module !== "string" || !/\.m?js$/.test(module) || !insideHost(host, module, (s) => LITERAL.test(s))) return "module";
  if (density !== undefined && density !== "compact" && density !== "comfortable") return "density";
  return { path, ...(nav !== undefined ? { nav: nav as string } : {}), permission, module, density: density ?? "comfortable" };
}

/**
 * Loads the host's manifest. It never throws: an answer that is not 2xx
 * JSON shaped as a manifest, no answer, or none within the timeout is
 * `failed`. Only an abort by the caller rejects.
 */
export async function loadHostScreens(
  declared: DeclaredScreens,
  fetcher: HostFetch = (input, init) => fetch(input, init),
  signal?: AbortSignal,
): Promise<HostScreens> {
  const failed: HostScreens = { host: declared.host, state: "failed", screens: [], refused: [] };
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), HOST_SCREENS_TIMEOUT_MS);
  const onAbort = () => timeout.abort();
  signal?.addEventListener("abort", onAbort);
  try {
    const res = await fetcher(declared.manifest, {
      method: "GET",
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal: timeout.signal,
    });
    if (!res.ok) return failed;
    const parsed = parseManifest(declared.host, await res.json());
    if (!parsed) return failed;
    return { host: declared.host, state: "ok", ...parsed };
  } catch (err) {
    if (signal?.aborted) throw err;
    return failed;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", onAbort);
  }
}

/** The screen a pathname inside the host's console is, and its params, or null. */
export function resolveHostScreen(
  screens: readonly HostScreen[],
  pathname: string,
): { screen: HostScreen; params: Record<string, string> } | null {
  for (const screen of screens) {
    const params = match(screen.path, pathname);
    if (params) return { screen, params };
  }
  return null;
}

/** Whether a pathname is inside this host's console. */
export function isHostsPath(host: string, pathname: string): boolean {
  return pathname.startsWith(`${HOST_CONSOLE_PREFIX}${host}/`);
}
