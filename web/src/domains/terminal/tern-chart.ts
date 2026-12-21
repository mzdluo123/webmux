type Point = {
  id: string | number;
  disabled: boolean;
  x: number;
  y: number;
  size: number;
  group: string;
  label: string;
  title: string;
};

type Box = { left: number; top: number; right: number; bottom: number };

function text(value: unknown) {
  return typeof value === "string" ? value.trim() : "";
}

function finite(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value);
}

function readPoints(raw: unknown, log: boolean) {
  const points: Point[] = [];
  if (!Array.isArray(raw)) return points;
  const seen = new Set<string>();
  for (const item of raw) {
    if (!item || typeof item !== "object") continue;
    const { id, x, y, size, group, label, title, hidden, disabled } =
      item as Record<string, unknown>;
    if (
      hidden === true ||
      (id !== undefined &&
        (typeof id !== "string" || !id.trim() || seen.has(id))) ||
      !finite(x) ||
      !finite(y) ||
      (log && x <= 0)
    )
      continue;
    // A point without a wire id contributes to the plot but cannot send an
    // event. Numeric render keys cannot collide with the string wire ids.
    if (id !== undefined) seen.add(id);
    points.push({
      id: id ?? points.length,
      disabled: id === undefined || disabled === true || !!text(disabled),
      x,
      y,
      size: finite(size) && size > 0 ? size : 0,
      group: text(group),
      label: text(label) || text(title) || id || `${x}, ${y}`,
      title: text(title),
    });
  }
  return points;
}

function numberLabel(value: number) {
  const tick = Number(value.toPrecision(6));
  return String(Number.isFinite(tick) ? tick : value);
}

function linearTicks(low: number, high: number, count: number) {
  const rough = (high - low) / count;
  if (!(rough > 0) || !Number.isFinite(rough))
    return low === high ? [low] : [low, high];
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = ([1, 2, 5].find((n) => n * power >= rough) ?? 10) * power;
  const start = Math.ceil(low / step);
  const ticks = [];
  for (let i = 0; i <= count; i++) {
    const value = (start + i) * step;
    if (value > high) break;
    if (value >= low) ticks.push(value);
  }
  return ticks.length ? ticks : [low, high];
}

function axis(points: Point[], key: "x" | "y", count: number, log = false) {
  let low = Infinity,
    high = -Infinity;
  for (const point of points) {
    const value = point[key];
    low = Math.min(low, value);
    high = Math.max(high, value);
  }
  if (high === -Infinity) return { ticks: [0], fraction: () => 0.5 };
  const min = log ? Math.log10(low) : low;
  const max = log ? Math.log10(high) : high;
  const ticks: number[] = [];
  if (log && max - min >= 1) {
    for (let i = Math.floor(min); i <= max; i++) {
      for (const factor of [1, 2, 5]) {
        const value = factor * 10 ** i;
        if (value >= low && value <= high) ticks.push(value);
      }
    }
  } else {
    ticks.push(...linearTicks(low, high, count));
  }
  function fraction(value: number) {
    if (min === max) return 0.5;
    if (log) return (Math.log10(value) - min) / (max - min);
    if (!Number.isFinite(max - min))
      return (value / 2 - min / 2) / (max / 2 - min / 2);
    return (value - min) / (max - min);
  }
  return { ticks, fraction };
}

// Index occupied rectangles by horizontal band. A crowded chart should not
// scan the entire catalog for every candidate marker and label position.
function occupancy(right: number, bottom: number) {
  const bands = new Map<number, Box[]>();
  return (box: Box) => {
    if (box.left < 0 || box.top < 0 || box.right > right || box.bottom > bottom)
      return false;
    const first = Math.floor(box.top / 24),
      last = Math.floor(box.bottom / 24);
    for (let i = first; i <= last; i++) {
      if (
        bands
          .get(i)
          ?.some(
            (other) =>
              box.left < other.right &&
              box.right > other.left &&
              box.top < other.bottom &&
              box.bottom > other.top,
          )
      )
        return false;
    }
    for (let i = first; i <= last; i++) {
      const band = bands.get(i);
      if (band) band.push(box);
      else bands.set(i, [box]);
    }
    return true;
  };
}

// Half-cell steps fit between previously placed markers even when their
// coordinates are off-grid. Search near the true position before spilling.
const offsets = Array.from({ length: 21 }, (_, i) => (i - 10) * 12)
  .flatMap((x, _, values) => values.map((y) => ({ x, y })))
  .sort((a, b) => Math.hypot(a.x, a.y) - Math.hypot(b.x, b.y));

function labelWidth(label: string) {
  let width = 0;
  for (const char of label) width += char.codePointAt(0)! > 127 ? 13 : 8;
  return width;
}

export function ternChart(props: Record<string, unknown>, width: number) {
  const log = props.xLog === true;
  const data = readPoints(
    props.kind === "scatter" ? props.points : undefined,
    log,
  );
  const yAxis = axis(data, "y", 6);
  const left = Math.min(
    72,
    Math.max(...yAxis.ticks.map((tick) => labelWidth(numberLabel(tick)))) + 8,
  );
  const plotWidth = Math.max(120, finite(width) ? Math.floor(width) - left : 0);
  const columns = Math.floor(plotWidth / 24);
  // Each off-grid target can obstruct at most four grid slots. Reserve enough
  // space to move every coincident target without losing a selectable item.
  const height = Math.max(
    Math.min(312, Math.max(228, Math.round(plotWidth * 0.84))),
    Math.ceil((4 * data.length) / columns) * 24,
  );
  const xAxis = axis(data, "x", Math.max(2, Math.floor(plotWidth / 56)), log);
  const unit = text(props.xUnit);
  const xTicks = [];
  let end = 0;
  for (const tick of xAxis.ticks) {
    const label = unit + numberLabel(tick);
    const half = labelWidth(label) / 2;
    const x = 14 + xAxis.fraction(tick) * (plotWidth - 28);
    const center = Math.max(half, Math.min(x, plotWidth - half));
    if (center - half < end || half * 2 > plotWidth) continue;
    xTicks.push({ x, center, label });
    end = center + half + 8;
  }
  const y = (value: number) => 14 + (1 - yAxis.fraction(value)) * (height - 28);
  const yTicks = [];
  let previous = Infinity;
  for (const tick of yAxis.ticks) {
    const position = y(tick);
    if (previous - position < 20) continue;
    yTicks.push({ label: numberLabel(tick), y: position });
    previous = position;
  }
  const palette = new Map<string, number>();
  let largest = 0;
  for (const point of data) {
    largest = Math.max(largest, point.size);
    if (point.group && !palette.has(point.group))
      palette.set(point.group, palette.size);
  }
  const reserve = occupancy(plotWidth, height);
  let nextSlot = 0;
  function place(marker: { x: number; y: number }) {
    const tryPlace = (x: number, y: number) => {
      if (
        !reserve({ left: x - 12, top: y - 12, right: x + 12, bottom: y + 12 })
      )
        return false;
      marker.x = x;
      marker.y = y;
      return true;
    };
    for (const offset of offsets) {
      if (tryPlace(marker.x + offset.x, marker.y + offset.y)) return;
    }
    // A large pile at one coordinate: consume spare slots only once.
    for (;;) {
      const x = 12 + (nextSlot % columns) * 24;
      const y = 12 + Math.floor(nextSlot++ / columns) * 24;
      if (tryPlace(x, y)) return;
    }
  }
  const direction = props.frontier;
  const up = direction === "up-left" || direction === "up-right";
  const right = direction === "up-right" || direction === "down-right";
  const draw = up || right || direction === "down-left";
  let best = up ? -Infinity : Infinity;
  const points = data
    .sort(
      (a, b) => (right ? b.x - a.x : a.x - b.x) || (up ? b.y - a.y : a.y - b.y),
    )
    .map((point) => {
      const cx = 14 + xAxis.fraction(point.x) * (plotWidth - 28);
      const cy = y(point.y);
      const frontier = draw && (up ? point.y > best : point.y < best);
      if (frontier) best = point.y;
      return {
        ...point,
        cx,
        cy,
        frontier,
        marker: { x: cx, y: cy },
        color: palette.get(point.group) ?? 0,
        radius: point.size ? Math.sqrt(16 + 48 * (point.size / largest)) : 4,
        details:
          point.title ||
          `${point.label} · ${unit}${point.x} · ${text(props.yLabel)} ${point.y}`,
      };
    });
  // Reserve the line's endpoints first, then displace nearby alternatives.
  const frontier = points.filter((p) => p.frontier);
  for (const point of frontier) place(point.marker);
  for (const point of points) if (!point.frontier) place(point.marker);
  const labels: {
    id: Point["id"];
    text: string;
    x: number;
    y: number;
    width: number;
  }[] = [];
  const selected =
    typeof props.selected === "string"
      ? points.find((p) => p.id === props.selected)
      : undefined;
  function addCaption(point: (typeof points)[number]) {
    const { x, y } = point.marker;
    const width = labelWidth(point.label);
    for (const [left, top] of [
      [x + 12, y - 9],
      [x - width - 12, y - 9],
      [x - width / 2, y - 30],
      [x - width / 2, y + 12],
    ] as const) {
      if (reserve({ left, top, right: left + width, bottom: top + 18 })) {
        labels.push({
          id: point.id,
          text: point.label,
          x: left + width / 2,
          y: top + 9,
          width,
        });
        return;
      }
    }
  }
  if (selected) addCaption(selected);
  for (const point of frontier) if (point !== selected) addCaption(point);
  if (!draw || points.length <= 8) {
    for (const point of points)
      if (point !== selected && !point.frontier) addCaption(point);
  }
  return {
    left,
    plotWidth,
    height,
    xTicks,
    yTicks,
    points,
    selected,
    labels,
    frontier,
    palette,
  };
}
