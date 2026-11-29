// The host's screens, loaded once from its manifest and provided to the shell
// (0073; ./screens.ts). With no manifest named on the page there is nothing
// to load and no request is made: the context is null, and the shell and its
// navigation are what they were before a host could offer a screen.

import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import type { HostFetch } from "../i18n/host";
import { loadHostScreens, type DeclaredScreens, type HostScreens } from "./screens";

export const HostScreensContext = createContext<HostScreens | null>(null);

/** The host's screens in scope, or null when the host offers none. */
export function useHostScreens(): HostScreens | null {
  return useContext(HostScreensContext);
}

export function HostScreensProvider({
  declared,
  fetcher,
  children,
}: {
  declared: DeclaredScreens | null;
  fetcher?: HostFetch;
  children: ReactNode;
}) {
  const [screens, setScreens] = useState<HostScreens | null>(() =>
    declared ? { host: declared.host, state: "loading", screens: [], refused: [] } : null,
  );
  useEffect(() => {
    if (!declared) {
      setScreens(null);
      return;
    }
    const abort = new AbortController();
    setScreens({ host: declared.host, state: "loading", screens: [], refused: [] });
    loadHostScreens(declared, fetcher, abort.signal).then(
      (loaded) => {
        // A host's developer reads why an entry was dropped here; the
        // operator is told that one was, in the navigation.
        for (const r of loaded.refused) console.warn(`hoplock: ${declared.host}'s screen #${r.index} is not listed: ${r.reason}`);
        setScreens(loaded);
      },
      () => {
        // Aborted: this page moved on, and the next load answers.
      },
    );
    return () => abort.abort();
  }, [declared?.host, declared?.manifest, fetcher]);
  return <HostScreensContext.Provider value={screens}>{children}</HostScreensContext.Provider>;
}
