import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount } from "./tern-fixture";

const sf = "model-switch";
const first = { id: "p/a", label: "Atlas", facts: { int: "42", speed: "~93" } };
const second = {
  id: "q/b",
  label: "Boreal",
  facts: { int: "54", speed: "107" },
};
const group = { group: "recent", label: "Recent", count: 1 };
const picker = {
  id: "picker",
  k: "picker",
  p: {
    noun: "models",
    search: "list",
    preview: "aside",
    layout: "rows",
    placeholder: "Search, @ for roles…",
    query: "",
    cursor: 0,
    scopeStyle: "rail",
    scope: "all",
    scopes: [
      { id: "provider:p", label: "Pine", mark: { text: "Pi" } },
      { id: "provider:q", label: "Quartz", mark: { text: "Qu" } },
    ],
    columns: [
      { id: "int", head: "Int", format: "num", priority: 4 },
      { id: "speed", head: "t/s", format: "num", priority: 3 },
    ],
    items: [first, second],
    order: [group, first.id, second.id],
    selected: first.id,
    current: [first.id],
    level: {
      label: "Thinking",
      value: "low",
      steps: [
        { id: "low", label: "Low" },
        { id: "medium", label: "Med" },
      ],
    },
  },
  c: [
    {
      id: "heading",
      k: "text",
      p: { role: "omp.picker.title", text: "Frontier" },
    },
    {
      id: "plot",
      k: "chart",
      p: {
        kind: "scatter",
        frontier: "up-left",
        xLog: true,
        xUnit: "$",
        xLabel: "$/M",
        yLabel: "Int",
        selected: "a",
        points: [
          {
            id: "a",
            label: "Atlas",
            x: 1,
            y: 42,
            size: 93,
            group: "Assigned",
            title: "Atlas · $1/M",
          },
          {
            id: "b",
            label: "Boreal",
            x: 4,
            y: 54,
            size: 107,
            group: "Quartz",
            title: "Boreal · $4/M",
          },
        ],
      },
    },
  ],
};

async function show(writable = true, width = 1280) {
  await page.viewport(width, width < 400 ? 568 : 900);
  const { update, sent, focusTerminal } = mount(writable);
  let s = 1;
  await update(
    { verb: "o", body: { id: sf, mode: "inline" } },
    {
      verb: "f",
      body: {
        sf,
        s,
        ops: [
          ["add", "layer", sf, null, { id: "layer", k: "col", c: [picker] }],
        ],
      },
    },
  );
  const patch = (...ops: unknown[][]) =>
    update({ verb: "f", body: { sf, s: ++s, ops } });
  return { patch, sent, focusTerminal };
}

afterEach(async () => {
  await page.viewport(1024, 900);
});

test("windowed pickers request mounted spans without jumping back to selection on arrival", async () => {
  const { patch, sent } = await show();
  const size = 1_048_576;
  const ranges = () => sent.filter(({ ev }) => ev === "range");
  await patch([
    "set",
    "picker",
    {
      order: [first.id],
      window: { at: 0, size },
      preview: "none",
    },
  ]);
  const atlas = page.getByRole("button", { name: "Atlas", exact: true });
  await expect.element(atlas).toBeVisible();
  await expect.poll(ranges).toHaveLength(1);
  expect(ranges()[0]).toMatchObject({ sf, id: "picker", from: 0 });
  expect(ranges()[0]?.to).toBeLessThan(100);
  const pane = atlas
    .element()
    .closest<HTMLElement>('[data-slot="scroll-area-viewport"]')!;
  pane.scrollTop = pane.scrollHeight;
  await expect.poll(() => ranges().at(-1)?.to).toBe(size);
  const from = Number(ranges().at(-1)?.from);
  expect(from).toBeGreaterThan(size - 100);
  const order = Array.from(
    { length: size - from },
    (_, i) => `result:${from + i}`,
  );
  await patch([
    "set",
    "picker",
    {
      order,
      itemsAdd: order.map((id) => ({ id })),
      window: { at: from, size },
    },
  ]);
  const last = page.getByRole("button", { name: order.at(-1)!, exact: true });
  await expect.element(last).toBeVisible();
  expect(pane.scrollTop + pane.clientHeight).toBe(pane.scrollHeight);
  await last.click();
  expect(sent).toContainEqual({
    sf,
    ev: "select",
    id: "picker",
    item: order.at(-1),
  });
  expect(ranges()).toHaveLength(2);
});

test("observers show a window's full count without requesting missing entries", async () => {
  const { patch, sent } = await show(false);
  await patch(["set", "picker", { order: [], window: { at: 0, size: 100 } }]);
  await expect.element(page.getByText("100 models")).toBeVisible();
  expect(sent.some((event) => event.ev === "range")).toBe(false);
});

test("the chart sends a logical model ID, not a route or an activation", async () => {
  const { patch, sent } = await show();
  await patch([
    "set",
    "picker",
    { itemsAdd: [{ ...second, label: "Boreal on Quartz" }] },
  ]);
  const point = page.getByRole("button", { name: "Boreal", exact: true });
  await point.click();
  const choices = () =>
    sent.filter(({ ev }) => ev === "select" || ev === "activate");
  expect(choices()).toEqual([{ sf, ev: "select", id: "plot", item: "b" }]);
  // Only the program can resolve the selected logical model to a route.
  await patch(
    ["set", "picker", { selected: second.id }],
    ["set", "plot", { selected: "b" }],
  );
  const row = page.getByRole("button", { name: /Boreal on Quartz/ });
  await expect.element(row).toHaveAttribute("aria-pressed", "true");
  await expect
    .element(page.getByRole("button", { name: "Atlas", exact: true }).first())
    .toHaveAttribute("aria-current", "true");
  await row.dblClick();
  expect(choices().filter(({ ev }) => ev === "activate")).toEqual([
    { sf, ev: "activate", id: "picker", item: second.id },
  ]);
});

test("incremental catalogue edits preserve other rows, use the latest route and drop deleted choices", async () => {
  const { patch, sent } = await show();
  await expect.element(page.getByText("~93", { exact: true })).toBeVisible();
  const newest = { id: "q/c", label: "Cirrus" };
  await patch([
    "set",
    "picker",
    {
      itemsAdd: [{ ...first, label: "Atlas Pro" }, newest],
      itemsDel: [second.id],
      order: [group, first.id, newest.id],
    },
  ]);
  const row = page.getByRole("button", { name: /Cirrus/ });
  await row.click();
  expect(sent).toContainEqual({
    sf,
    ev: "select",
    id: "picker",
    item: newest.id,
  });
  await patch([
    "set",
    "picker",
    { selected: newest.id, itemsAdd: [{ ...newest, label: "Cirrus Plus" }] },
  ]);
  await expect
    .element(page.getByRole("button", { name: /Atlas Pro/ }))
    .toBeVisible();
  await expect
    .element(page.getByRole("button", { name: /Cirrus Plus/ }))
    .toBeVisible();
  await patch([
    "set",
    "picker",
    { order: [second.id], selected: null, empty: "No matching models" },
  ]);
  await expect.element(page.getByText("No matching models")).toBeVisible();
  expect(sent.some((event) => event.ev === "activate")).toBe(false);
});

test("choosing a reasoning level sends its protocol id, without activating the candidate", async () => {
  const { sent } = await show();
  await page.getByRole("radio", { name: "Med", exact: true }).click();
  expect(
    sent.filter((event) => event.ev === "action" || event.ev === "activate"),
  ).toEqual([
    { sf, ev: "action", id: "picker", act: "level", value: "medium" },
  ]);
});

test("the implicit all-providers action restores the catalogue, not the active model", async () => {
  const { patch, sent } = await show();
  await page.getByRole("radio", { name: "Pine", exact: true }).click();
  await patch(["set", "picker", { scope: "provider:p", order: [first.id] }]);
  await page.getByRole("radio", { name: "全部", exact: true }).click();
  expect(sent.filter(({ ev }) => ev === "action" || ev === "activate")).toEqual(
    [
      { sf, ev: "action", id: "picker", act: "scope", value: "provider:p" },
      { sf, ev: "action", id: "picker", act: "scope", value: "all" },
    ],
  );
});

test("phone preview keeps the chosen route through tab changes and requires explicit activation", async () => {
  const { patch, sent } = await show(true, 320);
  await page.getByRole("radio", { name: "预览", exact: true }).click();
  await page.getByRole("button", { name: "Boreal", exact: true }).click();
  await patch(
    ["set", "picker", { selected: second.id }],
    ["set", "plot", { selected: "b" }],
  );
  expect(sent.some(({ ev }) => ev === "activate")).toBe(false);
  await page.getByRole("radio", { name: "列表", exact: true }).click();
  const apply = page.getByRole("button", { name: "使用模型", exact: true });
  await apply.click();
  expect(sent.filter(({ ev }) => ev === "activate")).toEqual([
    { sf, id: "picker", ev: "activate", item: second.id },
  ]);
  await patch([
    "set",
    "picker",
    { itemsAdd: [{ ...second, disabled: "Offline" }] },
  ]);
  await expect.element(apply).toBeDisabled();
});

test("long agent tasks leave the next row visible and use the full preview width", async () => {
  const { patch, sent } = await show();
  const detail =
    "Review the background task tray and keyboard controls. ".repeat(40);
  await patch(
    ["del", "plot"],
    [
      "set",
      "picker",
      {
        noun: "agents",
        scopes: [{ id: "running", label: "Running", count: 2 }],
        itemsAdd: [{ ...first, detail }],
      },
    ],
    [
      "add",
      "task",
      "picker",
      null,
      {
        id: "task",
        k: "kv",
        p: { items: [{ k: "Task", v: detail }] },
      },
    ],
  );
  await document.fonts.ready;
  const next = page.getByRole("button", { name: "Boreal", exact: true });
  const preview = document.querySelector("dd")!;
  expect(preview.clientWidth).toBeGreaterThan(
    preview.parentElement!.clientWidth * 0.9,
  );
  expect(preview.textContent).toBe(detail);
  for (const width of [1280, 320]) {
    await page.viewport(width, 568);
    const rect = next.element().getBoundingClientRect();
    expect(
      document
        .elementFromPoint(rect.left + 10, rect.top + 10)
        ?.closest("button"),
    ).toBe(next.element());
  }
  await page.getByRole("radio", { name: "Running" }).click();
  expect(sent).toContainEqual({
    sf,
    ev: "action",
    id: "picker",
    act: "scope",
    value: "running",
  });
});

test("observers can read the catalogue but cannot change model or effort", async () => {
  const { sent, focusTerminal } = await show(false);
  await expect
    .element(page.getByRole("radio", { name: "Med", exact: true }))
    .toBeDisabled();
  await expect
    .element(page.getByRole("button", { name: /Atlas/ }).first())
    .toBeDisabled();
  await expect
    .element(page.getByRole("button", { name: "Boreal", exact: true }).last())
    .toHaveAttribute("aria-disabled", "true");
  expect(focusTerminal).not.toHaveBeenCalled();
  expect(sent).toEqual([]);
});
