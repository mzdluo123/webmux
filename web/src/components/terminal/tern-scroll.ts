import type { TernDocument } from "../../hooks/terminal/tern-document.svelte";

// A node can own a viewport (ANSI output, picker) or be inside one. Ignore
// viewports belonging to descendants, e.g. a code block in a transcript.
export function scrollSurface(
  root: HTMLElement,
  doc: TernDocument,
  op: NonNullable<TernDocument["scroll"]>,
) {
  const target = root.querySelector<HTMLElement>(
    `[data-tern-id="${CSS.escape(op.node.id)}"]`,
  );
  if (!target) return;
  const selector = "[data-scroll-area-viewport]";
  let viewport =
    Array.from(target.querySelectorAll<HTMLElement>(selector)).find(
      (element) =>
        element.closest("[data-tern-id]") === target &&
        element.scrollHeight > element.clientHeight,
    ) ?? target.closest<HTMLElement>(selector);
  while (viewport && viewport.scrollHeight <= viewport.clientHeight)
    viewport = viewport.parentElement?.closest<HTMLElement>(selector) ?? null;
  if (
    !viewport ||
    !root.contains(viewport) ||
    (!doc.screen && viewport.hasAttribute("data-transcript"))
  )
    return;
  const line = parseFloat(getComputedStyle(viewport).lineHeight) || 20;
  const { direction } = op;
  if (direction === "start" || direction === "end")
    viewport.scrollTop = direction === "start" ? 0 : viewport.scrollHeight;
  else {
    const step = direction.startsWith("page-")
      ? Math.max(line, viewport.clientHeight - line)
      : line;
    viewport.scrollTop += direction.endsWith("-up") ? -step : step;
  }
}
