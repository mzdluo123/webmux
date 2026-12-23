type JsonObject = Record<string, unknown>;
type Container = unknown[] | JsonObject;
type Range = { start: number; end: number; keys?: string[] };

export interface JsonRow {
  key?: string;
  indexWidth?: number;
  text: string;
  kind?: string;
  children?: () => JsonRow[];
  range?: boolean;
}

function container(value: unknown): value is Container {
  return value !== null && typeof value === "object";
}

function literal(value: unknown): string {
  return JSON.stringify(value) ?? "null";
}

// Stop as soon as the one-line budget is spent, including on deep input.
function compact(value: unknown, budget: number): string | undefined {
  if (budget <= 0) return;
  if (!container(value)) {
    if (
      typeof value === "string" &&
      (value.length > budget || value.includes("\n"))
    )
      return;
    const text = literal(value);
    return text.length <= budget ? text : undefined;
  }
  const array = Array.isArray(value);
  let result = array ? "[" : "{";
  if (array) {
    for (const child of value) {
      if (result.length > 1) result += ", ";
      const item = compact(child, budget - result.length - 1);
      if (item == null) return;
      result += item;
    }
    return result + "]";
  }
  for (const key in value) {
    if (!Object.hasOwn(value, key)) continue;
    if (result.length > 1) result += ", ";
    result += `${key}: `;
    const item = compact(value[key], budget - result.length - 1);
    if (item == null) return;
    result += item;
  }
  return result + "}";
}

function booleans(items: unknown[], start: number, end: number) {
  let yes = 0;
  for (let i = start; i < end; i++) if (items[i]) yes++;
  const no = end - start - yes;
  const rare = yes <= no;
  const runs: string[] = [];
  for (let i = start; i < end; i++) {
    if (items[i] !== rare) continue;
    if (runs.length === 5) {
      runs.push("…");
      break;
    }
    const first = i;
    while (i + 1 < end && items[i + 1] === rare) i++;
    runs.push(first === i ? `${i}` : `${first}‥${i}`);
  }
  return (
    `${yes} true, ${no} false` +
    (runs.length ? ` · ${rare} at ${runs.join(" ")}` : "")
  );
}

function preview(value: Container, range: Range) {
  const { start, end, keys } = range;
  const array = Array.isArray(value);
  const count = end - start;
  if (array && typeof value[start] === "boolean") {
    let i = start;
    while (i < end && typeof value[i] === "boolean") i++;
    if (i === end) return `(${count}) ${booleans(value, start, end)}`;
  }
  const parts: string[] = [];
  for (let i = start; i < end && parts.length < 3; i++) {
    const key = keys?.[i] ?? String(i);
    const item = (value as JsonObject)[key];
    const text = container(item)
      ? Array.isArray(item)
        ? "[…]"
        : "{…}"
      : typeof item === "string" && item.length > 30
        ? literal(item.slice(0, 30) + "…")
        : literal(item);
    parts.push(array ? text : `${key}: ${text}`);
  }
  if (count > parts.length) parts.push("…");
  return array ? `(${count}) [${parts.join(", ")}]` : `{${parts.join(", ")}}`;
}

function bounds(value: Container): Range {
  if (Array.isArray(value)) return { start: 0, end: value.length };
  const keys = Object.keys(value);
  return { start: 0, end: keys.length, keys };
}

function row(
  key: string | undefined,
  value: unknown,
  indexWidth?: number,
): JsonRow {
  if (typeof value === "string" && value.includes("\n")) {
    return {
      key,
      indexWidth,
      text: `${value.split("\n", 1)[0]}…`,
      children: () =>
        value
          .split("\n")
          .map((text, i) => ({ key: String(i), text, kind: "string" })),
    };
  }
  if (!container(value))
    return { key, indexWidth, text: literal(value), kind: typeof value };
  const short = compact(value, 60);
  if (short) return { key, indexWidth, text: short };
  const range = bounds(value);
  return {
    key,
    indexWidth,
    text: preview(value, range),
    children: () => rows(value, range),
  };
}

function stride(items: unknown[], start: number, end: number) {
  if (end - start <= 10) return 1;
  const bool = typeof items[start] === "boolean";
  let width = bool ? 50 : 10;
  for (let i = start; i < end; i++) {
    const item = items[i];
    if (bool && typeof item === "boolean") continue;
    if (
      bool ||
      (item !== null && typeof item !== "number" && typeof item !== "string")
    )
      return 1;
    if (typeof item === "string" && (item.length > 20 || item.includes("\n")))
      return 1;
    if (literal(item).length > 6) width = 5;
  }
  return width;
}

function rows(value: Container, { start, end, keys }: Range): JsonRow[] {
  const array = Array.isArray(value);
  const width = array ? stride(value, start, end) : 1;
  const indexWidth = array ? String(end - 1).length : undefined;
  const result: JsonRow[] = [];
  if (end - start > 50 * width) {
    const step = 10 ** (Math.ceil(Math.log10(end - start)) - 1);
    for (let i = start; i < end; i += step) {
      const range = { start: i, end: Math.min(end, i + step), keys };
      result.push({
        key: `${i}‥${range.end - 1}`,
        text: preview(value, range),
        range: true,
        children: () => rows(value, range),
      });
    }
    return result;
  }
  for (let i = start; i < end; i += width) {
    const key = keys?.[i] ?? String(i);
    if (width === 1) {
      result.push(row(key, (value as JsonObject)[key], indexWidth));
      continue;
    }
    let text = "";
    for (let j = i; j < Math.min(end, i + width); j++) {
      if (j > i && (width !== 50 || (j - i) % 10 === 0)) text += " ";
      const item = (value as unknown[])[j];
      text += width === 50 ? (item ? "■" : "□") : literal(item);
    }
    result.push({ key, indexWidth, text });
  }
  return result;
}

export function jsonRows(value: unknown): JsonRow[] {
  if (!container(value)) return [row(undefined, value)];
  const range = bounds(value);
  return range.end ? rows(value, range) : [row(undefined, value)];
}
