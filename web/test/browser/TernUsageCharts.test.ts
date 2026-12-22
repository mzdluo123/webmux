import { afterEach, expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

test("the full year fits on a phone and skips future dates without dropping inactive days", async () => {
  await page.viewport(320, 568);
  const { update } = mount(false);
  const cells = Array.from({ length: 7 }, (_, day) =>
    Array.from({ length: 53 }, (_, week) => {
      if (week === 52 && day > 1) return null;
      return week === 52 && day === 1 ? 0.75 : 0;
    }),
  );
  const summary = "12 requests · last 53 weeks";
  await update(
    ...open("usage", [
      {
        id: "calendar",
        k: "chart",
        p: {
          kind: "heatmap",
          token: "accent",
          summary,
          cells,
          rows: ["M", "", "W", "", "F", "", ""],
          cols: [
            { at: 2, label: "Jan" },
            { at: 6, label: "Feb" },
            { at: 50, label: "Dec" },
          ],
          tips: cells.map((row, day) =>
            row.map((value, week) =>
              value === null
                ? null
                : value
                  ? "Tue 22 Dec · $4.23 · 12 requests"
                  : `Week ${week} day ${day} · No activity`,
            ),
          ),
        },
      },
      {
        id: "legend",
        k: "chart",
        p: {
          kind: "heatmap",
          token: "accent",
          cells: [[0, 0.25, 0.5, 0.75, 1]],
        },
      },
    ]),
  );
  const calendar = page.getByRole("slider", { name: summary });
  await expect.element(calendar).toBeVisible();
  const plot = calendar.element();
  const marks = plot.querySelectorAll("rect");
  expect(marks).toHaveLength(52 * 7 + 2);
  expect(marks[0].getBoundingClientRect().left).toBeGreaterThan(0);
  expect(
    marks[marks.length - 1].getBoundingClientRect().right,
  ).toBeLessThanOrEqual(320);
  const months = [...plot.querySelectorAll("text")].filter(
    (el) => el.textContent.length === 3,
  );
  expect(months.map((el) => el.textContent)).toContain("Jan");
  expect(months.at(-1)?.textContent).toBe("Dec");
  for (const [i, month] of months.entries()) {
    if (i) {
      expect(month.getBoundingClientRect().left).toBeGreaterThan(
        months[i - 1].getBoundingClientRect().right,
      );
    }
  }
  await userEvent.tab();
  const tooltip = page.getByRole("tooltip");
  await expect
    .element(tooltip)
    .toHaveTextContent("Tue 22 Dec · $4.23 · 12 requests");
  await userEvent.keyboard("{ArrowLeft}{ArrowLeft}");
  await expect
    .element(tooltip)
    .toHaveTextContent("Week 51 day 6 · No activity");
  await userEvent.tab();
  await expect.element(tooltip).not.toBeInTheDocument();
  const scale = document.querySelectorAll('[data-tern-id="legend"] rect');
  expect(scale).toHaveLength(5);
  expect(getComputedStyle(scale[1]).fillOpacity).toBe("0.25");
  expect(getComputedStyle(scale[4]).fillOpacity).toBe("1");
});

test("spark bars scale to the peak and expose the supplied details even for a zero day", async () => {
  const { update } = mount();
  const series = [
    { value: 0, title: "Mon 6 Apr · $0.00 · 0 requests" },
    { value: 12, title: "Tue 7 Apr · $4.23 · 12 requests" },
    { value: 6, title: "Wed 8 Apr · $2.99 · 6 requests" },
  ];
  await update(
    ...open("usage", [
      {
        id: "spark",
        k: "chart",
        p: { kind: "spark", series, token: "accent" },
      },
    ]),
  );
  const spark = page.getByRole("slider");
  await expect.element(spark).toBeVisible();
  const bars = spark
    .element()
    .querySelectorAll('rect:not([fill="transparent"])');
  expect(bars[1].getBoundingClientRect().height).toBeCloseTo(
    2 * bars[2].getBoundingClientRect().height,
  );
  await spark.click({ position: { x: 12, y: 4 } });
  await expect
    .element(page.getByRole("tooltip"))
    .toHaveTextContent(series[0].title);
  await userEvent.keyboard("{ArrowRight}");
  await expect
    .element(spark)
    .toHaveAttribute("aria-valuetext", series[1].title);
});
