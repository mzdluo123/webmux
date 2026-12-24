import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

test("the task center follows the pane width without crowding the working label", async () => {
  await page.viewport(1568, 900);
  const { update } = mount();
  const label = "撤回临时的单工具强制折叠";
  const task = "实现完成后自动折叠并保留手动展开";
  const activity = {
    id: "activity",
    k: "row",
    p: { role: "omp.hud.activity", align: "center", gap: "sm" },
    c: [
      {
        id: "status",
        k: "col",
        p: { role: "omp.hud.status" },
        c: [
          {
            id: "working",
            k: "row",
            p: { role: "omp.working", gap: "sm" },
            c: [
              { id: "spin", k: "spinner" },
              { id: "time", k: "elapsed", p: { stopped: 10800 } },
              {
                id: "label",
                k: "shimmer",
                p: { role: "omp.working.label", text: label },
              },
            ],
          },
        ],
      },
      {
        id: "todo",
        k: "checklist",
        p: {
          role: "omp.hud.todo",
          mode: "hud",
          phases: [
            { title: "检查", items: [{ text: task, status: "active" }] },
          ],
        },
      },
    ],
  };
  const dock = {
    id: "dock",
    k: "col",
    c: [
      activity,
      {
        id: "composer",
        k: "col",
        p: { role: "omp.editor" },
        c: [
          { id: "input", k: "editor", p: { text: "未发送的草稿" } },
          {
            id: "bar",
            k: "row",
            p: { role: "omp.composer.bar" },
            c: [
              {
                id: "cost",
                k: "text",
                p: {
                  role: "omp.composer.usage",
                  text: "$7.41",
                  actions: { click: "status.cost" },
                },
              },
            ],
          },
        ],
      },
    ],
  };
  await update(
    { verb: "o", body: { id: "chat", mode: "inline" } },
    {
      verb: "f",
      body: { sf: "chat", s: 1, ops: [["add", "dock", "chat", null, dock]] },
    },
  );
  const pane = document.querySelector<HTMLElement>("[data-tern-surface]")!;
  const rail = page.getByRole("complementary", { name: "任务中心" });
  const trigger = page.getByRole("button", { name: "任务中心", exact: true });
  const draft = page.getByText("未发送的草稿");
  await expect.element(rail.getByText(task)).toBeVisible();
  await expect.element(rail.getByText("$7.41")).toBeVisible();
  const left = draft.element().getBoundingClientRect().left;
  await page.getByRole("button", { name: "收起任务中心" }).click();
  await expect.element(rail).not.toBeInTheDocument();
  expect(draft.element().getBoundingClientRect().left).toBe(left);
  await trigger.click();
  for (const width of [1200, 1199, 768, 767, 390, 320]) {
    pane.style.width = `${width}px`;
    if (width >= 1200) {
      await expect.element(rail).toBeVisible();
      await expect
        .poll(
          () =>
            rail.element().getBoundingClientRect().left -
            draft.element().getBoundingClientRect().right,
        )
        .toBeGreaterThanOrEqual(0);
      continue;
    }
    await expect.element(trigger).toBeVisible();
    const bounds = page.getByText(label).element().getBoundingClientRect();
    expect(bounds.width).toBeGreaterThan(bounds.height);
    expect(trigger.element().getBoundingClientRect().right).toBeLessThanOrEqual(
      width,
    );
  }
  await trigger.click();
  const sheet = page.getByRole("dialog", { name: "任务中心" });
  await expect.element(sheet.getByText(task)).toBeVisible();
  await sheet.getByRole("tab", { name: "会话用量" }).click();
  await expect.element(sheet.getByText("$7.41")).toBeVisible();
  await sheet.getByRole("button", { name: "关闭" }).click();
  await expect.element(draft).toBeVisible();
});

test("checklist progress and accessible states agree across task formats", async () => {
  await page.viewport(320, 568);
  const { update } = mount();
  const items = [
    { text: "math", state: "active" },
    { text: "attachment".repeat(6), status: "pending" },
    { text: "styles", status: "blocked", note: "等待主题确认" },
    { text: "scroll", done: true },
    { text: "window", status: "dropped" },
  ];
  await update(
    ...open("chat", [
      {
        id: "todo",
        k: "checklist",
        p: { title: "计划", phases: [{ title: "组件", items }] },
      },
    ]),
  );
  await expect
    .element(page.getByRole("button", { name: /计划.*2\/5/ }))
    .toBeVisible();
  const group = document.querySelector("details")!;
  expect(group.querySelector("summary")?.textContent).toContain("2/5");
  expect(group.scrollWidth).toBeLessThanOrEqual(group.clientWidth);
  for (const status of ["进行中", "待办", "受阻", "完成", "已取消"]) {
    await expect
      .element(page.getByLabelText(status, { exact: true }))
      .toBeVisible();
  }
  await expect.element(page.getByText("等待主题确认")).toBeVisible();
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
  const { sent, update, focusTerminal } = await composer();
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
  expect(sent).toContainEqual({ sf: "chat", id: "text", ev: "focus" });
  expect(focusTerminal).toHaveBeenCalledOnce();
  await rail.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    { sf: "chat", id: "context", ev: "action", act: "status.context" },
  ]);
});

test("the rail stays readable but inactive when observing", async () => {
  const { focusTerminal } = await composer(false);
  await expect
    .element(page.getByRole("button", { name: "editor" }))
    .toBeDisabled();
  expect(focusTerminal).not.toHaveBeenCalled();
  await expect
    .element(page.getByRole("button", { name: "Context window" }))
    .toBeDisabled();
  await expect.element(page.getByText("272K")).toBeVisible();
});
