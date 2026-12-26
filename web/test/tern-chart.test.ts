import { expect, test } from "vite-plus/test";
import { ternChart } from "../src/domains/terminal/tern-chart";

const scatter = {
  kind: "scatter",
  frontier: "up-left",
  xLog: true,
  xUnit: "$",
  yLabel: "Int",
};

test("up-left frontier ignores dominated points and resolves ties without dropping routes", () => {
  const chart = ternChart(
    {
      ...scatter,
      selected: "sonnet",
      points: [
        { id: "neon", x: 6, y: 59, size: 100, group: "Gemini" },
        { id: "sol", x: 4, y: 55, size: 30, group: "GPT" },
        { id: "sonnet", x: 4, y: 55, size: 20, group: "Claude" },
        { id: "slower", x: 4, y: 51, group: "Claude" },
        { id: "costly", x: 12, y: 59, group: "Gemini" },
        { id: "basic", x: 0.1, y: 45, group: "GPT" },
      ],
    },
    400,
  );
  expect(chart.frontier.map(({ id }) => id)).toEqual(["basic", "sol", "neon"]);
  const sol = chart.points.find(({ id }) => id === "sol")!;
  const sonnet = chart.selected!;
  expect(sonnet.id).toBe("sonnet");
  expect([sol.cx, sol.cy]).toEqual([sonnet.cx, sonnet.cy]);
  expect(sol.marker).not.toEqual(sonnet.marker);
  expect(sonnet.radius).toBeLessThan(sol.radius);
  expect([...chart.palette.keys()]).toEqual(["Gemini", "GPT", "Claude"]);
  expect(sonnet.color).toBe(chart.palette.get("Claude"));
});

test("logarithmic prices skip zero and use equal spacing per decade", () => {
  const points = [0, 0.1, 1, 10, 100].map((x) => ({ id: String(x), x, y: 50 }));
  const chart = ternChart({ ...scatter, points }, 720);
  const xs = chart.points.map((point) => point.cx);
  const spacing = xs[2]! - xs[1]!;
  expect(chart.points.map((point) => point.x)).toEqual([0.1, 1, 10, 100]);
  expect(xs[1]! - xs[0]!).toBeCloseTo(spacing);
  expect(xs[3]! - xs[2]!).toBeCloseTo(spacing);
  expect(chart.xTicks.map((tick) => tick.label)).toEqual(
    expect.arrayContaining(["$0.1", "$1", "$10", "$100"]),
  );
  expect(chart.yTicks).toEqual([{ label: "50", y: chart.height / 2 }]);
});

test("crowded narrow charts keep all hit targets and visible labels disjoint and inside the plot", () => {
  const points = Array.from({ length: 30 }, (_, i) => ({
    id: `m${i}`,
    x: 0,
    y: 0,
    label: i ? `M${i}` : "long".repeat(40),
  }));
  const chart = ternChart({ kind: "scatter", points }, 248);
  expect(chart.points.map((point) => point.id)).toEqual(
    points.map((point) => point.id),
  );
  expect(chart.labels.some((label) => label.id === "m0")).toBe(false);
  expect(chart.labels.length).toBeGreaterThan(0);
  const boxes = [
    ...chart.points.map(({ marker }) => ({ ...marker, w: 12, h: 12 })),
    ...chart.labels.map(({ x, y, width }) => ({ x, y, w: width / 2, h: 9 })),
  ];
  for (const [i, box] of boxes.entries()) {
    expect(box.x - box.w).toBeGreaterThanOrEqual(0);
    expect(box.x + box.w).toBeLessThanOrEqual(chart.plotWidth);
    expect(box.y - box.h).toBeGreaterThanOrEqual(0);
    expect(box.y + box.h).toBeLessThanOrEqual(chart.height);
    for (const other of boxes.slice(0, i)) {
      expect(
        Math.abs(box.x - other.x) >= box.w + other.w ||
          Math.abs(box.y - other.y) >= box.h + other.h,
      ).toBe(true);
    }
  }
});

test("malformed or empty scatter data cannot invent selectable points", () => {
  const broken = [
    null,
    false,
    {},
    { id: "", x: 1, y: 2 },
    { id: "n", x: -1, y: 2 },
    { id: "hidden", x: 1, y: 2, hidden: true },
    { id: "s", x: "2", y: 3 },
    { id: "bad", x: 0, y: NaN },
    { id: "inf", x: Infinity, y: 0 },
  ];
  for (const points of [undefined, {}, [], broken]) {
    expect(ternChart({ ...scatter, points }, 320).points).toEqual([]);
  }
  const chart = ternChart(
    {
      ...scatter,
      points: [
        ...broken,
        { id: "ok", x: 1, y: 2, size: Infinity, label: {}, title: "Basic" },
        { id: "ok", x: 1, y: 3 },
        { x: 3, y: 5 },
        { id: "locked", x: 4, y: 4, disabled: "Offline" },
      ],
    },
    320,
  );
  expect(chart.points).toMatchObject([
    { id: "ok", x: 1, y: 2, label: "Basic", details: "Basic", disabled: false },
    { x: 3, y: 5, disabled: true },
    { id: "locked", disabled: true },
  ]);
  expect(Number.isFinite(chart.points[0]!.radius)).toBe(true);
});
