// Links a host's screen writes (0073; DESIGN.md §4): under the host's own
// prefix for its own screens, and under /console/ for Control's, which name
// the other console's prefix. Nothing else can be written from the kit.

import type { AnchorHTMLAttributes } from "react";
import { hostConsoleHref } from "../router/paths";
import { go, ShellLink } from "../router/router";

export { Link as ConsoleLink } from "../router/router";

export type HostLinkProps = Omit<AnchorHTMLAttributes<HTMLAnchorElement>, "href"> & {
  /** A path inside the host's console, relative to its prefix ("approvals/42"). */
  to: string;
  query?: Record<string, string>;
};

/** The link component of one host's screens: every href under its own prefix. */
export function hostLink(host: string): (props: HostLinkProps) => ReturnType<typeof ShellLink> {
  return function HostLink({ to, query, ...rest }: HostLinkProps) {
    return <ShellLink {...rest} href={hostConsoleHref(host, to, query)} />;
  };
}

/** Goes to one of a host's screens, without a reload. */
export function navigateHost(host: string, path: string, opts: { replace?: boolean; query?: Record<string, string> } = {}): void {
  go(hostConsoleHref(host, path, opts.query), opts.replace ? { replace: true } : {});
}
