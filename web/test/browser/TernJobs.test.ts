import { afterEach, expect, test } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

function button(name: string) {
  return page.getByRole("button", { name, exact: true });
}

const presentation = {
  running: true,
  rows: [
    { state: "ok", segments: [{ text: "git status" }] },
    { active: true, segments: [{ text: "git fetch", active: true }] },
  ],
  output: "older trace output",
};

test("foreground shell details follow live output without taking a reader away from older lines", async () => {
  const { update, sent } = mount(false);
  const text = "removed branch\n".repeat(80);
  await update(
    ...open("chat", [
      {
        id: "call",
        k: "tool",
        p: {
          name: "bash",
          intent: "Pulling code",
          status: "running",
          preview: "children",
        },
        c: [
          {
            id: "run",
            k: "col",
            p: { role: "omp.run" },
            c: [
              { id: "cmd", k: "shell", p: { cwd: "/work", presentation } },
              {
                id: "out",
                k: "ansi",
                p: { role: "omp.tool.bash.output", follow: true, text },
              },
              {
                id: "foot",
                k: "row",
                p: { role: "omp.run.foot" },
                c: [{ id: "elapsed", k: "elapsed", p: { age: 94000 } }],
              },
            ],
          },
        ],
      },
    ]),
  );
  await button("展开任务详情").click();
  const dialog = page.getByRole("dialog", { name: "Pulling code" });
  await expect.element(dialog.getByText("/work")).toBeVisible();
  await expect.element(dialog.getByText("已显示 80 行")).toBeVisible();
  expect(dialog.element().querySelector("mark")?.textContent).toBe("git fetch");
  expect(dialog.element().textContent).not.toContain("PIDs");
  expect(dialog.element().textContent).not.toContain("older trace output");
  const pane = dialog
    .element()
    .querySelector("pre")
    ?.closest<HTMLElement>("[data-scroll-area-viewport]");
  if (!pane) throw new Error("Missing task output");
  await expect.poll(() => pane.scrollTop).toBeGreaterThan(0);
  pane.scrollTop = 42;
  await expect.element(button("跳至最新输出")).toBeVisible();
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [["set", "out", { text: text + "final branch" }]],
    },
  });
  await expect.element(dialog.getByText("已显示 81 行")).toBeVisible();
  expect(pane.scrollTop).toBe(42);
  await button("跳至最新输出").click();
  await expect.element(dialog.getByText("跟随输出")).toBeVisible();
  expect(pane.scrollTop + pane.clientHeight).toBeGreaterThanOrEqual(
    pane.scrollHeight - 1,
  );
  await userEvent.keyboard("{Escape}");
  await expect.element(dialog).not.toBeInTheDocument();
  expect(sent).toEqual([]);
});

function part(
  id: string,
  k: string,
  role: string,
  p: Record<string, unknown> = {},
  c: unknown[] = [],
) {
  return { id, k, p: { role, ...p }, c };
}

test("a live card opens the host's sheet rather than jumping to the tool; streams, metrics and dismissal use current host state", async () => {
  await page.viewport(320, 568);
  const { update, sent, escape } = mount();
  const dock = part("dock", "col", "", {}, [
    part("tray", "col", "omp.tray", {}, [
      part(
        "card",
        "col",
        "omp.tray.card",
        { ref: "build", status: "running", item: "job" },
        [
          part("tail", "text", "omp.tray.out", { text: "Fetching…" }),
          part("actions", "row", "omp.tray.acts", {}, [
            part("thread", "button", "", {
              actions: { click: "tray.thread=build" },
            }),
          ]),
        ],
      ),
    ]),
  ]);
  await update(...open("chat", []), {
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["add", "dock", "chat", null, dock]] },
  });
  await button("后台任务").click();
  await button("查看：build").click();
  expect(sent).toContainEqual({
    sf: "chat",
    id: "tray",
    ev: "action",
    act: "tray.open",
    value: "build",
  });
  const tabs = part("tabs", "tabs", "omp.jobs.tabs", {
    active: "build",
    items: [
      { id: "build", label: "Build site", badge: "2m14s" },
      { id: "lint", label: "Lint" },
    ],
  });
  const facts = part("facts", "kv", "omp.jobs.facts", {
    items: [
      { k: "Directory", v: [{ t: "/work" }] },
      { k: "PIDs", v: [{ t: "16739, 16740" }] },
    ],
  });
  const source = part("source", "row", "omp.jobs.source", {}, [
    part("streams", "menu", "", {
      text: "Output",
      items: [{ id: "source:pipe", label: "Pipe" }],
    }),
    part("follow", "text", "omp.jobs.follow", { text: "Following" }),
  ]);
  const run = part("run", "col", "omp.jobs.run", {}, [
    part("shell", "shell", "omp.jobs.command", { presentation }),
    part("out", "col", "omp.jobs.out", {}, [
      source,
      part("ansi", "ansi", "omp.jobs.output", {
        follow: true,
        text: "branch deleted",
      }),
    ]),
  ]);
  const widget = part("widget", "col", "omp.jobs.widget", {}, [
    part("stats", "text", "omp.job.widget.stat", {
      spans: [{ t: "lines 79 · lines/s 0" }],
    }),
  ]);
  const sheet = part(
    "sheet",
    "overlay",
    "omp.overlay.jobs",
    { modal: true, aria: "Jobs" },
    [
      part("body", "col", "", {}, [
        part("bar", "row", "omp.jobs.bar", {}, [tabs]),
        part("detail", "col", "omp.jobs.detail", {}, [facts, run, widget]),
      ]),
    ],
  );
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 3,
      ops: [
        ["add", "layer", "chat", null, part("layer", "col", "", {}, [sheet])],
      ],
    },
  });
  const dialog = page.getByRole("dialog", { name: "Jobs" });
  for (const text of [
    "2m14s",
    "16739, 16740",
    "branch deleted",
    "lines 79 · lines/s 0",
  ]) {
    await expect.element(dialog.getByText(text)).toBeVisible();
  }
  expect(dialog.element().textContent).not.toContain("older trace output");
  expect(dialog.element().getBoundingClientRect().right).toBeLessThanOrEqual(
    innerWidth,
  );
  await button("Output").click();
  await page.getByRole("menuitem", { name: "Pipe" }).click();
  expect(sent).toContainEqual({
    sf: "chat",
    id: "streams",
    ev: "action",
    act: "source:pipe",
  });
  await button("Lint").click();
  expect(sent).toContainEqual({
    sf: "chat",
    id: "tabs",
    ev: "select",
    item: "lint",
  });
  await button("关闭").click();
  expect(escape).toHaveBeenCalledOnce();
});
