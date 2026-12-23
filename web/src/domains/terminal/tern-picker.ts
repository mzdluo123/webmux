type Row = Record<string, unknown>;

// A set can carry changes alongside the last complete catalog. Consume those
// fields once, so later selection and query updates never replay them.
export function mergePickerCatalog(props: Row) {
  const { itemsAdd, itemsDel } = props;
  if (!Array.isArray(itemsAdd) && !Array.isArray(itemsDel)) return;
  const rows = new Map<string, Row>();
  for (const source of [props.items, itemsAdd]) {
    if (!Array.isArray(source)) continue;
    for (const row of source) {
      if (typeof row?.id === "string") rows.set(row.id, row);
    }
  }
  if (Array.isArray(itemsDel)) {
    for (const id of itemsDel) if (typeof id === "string") rows.delete(id);
  }
  props.items = [...rows.values()];
  delete props.itemsAdd;
  delete props.itemsDel;
}

// The catalogue can outlive many order changes (search, scope, recent rows).
// Keep the index independent of the visible projection and the cursor.
export function pickerIndex(items: Row[]) {
  const index = new Map<string, Row>();
  for (const row of items) {
    if (typeof row.id === "string" && !row.hidden) index.set(row.id, row);
  }
  return index;
}

export interface PickerCatalogue {
  rows: { key: string; item: Row; group: boolean }[];
  index: Map<string, Row>;
  visible: { has(id: string): boolean; size: number };
}

export function pickerRows(
  index: Map<string, Row>,
  order: unknown,
  slice?: PickerWindow,
): PickerCatalogue {
  const rows: PickerCatalogue["rows"] = [];
  if (slice) {
    return {
      rows,
      index,
      visible: {
        size: slice.size,
        has: (id) => index.has(id) && slice.order.includes(id),
      },
    };
  }
  const visible = new Set<string>();
  for (const key of Array.isArray(order) ? order : index.keys()) {
    if (typeof key === "string") {
      const item = index.get(key);
      if (!item || visible.has(key)) continue;
      rows.push({ key: `row:${key}`, item, group: false });
      visible.add(key);
    } else if (
      key &&
      typeof key === "object" &&
      typeof key.group === "string" &&
      !key.hidden
    ) {
      rows.push({ key: `group:${rows.length}`, item: key, group: true });
    }
  }
  return { rows, visible, index };
}

export function pickerWindow(p: Row) {
  if (!p.window || p.layout === "tiles" || p.flow === "up") return;
  const { at, size } = p.window as Row;
  if (
    typeof at !== "number" ||
    !Number.isInteger(at) ||
    at < 0 ||
    typeof size !== "number" ||
    !Number.isInteger(size) ||
    size > 1_048_576
  )
    return;
  const order = Array.isArray(p.order)
    ? p.order
    : Array.isArray(p.items)
      ? p.items.map((item) => item?.id)
      : [];
  if (
    at + order.length > size ||
    !order.every((id) => typeof id === "string" && id.length)
  )
    return;
  return { at, size, order: order as string[] };
}

export interface PickerWindow {
  at: number;
  size: number;
  order: string[];
}

export function samePickerList(a: PickerWindow, b: PickerWindow) {
  if (a.size !== b.size) return false;
  const end = Math.min(a.at + a.order.length, b.at + b.order.length);
  for (let i = Math.max(a.at, b.at); i < end; i++) {
    if (a.order[i - a.at] !== b.order[i - b.at]) return false;
  }
  return true;
}

// A million rows exceed browser layout limits. Scale the scroll track only,
// leaving the mounted rows at their real height and both endpoints reachable.
export function pickerTrack(size: number, row: number, height: number) {
  const full = size * row;
  const track = Math.min(full, 16_000_000);
  const max = Math.max(0, full - height);
  const scale = full === track ? 1 : (track - height) / max;
  return {
    track,
    reveal(index: number, top: number) {
      const y = index * row;
      return (
        Math.max(0, Math.min(y, Math.max(y + row - height, top / scale))) *
        scale
      );
    },
    span(top: number) {
      const y = Math.min(max, Math.max(0, top / scale));
      const from = Math.max(0, Math.floor(y / row) - 3);
      const to = Math.min(size, Math.ceil((y + height) / row) + 3);
      return { from, to, offset: from * row - y * (1 - scale) };
    },
  };
}

// Ranges are UTF-16 offsets into the displayed label, not HTML or a pattern.
export function pickerHighlights(text: string, hits: unknown) {
  if (!Array.isArray(hits)) return;
  const spans: { t: string; s?: string }[] = [];
  let at = 0;
  for (const hit of hits) {
    if (!Array.isArray(hit)) continue;
    const [from, to] = hit;
    if (
      !Number.isInteger(from) ||
      !Number.isInteger(to) ||
      from < at ||
      to <= from ||
      to > text.length
    )
      continue;
    if (from > at) spans.push({ t: text.slice(at, from) });
    spans.push({ t: text.slice(from, to), s: "mark" });
    at = to;
  }
  if (!at) return;
  if (at < text.length) spans.push({ t: text.slice(at) });
  return spans;
}

export function pickerFact(value: unknown, format: unknown) {
  if (typeof value !== "number" || format !== "num") return value;
  if (value >= 1_000_000) return `${+(value / 1_000_000).toFixed(2)}M`;
  if (value >= 1_000) return `${+(value / 1_000).toFixed(1)}k`;
  return value;
}
