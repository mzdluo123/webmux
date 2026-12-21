// Surface output is text, not a nested terminal. Interpret SGR only; never
// dispatch device queries, OSC links or clipboard sequences to xterm.
const palette = [
  "var(--muted-foreground)",
  "var(--destructive)",
  "var(--success)",
  "var(--warning)",
  "var(--info)",
  "var(--chart-4)",
  "var(--chart-2)",
  "var(--foreground)",
];

function rgb(r: number, g: number, b: number) {
  return [r, g, b].every((c) => Number.isInteger(c) && c >= 0 && c <= 255)
    ? `rgb(${r} ${g} ${b})`
    : undefined;
}
function indexed(n: number) {
  if (!Number.isInteger(n) || n < 0 || n > 255) return;
  if (n < 16) return palette[n % 8];
  if (n >= 232) {
    const gray = 8 + (n - 232) * 10;
    return rgb(gray, gray, gray);
  }
  const channel = (v: number) => (v === 0 ? 0 : 55 + 40 * v);
  const i = n - 16;
  return rgb(
    channel(Math.floor(i / 36)),
    channel(Math.floor(i / 6) % 6),
    channel(i % 6),
  );
}

interface Style {
  fg?: string;
  bg?: string;
  bold?: boolean;
  dim?: boolean;
  italic?: boolean;
  underline?: boolean;
  strike?: boolean;
  inverse?: boolean;
}

function update(previous: Style, params: string): Style {
  let style = { ...previous };
  const args = params.split(";").map(Number);
  for (let i = 0; i < args.length; i++) {
    const n = args[i]!;
    if (n === 0) style = {};
    else if (n === 1) style.bold = true;
    else if (n === 2) style.dim = true;
    else if (n === 22) style.dim = style.bold = false;
    else if (n === 3 || n === 23) style.italic = n === 3;
    else if (n === 4 || n === 24) style.underline = n === 4;
    else if (n === 7 || n === 27) style.inverse = n === 7;
    else if (n === 9 || n === 29) style.strike = n === 9;
    else if (n === 39) delete style.fg;
    else if (n === 49) delete style.bg;
    else if (n === 38 || n === 48) {
      const mode = args[++i];
      const color =
        mode === 5
          ? indexed(args[++i]!)
          : mode === 2
            ? rgb(args[++i]!, args[++i]!, args[++i]!)
            : undefined;
      if (color) style[n === 38 ? "fg" : "bg"] = color;
    } else if ((n >= 30 && n <= 37) || (n >= 90 && n <= 97))
      style.fg = palette[n % 10];
    else if ((n >= 40 && n <= 47) || (n >= 100 && n <= 107))
      style.bg = palette[n % 10];
  }
  return style;
}

export function ternAnsi(text: string) {
  const runs: { start: number; text: string; style: Style }[] = [];
  let style: Style = {};
  let start = 0;
  const sequence =
    // oxlint-disable-next-line no-control-regex -- Parse ESC, BEL and ST as terminal sequence boundaries.
    /\x1b(?:\[([0-9;]*)([ -/]*[@-~])|[\]PX^_][^\x1b\x07]*(?:\x07|\x1b\\|$)|.)/gs;
  for (const match of text.matchAll(sequence)) {
    // Preserve visible text but cap DOM growth on alternating SGR runs.
    if (runs.length === 4096) {
      runs.push({
        start,
        text: text.slice(start).replace(sequence, ""),
        style: {},
      });
      return runs;
    }
    if (match.index > start)
      runs.push({ start, text: text.slice(start, match.index), style });
    if (match[2] === "m") style = update(style, match[1] ?? "");
    start = match.index + match[0].length;
  }
  if (start < text.length) runs.push({ start, text: text.slice(start), style });
  return runs;
}
