import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

async function composer(writable = true) {
  const session = mount(writable);
  const meter = {
    id: "context",
    k: "meter",
    p: {
      role: "omp.composer.context",
      title: "Context window",
      total: "272K",
      actions: { click: "status.context" },
      marks: [{ at: 0.85, icon: "context.compaction", title: "Auto-compact" }],
    },
  };
  const input = { id: "text", k: "editor", p: { text: "draft" } };
  const editor = {
    id: "composer",
    k: "col",
    p: { role: "omp.editor" },
    c: [meter, input],
  };
  await session.update(
    { verb: "o", body: { id: "chat", mode: "inline" } },
    {
      verb: "f",
      body: {
        sf: "chat",
        s: 1,
        ops: [
          ["add", "dock", "chat", null, { id: "dock", k: "col", c: [editor] }],
        ],
      },
    },
  );
  return session;
}

test("context follows the fill along the top edge without stealing clicks in the draft", async () => {
  await page.viewport(320, 568);
  const { sent, update } = await composer();
  const rail = page.getByRole("button", { name: "Context window" });
  const draft = page.getByText("draft");
  const before = draft.element().getBoundingClientRect();
  await expect.element(page.getByText("272K")).toBeVisible();
  expect(rail.element().textContent).not.toContain("%");
  let s = 1;
  for (const pct of [4, 14, 85, 100]) {
    await update({
      verb: "f",
      body: {
        sf: "chat",
        s: ++s,
        ops: [["set", "context", { label: `${pct}%`, value: pct / 100 }]],
      },
    });
    const tag = page
      .getByText(`${pct}%`, { exact: true })
      .element()
      .getBoundingClientRect();
    const line = rail.element().getBoundingClientRect();
    expect(
      Math.abs(tag.x + tag.width / 2 - line.x - (line.width * pct) / 100),
    ).toBeLessThan(1);
    expect(tag.bottom).toBeLessThan(before.top);
    expect(tag.top).toBeGreaterThanOrEqual(line.top - 1);
    expect(tag.height).toBeLessThanOrEqual(
      page.getByText("272K").element().getBoundingClientRect().height,
    );
    expect(tag.left).toBeGreaterThanOrEqual(0);
    expect(tag.right).toBeLessThanOrEqual(innerWidth);
    expect(draft.element().getBoundingClientRect().top).toBe(before.top);
    if (pct === 85)
      expect(tag.bottom).toBeLessThanOrEqual(
        rail.element().querySelector("svg")!.getBoundingClientRect().top,
      );
  }
  await draft.click();
  expect(sent).not.toContainEqual(
    expect.objectContaining({ act: "status.context" }),
  );
  await rail.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    { sf: "chat", id: "context", ev: "action", act: "status.context" },
  ]);
});

test("the rail stays readable but inactive when observing", async () => {
  await composer(false);
  await expect
    .element(page.getByRole("button", { name: "Context window" }))
    .toBeDisabled();
  await expect.element(page.getByText("272K")).toBeVisible();
});
