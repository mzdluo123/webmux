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

export function pickerRows(index: Map<string, Row>, order: unknown) {
  const rows: { key: string; item: Row; group: boolean }[] = [];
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
  return { rows, visible };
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
