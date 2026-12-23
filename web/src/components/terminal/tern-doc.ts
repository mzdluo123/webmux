type Run = { node: Text; start: number; end: number; offset: number };

// Match text nodes in order rather than looking up the selected string. Two
// paragraphs may contain the same words, and the source includes Markdown
// delimiters, list bullets, headings and link targets the preview omits.
export function documentRuns(root: HTMLElement, source: string) {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  const runs: Run[] = [];
  let cursor = 0;
  for (let next = walker.nextNode(); next; next = walker.nextNode()) {
    const node = next as Text;
    if (
      !node.data.trim() ||
      node.parentElement?.closest("button,svg,[aria-hidden=true]")
    )
      continue;
    const whole = source.indexOf(node.data, cursor);
    if (whole !== -1) {
      cursor = whole + node.length;
      runs.push({ node, start: whole, end: cursor, offset: 0 });
    } else {
      for (const match of node.data.matchAll(/\S+/g)) {
        const start = source.indexOf(match[0], cursor);
        if (start < 0) continue;
        cursor = start + match[0].length;
        runs.push({ node, start, end: cursor, offset: match.index });
      }
    }
  }
  return runs;
}

export function sourceRange(runs: Run[], range: Range) {
  let at: number | undefined;
  let end = 0;
  for (const run of runs) {
    if (!range.intersectsNode(run.node)) continue;
    const first = range.startContainer === run.node ? range.startOffset : 0;
    const last =
      range.endContainer === run.node ? range.endOffset : run.node.length;
    const left = run.start + Math.max(0, first - run.offset);
    const right = Math.min(run.end, run.start + last - run.offset);
    if (left >= right && !range.collapsed) continue;
    at ??= left;
    end = right;
  }
  return at === undefined ? undefined : { at, end };
}

export function quoteRange(runs: Run[], at: number, length: number) {
  let lo = 0;
  let hi = runs.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (runs[mid]!.end <= at) lo = mid + 1;
    else hi = mid;
  }
  const first = runs[lo];
  while (lo < runs.length && runs[lo]!.start < at + length) lo++;
  const last = runs[lo - 1];
  if (!first || !last || first.start > last.start) return;
  const range = new Range();
  range.setStart(first.node, first.offset + Math.max(0, at - first.start));
  range.setEnd(
    last.node,
    last.offset + Math.min(last.end, at + length) - last.start,
  );
  return range;
}

export function cardGaps(top: number[], heights: number[], active: number) {
  for (let i = active - 1; i >= 0; i--)
    top[i] = Math.min(top[i]!, top[i + 1]! - heights[i]! - 8);
  let end = 0;
  return top.map((y, i) => {
    const gap = Math.max(0, y - end);
    end += gap + heights[i]! + 8;
    return gap;
  });
}

export function replaceDocument(input: HTMLTextAreaElement, next: string) {
  const old = input.value;
  if (old === next) return;
  let prefix = 0;
  while (prefix < old.length && old[prefix] === next[prefix]) prefix++;
  let suffix = 0;
  while (
    suffix < Math.min(old.length, next.length) - prefix &&
    old[old.length - suffix - 1] === next[next.length - suffix - 1]
  )
    suffix++;
  input.setRangeText(
    next.slice(prefix, next.length - suffix),
    prefix,
    old.length - suffix,
    "preserve",
  );
}

const markers: Record<string, string> = { b: "**", i: "*", e: "`", s: "~~" };

// Browser editing commands keep formatting changes on the native undo stack.
export function formatMarkdown(
  input: HTMLTextAreaElement,
  event: KeyboardEvent,
) {
  const text = input.value;
  const start = input.selectionStart;
  const end = input.selectionEnd;
  const before = text.slice(text.lastIndexOf("\n", start - 1) + 1, start);
  const list = /^(\s*)([-+*]|\d+[.)]) (?:\[[ xX]\] )?/.exec(before);
  let insert: string;
  let select: [number, number] | undefined;
  if (event.metaKey || event.ctrlKey) {
    const marker = markers[event.key.toLowerCase()];
    if (!marker || (marker === "~~" && !event.shiftKey)) return;
    const wrapped =
      text.slice(0, start).endsWith(marker) &&
      text.slice(end).startsWith(marker);
    const shift = wrapped ? -marker.length : marker.length;
    if (wrapped) input.setSelectionRange(start + shift, end - shift);
    const selection = text.slice(start, end);
    insert = wrapped ? selection : marker + selection + marker;
    select = [start + shift, end + shift];
  } else if (event.key === "Tab" && list) {
    const line = start - before.length;
    const remove = event.shiftKey ? Math.min(2, list[1]!.length) : 0;
    input.setSelectionRange(line, line + remove);
    insert = event.shiftKey ? "" : "  ";
    select = [start + insert.length - remove, end + insert.length - remove];
  } else if (event.key === "Enter" && !event.shiftKey && list) {
    if (list[0] === before) {
      input.setSelectionRange(start - before.length, end);
      insert = "";
    } else
      insert =
        "\n" +
        list[0]
          .replace(/\d+/, (n) => String(Number(n) + 1))
          .replace(/\[[xX]\]/, "[ ]");
  } else return;
  event.preventDefault();
  if (!document.execCommand("insertText", false, insert)) {
    input.setRangeText(insert, input.selectionStart, input.selectionEnd, "end");
    input.dispatchEvent(new Event("input", { bubbles: true }));
  }
  if (select) input.setSelectionRange(...select);
}
