// A HOST'S SCREEN, RENDERED IN CONTROL'S SHELL (0073; PLAN M27, M20, M11).
//
// The shell imports the screen's module from the host's own prefix — a
// same-origin URL the shell's policy (`script-src 'self'`) allows, and no
// other — and renders its default export inside the content column, with
// the kit (./kit.ts). Before the module, the screen is the shell's: its
// loading state while the host's catalogue and the module are read, the
// refusal for an operator who does not hold the screen's permission (the
// module is not loaded for them), and its error state when the module cannot
// be loaded, has no screen to export, or throws while it renders — an error
// that names the host, never an outage of Control's (M11).

import * as React from "react";
import { Component, useContext, useEffect, useMemo, useState, type ComponentType, type ErrorInfo, type ReactNode } from "react";
import * as JsxRuntime from "react/jsx-runtime";
import { Button } from "../components/Button";
import { PageHeader } from "../components/PageHeader";
import { ErrorState, PartialNotice, Skeleton } from "../components/States";
import { STATUS, Status } from "../components/Status";
import { VisuallyHidden } from "../components/VisuallyHidden";
import { HostCatalogueContext, hostText } from "../i18n/host";
import { useI18n } from "../i18n/I18n";
import { consoleHref, hostConsoleHref } from "../router/paths";
import { holds } from "../shell/chrome";
import { fromAnswer, useLoad } from "../shell/load";
import { useDeployment } from "../shell/Shell";
import screenStyles from "../screens/Screen.module.css";
import stateStyles from "../components/States.module.css";
import { COMPONENTS } from "./components";
import { KIT_VERSION, type HostKit, type HostScreenProps } from "./kit";
import { ConsoleLink, hostLink, navigateHost } from "./links";
import type { HostScreen } from "./screens";

/** How a module is imported: the browser's dynamic import, or a test's. */
export type ModuleLoader = (url: string) => Promise<unknown>;

const importModule: ModuleLoader = (url) => import(/* @vite-ignore */ url);

/**
 * Each module once per page and attempt: navigating between a host's screens
 * does not import one again, and a retry asks for it afresh, under a URL the
 * browser has not already failed (it remembers a module that did not load).
 */
const modules = new Map<string, Promise<ComponentType<HostScreenProps> | "export">>();
/** Each module that has loaded, so going back to its screen shows it at once, with no loading state between. */
const loaded = new Map<string, ComponentType<HostScreenProps> | "export">();

function moduleURL(url: string, attempt: number): string {
  return attempt === 0 ? url : `${url}?attempt=${attempt}`;
}

/**
 * Imports a screen's module once, and reads its default export: the screen,
 * or "export" when it has none to render. A module that does not load
 * rejects, and is asked for again on the next attempt.
 */
export function importScreen(url: string, load: ModuleLoader = importModule): Promise<ComponentType<HostScreenProps> | "export"> {
  let p = modules.get(url);
  if (!p) {
    p = load(url).then((m) => {
      const screen = (m as { default?: unknown } | null)?.default;
      const out = typeof screen === "function" ? (screen as ComponentType<HostScreenProps>) : "export";
      loaded.set(url, out);
      return out;
    });
    // A failure is not kept: the next attempt asks again.
    p.catch(() => modules.delete(url));
    modules.set(url, p);
  }
  return p;
}

function stateOf(s: ComponentType<HostScreenProps> | "export" | undefined): ModuleState {
  if (s === undefined) return { state: "loading" };
  return s === "export" ? { state: "failed", failure: "export" } : { state: "ok", screen: s };
}

type Failure = "import" | "export" | "render";
type ModuleState = { state: "loading" } | { state: "ok"; screen: ComponentType<HostScreenProps> } | { state: "failed"; failure: Failure };

/** The screen's name in the host's words, or its key, set apart, where the host gives none. */
export function useHostScreenLabel(screen: HostScreen): ReactNode {
  const { locale } = useI18n();
  const catalogue = useContext(HostCatalogueContext);
  const key = screen.nav;
  const named = key ? hostText(catalogue, key, locale) : undefined;
  if (named !== undefined) return named;
  return (
    <span translate="no" dir="ltr" data-named-by="code">
      {key ?? screen.path}
    </span>
  );
}

export function HostScreenView({
  host,
  screen,
  params,
  load = importModule,
}: {
  host: string;
  screen: HostScreen;
  params: Record<string, string>;
  load?: ModuleLoader;
}) {
  const i18n = useI18n();
  const { t, locale } = i18n;
  const deployment = useDeployment();
  const catalogue = useContext(HostCatalogueContext);
  const label = useHostScreenLabel(screen);
  const allowed = holds(deployment.session, deployment.tenant, screen.permission);
  const [attempt, setAttempt] = useState(0);
  const [mod, setMod] = useState<ModuleState>(() => stateOf(loaded.get(moduleURL(screen.module, 0))));
  const named = `\u2068${host}\u2069`;

  useEffect(() => {
    if (!allowed) return;
    let live = true;
    const url = moduleURL(screen.module, attempt);
    setMod(stateOf(loaded.get(url)));
    importScreen(url, load).then(
      (s) => {
        if (live) setMod(stateOf(s));
      },
      () => {
        if (live) setMod({ state: "failed", failure: "import" });
      },
    );
    return () => {
      live = false;
    };
  }, [screen.module, attempt, allowed, load]);

  const catalogueState = catalogue?.state ?? "failed";
  const kit = useMemo<HostKit>(
    () => ({
      version: KIT_VERSION,
      host,
      React,
      jsx: { jsx: JsxRuntime.jsx, jsxs: JsxRuntime.jsxs, Fragment: JsxRuntime.Fragment },
      components: COMPONENTS,
      load: { useLoad, fromAnswer },
      catalogue: catalogueState === "ok" ? "ok" : "failed",
      text: (key, values) => hostText(catalogue, key, locale, values) ?? key,
      hostText: (key, values) => hostText(catalogue, key, locale, values),
      i18n,
      api: {
        call: (name, call) => deployment.api.call(name, call),
        tenant: (method, path, call) => {
          if (deployment.tenant === null) {
            return Promise.resolve({ kind: "refused", status: 403, error: { code: "tenant_out_of_scope" } });
          }
          return deployment.api.hostCall(host, { kind: "tenant", tenant: deployment.tenant }, method, path, call);
        },
        crossTenant: (path, call) => deployment.api.hostCall(host, { kind: "crossTenant" }, "GET", path, call),
        client: deployment.api,
      },
      tenant: deployment.tenant,
      holds: (permission) => holds(deployment.session, deployment.tenant, permission),
      href: (path, query) => hostConsoleHref(host, path, query),
      navigate: (path, opts) => navigateHost(host, path, opts),
      Link: hostLink(host),
      consoleHref,
      ConsoleLink,
    }),
    [host, catalogue, catalogueState, locale, i18n, deployment.api, deployment.tenant, deployment.session],
  );

  const frame = (state: string, body: ReactNode) => (
    <div className={screenStyles.screen} data-host-screen={screen.path} data-host-screen-state={state}>
      <PageHeader title={label} />
      {body}
    </div>
  );

  if (!allowed) return frame("refused", <ErrorState error={{ code: "forbidden" }} kind="refused" />);
  // The host's words are part of the screen: it waits for them as for its
  // module, so a name never flickers from its code to the host's.
  if (catalogueState === "loading" || mod.state === "loading") {
    return frame(
      "loading",
      <div className={stateStyles.frame} data-state="loading" aria-busy="true">
        <VisuallyHidden>
          <span role="status">{t("common.loading")}</span>
        </VisuallyHidden>
        <Skeleton shape="block" size="full" />
      </div>,
    );
  }
  const failed = (failure: Failure) =>
    frame(
      "failed",
      <HostScreenFailed host={named} failure={failure} onRetry={() => setAttempt((n) => n + 1)} />,
    );
  if (mod.state === "failed") return failed(mod.failure);
  const Screen = mod.screen;
  return (
    <div className={screenStyles.screen} data-host-screen={screen.path} data-host-screen-state="ok">
      {catalogueState === "failed" ? <PartialNotice gaps={[t("hostScreens.gap.catalogue", { host: named })]} /> : null}
      <Boundary key={attempt} fallback={() => <HostScreenFailed host={named} failure="render" onRetry={() => setAttempt((n) => n + 1)} />}>
        <Screen kit={kit} params={params} />
      </Boundary>
    </div>
  );
}

/** The screen's error state: the host's screen, and which way it failed. */
function HostScreenFailed({ host, failure, onRetry }: { host: string; failure: Failure; onRetry(): void }) {
  const { t } = useI18n();
  const text =
    failure === "import"
      ? t("hostScreens.failed.import", { host })
      : failure === "export"
        ? t("hostScreens.failed.export", { host })
        : t("hostScreens.failed.render", { host });
  return (
    <section className={stateStyles.state} data-state="error" data-kind="host" data-host-failure={failure} role="alert">
      <Status tone={STATUS.unavailable.tone} label={t(STATUS.unavailable.label)} pill />
      <p className={stateStyles.text}>{text}</p>
      <div>
        <Button onClick={onRetry}>{t("common.retry")}</Button>
      </div>
    </section>
  );
}

/** Catches what a host's component throws while it renders: the host's failure, and never the shell's. */
class Boundary extends Component<{ fallback: () => ReactNode; children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };
  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true };
  }
  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    console.error("hoplock: a host's screen stopped while it rendered", error, info.componentStack);
  }
  override render(): ReactNode {
    return this.state.failed ? this.props.fallback() : this.props.children;
  }
}
