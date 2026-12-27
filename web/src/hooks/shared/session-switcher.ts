import { getContext, setContext } from "svelte";
import { globalShortcut, watchGlobalShortcut } from "./global-shortcut";

const key = Symbol("session switcher");
type OpenSwitcher = (invoker: HTMLElement | null) => void;

export function provideSessionSwitcher(open: OpenSwitcher) {
  setContext(key, open);
}

export function findSessionSwitcher() {
  return getContext<OpenSwitcher | undefined>(key);
}

export const sessionSwitcherShortcut = globalShortcut("k");

export function watchSessionSwitcherShortcut(
  available: () => boolean,
  open: OpenSwitcher,
) {
  return watchGlobalShortcut(sessionSwitcherShortcut, available, () => {
    const active = document.activeElement;
    open(active instanceof HTMLElement ? active : null);
  });
}
