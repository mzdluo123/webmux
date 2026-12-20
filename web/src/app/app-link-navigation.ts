import { appPathname, publicPath } from "../platform/web-base";
import { updateAddress } from "../platform/navigation";
import { matchRoute } from "../hooks/shared/route";
import { syncHostFromPath } from "../hooks/shared/hosts.svelte";
import { shellUi } from "../hooks/shared/shell.svelte";
import { workbenchLayout } from "../domains/workspace/workbench-layout.svelte";
import { navigateRaw } from "../platform/api";
import {
  hostRoutePath,
  legacyHome,
  parseHostPath,
  stripHostPrefix,
} from "../platform/host-path";
import { activeHostId } from "../platform/storage";

export interface AppLinkNavigationTarget {
  sessionId: () => string;
  activateSession: (id: string) => boolean;
  reopenSession: (id: string) => boolean;
  setPendingSessionOpen: (id: string) => void;
}

export function normalizeLegacyNewPath(rawPathname: string): string {
  const pathname = syncHostFromPath(rawPathname);
  const rootPath = legacyHome(pathname);
  if (!rootPath) return pathname;
  workbenchLayout.value = "queue";
  workbenchLayout.attentionOnly = false;
  workbenchLayout.queueView = "composer";
  updateAddress(rootPath);
  shellUi.requestQuickStartFocus("auto");
  return rootPath;
}

// Plain anchors to app routes would reload the whole document, which blanks
// an iOS standalone PWA; route them through history instead.
export function createAppLinkHandler(target: AppLinkNavigationTarget) {
  return (event: MouseEvent) => {
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    const anchor =
      event.target instanceof Element ? event.target.closest("a") : null;
    if (!anchor || anchor.hasAttribute("download")) return;
    if (anchor.target && anchor.target !== "_self") return;
    const url = new URL(anchor.href, location.href);
    if (url.origin !== location.origin) return;
    const pathname = appPathname(url.pathname);
    const inner = stripHostPrefix(pathname);
    const targetRoute = matchRoute(pathname);
    const appRoute = inner === "/" || targetRoute.name !== "sessions";
    if (!appRoute) return;
    const destination = hostRoutePath(pathname + url.search + url.hash);
    const destUrl = new URL(publicPath(destination), location.origin);
    const sameHost =
      parseHostPath(appPathname(destUrl.pathname)).hostId === activeHostId();
    // References to an open split pane select it without replacing the
    // layout, including when its ID is the current route's anchor.
    if (
      sameHost &&
      targetRoute.name === "terminal" &&
      !url.search &&
      !url.hash
    ) {
      event.preventDefault();
      if (target.activateSession(targetRoute.id)) return;
      if (
        targetRoute.id === target.sessionId() &&
        target.reopenSession(targetRoute.id)
      ) {
        return;
      }
      target.setPendingSessionOpen(targetRoute.id);
      navigateRaw(destUrl.pathname);
      return;
    }
    if (
      destUrl.pathname === location.pathname &&
      destUrl.search === location.search
    )
      return;
    event.preventDefault();
    navigateRaw(destUrl.pathname + destUrl.search + destUrl.hash);
  };
}
