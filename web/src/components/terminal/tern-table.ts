import {
  entries,
  fields,
  label,
  record,
  type Props,
} from "../../hooks/terminal/tern-document.svelte";

export interface TableRow {
  id: string;
  cells: Props;
  data: Props;
}

function identified(value: unknown) {
  const seen = new Set<string>();
  const result: { id: string; data: Props }[] = [];
  for (const data of entries(value)) {
    const id = data.id;
    if (typeof id !== "string" || !id || seen.has(id)) continue;
    seen.add(id);
    result.push({ id, data });
  }
  return result;
}

export function tableRows(value: unknown): TableRow[] {
  return identified(value).map(({ id, data }) => ({
    id,
    data,
    cells: fields(data.cells),
  }));
}

export function cellText(cell: unknown): unknown {
  if (!record(cell)) return typeof cell === "boolean" ? String(cell) : cell;
  if (cell.text !== undefined) return cell.text;
  for (const item of Object.values(cell)) {
    if (record(item)) return item.text ?? item.title;
  }
  return "";
}

function cells(text: string) {
  let count = 0;
  for (const ch of text) {
    if (/[\p{Mark}\u200d]/u.test(ch)) continue;
    count +=
      /[\p{Script=Han}\p{Script=Hangul}\p{Script=Hiragana}\p{Script=Katakana}\p{Emoji_Presentation}\uff01-\uff60]/u.test(
        ch,
      )
        ? 2
        : 1;
  }
  return count;
}

export function truncateCell(value: unknown, budget: number, how: unknown) {
  if (how !== "middle" && how !== "start") return value;
  const text = label(value);
  if (cells(text) <= budget) return value;
  let room = Math.max(0, budget - 1);
  const chars = Array.from(text);
  let end = "";
  const base = text.slice(
    Math.max(text.lastIndexOf("/"), text.lastIndexOf("\\")) + 1,
  );
  const tail =
    how === "start"
      ? room
      : Math.max(
          Math.ceil(room / 2),
          base !== text ? Math.min(room - 1, cells(base) + 1) : 0,
        );
  let used = 0;
  while (chars.length && used < tail) {
    const ch = chars.pop() ?? "";
    const size = cells(ch);
    if (used + size > tail) break;
    used += size;
    end = ch + end;
  }
  room -= used;
  let start = "";
  if (how === "middle")
    for (const ch of chars) {
      room -= cells(ch);
      if (room < 0) break;
      start += ch;
    }
  return `${start}…${end}`;
}

function numeric(value: unknown) {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

interface Column {
  id: string;
  data: Props;
  width: number;
  priority: number;
  grow: number;
}

export function tableColumns(value: unknown, rows: TableRow[]): Column[] {
  return identified(value).map(({ id, data }) => {
    let width = cells(label(data.head)) + (data.sortable ? 2 : 0);
    for (const row of rows) {
      const cell = row.cells[id];
      let size = 0;
      if (record(cell) && (cell.meter || cell.spark)) size = 8;
      else {
        size = cells(label(cellText(cell)));
        if (record(cell)) {
          if (cell.button) size += fields(cell.button).icon ? 6 : 3;
          else if (cell.dot || cell.icon || cell.badge) size += 2;
        }
      }
      width = Math.max(width, size);
    }
    return {
      id,
      data,
      width,
      priority: numeric(data.priority),
      grow: Math.max(0, numeric(data.grow)),
    };
  });
}

export function fitColumns(cols: Column[], width: number, unit: number) {
  const sizes = cols.map((col) => {
    const natural = col.width * unit + 14;
    const min = col.grow ? Math.min(natural, 24 * unit + 14) : natural;
    return { ...col, natural, min };
  });
  let remaining = width;
  for (const col of sizes) remaining -= col.min;
  if (remaining < 0) {
    const order = [...sizes].sort((a, b) => b.priority - a.priority);
    while (remaining < 0 && order.length > 1) {
      const hidden = order.pop();
      if (!hidden) break;
      remaining += hidden.min;
      hidden.min = 0;
    }
  }
  const shown = sizes.filter((c) => c.min > 0);
  let flex = 0;
  let stretch = 0;
  for (const col of shown) {
    flex += col.grow;
    stretch += col.natural - col.min;
  }
  return shown.map((col) => {
    const px =
      remaining < 0
        ? Math.max(0, width)
        : remaining < stretch
          ? col.min + ((col.natural - col.min) * remaining) / stretch
          : col.natural +
            (flex ? ((remaining - stretch) * col.grow) / flex : 0);
    return { ...col, px, budget: Math.max(0, Math.floor((px - 14) / unit)) };
  });
}

export function pickRange(
  rows: TableRow[],
  picked: ReadonlySet<string>,
  anchor: string | undefined,
  id: string,
) {
  const next = new Set(picked);
  const first = anchor ? rows.findIndex((r) => r.id === anchor) : -1;
  if (first < 0) {
    if (!next.delete(id)) next.add(id);
  } else {
    const last = rows.findIndex((r) => r.id === id);
    for (let i = Math.min(first, last); i <= Math.max(first, last); i++) {
      const row = rows[i];
      if (row && !row.data.disabled) next.add(row.id);
    }
  }
  return next;
}

export function sparkPoints(spark: Props) {
  const values: number[] = Array.isArray(spark.values)
    ? spark.values.filter(Number.isFinite)
    : [];
  let min = Infinity;
  let max = -Infinity;
  for (const value of values) {
    min = Math.min(min, value);
    max = Math.max(max, value);
  }
  if (typeof spark.min === "number") min = spark.min;
  if (typeof spark.max === "number") max = spark.max;
  return values
    .map(
      (v, i) =>
        `${(100 * i) / Math.max(1, values.length - 1)},${max > min ? 15 - 14 * Math.min(1, Math.max(0, (v - min) / (max - min))) : 8}`,
    )
    .join(" ");
}

export function meterData(meter: Props) {
  const thresholds = fields(meter.thresholds);
  const parts = [];
  let total = 0;
  const tips = [];
  for (const part of entries(meter.parts)) {
    const value = Math.max(0, Math.min(1 - total, numeric(part.value)));
    if (!value) continue;
    total += value;
    parts.push({ token: part.token, value, hatch: !!part.hatch });
    if (part.label)
      tips.push(`${label(part.label)} ${Math.round(value * 100)}%`);
  }
  if (typeof meter.value === "number")
    total = Math.max(0, Math.min(1, meter.value));
  const level =
    typeof thresholds.bad === "number" && total >= thresholds.bad
      ? "bad"
      : typeof thresholds.warn === "number" && total >= thresholds.warn
        ? "warn"
        : undefined;
  if (!parts.length && total)
    parts.push({
      token: level === "bad" ? "error" : (level ?? meter.tone),
      value: total,
      hatch: false,
    });
  return { parts, level, total, title: label(meter.title) || tips.join(" · ") };
}
