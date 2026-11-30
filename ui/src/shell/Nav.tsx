// The navigation (DESIGN.md §4): fixed, labelled — never icon-only — and
// listing only the screens that exist (../screens/registry), then a host's
// (0073): each screen its manifest lists with a navigation entry, offered
// only to an operator holding its permission in the tenant in scope, linking
// under the host's own prefix and never under /console/, and named in the
// host's catalogue. The host's entries wait for its manifest and its
// catalogue, so none appears under its code and then changes; a manifest
// that could not be loaded, or an entry that was refused, is a gap named
// here, never an error.

import { useContext, type ReactNode } from "react";
import type { HostScreen } from "../host/screens";
import { useHostScreens } from "../host/HostScreensProvider";
import { useHostScreenLabel } from "../host/HostScreen";
import { HostCatalogueContext } from "../i18n/host";
import { useI18n } from "../i18n/I18n";
import { Link, match, ShellLink } from "../router/router";
import { SCREENS } from "../screens/registry";
import { holds } from "./chrome";
import { useDeployment } from "./Shell";
import styles from "./Nav.module.css";

/** The host's screens an operator is offered an entry for: listed with one, and holding its permission. */
export function offeredHostScreens(screens: readonly HostScreen[], allowed: (permission: string) => boolean): HostScreen[] {
  return screens.filter((s) => s.nav !== undefined && allowed(s.permission));
}

export function Nav({
  path,
  host,
  open,
  onNavigate,
  footer,
}: {
  path: string;
  /** The pathname, when it is inside a host's console. */
  host: string | null;
  open: boolean;
  onNavigate(): void;
  footer?: ReactNode;
}) {
  const { t } = useI18n();
  const screens = useHostScreens();
  const catalogue = useContext(HostCatalogueContext);
  const { session, tenant } = useDeployment();
  const settled = screens !== null && screens.state !== "loading" && catalogue?.state !== "loading";
  const offered = settled ? offeredHostScreens(screens.screens, (p) => holds(session, tenant, p)) : [];
  const named = screens ? `\u2068${screens.host}\u2069` : "";
  const gap = !settled
    ? null
    : screens.state === "failed"
      ? t("hostScreens.gap.manifest", { host: named })
      : screens.refused.length > 0
        ? t("hostScreens.gap.refused", { host: named, count: screens.refused.length })
        : null;
  return (
    <nav
      id="console-nav"
      className={styles.nav}
      data-open={open || undefined}
      aria-label={t("shell.nav.label")}
      data-host-screens={screens === null ? undefined : settled ? screens.state : "loading"}
    >
      <p className={styles.product}>{t("app.name")}</p>
      <ul className={styles.list}>
        {SCREENS.filter((s) => s.nav).map((s) => {
          const section = s.section ?? s.path;
          const active = match(s.path, path) !== null || path === section || path.startsWith(section + "/");
          return (
            <li key={s.id}>
              <Link
                to={s.path}
                className={styles.item}
                aria-current={active ? "page" : undefined}
                onClick={onNavigate}
              >
                {t(s.nav as NonNullable<typeof s.nav>)}
              </Link>
            </li>
          );
        })}
      </ul>
      {screens && (offered.length > 0 || gap) ? (
        <div className={styles.host} data-host-nav={screens.host}>
          {offered.length > 0 ? (
            <ul className={styles.list} aria-label={t("nav.host.label", { host: named })}>
              {offered.map((s) => (
                <li key={s.path}>
                  <HostEntry screen={s} active={host !== null && match(s.path, host) !== null} onNavigate={onNavigate} />
                </li>
              ))}
            </ul>
          ) : null}
          {gap ? (
            <p className={styles.gap} data-host-gap={screens.state === "failed" ? "manifest" : "refused"}>
              {gap}
            </p>
          ) : null}
        </div>
      ) : null}
      <div className={styles.footer}>{footer}</div>
    </nav>
  );
}

function HostEntry({ screen, active, onNavigate }: { screen: HostScreen; active: boolean; onNavigate(): void }) {
  const label = useHostScreenLabel(screen);
  return (
    <ShellLink href={screen.path} className={styles.item} aria-current={active ? "page" : undefined} onClick={onNavigate} data-host-entry={screen.path}>
      {label}
    </ShellLink>
  );
}
