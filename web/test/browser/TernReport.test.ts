import { afterEach, expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { mount } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

async function report(role: string, writable = true) {
  await page.viewport(320, 568);
  const session = mount(writable);
  const panel = {
    id: "report",
    k: "overlay",
    p: { role, head: [{ t: "Report" }], modal: true },
    c: [
      {
        id: "body",
        k: "col",
        p: { role: "omp.context" },
        c: [
          {
            id: "overview",
            k: "col",
            c: [
              {
                id: "categories",
                k: "list",
                c: Array.from({ length: 40 }, (_, i) => ({
                  id: `category-${i}`,
                  k: "item",
                  p: {
                    label: `Category ${i}`,
                    value: [{ t: `${i}K · ${i}%` }],
                  },
                })),
              },
            ],
          },
          {
            id: "actions",
            k: "row",
            p: { role: "omp.actions" },
            c: [
              {
                id: "dismiss",
                k: "button",
                p: { text: "Close", actions: { click: "close" } },
              },
            ],
          },
        ],
      },
    ],
  };
  await session.update(
    { verb: "o", body: { id: "chat", mode: "inline" } },
    {
      verb: "f",
      body: {
        sf: "chat",
        s: 1,
        ops: [
          ["add", "layer", "chat", null, { id: "layer", k: "col", c: [panel] }],
        ],
      },
    },
  );
  return session;
}

test("a long report keeps its live close action in reach while reading the last category", async () => {
  const { sent, update, focusTerminal } = await report("omp.overlay.report");
  const close = page.getByRole("button", { name: /关闭|Close/ });
  const rect = close.element().getBoundingClientRect();
  expect(rect.bottom).toBeLessThanOrEqual(innerHeight);
  const last = page.getByText("39K · 39%");
  last.element().scrollIntoView({ block: "end" });
  expect(last.element().getBoundingClientRect().bottom).toBeLessThanOrEqual(
    innerHeight,
  );
  expect(close.element().getBoundingClientRect().top).toBe(rect.top);
  await close.click();
  expect(sent).toContainEqual({
    ev: "action",
    sf: "chat",
    id: "dismiss",
    act: "close",
  });
  expect(focusTerminal).toHaveBeenCalledOnce();
  await update({
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["del", "report"]] },
  });
  await expect.element(close).not.toBeInTheDocument();
});

test("Escape inside a usage report acts on the updated button, never a stale target", async () => {
  const { sent, update } = await report("omp.overlay.usage");
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [
        ["del", "dismiss"],
        [
          "add",
          "new",
          "actions",
          null,
          { id: "new", k: "button", p: { actions: { click: "close" } } },
        ],
      ],
    },
  });
  page
    .getByRole("button", { name: /关闭|Close/ })
    .element()
    .focus();
  await userEvent.keyboard("{Escape}");
  expect(sent.filter((e) => e.ev === "action")).toEqual([
    { ev: "action", sf: "chat", id: "new", act: "close" },
  ]);
});

test("observers cannot dismiss another controller's report", async () => {
  const { sent } = await report("omp.overlay.report", false);
  await expect
    .element(page.getByRole("button", { name: /关闭|Close/ }))
    .toBeDisabled();
  expect(sent).toEqual([]);
});
