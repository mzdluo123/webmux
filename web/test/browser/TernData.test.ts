import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

test("a sort and picks survive an unrelated frame but yield to changed props", async () => {
  const { update, sent } = mount();
  const sort = { col: "name", dir: "asc" };
  await update(
    ...open("data", [
      {
        id: "pods",
        k: "table",
        p: {
          selectable: true,
          multi: true,
          sort,
          picked: ["missing"],
          cols: [
            { id: "name", head: "Pod", sortable: true, grow: 1 },
            { id: "run", head: "Action" },
          ],
          rows: [
            {
              id: "a",
              cells: {
                name: "alpha",
                run: { button: { text: "Restart", act: "restart" } },
              },
            },
            { id: "b", disabled: "Locked", cells: { name: "beta" } },
            { id: "c", cells: { name: "charlie" } },
          ],
          bar: [{ act: "save", text: "Export" }],
        },
      },
    ]),
  );
  const header = page.getByRole("button", { name: "Pod" });
  await header.click();
  expect(sent).toContainEqual({
    sf: "data",
    ev: "action",
    id: "pods",
    act: "sort",
    value: { col: "name", dir: "desc" },
  });
  await page.getByText("alpha").click();
  const picks = () =>
    sent.filter((e) => e.ev === "change" || e.ev === "select");
  expect(picks()).toEqual([
    { sf: "data", ev: "change", id: "pods", value: ["missing", "a"] },
    { sf: "data", ev: "select", id: "pods", item: "a" },
  ]);
  await update({
    verb: "f",
    body: {
      sf: "data",
      s: 2,
      ops: [
        ["set", "pods", { sort, picked: ["missing"], hint: "Export as CSV" }],
      ],
    },
  });
  await expect
    .element(page.getByRole("columnheader", { name: "Pod" }))
    .toHaveAttribute("aria-sort", "descending");
  await page.getByText("beta").click();
  await page.getByRole("button", { name: "Restart" }).click();
  expect(sent).toContainEqual({
    sf: "data",
    ev: "action",
    id: "pods",
    act: "restart",
    item: "a",
  });
  expect(picks()).toHaveLength(2);
  await page.getByRole("button", { name: "Export" }).click();
  expect(sent).toContainEqual({
    sf: "data",
    ev: "action",
    id: "pods",
    act: "save",
    value: ["missing", "a"],
  });
  await update({
    verb: "f",
    body: {
      sf: "data",
      s: 3,
      ops: [["set", "pods", { sort: null, picked: [] }]],
    },
  });
  await expect
    .element(page.getByRole("button", { name: "Export" }))
    .not.toBeInTheDocument();
  await expect
    .element(page.getByRole("columnheader", { name: "Pod" }))
    .not.toHaveAttribute("aria-sort");
});

test("tree disclosures track the item id, forget removed ids and ignore duplicate subtrees", async () => {
  const { update, sent } = mount();
  const root = {
    id: "src",
    label: "Source",
    open: false,
    children: [{ id: "child", label: "main.ts" }],
  };
  await update(
    ...open("files", [
      {
        id: "files-tree",
        k: "tree",
        p: { nodes: [root, { ...root, label: "Duplicate" }] },
      },
    ]),
  );
  await expect.element(page.getByText("Duplicate")).not.toBeInTheDocument();
  await page.getByRole("button", { name: /Source/ }).click();
  expect(sent).toContainEqual({
    sf: "files",
    id: "files-tree",
    ev: "toggle",
    key: "src",
    collapsed: false,
  });
  const set = (s: number, nodes: unknown[]) =>
    update({
      verb: "f",
      body: { sf: "files", s, ops: [["set", "files-tree", { nodes }]] },
    });
  await set(2, [{ id: "other", label: "Other" }, root]);
  await expect.element(page.getByText("main.ts")).toBeVisible();
  await set(3, []);
  await set(4, [root]);
  await expect.element(page.getByText("main.ts")).not.toBeInTheDocument();
});

test("JSON folds locally; a split action sends only the child id and blocks busy commands", async () => {
  const { update, sent } = mount();
  await update(
    ...open("actions", [
      {
        id: "obj",
        k: "json",
        p: {
          value: {
            result: {
              a: 1,
              b: 2,
              c: 3,
              detail:
                "full detail longer than a compact JSON row should occupy",
            },
          },
        },
      },
      {
        id: "buttons",
        k: "buttons",
        p: { variant: "split", label: "Deployment" },
        c: [
          {
            id: "deploy",
            k: "button",
            p: { text: "Deploy", actions: { click: "launch" } },
          },
          { id: "pending", k: "button", p: { text: "Running", busy: true } },
        ],
      },
    ]),
  );
  await page.getByRole("button", { name: /result/ }).click();
  await expect.element(page.getByText("detail", { exact: true })).toBeVisible();
  await expect
    .element(page.getByRole("button", { name: "Running" }))
    .toBeDisabled();
  await page.getByRole("button", { name: "Deploy", exact: true }).click();
  expect(sent.filter((e) => e.ev === "toggle" || e.ev === "action")).toEqual([
    { sf: "actions", id: "deploy", ev: "action", act: "launch" },
  ]);
});

test("math rejects untrusted resources and preserves invalid TeX as source", async () => {
  const { update } = mount();
  await update(
    ...open("formulae", [
      { id: "eq", k: "math", p: { text: "\\frac{1}{2}", display: true } },
      { id: "bad", k: "math", p: { text: "\\frac{" } },
      {
        id: "unsafe",
        k: "math",
        p: { text: "\\includegraphics{https://example.invalid/external.png}" },
      },
    ]),
  );
  await expect
    .poll(() => document.querySelector(".katex-display .mfrac"))
    .not.toBeNull();
  await expect
    .poll(() => document.querySelector("code.math-err")?.textContent)
    .toBe("\\frac{");
  expect(document.querySelector("img[src*='external.png']")).toBeNull();
});
