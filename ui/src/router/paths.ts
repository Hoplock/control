// EVERY URL THE CONSOLE WRITES IS UNDER /console/ (PLAN M27, DESIGN.md §4).
//
// The shell, every asset (vite.config.ts's base), every deep link and every
// URL-serialisable filter. consoleHref is the only way to make one, so a URL
// outside the prefix cannot be written by accident: a screen names a path
// inside the console ("audit/records") and gets "/console/audit/records". A
// host's screens are under /host-console/<provider>/ and are linked with
// hostConsoleHref, never from inside this prefix.

export const CONSOLE_PREFIX = "/console/";
export const HOST_CONSOLE_PREFIX = "/host-console/";

// The build's asset base and the router's base are one value. (A test run
// has no base: vitest serves from "/".)
if (import.meta.env.MODE !== "test" && import.meta.env.BASE_URL !== CONSOLE_PREFIX) {
  throw new Error(`the console is built for ${import.meta.env.BASE_URL}, not ${CONSOLE_PREFIX}`);
}

/** A path inside the console, as a URL. Query values are encoded. */
export function consoleHref(path: string, query?: Record<string, string>): string {
  const clean = path.replace(/^\/+/, "");
  if (clean.split("/").some((s) => s === ".." || s === ".")) {
    throw new Error(`${path} leaves the console`);
  }
  const q = new URLSearchParams(query ?? {}).toString();
  return CONSOLE_PREFIX + clean + (q ? `?${q}` : "");
}

/** A host's `<owner>/<name>` (PLAN M27). */
const PROVIDER = /^[a-z0-9][a-z0-9-]*\/[a-z0-9][a-z0-9-]*$/;

/** A path in a host's screens: the other console's prefix, named. Query values are encoded. */
export function hostConsoleHref(provider: string, path: string, query?: Record<string, string>): string {
  if (!PROVIDER.test(provider)) throw new Error(`${provider} is not <owner>/<name>`);
  const clean = path.replace(/^\/+/, "");
  if (clean.split("/").some((s) => s === ".." || s === ".")) {
    throw new Error(`${path} leaves ${provider}'s console`);
  }
  const q = new URLSearchParams(query ?? {}).toString();
  return HOST_CONSOLE_PREFIX + provider + "/" + clean + (q ? `?${q}` : "");
}

/**
 * The pathname, when it is inside a host's console — under
 * /host-console/<owner>/<name>/ — or null. The shell renders a host's screen
 * there (0073); which host's is the page's to say (host/screens.ts).
 */
export function insideHostConsole(pathname: string): string | null {
  if (!pathname.startsWith(HOST_CONSOLE_PREFIX)) return null;
  const [owner, name] = pathname.slice(HOST_CONSOLE_PREFIX.length).split("/");
  if (owner === undefined || name === undefined || !PROVIDER.test(`${owner}/${name}`)) return null;
  if (pathname.split("/").some((s) => s === ".." || s === ".")) return null;
  return pathname;
}

/** The console path a location names, without the prefix, or null outside it. */
export function insideConsole(pathname: string): string | null {
  if (pathname === CONSOLE_PREFIX.slice(0, -1)) return "";
  return pathname.startsWith(CONSOLE_PREFIX) ? pathname.slice(CONSOLE_PREFIX.length) : null;
}

/**
 * A return path a sign-in may send the browser back to: inside the console,
 * or inside a host's (a deep link to one of its screens, 0073), and never a
 * scheme-relative or absolute URL (an open redirect).
 */
export function safeReturn(value: string | null | undefined): string {
  if (!value || value.startsWith("//") || value.includes("\\")) return CONSOLE_PREFIX;
  const pathname = value.split(/[?#]/)[0] as string;
  if (value.startsWith(CONSOLE_PREFIX) || insideHostConsole(pathname) !== null) return value;
  return CONSOLE_PREFIX;
}
