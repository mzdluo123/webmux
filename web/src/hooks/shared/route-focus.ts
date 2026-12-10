import { onMount, tick } from "svelte";
import { shellUi } from "./shell.svelte";

/** Focuses newly rendered routes without stealing focus from their own inputs. */
export function useRouteFocus() {
  let pending: string | undefined;
  let observer: MutationObserver | undefined;
  let observing = false;

  const stopObserving = () => {
    if (!observing) return;
    observer?.disconnect();
    observing = false;
  };

  const startObserving = () => {
    if (observing || !observer) return;
    const root = document.getElementById("app");
    if (!root) return;
    observer.observe(root, { childList: true, subtree: true });
    observing = true;
  };

  const focusTarget = () => {
    if (!pending) {
      stopObserving();
      return;
    }
    const target = document.querySelector<HTMLElement>(pending);
    if (!target) return;
    const main = pending.startsWith("main");
    const active = document.activeElement;
    // Keep a page's input autofocus or focus the user moved as it loaded.
    if (
      main
        ? target.contains(active)
        : active &&
          active !== document.body &&
          !active.closest('[data-slot="drawer-content"]')
    ) {
      pending = undefined;
      stopObserving();
      return;
    }
    if (main) target.tabIndex = -1;
    target.focus({ preventScroll: true });
    if (main || document.activeElement === target) {
      pending = undefined;
      stopObserving();
    }
  };

  onMount(() => {
    observer = new MutationObserver(focusTarget);
    if (pending) startObserving();
    return () => {
      stopObserving();
      observer = undefined;
    };
  });

  return (target: "main" | "sidebar-opener" = "main") => {
    // The open drawer owns focus while changing the route underneath it.
    if (shellUi.drawerOpen) return;
    pending =
      target === "main"
        ? 'main:not([data-cache-hidden="true"]), [role="main"]:not([data-cache-hidden="true"])'
        : ".app-shell-main [data-sidebar-opener]";
    startObserving();
    void tick().then(focusTarget);
  };
}
