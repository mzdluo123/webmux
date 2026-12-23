import { afterEach, expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

const job = {
  id: "job",
  k: "row",
  p: {
    role: "omp.hud.job",
    ref: "build",
    status: "running",
    actions: { click: "jobs.open=build", menu: [{ id: "jobs.cancel=build" }] },
  },
  c: [
    {
      id: "name",
      k: "text",
      p: { role: "omp.hud.job.name", text: "Build site" },
    },
  ],
};
const agent = {
  id: "agent",
  k: "col",
  p: { role: "omp.tray.card", ref: "review", status: "queued", item: "agent" },
  c: [
    {
      id: "head",
      k: "row",
      p: { role: "omp.tray.head" },
      c: [
        {
          id: "agent-name",
          k: "text",
          p: { role: "omp.tray.name", text: "Review" },
        },
      ],
    },
  ],
};
const dock = {
  id: "dock",
  k: "col",
  c: [
    { id: "jobs", k: "col", p: { role: "omp.hud.jobs" }, c: [job] },
    { id: "tray", k: "col", p: { role: "omp.tray" }, c: [agent] },
    { id: "draft", k: "editor", p: { text: "Keep this draft" } },
  ],
};
const receipt = {
  id: "activity",
  k: "col",
  p: { role: "omp.activity", chatPart: "note" },
  c: [
    {
      id: "block",
      k: "col",
      p: { role: "omp.status-block" },
      c: [
        {
          id: "receipt",
          k: "col",
          p: { role: "omp.fleet.receipt", ref: "build", status: "failed" },
          c: [
            {
              id: "title",
              k: "row",
              p: { role: "omp.fleet.receipt.head" },
              c: [
                {
                  id: "label",
                  k: "text",
                  p: { role: "omp.fleet.receipt.name", text: "Build site" },
                },
              ],
            },
            {
              id: "summary",
              k: "text",
              p: {
                role: "omp.fleet.receipt.line",
                text: "Compile static files",
              },
            },
            {
              id: "acts",
              k: "row",
              p: { role: "omp.fleet.receipt.acts" },
              c: [
                {
                  id: "show",
                  k: "button",
                  p: { text: "Show", actions: { click: "tray.thread=build" } },
                },
                {
                  id: "retry",
                  k: "button",
                  p: { text: "Re-run", actions: { click: "tray.retry=build" } },
                },
              ],
            },
          ],
        },
        { id: "note", k: "text", p: { text: "Artifact unavailable" } },
      ],
    },
  ],
};

function button(name: string) {
  return page.getByRole("button", { name, exact: true });
}

test("live tasks replace stale receipts, then expose the original retry without duplicating transcript controls", async () => {
  const { update, sent } = mount();
  await update(...open("chat", [receipt]), {
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["add", "dock", "chat", null, dock]] },
  });
  await expect.element(page.getByText("Artifact unavailable")).toBeVisible();
  await expect.element(button("Re-run")).not.toBeInTheDocument();
  await button("后台任务").click();
  await expect.element(button("重试：Build site")).not.toBeInTheDocument();
  await button("停止：Build site").click();
  await button("停止：Review").click();
  await button("查看：Review").click();
  await button("后台任务").click();
  await button("查看：Build site").click();
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 3,
      ops: [
        ["del", "job"],
        ["del", "agent"],
      ],
    },
  });
  await button("后台任务").click();
  await expect.element(page.getByText("Compile static files")).toBeVisible();
  await button("重试：Build site").click();
  await expect.element(page.getByText("Keep this draft")).toBeVisible();
  expect(sent.filter((e) => e.ev === "action")).toEqual([
    { sf: "chat", ev: "action", id: "job", act: "jobs.cancel", value: "build" },
    { sf: "chat", ev: "action", id: "tray", act: "tray.stop", value: "review" },
    { sf: "chat", ev: "action", id: "tray", act: "tray.open", value: "review" },
    { sf: "chat", ev: "action", id: "job", act: "jobs.open", value: "build" },
    {
      sf: "chat",
      ev: "action",
      id: "retry",
      act: "tray.retry",
      value: "build",
    },
  ]);
});

test("viewing a receipt reveals its original tool outside the recent five", async () => {
  const { update, sent } = mount();
  await update(
    ...open("chat", [
      ...Array.from({ length: 6 }, (_, i) => ({
        id: `tool${i}`,
        k: "tool",
        p: { title: `Step ${i}`, status: "done" },
        c: [{ id: `out${i}`, k: "text", p: { text: `Output ${i}` } }],
      })),
      {
        id: "reply",
        k: "col",
        p: { role: "omp.assistant" },
        c: [{ id: "body", k: "md", p: { text: "All checked" } }],
      },
      receipt,
    ]),
  );
  await expect.element(page.getByText("Step 0")).not.toBeInTheDocument();
  await button("后台任务").click();
  await button("查看：Build site").click();
  expect(sent).toContainEqual({
    sf: "chat",
    id: "show",
    ev: "action",
    act: "tray.thread",
    value: "build",
  });
  await update({
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["reveal", "tool0", "nearest"]] },
  });
  await expect.element(page.getByText("Output 0")).toBeVisible();
});

test("phone observers can read and close the drawer without sending job actions", async () => {
  await page.viewport(320, 568);
  const { update, sent } = mount(false);
  await update(...open("chat", [receipt]));
  await button("后台任务").click();
  await expect
    .element(page.getByRole("dialog", { name: "后台任务" }))
    .toBeVisible();
  await expect.element(button("重试：Build site")).toBeDisabled();
  await expect.element(button("查看：Build site")).toBeDisabled();
  await userEvent.keyboard("{Escape}");
  await expect.element(page.getByRole("dialog")).not.toBeInTheDocument();
  expect(sent).toEqual([]);
});

test("clearing completed work keeps failures and never sends a dismissal to the host", async () => {
  const { update, sent } = mount();
  await update(
    ...open("chat", [
      receipt,
      {
        id: "done",
        k: "col",
        p: { role: "omp.fleet.receipt", ref: "lint", status: "done" },
      },
    ]),
  );
  await button("后台任务").click();
  await expect.element(page.getByText("lint")).toBeVisible();
  await button("清除已完成").click();
  await expect.element(page.getByText("lint")).not.toBeInTheDocument();
  await expect.element(button("重试：Build site")).toBeVisible();
  await userEvent.keyboard("{Escape}");
  await expect.element(button("后台任务")).not.toBeInTheDocument();
  await update(
    ...open("different", [
      { id: "new", k: "text", p: { text: "Another session" } },
    ]),
  );
  await expect.element(page.getByText("Another session")).toBeVisible();
  await expect.element(button("重试：Build site")).not.toBeInTheDocument();
  expect(sent.filter((e) => e.ev === "action")).toEqual([]);
});
