// The signed-in shell (DESIGN.md §4): the stripe, the top bar, the
// navigation and the content column, around the screen the path names.
//
// It reads, for the tenant in scope, the three things the chrome shows — the
// deployment's identity, its health and its supervisors (0046) — through the
// API client, as the operator: a role without instance:read sees the chrome
// say so, never a privileged answer.

import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import type { ApiClient } from "../api/client";
import type { Health, Identity, Session, Supervisor, Supervisors } from "../api/types";
import type { MessageKey } from "../i18n/catalogue";
import { CommandPalette } from "../components/Combobox";
import { ToastProvider } from "../components/Toast";
import { HostScreenView } from "../host/HostScreen";
import { useHostScreens } from "../host/HostScreensProvider";
import { isHostsPath, resolveHostScreen, type HostScreens } from "../host/screens";
import { HostCatalogueContext, hostText } from "../i18n/host";
import { useI18n } from "../i18n/I18n";
import { applyTheme, loadPrefs, operatorKey, savePrefs, type Prefs } from "../prefs/prefs";
import { go, match, navigate, useLocation } from "../router/router";
import { HOME, SCREENS, type Screen } from "../screens/registry";
import { NotFound } from "../screens/NotFound";
import { PageHeader } from "../components/PageHeader";
import { PartialNotice, Skeleton } from "../components/States";
import { VisuallyHidden } from "../components/VisuallyHidden";
import screenStyles from "../screens/Screen.module.css";
import stateStyles from "../components/States.module.css";
import { currentTenant, holds, liveSupervisors, tenantsInScope } from "./chrome";
import { useLoad, type Load } from "./load";
import { Nav, offeredHostScreens } from "./Nav";
import { TopBar } from "./TopBar";
import styles from "./Shell.module.css";

/** How often the chrome re-reads the deployment's health while visible. */
const HEALTH_EVERY_MS = 30_000;

export interface DeploymentView {
  tenant: string | null;
  tenants: readonly string[];
  session: Session;
  identity: Load<Identity>;
  health: Load<Health>;
  /** The live supervisor credentials in this tenant (M19): the chrome's badges, and who the audit view names. */
  supervisors: readonly Supervisor[];
  refresh(): void;
  api: ApiClient;
}

/** What the shell provides its screens; a test provides it to a screen it renders alone. */
export const DeploymentContext = createContext<DeploymentView | null>(null);

/** What the shell knows about the deployment, for a screen beneath it. */
export function useDeployment(): DeploymentView {
  const v = useContext(DeploymentContext);
  if (!v) throw new Error("useDeployment outside the shell");
  return v;
}

function resolveScreen(path: string): { screen: Screen; params: Record<string, string> } | null {
  for (const screen of SCREENS) {
    const params = match(screen.path, path);
    if (params) return { screen, params };
  }
  return null;
}

/** What a pathname inside a host's console is: one of its screens, or why it is none. */
type HostPage =
  | { kind: "screen"; resolved: NonNullable<ReturnType<typeof resolveHostScreen>> }
  | { kind: "loading" }
  | { kind: "unlisted"; host: string }
  | { kind: "notFound" };

function hostPage(screens: HostScreens | null, pathname: string): HostPage {
  if (!screens || !isHostsPath(screens.host, pathname)) return { kind: "notFound" };
  if (screens.state === "loading") return { kind: "loading" };
  if (screens.state === "failed") return { kind: "unlisted", host: screens.host };
  const resolved = resolveHostScreen(screens.screens, pathname);
  return resolved ? { kind: "screen", resolved } : { kind: "notFound" };
}

export function Shell({ api, session, onSignedOut }: { api: ApiClient; session: Session; onSignedOut(): void }) {
  const { t, locale } = useI18n();
  const location = useLocation();
  const hostScreens = useHostScreens();
  const hostCatalogue = useContext(HostCatalogueContext);
  const [prefs, setPrefs] = useState<Prefs>(() => loadPrefs(operatorKey(session)));
  const [navOpen, setNavOpen] = useState(false);
  const tenants = useMemo(() => tenantsInScope(session), [session]);
  const tenant = currentTenant(tenants, prefs.tenant);
  const canRead = holds(session, tenant, "instance:read");
  const key = canRead && tenant ? tenant : null;

  const [identity, refreshIdentity] = useLoad<Identity>(key, (signal) =>
    api.call("instance", { params: { tenant: tenant as string }, signal }),
  );
  const [health, refreshHealth] = useLoad<Health>(
    key,
    (signal) => api.call("instanceHealth", { params: { tenant: tenant as string }, signal }),
    HEALTH_EVERY_MS,
  );
  const [supervisors] = useLoad<Supervisors>(key, (signal) =>
    api.call("instanceSupervisors", { params: { tenant: tenant as string }, signal }),
  );

  const forbidden: Load<never> = {
    state: "refused",
    status: 403,
    error: { code: "forbidden" },
  };

  useEffect(() => applyTheme(prefs.theme), [prefs.theme]);

  const change = (next: Prefs) => {
    setPrefs(next);
    savePrefs(operatorKey(session), next);
  };

  const signOut = async () => {
    await api.call("endSession");
    onSignedOut();
  };

  useEffect(() => {
    if (location.host === null && location.path === "") navigate(HOME, { replace: true });
  }, [location.path, location.host]);
  const resolved = location.host === null ? resolveScreen(location.path) : null;
  const host = location.host === null ? null : hostPage(hostScreens, location.host);
  const ownDensity = host?.kind === "screen" ? host.resolved.screen.density : resolved?.screen.density;
  const density = prefs.density === "screen" ? (ownDensity ?? "comfortable") : prefs.density;

  const view: DeploymentView = {
    tenant,
    tenants,
    session,
    identity: key ? identity : forbidden,
    health: key ? health : forbidden,
    supervisors: liveSupervisors(key ? supervisors : forbidden),
    refresh: () => {
      refreshIdentity();
      refreshHealth();
    },
    api,
  };

  let content: ReactNode;
  if (host && location.host !== null) {
    switch (host.kind) {
      case "screen":
        content = (
          <HostScreenView
            key={location.host}
            host={hostScreens?.host as string}
            screen={host.resolved.screen}
            params={host.resolved.params}
          />
        );
        break;
      case "loading":
        content = (
          <div className={stateStyles.frame} data-state="loading" aria-busy="true">
            <VisuallyHidden>
              <span role="status">{t("common.loading")}</span>
            </VisuallyHidden>
            <Skeleton shape="title" size="m" />
            <Skeleton shape="block" size="full" />
          </div>
        );
        break;
      case "unlisted": {
        // The host's screens could not be listed: a gap on this page, which
        // the navigation names too — never an error page (0073).
        const named = `\u2068${host.host}\u2069`;
        content = (
          <div className={screenStyles.screen} data-state="partial" data-host-unlisted={host.host}>
            <PageHeader title={t("hostScreens.unlisted.title", { host: named })} />
            <PartialNotice gaps={[t("hostScreens.gap.manifest", { host: named })]} />
          </div>
        );
        break;
      }
      case "notFound":
        content = <NotFound path="" href={location.host} />;
    }
  } else if (resolved) content = resolved.screen.render(resolved.params);
  else if (location.path === "") content = null;
  else content = <NotFound path={location.path} />;

  // The host's screens the palette goes to: those the navigation offers.
  const hostCommands =
    hostScreens?.state === "ok" && hostCatalogue?.state !== "loading"
      ? offeredHostScreens(hostScreens.screens, (p) => holds(session, tenant, p)).map((s) => ({
          id: `host:${s.path}`,
          label: t("palette.go", { screen: hostText(hostCatalogue, s.nav as string, locale) ?? (s.nav as string) }),
        }))
      : [];

  return (
    <DeploymentContext.Provider value={view}>
      <div className={styles.shell} data-density={density}>
        <a className={styles.skip} href="#content">
          {t("shell.skipToContent")}
        </a>
        <TopBar
          session={session}
          identity={view.identity}
          health={view.health}
          tenants={tenants}
          tenant={tenant}
          supervisors={view.supervisors}
          navOpen={navOpen}
          onNav={setNavOpen}
          onTenant={(next) => change({ ...prefs, tenant: next })}
          prefs={prefs}
          onPrefs={change}
          onSignOut={signOut}
        />
        <Nav
          path={location.path}
          host={location.host}
          open={navOpen}
          onNavigate={() => setNavOpen(false)}
          footer={
            <CommandPalette
                commands={[
                  ...SCREENS.filter((s) => s.nav).map((s) => ({
                    id: `go:${s.path}`,
                    label: t("palette.go", { screen: t(s.nav as MessageKey) }),
                  })),
                  ...hostCommands,
                  { id: "theme:light", label: t("palette.theme", { theme: t("prefs.theme.light") }) },
                  { id: "theme:dark", label: t("palette.theme", { theme: t("prefs.theme.dark") }) },
                  { id: "theme:system", label: t("palette.theme", { theme: t("prefs.theme.system") }) },
                  { id: "density:compact", label: t("palette.density", { density: t("prefs.density.compact") }) },
                  { id: "density:comfortable", label: t("palette.density", { density: t("prefs.density.comfortable") }) },
                ]}
                onRun={(o) => {
                  const [kind, value] = o.id.split(":") as [string, string];
                  if (kind === "host") go(o.id.slice("host:".length));
                  else if (kind === "go") navigate(value);
                  else if (kind === "theme") change({ ...prefs, theme: value as Prefs["theme"] });
                  else if (kind === "density") change({ ...prefs, density: value as Prefs["density"] });
                }}
              />
          }
        />
        <ToastProvider>
          <main id="content" className={styles.main} tabIndex={-1}>
            {content}
          </main>
        </ToastProvider>
      </div>
    </DeploymentContext.Provider>
  );
}
