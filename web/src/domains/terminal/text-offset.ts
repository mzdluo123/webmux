// Offsets are UTF-16, as on the Tern wire.
function segment(text: string, at: number, granularity: "grapheme" | "word") {
  const found = new Intl.Segmenter(undefined, { granularity })
    .segment(text)
    .containing(Math.min(at, text.length - 1));
  return found
    ? { from: found.index, to: found.index + found.segment.length }
    : { from: at, to: at };
}

export function wordAt(text: string, at: number) {
  return segment(text, at, "word");
}

export function lineAt(text: string, at: number) {
  const end = text.indexOf("\n", at);
  return {
    from: at === 0 ? 0 : text.lastIndexOf("\n", at - 1) + 1,
    to: end < 0 ? text.length : end,
  };
}

/** The caret offset nearest a viewport point, over `parts` holding `text` in
 * order. Decorations drawn between the parts never count. */
export function offsetAtPoint(
  parts: readonly Element[],
  text: string,
  x: number,
  y: number,
): number {
  const nodes = parts.flatMap((part) =>
    part.firstChild instanceof Text ? [part.firstChild] : [],
  );
  if (!parts[0] || !nodes.length) return 0;
  const lineHeight = parseFloat(getComputedStyle(parts[0]).lineHeight) || 0;
  const range = document.createRange();
  function precedes(index: number) {
    let at = index;
    for (const node of nodes) {
      if (at >= node.length) {
        at -= node.length;
        continue;
      }
      range.setStart(node, at);
      range.setEnd(node, at + 1);
      const rect = range.getBoundingClientRect();
      const middle = (rect.top + rect.bottom) / 2;
      const half = Math.max(lineHeight, rect.height) / 2;
      if (middle + half <= y) return true;
      // A line break ends its own line; a click past it stays on that line.
      return (
        middle - half <= y &&
        text[index] !== "\n" &&
        (rect.left + rect.right) / 2 < x
      );
    }
    return false;
  }
  let low = 0;
  let high = text.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (precedes(middle)) low = middle + 1;
    else high = middle;
  }
  return low < text.length ? segment(text, low, "grapheme").from : low;
}
