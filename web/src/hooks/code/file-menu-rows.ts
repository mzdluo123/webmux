import type { FileTarget } from "../../domains/code/code-file-actions";
import { longPress } from "../shared/long-press";

export type FileMenu = (
  node: FileTarget,
  at: HTMLElement | { x: number; y: number },
  row: HTMLElement,
) => void;

// Delegate to the list so refreshing a row cannot cancel a pending hold.
export function fileMenuRows(getMenu: () => FileMenu | undefined) {
  const rows = new WeakMap<HTMLElement, FileTarget>();
  const register = (node: FileTarget) => (element: HTMLElement) => {
    rows.set(element, node);
  };
  const hold = longPress((row) => {
    const node = rows.get(row);
    if (node) getMenu()?.(node, row, row);
  }, "button[data-file-entry]");
  return { hold, register };
}
