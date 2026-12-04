// THE KIT A HOST'S SCREEN IS HANDED (0073; PLAN M15, M20, M21, M2).
//
// A host's screen is a JavaScript module the shell imports from the host's
// own /host-console/<host>/ (host/screens.ts). Its default export is a React
// component, and the shell renders it inside its own chrome with two props:
// the screen's path parameters and this kit — everything a screen needs that
// is Control's, so that the module carries none of it:
//
//   - React and its JSX runtime: Control's, the one on the page. A module that
//     brought its own would have hooks that are not this page's;
//   - the component set (ui/src/components/, DESIGN.md §7), which a host's
//     screens build from and never replace (M20) — the same buttons, tables,
//     states and status vocabulary (STATUS) as every screen of Control's;
//   - the host's catalogue (M21): its own sentences for its own keys, with
//     values, pseudolocalised in a pseudolocale build as Control's are — and
//     the key itself where the catalogue does not name it;
//   - Control's locale helpers: the active locale and direction, Control's
//     own words (`t`), and every date, number and list through Intl (§9);
//   - the API, as the operator (M2): Control's routes by name, and the
//     host's own under its namespace, /api/v1/hosts/<host>/ (M27). A screen
//     declares the north-bound version each call reads through
//     `Call.apiVersion` (M19), on every path here, from v0.62.0 (0075);
//   - the tenant in scope (M18), and whether the operator holds a permission
//     there — a courtesy for what to offer, never the control;
//   - links: under the host's own prefix for its screens, under /console/ for
//     Control's (DESIGN.md §4); nothing else can be written.
//
// THIS INTERFACE IS A COMPATIBILITY PROMISE to a host's screens, as
// server.Console is to its Go: a member is added deliberately, and one is
// never removed or changed in passing. `version` is 1 until one is.

import type * as ReactNamespace from "react";
import type { ComponentType } from "react";
import type * as JsxRuntime from "react/jsx-runtime";
import type { Answer, ApiClient, Call, HostMethod } from "../api/client";
import type { RouteName } from "../api/routes";
import type { Formatters } from "../i18n/format";
import type { Translate, Values } from "../i18n/messages";
import type { useLoad, fromAnswer } from "../shell/load";
import type { COMPONENTS } from "./components";
import type { ConsoleLink, HostLinkProps } from "./links";

/** The kit's version: what a module may check before it renders. */
export const KIT_VERSION = 1;

/** The props the shell renders a host's screen with. */
export interface HostScreenProps {
  kit: HostKit;
  /** The screen's path parameters: `:id` in its path is `params.id`. */
  params: Readonly<Record<string, string>>;
}

export interface HostKit {
  version: typeof KIT_VERSION;
  /** The host the screen is: its `<owner>/<name>`. */
  host: string;
  /** Control's React: the one on the page. */
  React: typeof ReactNamespace;
  /** Control's JSX runtime, for a module built with the automatic runtime. */
  jsx: Pick<typeof JsxRuntime, "jsx" | "jsxs" | "Fragment">;
  /** The component set (DESIGN.md §7): the only one a host's screen builds from. */
  components: typeof COMPONENTS;
  /** Reads with the four states (DESIGN.md §7): `useLoad` and `fromAnswer`, as Control's screens read. */
  load: { useLoad: typeof useLoad; fromAnswer: typeof fromAnswer };
  /** The host's catalogue, as it stood when the screen rendered. */
  catalogue: "ok" | "failed";
  /** The host's sentence for one of its own keys, with values — or the key, set apart, where the catalogue does not name it (M21). */
  text(key: string, values?: Values): string;
  /** The host's sentence, or undefined where its catalogue does not name it: the cue to name a thing by its code. */
  hostText(key: string, values?: Values): string | undefined;
  /** Control's locale helpers (DESIGN.md §9). */
  i18n: { locale: string; dir: "ltr" | "rtl"; t: Translate; f: Formatters };
  api: HostApi;
  /** The tenant in scope (M18), or null where the session has none. */
  tenant: string | null;
  /** Whether the operator holds a permission in the tenant in scope. A courtesy: the API is the control (M2). */
  holds(permission: string): boolean;
  /** A URL under the host's own prefix, for one of its screens. */
  href(path: string, query?: Record<string, string>): string;
  /** Goes to one of the host's screens, without a reload. */
  navigate(path: string, opts?: { replace?: boolean; query?: Record<string, string> }): void;
  /** A link to one of the host's screens. */
  Link: ComponentType<HostLinkProps>;
  /** A URL under /console/, for one of Control's screens. */
  consoleHref(path: string, query?: Record<string, string>): string;
  /** A link to one of Control's screens. */
  ConsoleLink: typeof ConsoleLink;
}

/** The API as a host's screen calls it: always as the operator, and an answer kept on its side of M11. */
export interface HostApi {
  /** One of Control's routes, by its name in ui/src/api/routes.ts. */
  call<T>(name: RouteName, call?: Call): Promise<Answer<T>>;
  /** One of the host's tenant routes, `tenants/{tenant}/<path>`, in the tenant in scope. */
  tenant<T>(method: HostMethod, path: string, call?: Omit<Call, "params">): Promise<Answer<T>>;
  /** One of the host's cross-tenant reads (M24), `cross-tenant/<path>`. */
  crossTenant<T>(path: string, call?: Omit<Call, "params" | "body">): Promise<Answer<T>>;
  /** The client itself, for a file the API streams (`download`). */
  client: ApiClient;
}
