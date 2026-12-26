import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

function prompt(id: string, text: string) {
  return {
    id,
    k: "card",
    p: { role: "omp.user", tone: "user" },
    c: [{ id: `${id}-md`, k: "md", p: { text } }],
  };
}

const navigation = () => page.getByRole("navigation", { name: "对话导航" });
const trigger = () =>
  page.getByRole("button", { name: "对话导航", exact: true });

test("read-only turns scroll independently and follow the transcript", async () => {
  await page.viewport(1536, 560);
  const { update, sent } = mount(false);
  await update(
    ...open("chat", [
      {
        id: "block",
        k: "col",
        p: { role: "omp.block" },
        c: [prompt("first", "检查\n  项目依赖")],
      },
      {
        id: "compact",
        k: "col",
        p: { role: "omp.compact" },
        c: Array.from({ length: 24 }, (_, i) =>
          prompt(`u${i}`, `问题 ${i + 2}`),
        ),
      },
    ]),
  );
  const nav = navigation();
  const last = nav.getByRole("button", { name: /问题 25/ });
  await expect.element(last).toHaveAttribute("aria-current", "true");
  const pane = document.querySelector<HTMLElement>("[data-transcript]")!;
  const rail = nav
    .element()
    .closest<HTMLElement>("[data-scroll-area-viewport]")!;
  await expect.poll(() => rail.scrollTop).toBeGreaterThan(0);
  const bottom = pane.scrollTop;
  rail.scrollTop = 0;
  expect(pane.scrollTop).toBe(bottom);
  const first = nav.getByRole("button", { name: /第 1 轮 检查 项目依赖/ });
  await first.click();
  await expect.element(first).toHaveAttribute("aria-current", "true");
  expect(pane.scrollTop).toBeLessThan(bottom);
  pane.scrollTop = pane.scrollHeight;
  await expect.element(last).toHaveAttribute("aria-current", "true");
  expect(sent).toEqual([]);
});

test("the drawer skips synthetic and hidden prompts and preserves rail collapse across resizing", async () => {
  await page.viewport(1536, 560);
  const { update } = mount();
  await update(
    ...open("chat", [
      { ...prompt("auto", "日志"), p: { role: "omp.user.synthetic" } },
      { ...prompt("gone", "撤回"), p: { role: "omp.user", hidden: true } },
    ]),
  );
  await expect.element(navigation()).not.toBeInTheDocument();
  await expect.element(trigger()).not.toBeInTheDocument();
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [
        ["add", "start", "main", null, prompt("start", "查看依赖")],
        [
          "add",
          "reply",
          "main",
          null,
          { id: "reply", k: "text", p: { text: "说明\n".repeat(80) } },
        ],
        ["add", "end", "main", null, prompt("end", "开始升级")],
      ],
    },
  });
  await page.getByRole("button", { name: "收起对话导航" }).click();
  await page.viewport(390, 600);
  await expect.element(trigger()).toHaveAttribute("aria-haspopup", "dialog");
  await trigger().click();
  const pane = document.querySelector<HTMLElement>("[data-transcript]")!;
  await expect.poll(() => pane.scrollTop).toBeGreaterThan(0);
  const bottom = pane.scrollTop;
  await navigation()
    .getByRole("button", { name: /第 1 轮 查看依赖/ })
    .click();
  await expect.element(navigation()).not.toBeInTheDocument();
  expect(pane.scrollTop).toBeLessThan(bottom);
  await page.viewport(1536, 560);
  await expect.element(trigger()).toHaveAttribute("aria-expanded", "false");
  await trigger().click();
  await expect
    .element(navigation().getByRole("button", { name: /第 2 轮 开始升级/ }))
    .toBeVisible();
});
