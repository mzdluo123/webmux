import { codeReader } from "./code-dock";
import { spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { access, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { basename, join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import type { APIRequestContext, Page } from "@playwright/test";
import {
  chooseDockPanel,
  chooseDockPanelById,
  chooseLaunch,
  expect,
  expectChatInputAvailable,
  expectSessionInputSide,
  expectTerminalLine,
  nameSession,
  openSessionMenu,
  openDockCommands,
  openSessionSwitcher,
  openSplitPanel,
  openSessionLink,
  openSessionQueue,
  toggleCode,
  runCommand,
  revealSidebar,
  selectSessionInputSide,
  sessionHeader,
  sessionViewTabs,
  useWorkbenchBranches,
  workspaceLayoutTest as test,
  useDirectory,
} from "./fixtures";
import type { E2EServer } from "./server.mjs";

// Hybrid sessions run the fake agent (internal/acp/testdata/fakeagent), which
// global-setup puts every supported fake agent and connector first on each
// backend's PATH. Its TUI does not echo typing: a line
// later run replays the stored conversation, and replies stream as
// "< echo: text". Its ACP side answers "echo: text" after a thought and a
// "Read file" tool call. FAKEAGENT_TURN_DELAY paces every streamed piece
// (TUI: every word).

type Side = "terminal" | "chat";
type Options = {
  name?: string;
  agent?:
    | "omp"
    | "opencode"
    | "codex"
    | "claude"
    | "kimi"
    | "qoder"
    | "qodercn";
  env?: Record<string, string>;
};

async function hybridConfig(
  request: APIRequestContext,
  name: string,
  { agent = "omp", env = {} }: Options,
): Promise<string> {
  const response = await request.post("/api/launch-configs", {
    data: { name, cmd: [agent], env, chat: true },
  });
  expect(response.status(), await response.text()).toBe(201);
  return (await response.json()).id;
}

async function createHybrid(
  request: APIRequestContext,
  cwd: string,
  view: Side,
  options: Options = {},
): Promise<string> {
  const name = options.name ?? `E2E ${view}`;
  const configId = await hybridConfig(request, name, options);
  const response = await request.post("/api/sessions", {
    data: { cwd, configId, view, name },
  });
  expect(response.status(), await response.text()).toBe(201);
  return (await response.json()).session.id;
}

const conversation = (page: Page) =>
  page.getByRole("list", { name: "对话", exact: true });
const composer = (page: Page) =>
  page.getByRole("textbox", { name: "消息", exact: true });
const working = (page: Page) =>
  page.getByRole("status").filter({ hasText: "正在工作…" });
const statusDot = (page: Page) => sessionHeader(page).locator(".status-dot");

async function expectSide(page: Page, side: Side) {
  if (side === "chat") await expect(composer(page)).toBeEditable();
  else {
    await expect(page.locator("[data-chat-view]")).toHaveCount(0);
    // The arrival screen can stay up for 10s waiting for the new run to
    // draw. Give it its own deadline before checking the terminal surface.
    await expect(
      page.getByRole("heading", { name: "正在切换到终端…", exact: true }),
    ).toBeHidden({ timeout: 15_000 });
    await expect(page.locator(".xterm")).toBeVisible();
  }
  await expectSessionInputSide(page, side);
}

async function openHybrid(page: Page, id: string, side: Side) {
  await page.goto(`/s/${id}`);
  await expectSide(page, side);
  if (side === "terminal") await expectTerminalLine(page, "prompt>");
}

async function sendChat(page: Page, text: string) {
  await composer(page).fill(text);
  await page.getByRole("button", { name: /^(发送|加入排队)$/ }).click();
  // The composer empties once the prompt is taken. A permission or form
  // request opening at once takes the composer's place, which counts too.
  await expect
    .poll(() =>
      composer(page).evaluateAll((boxes) =>
        boxes.every((box) => (box as HTMLTextAreaElement).value === ""),
      ),
    )
    .toBe(true);
}

async function chatTurn(page: Page, text: string) {
  await sendChat(page, text);
  await expect(conversation(page)).toContainText(`echo: ${text}`);
  await expect(working(page)).toHaveCount(0);
}

async function waitForLayoutCommit(page: Page) {
  await page.evaluate(() => {
    const { promise, resolve } = Promise.withResolvers<void>();
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()));
    return promise;
  });
}

async function waitForDocumentBottom(page: Page) {
  // 失焦后先等文档接管滚动，再让布局和底部跟随完成一轮渲染。
  await expect
    .poll(() =>
      page.evaluate(
        () =>
          window.scrollY > 0 &&
          Math.abs(
            document.scrollingElement!.scrollHeight -
              window.innerHeight -
              window.scrollY,
          ) <= 1,
      ),
    )
    .toBe(true);
  await waitForLayoutCommit(page);
}

test("inspecting a terminal panel does not change its hybrid input view or discard the chat draft", async ({
  page,
  request,
  workDir,
}, { project }) => {
  const id = await createHybrid(request, workDir, "chat", {
    name: "Docked chat",
  });
  await openHybrid(page, id, "chat");
  await composer(page).fill("keep this chat draft");
  const pane = page.locator(`[data-dock-panel="${id}"]`);
  await expect(pane.getByRole("textbox", { name: "消息" })).toBeVisible();
  if (!project.use.isMobile) {
    await expect(
      sessionHeader(page).getByRole("button", {
        name: "会话菜单",
        exact: true,
      }),
    ).toHaveText("会话");
    await (
      await openDockCommands(pane)
    )
      .getByRole("menuitem", { name: /^放大/ })
      .click();
    await pane.getByRole("button", { name: /^还原「/ }).click();
  }
  const state = await (await request.get(`/api/sessions/${id}`)).json();
  expect(state.view).toBe("chat");
  await expect(composer(page)).toBeVisible();
  await expect(composer(page)).toHaveValue("keep this chat draft");
});

test("search opens only the target message in an existing split", async ({
  page,
  request,
  workDir,
}, testInfo) => {
  test.skip(!!testInfo.project.use.isMobile, "two visible chat panes");
  const anchor = await createHybrid(request, workDir, "chat", {
    name: "Anchor",
  });
  const target = await createHybrid(request, workDir, "chat", {
    name: "Target chat",
  });
  await openHybrid(page, target, "chat");
  await chatTurn(page, "Review the needle change");
  await openHybrid(page, anchor, "chat");
  await chatTurn(page, "Unrelated first message");
  await openSplitPanel(page);
  await page
    .getByRole("button", { name: "加入已有会话…", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /Target chat/ })
    .click();
  const firstPane = page.locator(`[data-dock-panel="${anchor}"]`);
  const targetPane = page.locator(`[data-dock-panel="${target}"]`);
  await expect(
    targetPane.getByText("Review the needle change", { exact: false }).first(),
  ).toBeVisible();
  await firstPane.getByRole("textbox", { name: "消息" }).click();
  const search = await openSessionSwitcher(page);
  await search.getByRole("combobox").fill("needle change");
  const match = search.getByRole("option", {
    name: /你 · Review the needle change/,
  });
  await expect(match).toBeVisible();
  const pending = Promise.withResolvers<void>();
  const started = Promise.withResolvers<void>();
  await page.route(
    "**/api/chat/search?*",
    async (route) => {
      started.resolve();
      await pending.promise;
      await route.continue();
    },
    { times: 1 },
  );
  try {
    await search.getByRole("combobox").fill("needle changes");
    await started.promise;
    // Changing the term must not flicker the existing, server-ranked hits.
    await expect(match).toBeVisible();
  } finally {
    pending.resolve();
  }
  await expect(match).toHaveCount(0);
  await search.getByRole("combobox").fill("needle change");
  await match.click();
  await expect(page.locator(`[data-session-id="${target}"]`)).toHaveAttribute(
    "data-active",
    "true",
  );
  await expect(targetPane.locator("[data-message-highlight]")).toContainText(
    "Review the needle change",
  );
  await expect(firstPane.locator("[data-message-highlight]")).toHaveCount(0);
  expect(new URL(page.url()).pathname).toBe(`/s/${anchor}`);
  expect(new URL(page.url()).search).toBe("");
  await page.getByRole("button", { name: "清除消息定位" }).click();
  await expect(targetPane.locator("[data-message-highlight]")).toHaveCount(0);
  // Selecting the root session while the secondary pane is active must
  // activate the root without resetting the split or jumping the other pane.
  await openSessionSwitcher(page);
  await search.getByRole("combobox").fill("Unrelated first");
  await search
    .getByRole("option", { name: /你 · Unrelated first message/ })
    .click();
  await expect(page.locator(`[data-session-id="${anchor}"]`)).toHaveAttribute(
    "data-active",
    "true",
  );
  await expect(firstPane.locator("[data-message-highlight]")).toContainText(
    "Unrelated first message",
  );
  await expect(targetPane.locator("[data-message-highlight]")).toHaveCount(0);
  await expect(page.locator(".split-terminal")).toHaveCount(2);
  expect(new URL(page.url()).search).toBe("");
  const survivingPane = await targetPane.elementHandle();
  const documentIdentity = await page.locator("body").elementHandle();
  await targetPane
    .getByRole("textbox", { name: "消息" })
    .fill("Keep neighboring search draft 中文🙂");
  await openSplitPanel(page.locator(`[data-session-id="${anchor}"]`));
  await page
    .getByRole("button", { name: "关闭窗格（保留会话）", exact: true })
    .click();
  await expect(firstPane).toHaveCount(0);
  await expect(page.locator(".split-terminal")).toHaveCount(1);
  expect(new URL(page.url()).pathname).toBe(`/s/${anchor}`);
  await openSessionSwitcher(page);
  await search.getByRole("combobox").fill("Unrelated first");
  await search
    .getByRole("option", { name: /你 · Unrelated first message/ })
    .click();
  await expect(page.locator(`[data-session-id="${anchor}"]`)).toHaveAttribute(
    "data-active",
    "true",
  );
  await expect(firstPane.locator("[data-message-highlight]")).toContainText(
    "Unrelated first message",
  );
  await expect(targetPane.locator("[data-message-highlight]")).toHaveCount(0);
  await expect(page.locator(".split-terminal")).toHaveCount(2);
  await expect(targetPane.getByRole("textbox", { name: "消息" })).toHaveValue(
    "Keep neighboring search draft 中文🙂",
  );
  expect(await survivingPane!.evaluate((element) => element.isConnected)).toBe(
    true,
  );
  expect(
    await documentIdentity!.evaluate((element) => element.isConnected),
  ).toBe(true);
  expect(new URL(page.url()).search).toBe("");
  await page.reload();
  await expect(firstPane.getByRole("textbox", { name: "消息" })).toBeEditable();
  await expect(page.locator("[data-message-highlight]")).toHaveCount(0);
});

test("message search activates its pane after restoring a saved split", async ({
  page,
  request,
  workDir,
}) => {
  const target = await createHybrid(request, workDir, "chat", {
    name: "Saved target",
  });
  const other = await createHybrid(request, workDir, "chat", {
    name: "Saved active pane",
  });
  await openHybrid(page, target, "chat");
  await chatTurn(page, "Find the restored needle");
  await openSplitPanel(page);
  await page
    .getByRole("button", { name: "加入已有会话…", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /Saved active pane/ })
    .click();
  await expect(page.locator(`[data-session-id="${other}"]`)).toHaveAttribute(
    "data-active",
    "true",
  );
  await page.goto("/");
  const search = await openSessionSwitcher(page);
  await search.getByRole("combobox").fill("restored needle");
  await page.evaluate(() => {
    document.documentElement.dataset.searchJumpDocument = "same-document";
  });
  await search
    .getByRole("option", { name: /你 · Find the restored needle/ })
    .click();

  const targetPane = page.locator(`[data-dock-panel="${target}"]`);
  await expect(page.locator(`[data-session-id="${target}"]`)).toHaveAttribute(
    "data-active",
    "true",
  );
  await expect(targetPane.locator("[data-message-highlight]")).toBeVisible();
  await expect(targetPane.locator("[data-message-highlight]")).toContainText(
    "Find the restored needle",
  );
  await expect(page.locator(".split-terminal")).toHaveCount(2);
  await expect(
    page.locator(`[data-dock-panel="${other}"] [data-message-highlight]`),
  ).toHaveCount(0);
  await expect(page).toHaveURL(new RegExp(`/s/${target}$`));
  await expect(page.locator("html")).toHaveAttribute(
    "data-search-jump-document",
    "same-document",
  );
});

test("message search reveals chat before consuming a jump hidden by narrow code", async ({
  page,
  request,
  workDir,
}) => {
  const target = await createHybrid(request, workDir, "chat", {
    name: "Code target",
  });
  await createHybrid(request, workDir, "chat", { name: "Code sibling" });
  await openHybrid(page, target, "chat");
  await chatTurn(page, "Find the obscured needle");
  await openSplitPanel(page);
  await page
    .getByRole("button", { name: "加入已有会话…", exact: true })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /Code sibling/ })
    .click();
  await page.setViewportSize({ width: 390, height: 844 });
  await chooseDockPanel(page, "Code target");
  const targetPane = page.locator(`[data-dock-panel="${target}"]`);
  const mountedPane = await targetPane.elementHandle();
  await toggleCode(page);
  await expect(
    page.locator(`[data-dock-panel="files:${target}"]`),
  ).toBeVisible();
  await expect(targetPane.locator("[data-chat-view]")).toBeHidden();
  const search = await openSessionSwitcher(page);
  await search.getByRole("combobox").fill("obscured needle");
  await search
    .getByRole("option", { name: /你 · Find the obscured needle/ })
    .click();

  await expect(targetPane.locator("[data-chat-view]")).toBeVisible();
  await expect(targetPane.locator("[data-message-highlight]")).toBeVisible();
  await expect(targetPane.locator("[data-message-highlight]")).toContainText(
    "Find the obscured needle",
  );
  await expect(
    page.locator(`[data-dock-panel="files:${target}"]`),
  ).toBeHidden();
  expect(await mountedPane!.evaluate((pane) => pane.isConnected)).toBe(true);
  await expect(page.locator(".split-terminal")).toHaveCount(2);
  await expect(page).toHaveURL(new RegExp(`/s/${target}$`));
});

test("changing the first hybrid view preserves the adjacent shell and document geometry", async ({
  page,
  request,
  workDir,
}, info) => {
  test.skip(!!info.project.use.isMobile, "Simultaneous panes");
  await writeFile(join(workDir, "geometry.txt"), "stable position");
  const id = await createHybrid(request, workDir, "chat", { name: "Geometry" });
  await openHybrid(page, id, "chat");
  await openSplitPanel(page);
  await page.getByRole("button", { name: "左右分屏 · 新建 Shell" }).click();
  const anchor = page.locator(`[data-dock-panel="${id}"]`);
  const shell = page.locator("[data-dock-panel]").filter({
    has: page.locator(`.split-terminal:not([data-session-id="${id}"])`),
  });
  await expect(shell).toBeVisible();
  await anchor.getByRole("textbox", { name: "消息" }).click();
  await page.getByRole("button", { name: "文件树 · Geometry" }).click();
  await page.getByRole("button", { name: "geometry.txt", exact: true }).click();
  const reader = page.locator(`[data-dock-panel="reader:${id}"]`);
  await expect(reader).toContainText("stable position");
  const before = await Promise.all([shell.boundingBox(), reader.boundingBox()]);
  await anchor.locator(".dock-title-space").click();
  await page
    .locator(".session-toolbar")
    .getByRole("tab", { name: "终端", exact: true })
    .click();
  await expect(anchor.locator(".xterm")).toBeVisible();
  expect(
    await Promise.all([shell.boundingBox(), reader.boundingBox()]),
  ).toEqual(before);
  await page
    .locator(".session-toolbar")
    .getByRole("button", { name: "全屏", exact: true })
    .click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(true);
  await anchor.getByRole("button", { name: /^放大「/ }).click();
  await expect(shell).toBeHidden();
  await anchor.getByRole("button", { name: /^还原「/ }).click();
  await expect(shell).toBeVisible();
  expect(await page.evaluate(() => !!document.fullscreenElement)).toBe(true);
  await page
    .locator(".session-toolbar")
    .getByRole("button", { name: "退出全屏", exact: true })
    .click();
  await expect
    .poll(() => page.evaluate(() => !!document.fullscreenElement))
    .toBe(false);
});

async function tuiTurn(page: Page, text: string) {
  await runCommand(page, text);
  await expectTerminalLine(page, `< echo: ${text}`);
  await expect(statusDot(page)).not.toHaveClass(/status-running/);
}

// Choose the input side from the responsive header controls.
async function switchTo(page: Page, side: Side, confirm = false) {
  await selectSessionInputSide(page, side);
  if (confirm) {
    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText(
      side === "chat" ? "切换到聊天？" : "切换到终端？",
    );
    await dialog.getByRole("button", { name: "确认", exact: true }).click();
  }
  await expectSide(page, side);
}

test.describe("hybrid sessions with the fake agent", () => {
  test("turn-end diff uses the tool's captured before and after text", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat");
    await openHybrid(page, id, "chat");
    await chatTurn(page, "fixture turn diff");
    await page
      .getByRole("button", { name: "本轮改动 · 1 个文件", exact: true })
      .click();
    const file = page.getByRole("button", { name: /^app\.ts/ });
    await file.click();
    await expect(file).toHaveAttribute("aria-pressed", "true");
    const diff = page.getByRole("region", { name: "回合差异：app.ts" });
    await expect(diff).toHaveCount(2);
    await expect(diff.nth(0)).toContainText("export const title = 'Old';");
    await expect(diff.nth(0)).toContainText("export const title = 'New';");
    await expect(diff.nth(1)).toContainText("export const footer = 'Before';");
    await expect(diff.nth(1)).toContainText("export const footer = 'After';");
    await file.click();
    await expect(file).toHaveAttribute("aria-pressed", "false");
    await expect(diff).toHaveCount(0);
  });

  test("create then edit shows one final new-file diff across the Go wire", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat");
    await openHybrid(page, id, "chat");
    await chatTurn(page, "fixture create then edit diff");
    await page
      .getByRole("button", { name: "本轮改动 · 1 个文件", exact: true })
      .click();
    const file = page.getByRole("button", { name: /^app\.ts/ });
    await expect(file).toContainText("新增 2 行，删除 0 行");
    await file.click();
    const diff = page.getByRole("region", { name: "回合差异：app.ts" });
    await expect(diff).toHaveCount(1);
    await expect(diff).toContainText("keep");
    await expect(diff).toContainText("replacement");
    await expect(diff).not.toContainText("original");
  });

  for (const [action, stats] of [
    ["rewrite", "新增 1 行，删除 1 行"],
    ["restore", "新增 0 行，删除 0 行"],
  ] as const) {
    test(`clear then ${action} shows only the net turn diff`, async ({
      page,
      request,
      workDir,
    }) => {
      const id = await createHybrid(request, workDir, "chat");
      await openHybrid(page, id, "chat");
      await chatTurn(page, `fixture clear then ${action} diff`);
      await page
        .getByRole("button", { name: "本轮改动 · 1 个文件", exact: true })
        .click();
      const file = page.getByRole("button", { name: /^app\.ts/ });
      await expect(file).toContainText(stats);
      await file.click();
      const diff = page.getByRole("region", { name: "回合差异：app.ts" });
      await expect(diff).toHaveCount(1);
      if (action === "rewrite") {
        await expect(diff).toContainText("original");
        await expect(diff).toContainText("replacement");
      }
    });
  }

  test("deleted turn-diff files search the captured old content", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat");
    await openHybrid(page, id, "chat");
    await chatTurn(page, "fixture deleted file diff");
    await page
      .getByRole("button", { name: "本轮改动 · 1 个文件", exact: true })
      .click();
    await page.getByRole("button", { name: /^removed\.ts/ }).click();
    const diff = page.getByRole("region", { name: "回合差异：removed.ts" });
    await expect(diff).toContainText("export const removed = 'Deleted';");
    await diff.getByRole("button", { name: "文件内查找", exact: true }).click();
    const search = diff.getByRole("textbox", { name: "查找", exact: true });
    await search.fill("Deleted");
    await search.press("Enter");
    await expect(diff.getByRole("status")).toHaveText("修改前 · 1 / 1");
  });

  test.describe("macOS find shortcut ownership", () => {
    test.use({
      userAgent:
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36",
    });

    test("Cmd+F searches the focused turn diff, then the terminal after switching", async ({
      page,
      request,
      workDir,
    }, testInfo) => {
      test.skip(
        testInfo.project.use.isMobile,
        "macOS desktop keyboard shortcut",
      );
      await page.addInitScript(() => {
        Object.defineProperty(navigator, "platform", { get: () => "MacIntel" });
      });
      const id = await createHybrid(request, workDir, "chat");
      await openHybrid(page, id, "chat");
      await chatTurn(page, "fixture turn diff");
      await page
        .getByRole("button", { name: "本轮改动 · 1 个文件", exact: true })
        .click();
      await page.getByRole("button", { name: /^app\.ts/ }).click();
      const diffs = page.getByRole("region", { name: "回合差异：app.ts" });
      await expect(diffs).toHaveCount(2);
      const diff = diffs.first();
      await diff
        .getByRole("button", { name: "文件内查找", exact: true })
        .focus();
      await page.keyboard.press("Meta+f");
      const search = diff.getByRole("textbox", { name: "查找", exact: true });
      await expect(search).toBeFocused();
      await search.fill("New");
      await search.press("Enter");
      await expect(diff.getByRole("status")).toContainText(/1\s*\/\s*1/);
      await diff
        .locator('[data-line-type="change-deletion"][data-column-number="1"]')
        .click();
      await search.fill("Old");
      await search.press("Enter");
      await expect(diff.getByRole("status")).toHaveText("修改前 · 1 / 1");
      await diff
        .locator('[data-line-type="change-addition"][data-column-number="1"]')
        .click();
      await search.fill("New");
      await search.press("Enter");
      await expect(diff.getByRole("status")).toHaveText("修改后 · 1 / 1");
      await expect(
        page.getByRole("textbox", { name: "查找终端输出" }),
      ).toHaveCount(0);
      await page.keyboard.press("Escape");
      await switchTo(page, "terminal");
      await page.locator(".xterm-helper-textarea").focus();
      await page.keyboard.press("Meta+f");
      await expect(
        page.getByRole("textbox", { name: "查找终端输出", exact: true }),
      ).toBeFocused();
    });
  });

  test("session references enter the active split chat draft", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(
      !!testInfo.project.use.isMobile,
      "two visible panes and desktop sidebar",
    );
    const anchor = await createHybrid(request, workDir, "terminal", {
      name: "Anchor",
    });
    const chat = await createHybrid(request, workDir, "chat", {
      name: "Focused chat",
    });
    const source = await createHybrid(request, workDir, "terminal", {
      name: "Reference source",
    });
    await page.goto(`/s/${anchor}`);
    await openSplitPanel(page);
    await page
      .getByRole("button", { name: "加入已有会话…", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: /Focused chat/ })
      .click();
    const pane = page.locator(`[data-dock-panel="${chat}"]`);
    const composer = pane.getByRole("textbox", { name: "消息" });
    await composer.click();
    await composer.fill("Compare with ");
    const row = page.getByRole("treeitem", { name: /^Reference source/ });
    await row.hover();
    await page
      .getByRole("tree")
      .getByRole("button", { name: "会话操作：Reference source", exact: true })
      .click();
    await page.getByRole("menuitem", { name: "引用到当前聊天" }).click();
    await expect(composer).toHaveValue(
      `Compare with [Reference source](/s/${source})`,
    );
    await page.getByRole("treeitem", { name: /^Anchor/ }).hover();
    await page
      .getByRole("tree")
      .getByRole("button", { name: "会话操作：Anchor", exact: true })
      .click();
    await page.getByRole("menuitem", { name: "引用到当前聊天" }).click();
    await expect(composer).toHaveValue(
      `Compare with [Reference source](/s/${source}) [Anchor](/s/${anchor})`,
    );
    await pane.getByRole("button", { name: "发送", exact: true }).click();
    const anchorPane = page.locator(`[data-session-id="${anchor}"]`);
    const mountedAnchor = await anchorPane.elementHandle();
    const mountedChat = await pane.elementHandle();
    const anchorReference = pane
      .getByRole("list", { name: "对话", exact: true })
      .getByRole("link", { name: "Anchor", exact: true })
      .first();
    await anchorReference.click();
    await expect(anchorPane).toHaveAttribute("data-active", "true");
    await expect(page.locator(`[data-session-id="${chat}"]`)).toHaveAttribute(
      "data-active",
      "false",
    );
    await expect(page).toHaveURL(`/s/${anchor}`);
    await expect(page.locator(".split-terminal")).toHaveCount(2);
    expect(
      await mountedAnchor!.evaluate((element) => element.isConnected),
    ).toBe(true);
    expect(await mountedChat!.evaluate((element) => element.isConnected)).toBe(
      true,
    );
    await composer.fill("Keep this split draft");
    await openSplitPanel(anchorPane);
    await page
      .getByRole("button", { name: "关闭窗格（保留会话）", exact: true })
      .click();
    await expect(anchorPane).toHaveCount(0);
    await expect(page.locator(".split-terminal")).toHaveCount(1);
    await expect(page).toHaveURL(`/s/${anchor}`);
    const documentIdentity = await page.locator("body").elementHandle();
    await anchorReference.click();
    await expect(anchorPane).toHaveAttribute("data-active", "true");
    await expect(page.locator(".split-terminal")).toHaveCount(2);
    await expect(composer).toHaveValue("Keep this split draft");
    expect(await mountedChat!.evaluate((element) => element.isConnected)).toBe(
      true,
    );
    expect(
      await documentIdentity!.evaluate((element) => element.isConnected),
    ).toBe(true);
    const reference = pane
      .getByRole("list", { name: "对话", exact: true })
      .getByRole("link", { name: "Reference source", exact: true })
      .first();
    await expect(reference).toHaveAttribute("href", `/s/${source}`);
    await reference.click();
    await expect(page).toHaveURL(`/s/${source}`);
  });

  test("a full layout reports a closed-anchor reference and retries after freeing a pane", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!!testInfo.project.use.isMobile, "desktop split layout controls");
    const anchor = await createHybrid(request, workDir, "terminal", {
      name: "Capacity anchor",
    });
    const chat = await createHybrid(request, workDir, "chat", {
      name: "Capacity chat",
    });
    const fillers: string[] = [];
    for (let i = 0; i < 7; i++)
      fillers.push(
        await createHybrid(request, workDir, "terminal", {
          name: `Capacity filler ${i + 1}`,
        }),
      );
    await page.goto(`/s/${anchor}`);
    await openSplitPanel(page);
    await page
      .getByRole("button", { name: "加入已有会话…", exact: true })
      .click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: /Capacity chat/ })
      .click();
    const pane = page.locator(`[data-dock-panel="${chat}"]`);
    const composer = pane.getByRole("textbox", { name: "消息" });
    await composer.fill(`[Capacity anchor](/s/${anchor})`);
    await pane.getByRole("button", { name: "发送", exact: true }).click();
    const reference = pane
      .getByRole("list", { name: "对话", exact: true })
      .getByRole("link", { name: "Capacity anchor", exact: true })
      .first();
    await expect(reference).toBeVisible();
    await composer.fill("keep this full-layout draft 中文🙂");
    await openSplitPanel(page.locator(`[data-session-id="${anchor}"]`));
    await page
      .getByRole("button", { name: "关闭窗格（保留会话）", exact: true })
      .click();
    for (let i = 0; i < fillers.length; i++) {
      await openSplitPanel(page.locator('.split-terminal[data-active="true"]'));
      await page
        .getByRole("button", { name: "加入已有会话…", exact: true })
        .click();
      await page
        .getByRole("dialog")
        .getByRole("button", { name: new RegExp(`Capacity filler ${i + 1}`) })
        .click();
    }
    await chooseDockPanel(page, "Capacity chat");
    const maximize = pane.getByRole("button", { name: /^放大「/ });
    await maximize.click();
    const documentIdentity = await page.locator("body").elementHandle();
    await expect(page.locator(".split-terminal")).toHaveCount(8);
    await reference.click();
    await expect(page.getByRole("alert")).toBeVisible();
    await expect(page.locator(`[data-session-id="${anchor}"]`)).toHaveCount(0);
    await expect(page.locator(".split-terminal")).toHaveCount(8);
    await expect(composer).toHaveValue("keep this full-layout draft 中文🙂");
    expect(
      await documentIdentity!.evaluate((element) => element.isConnected),
    ).toBe(true);
    await chooseDockPanel(page, "Capacity filler 7");
    await openSplitPanel(page.locator(`[data-session-id="${fillers[6]}"]`));
    await page
      .getByRole("button", { name: "关闭窗格（保留会话）", exact: true })
      .click();
    await chooseDockPanel(page, "Capacity chat");
    await maximize.click();
    await reference.click();
    await expect(page.getByRole("alert")).toHaveCount(0);
    await expect(page.locator(".split-terminal")).toHaveCount(8);
    await expect(page.locator(`[data-session-id="${anchor}"]`)).toHaveAttribute(
      "data-active",
      "true",
    );
    await expect(composer).toHaveValue("keep this full-layout draft 中文🙂");
    expect(
      await documentIdentity!.evaluate((element) => element.isConnected),
    ).toBe(true);
  });

  test("phones keep the input side selected while code is visible", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!testInfo.project.use.isMobile, "A phone layout");
    const id = await createHybrid(request, workDir, "chat");
    await page.setViewportSize({ width: 393, height: 851 });
    await openHybrid(page, id, "chat");
    // The picker changes the visible pane while the session keeps its input.
    await toggleCode(page);
    await expect(
      page.getByRole("region", { name: "文件树", exact: true }),
    ).toBeVisible();
    await expect(sessionViewTabs(page)).toBeHidden();
    await expect(page.locator(".terminal-header:visible")).toHaveCount(0);
    await toggleCode(page);
    await expectSide(page, "chat");
    await expect(
      page.getByRole("region", { name: "文件树", exact: true }),
    ).toBeHidden();
    await toggleCode(page);
    await chooseDockPanelById(page, id);
    await expectSide(page, "chat");
    await expect(
      page.getByRole("region", { name: "文件树", exact: true }),
    ).toBeHidden();
  });

  test("cached session leaves mobile chat history scrollable across viewport changes", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!testInfo.project.use.isMobile, "Document scrolling on mobile");
    const first = await createHybrid(request, workDir, "chat");
    const name = "Reading history";
    const second = await createHybrid(request, workDir, "chat", { name });
    await openHybrid(page, first, "chat");
    const switcher = await openSessionSwitcher(page);
    await switcher.getByRole("option", { name: new RegExp(name) }).click();
    await expect(page).toHaveURL(new RegExp(`/s/${second}$`));
    await expect(page.locator(".terminal-page[data-cache-hidden]")).toHaveCount(
      1,
    );
    const lines = Array.from({ length: 45 }, (_, i) => `History line ${i + 1}`);
    await chatTurn(page, lines.join("\n"));
    await composer(page).evaluate((el: HTMLTextAreaElement) => el.blur());
    await expect(
      page.locator(".terminal-page[data-document-scroll]"),
    ).toBeVisible();
    expect(
      await page.evaluate(
        () => getComputedStyle(document.documentElement).overflow,
      ),
    ).not.toBe("hidden");
    await waitForDocumentBottom(page);
    const beforeWheel = await page.evaluate(() => Math.round(window.scrollY));
    // Leave automatic following with reader input before resizing the viewport.
    await page.mouse.move(160, 240);
    await page.mouse.wheel(0, -240);
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBeLessThan(beforeWheel);
    await expect(page.getByRole("button", { name: "回到最新" })).toBeVisible();
    const readingOffset = await page.evaluate(() => window.scrollY);
    expect(readingOffset).toBeGreaterThan(0);
    const size = page.viewportSize()!;
    await page.setViewportSize({ width: size.width, height: size.height + 55 });
    await waitForLayoutCommit(page);
    expect(await page.evaluate(() => window.scrollY)).toBe(readingOffset);
  });

  test("mobile chat scrolls the document while resting and falls back to the fixed shell on focus, code, or terminal", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!testInfo.project.use.isMobile, "A phone layout");
    test.slow();
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await openHybrid(page, id, "chat");

    const terminalPage = page.locator(".terminal-page");
    await expect(terminalPage).toHaveAttribute("data-document-scroll", "true");
    await expect(conversation(page).locator("li")).toHaveCount(0);
    await expect(composer(page)).toBeInViewport();
    await expect
      .poll(() =>
        page.evaluate(() =>
          Math.round(
            document.querySelector("[data-chat-dock]")!.getBoundingClientRect()
              .bottom - window.innerHeight,
          ),
        ),
      )
      .toBe(0);

    for (let i = 0; i < 6; i++) {
      await chatTurn(
        page,
        `scroll-msg-${i} line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8`,
      );
    }
    // sendChat fills the composer (focusing it); blur to return to resting reading mode.
    await composer(page).evaluate((el: HTMLTextAreaElement) => el.blur());

    await expect(terminalPage).toHaveAttribute("data-document-scroll", "true");
    await expect
      .poll(() =>
        page.evaluate(
          () => getComputedStyle(document.documentElement).overflow,
        ),
      )
      .not.toBe("hidden");
    await waitForDocumentBottom(page);
    const initialMetrics = await page.evaluate(() => ({
      scrollHeight: document.scrollingElement!.scrollHeight,
      innerHeight: window.innerHeight,
      scrollY: window.scrollY,
      rootOverflow: getComputedStyle(document.documentElement).overflow,
      headerTop: document
        .querySelector(".session-toolbar")!
        .getBoundingClientRect().top,
      dockBottom: document
        .querySelector("[data-chat-dock]")!
        .getBoundingClientRect().bottom,
    }));
    expect(initialMetrics.scrollHeight).toBeGreaterThan(
      initialMetrics.innerHeight,
    );
    expect(initialMetrics.scrollY).toBeGreaterThan(0);
    expect(initialMetrics.rootOverflow).not.toBe("hidden");
    expect(Math.round(initialMetrics.headerTop)).toBe(0);
    expect(Math.round(initialMetrics.dockBottom)).toBe(
      initialMetrics.innerHeight,
    );

    // Scroll up to a reading offset and verify sticky header/dock and jump button.
    // Real reader input cancels pending automatic following from the last turn.
    const jump = page.getByRole("button", { name: "回到最新", exact: true });
    const beforeWheel = await page.evaluate(() => Math.round(window.scrollY));
    await page.mouse.move(195, 300);
    await page.mouse.wheel(0, -240);
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBeLessThan(beforeWheel);
    await expect(jump).toBeVisible();
    await page.evaluate(() => {
      window.scrollTo(0, 120);
      window.dispatchEvent(new Event("scroll"));
    });
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBe(120);
    await expect(jump).toBeVisible();
    const stickyBounds = await page.evaluate(() => ({
      headerTop: Math.round(
        document.querySelector(".session-toolbar")!.getBoundingClientRect().top,
      ),
      dockBottom: Math.round(
        document.querySelector("[data-chat-dock]")!.getBoundingClientRect()
          .bottom,
      ),
      innerHeight: window.innerHeight,
    }));
    expect(stickyBounds.headerTop).toBe(0);
    expect(stickyBounds.dockBottom).toBe(stickyBounds.innerHeight);

    // Simulating mobile browser toolbar collapse (viewport height grows) must not reset scrollY to 0.
    await page.setViewportSize({ width: 390, height: 900 });
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBeGreaterThan(0);
    await page.setViewportSize({ width: 390, height: 844 });

    // Focusing the composer falls back to the fixed shell and preserves the reading offset.
    await page.evaluate(() => {
      window.scrollTo(0, 100);
      window.dispatchEvent(new Event("scroll"));
    });
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBe(100);
    await composer(page).focus();
    await expect(terminalPage).not.toHaveAttribute(
      "data-document-scroll",
      "true",
    );
    await expect
      .poll(() =>
        page.evaluate(() => ({
          scrollY: Math.round(window.scrollY),
          scrollerTop: Math.round(
            document.querySelector<HTMLElement>(
              "[data-chat-view] [data-slot=scroll-area-viewport]",
            )?.scrollTop ?? 0,
          ),
          rootOverflow: getComputedStyle(document.documentElement).overflow,
        })),
      )
      .toEqual({ scrollY: 0, scrollerTop: 100, rootOverflow: "hidden" });

    // Blurring returns to document scroll and restores window.scrollY.
    await composer(page).evaluate((el: HTMLTextAreaElement) => el.blur());
    await expect(terminalPage).toHaveAttribute("data-document-scroll", "true");
    await expect
      .poll(() => page.evaluate(() => Math.round(window.scrollY)))
      .toBe(100);

    // Desktop pane width (>= 1024px) uses the fixed shell.
    await page.setViewportSize({ width: 1440, height: 720 });
    await expect(terminalPage).not.toHaveAttribute(
      "data-document-scroll",
      "true",
    );
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(terminalPage).toHaveAttribute("data-document-scroll", "true");

    // Opening the code panel on mobile uses the fixed shell.
    await toggleCode(page);
    await expect(terminalPage).not.toHaveAttribute(
      "data-document-scroll",
      "true",
    );
    await chooseDockPanelById(page, id);
    await expect(terminalPage).toHaveAttribute("data-document-scroll", "true");

    // Switching to the terminal resets window.scrollY to 0 and fits the PTY cleanly.
    await switchTo(page, "terminal");
    await expect(terminalPage).not.toHaveAttribute(
      "data-document-scroll",
      "true",
    );
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
  });

  test("wide document-scroll chat keeps turn ticks beside the app sidebar", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!!testInfo.project.use.isMobile, "A tablet-width desktop pane");
    const id = await createHybrid(request, workDir, "chat");
    await page.setViewportSize({ width: 1000, height: 900 });
    await openHybrid(page, id, "chat");
    for (let i = 0; i < 8; i++) {
      await chatTurn(
        page,
        `turn-nav-${i} line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8`,
      );
    }

    const navigation = page.getByRole("navigation", { name: "对话轮次" });
    await expect(navigation).toBeVisible();
    await expect
      .poll(() =>
        page
          .locator("[data-chat-view]")
          .evaluate((node) => node.getBoundingClientRect().width),
      )
      .toBeGreaterThanOrEqual(896);
    await expect
      .poll(() =>
        page
          .locator("[data-chat-view]")
          .evaluate((node) => node.getBoundingClientRect().width),
      )
      .toBeLessThan(1024);
    await expect
      .poll(() =>
        page.locator("[data-chat-view]").getAttribute("data-document-scroll"),
      )
      .toBe("true");
    const geometry = await page.evaluate(() => ({
      sidebarRight: document
        .querySelector(".app-sidebar")!
        .getBoundingClientRect().right,
      navigationLeft: document
        .querySelector('nav[aria-label="对话轮次"]')!
        .getBoundingClientRect().left,
    }));
    expect(geometry.navigationLeft).toBeGreaterThanOrEqual(
      geometry.sidebarRight,
    );

    const first = navigation.getByRole("button", {
      name: /^第 1 轮 · 你：turn-nav-0/,
    });
    await first.click();
    await expect(first).toHaveAttribute("aria-current", "location");
    await expect
      .poll(() => page.evaluate(() => window.scrollY))
      .toBeLessThan(100);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(1000);

    await page.setViewportSize({ width: 1440, height: 900 });
    await expect(page.locator("[data-chat-view]")).not.toHaveAttribute(
      "data-document-scroll",
    );
    const panel = page.locator(".terminal-header, [data-chat-dock]");
    const panelOrigin = await panel.evaluateAll((nodes) =>
      nodes.map((node) => node.getBoundingClientRect().top),
    );
    const windowOrigin = await page.evaluate(() => window.scrollY);
    await first.click();
    await first.press("End");
    await expect(navigation.getByRole("button").last()).toBeFocused();
    expect(
      await panel.evaluateAll((nodes) =>
        nodes.map((node) => node.getBoundingClientRect().top),
      ),
    ).toEqual(panelOrigin);
    expect(await page.evaluate(() => window.scrollY)).toBe(windowOrigin);
  });

  test("the phone menu gains input controls when session info arrives", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    test.skip(!testInfo.project.use.isMobile, "A phone layout");
    const id = await createHybrid(request, workDir, "terminal");
    await page.setViewportSize({ width: 393, height: 851 });
    // Until the terminal stream connects the page cannot know the session is
    // hybrid: the terminal menu has no input choices.
    const gate = Promise.withResolvers<void>();
    await page.routeWebSocket("**/ws/s/*", async (socket) => {
      await gate.promise;
      socket.connectToServer();
    });
    await page.goto(`/s/${id}`);
    await expect(
      page.getByRole("button", { name: "窗口控制", exact: true }),
    ).toBeVisible();
    const menu = await openSessionMenu(page);
    await expect(menu).toBeVisible();
    await expect(menu.getByRole("menuitemradio")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
    gate.resolve();
    await expectSide(page, "terminal");
  });

  for (const { start, agent } of [
    { start: "chat", agent: "omp" },
    { start: "terminal", agent: "opencode" },
    { start: "chat", agent: "claude" },
    { start: "terminal", agent: "claude" },
    { start: "terminal", agent: "kimi" },
    { start: "chat", agent: "qoder" },
    { start: "terminal", agent: "qodercn" },
  ] as const) {
    test(`an ${agent} conversation started on ${start === "chat" ? "chat" : "the terminal"} round-trips with its history on both sides`, async ({
      page,
      request,
      workDir,
    }) => {
      test.slow();
      const other: Side = start === "chat" ? "terminal" : "chat";
      const name = `E2E ${agent}`;
      await hybridConfig(request, name, { agent });
      await page.goto("/");
      await page
        .getByRole("main")
        .getByRole("button", { name: "＋ 新建会话", exact: true })
        .first()
        .click();
      await chooseLaunch(page, name);
      await page
        .getByRole("radiogroup", { name: "起始端", exact: true })
        .getByRole("radio", {
          name: start === "chat" ? "从聊天开始" : "从终端开始",
          exact: true,
        })
        .click();
      await useDirectory(page, workDir);
      await nameSession(page, "E2E round trip");
      await page
        .getByRole("button", { name: "创建并进入 →", exact: true })
        .click();
      await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
      await expectSide(page, start);
      if (start === "terminal") await expectTerminalLine(page, "prompt>");

      const turn = (side: Side, text: string) =>
        side === "chat" ? chatTurn(page, text) : tuiTurn(page, text);
      const expectHistory = async (side: Side, texts: string[]) => {
        for (const text of texts) {
          if (side === "terminal") {
            await expectTerminalLine(page, `> ${text}`);
            await expectTerminalLine(page, `< echo: ${text}`);
          } else {
            await expect(conversation(page)).toContainText(text);
            await expect(conversation(page)).toContainText(`echo: ${text}`);
          }
        }
      };

      await turn(start, `${start}-one`);
      await switchTo(page, other);
      await expectHistory(other, [`${start}-one`]);
      await turn(other, `${other}-two`);
      await switchTo(page, start);
      await expectHistory(start, [`${start}-one`, `${other}-two`]);
      // The conversation goes on where it came back.
      await turn(start, `${start}-three`);
    });
  }

  for (const start of ["chat", "terminal"] as const) {
    test(`a new session started on ${start === "chat" ? "chat" : "the terminal"} takes the files attached to its instruction`, async ({
      page,
      request,
      workDir,
    }) => {
      await hybridConfig(request, "E2E files", { agent: "claude" });
      await page.goto("/");
      await page
        .getByRole("main")
        .getByRole("button", { name: "＋ 新建会话", exact: true })
        .first()
        .click();
      await chooseLaunch(page, "E2E files");
      await page
        .getByRole("radiogroup", { name: "起始端", exact: true })
        .getByRole("radio", {
          name: start === "chat" ? "从聊天开始" : "从终端开始",
          exact: true,
        })
        .click();
      await useDirectory(page, workDir);
      const dialog = page.getByRole("dialog");
      const chooser = page.waitForEvent("filechooser");
      await dialog
        .getByRole("button", { name: "上传文件", exact: true })
        .click();
      await (
        await chooser
      ).setFiles({
        name: "spec.md",
        mimeType: "text/markdown",
        buffer: Buffer.from("# spec"),
      });
      await expect(
        dialog.getByRole("list", { name: "待发送附件", exact: true }),
      ).toContainText("spec.md");
      const submit = dialog.getByRole("button", { name: "创建并进入 →" });
      await expect(submit).toBeDisabled();
      await dialog.getByLabel("用户指令").fill("read the spec");
      const response = page.waitForResponse(
        (item) =>
          item.url().endsWith("/api/sessions") &&
          item.request().method() === "POST",
      );
      await submit.click();
      const { session } = await (await response).json();
      await expect(page).toHaveURL(new RegExp(`/s/${session.id}$`));
      await expectSide(page, start);
      const folder = await request.post(
        `/api/sessions/${session.id}/artifacts`,
      );
      const stored = join((await folder.json()).path, "uploads", "spec.md");
      expect(await readFile(stored, "utf8")).toBe("# spec");
      if (start === "chat")
        await expect(
          conversation(page).getByRole("list", { name: "附件", exact: true }),
        ).toContainText("spec.md");
    });
  }

  test("Claude replays a long conversation on both sides", async ({
    page,
    request,
    workDir,
  }) => {
    test.slow();
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
    });
    await openHybrid(page, id, "chat");
    for (let i = 0; i < 24; i++) await chatTurn(page, `history-${i}`);
    const viewport = page.viewportSize();
    if (viewport && viewport.width < 640) {
      // Leave editing and return to the pane title before opening its menu.
      // Auto-scrolling just the trigger into view can put it behind the
      // sticky workspace toolbar instead.
      await composer(page).blur();
      await expect(page.locator(".terminal-page")).toHaveAttribute(
        "data-document-scroll",
        "true",
      );
      await expect
        .poll(() => page.evaluate(() => window.scrollY))
        .toBeGreaterThan(0);
      await page.mouse.move(viewport.width / 2, viewport.height / 2);
      await page.mouse.wheel(
        0,
        -(await page.evaluate(() => document.scrollingElement!.scrollHeight)),
      );
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0);
    }
    await switchTo(page, "terminal");
    await expectTerminalLine(page, "> history-23");
    await expectTerminalLine(page, "< echo: history-23");
    await switchTo(page, "chat");
    await expect(conversation(page)).toContainText("echo: history-23");
    await conversation(page).locator("li").first().scrollIntoViewIfNeeded();
    await expect(conversation(page)).toContainText("history-0");
  });

  test("Claude steers a running turn without starting an extra idle turn", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: { FAKEAGENT_TURN_DELAY: "2s" },
    });
    await openHybrid(page, id, "chat");
    await sendChat(page, "steer-first");
    await expect(working(page)).toBeVisible();
    await expect(working(page)).toContainText(/· \d+ 秒/);
    await composer(page).fill("steer-nudge");
    await composer(page).press("Control+Enter");
    await expect(composer(page)).toHaveValue("");
    await expect(conversation(page)).toContainText("steer-nudge");
    await expect(conversation(page)).toContainText("echo: steer-first");
    await expect(working(page)).toHaveCount(0);
    await expect(
      page.getByRole("status").filter({ hasText: "已完成 · 用时" }),
    ).toContainText(/· 用时 \d+ 秒/);
    await chatTurn(page, "steer-after");
  });

  test("switching mid-turn interrupts the running side and keeps what it said", async ({
    page,
    request,
    workDir,
  }) => {
    test.slow();
    // Two seconds per streamed piece leave each turn running for several
    // seconds: four pieces in chat, one per word in the TUI.
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: { FAKEAGENT_TURN_DELAY: "2s" },
    });
    await openHybrid(page, id, "chat");

    await sendChat(page, "chat-mid");
    await expect(working(page)).toBeVisible();
    await switchTo(page, "terminal", true);
    // The cancelled turn kept the prompt and produced no reply.
    await expectTerminalLine(page, "> chat-mid");
    await expect(statusDot(page)).not.toHaveClass(/status-running/);
    await expectChatInputAvailable(page);

    await runCommand(page, "tui-mid a b c");
    await expect(statusDot(page)).toHaveClass(/status-running/);
    await switchTo(page, "chat", true);
    // The interrupt key stopped the TUI, which saved what it had.
    await expect(conversation(page)).toContainText("tui-mid a b c");
    await expect(conversation(page)).toContainText("echo: (interrupted)");
    await chatTurn(page, "after-mid");
  });

  test("cancelling the interrupt confirmation does not reopen it", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: { FAKEAGENT_TURN_DELAY: "2s" },
    });
    await openHybrid(page, id, "chat");

    await sendChat(page, "cancel-mid");
    await expect(working(page)).toBeVisible();
    await selectSessionInputSide(page, "terminal");
    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText("切换到终端？");
    await dialog.getByRole("button", { name: "取消", exact: true }).click();
    await expect(dialog).toHaveCount(0);
    // Handling focus after dismissal must not request another switch.
    await page.waitForTimeout(500);
    await expect(dialog).toHaveCount(0);
    await expectSide(page, "chat");
  });

  test("a permission request is answered once for every device", async ({
    page,
    request,
    browser,
    server,
    workDir,
  }, testInfo) => {
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: { FAKEAGENT_PERMISSION: "1" },
    });
    // Sessions start in auto mode; ask so the request reaches the user.
    const mode = await request.put(`/api/sessions/${id}/chat/permission-mode`, {
      data: { clientRequestId: "e2e-permission-ask", mode: "ask" },
    });
    expect(mode.status(), await mode.text()).toBe(204);
    // Record the request IDs this device sees on the chat channel.
    const requestIds = new Set<string>();
    page.on("websocket", (socket) => {
      if (!new URL(socket.url()).pathname.endsWith("/chat")) return;
      socket.on("framereceived", ({ payload }) => {
        const frame = JSON.parse(String(payload));
        for (const item of frame.state?.requests ?? [])
          requestIds.add(item.requestId);
      });
    });
    await openHybrid(page, id, "chat");
    // A second device with this project's screen and input.
    const { viewport, isMobile, hasTouch, userAgent, deviceScaleFactor } =
      testInfo.project.use;
    const other = await browser.newContext({
      baseURL: server.baseURL,
      viewport,
      isMobile,
      hasTouch,
      userAgent,
      deviceScaleFactor,
    });
    try {
      const phone = await other.newPage();
      await openHybrid(phone, id, "chat");
      const devices = [page, phone];
      const prompt = (device: Page) =>
        device.getByRole("region", { name: "等待授权", exact: true });

      await sendChat(page, "needs-ok");
      for (const device of devices) {
        await expect(prompt(device)).toContainText("Read file");
        await expect(
          prompt(device).getByRole("button", { name: "Reject", exact: true }),
        ).toBeVisible();
      }
      await prompt(phone)
        .getByRole("button", { name: "Reject", exact: true })
        .click();
      for (const device of devices) {
        await expect(prompt(device)).toHaveCount(0);
        await expect(conversation(device)).toContainText(
          "echo: needs-ok (rejected)",
        );
      }
      // The first answer won: a late answer from this device is refused.
      expect(requestIds.size).toBe(1);
      const late = await request.post(
        `/api/sessions/${id}/chat/requests/${[...requestIds][0]}`,
        {
          data: {
            clientRequestId: "e2e-late-answer",
            outcome: "selected",
            optionId: "allow",
          },
        },
      );
      expect(late.status()).toBe(409);
      expect((await late.json()).reason).toBe("answered");

      // The next request, asked from the phone, is answered here by its key.
      await sendChat(phone, "needs-again");
      for (const device of devices)
        await expect(prompt(device)).toContainText("Read file");
      await page.keyboard.press("1");
      for (const device of devices) {
        await expect(prompt(device)).toHaveCount(0);
        await expect(conversation(device)).toContainText("echo: needs-again");
      }
      await expect(conversation(phone)).not.toContainText(
        "needs-again (rejected)",
      );
    } finally {
      await other.close();
    }
  });

  test("Claude sends image and embedded-resource attachments", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: {
        FAKEAGENT_PROMPT_IMAGE: "1",
        FAKEAGENT_EMBEDDED_CONTEXT: "1",
      },
    });
    await openHybrid(page, id, "chat");
    const upload = async (
      name: string,
      mimeType: string,
      buffer: Buffer,
    ): Promise<string> => {
      const response = await request.post(`/api/sessions/${id}/upload`, {
        multipart: { file: { name, mimeType, buffer } },
      });
      expect(response.status(), await response.text()).toBe(201);
      return (await response.json()).path;
    };
    const image = await upload(
      "pixel.png",
      "image/png",
      Buffer.from(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
        "base64",
      ),
    );
    const text = await upload(
      "note.txt",
      "text/plain",
      Buffer.from("attached context\n"),
    );
    const prompted = await request.post(`/api/sessions/${id}/input`, {
      data: {
        clientRequestId: "e2e-claude-attachments",
        text: "inspect attachments",
        attachments: [
          {
            path: image,
            name: "pixel.png",
            mimeType: "image/png",
            size: 68,
            kind: "image",
          },
          {
            path: text,
            name: "note.txt",
            mimeType: "text/plain",
            size: 17,
            kind: "file",
          },
        ],
      },
    });
    expect(prompted.status(), await prompted.text()).toBe(200);
    await expect(conversation(page)).toContainText("echo: inspect attachments");
    await expect(
      conversation(page).getByRole("img", { name: "pixel.png", exact: true }),
    ).toHaveAttribute("src", /^blob:/);
    await expect(working(page)).toHaveCount(0);

    const info = await (await request.get(`/api/sessions/${id}`)).json();
    const stored = JSON.parse(
      await readFile(
        join(
          server.env.FAKEAGENT_STORE,
          "sessions",
          `${info.agent.sessionId}.json`,
        ),
        "utf8",
      ),
    );
    const message = stored.messages.find(
      (item: { role: string; text: string }) =>
        item.role === "user" && item.text === "inspect attachments",
    );
    expect(
      message.blocks.map((block: { type: string }) => block.type).sort(),
    ).toEqual(["image", "resource", "text"]);
  });

  test("queued prompts pause after a stop until continued or cleared", async ({
    page,
    request,
    workDir,
  }) => {
    test.slow();
    // Each turn streams four pieces two seconds apart: time to queue behind it.
    const id = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      env: { FAKEAGENT_TURN_DELAY: "2s" },
    });
    await openHybrid(page, id, "chat");
    const queue = page.getByRole("region", { name: "排队的消息", exact: true });
    const paused = queue.getByRole("status");

    await sendChat(page, "q-first");
    await expect(working(page)).toBeVisible();
    // With nothing typed the send button is the stop button.
    await expect(
      page.getByRole("button", { name: "停止", exact: true }),
    ).toBeVisible();
    await sendChat(page, "q-second");
    await sendChat(page, "q-third");
    await expect(queue).toContainText("排队 2");

    await page.getByRole("button", { name: "停止", exact: true }).click();
    await expect(paused).toHaveText("回合已中断，队列暂停");
    await expect(conversation(page)).toContainText("已中断 · 已输出的内容保留");
    await expect(working(page)).toHaveCount(0);
    await expect(queue).toContainText("排队 2");

    // Continuing sends from the head of the queue.
    await queue.getByRole("button", { name: "继续", exact: true }).click();
    await expect(queue).toContainText("排队 1");
    await expect(paused).toHaveCount(0);
    await expect(working(page)).toBeVisible();
    await expect(conversation(page)).toContainText("q-second");
    await page.getByRole("button", { name: "停止", exact: true }).click();
    await expect(paused).toHaveText("回合已中断，队列暂停");

    await queue.getByRole("button", { name: "清空", exact: true }).click();
    await expect(queue).toHaveCount(0);
    await expect(working(page)).toHaveCount(0);
    await expect(conversation(page)).not.toContainText("q-third");
    await chatTurn(page, "q-after");
  });

  test("quick commands insert into the chat message box without sending", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat");
    await openHybrid(page, id, "chat");
    await composer(page).fill("请执行 ");
    // The chat side has no soft-key bar: the entry sits beside the send button.
    await page
      .locator("[data-chat-composer]")
      .getByRole("button", { name: "快捷指令", exact: true })
      .click();
    const menu = page.getByRole("menu");
    await expect(menu).toContainText("插入消息");
    // An Enter command only inserts here: sending stays with the message box.
    await menu
      .getByRole("menuitem", { name: "恢复会话：/resume", exact: true })
      .click();
    await expect(composer(page)).toHaveValue("请执行 /resume");
    await expect(conversation(page)).not.toContainText("/resume");
  });

  test("clicking a code link in chat opens the file at its line range in the code browser", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    const srcDir = join(workDir, "src");
    await mkdir(srcDir);
    const lines = Array.from(
      { length: 40 },
      (_, i) => `export const line${i + 1} = ${i + 1};`,
    );
    await writeFile(join(srcDir, "target.ts"), `${lines.join("\n")}\n`);
    const id = await createHybrid(request, workDir, "chat");
    await openHybrid(page, id, "chat");

    await sendChat(page, "请看 [target.ts:25-27](src/target.ts#L25-L27)");
    const link = conversation(page).getByRole("link", {
      name: "target.ts:25-27",
      exact: true,
    });
    await expect(link).toBeVisible();
    await expect(working(page)).toHaveCount(0);
    await link.click();

    const code = codeReader(page);
    await expect(code).toBeVisible();
    await expect(
      code.getByRole("tab", { name: "src/target.ts · worktree", exact: true }),
    ).toHaveAttribute("aria-selected", "true");
    const sendRange = code.getByRole("button", {
      name: "插入所选位置（第 25-27 行）",
      exact: true,
    });
    await expect(sendRange).toBeEnabled();
    await sendRange.click();

    if (testInfo.project.use.isMobile) {
      await chooseDockPanelById(page, id);
      await expectSide(page, "chat");
    }
    await expect(composer(page)).toHaveValue(/src\/target\.ts.*25.*27/);
  });

  test("an idle chat side keeps the same agent process alive until explicitly archived", async ({
    page,
    request,
    workDir,
  }) => {
    const store = join(workDir, "idle-alive-store");
    await mkdir(store);
    const id = await createHybrid(request, workDir, "chat", {
      env: { FAKEAGENT_STORE: store },
    });
    await openHybrid(page, id, "chat");
    await chatTurn(page, "before-idle");

    const eventsPath = join(store, "events.log");
    const openPids = async () =>
      (await readFile(eventsPath, "utf8"))
        .trim()
        .split("\n")
        .map((line) => line.split(" "))
        .filter((parts) => parts[2] === "acp" && parts[3] === "open")
        .map((parts) => Number(parts[1]));
    const pidAlive = (pid: number) => {
      try {
        process.kill(pid, 0);
        return true;
      } catch {
        return false;
      }
    };

    const pids = await openPids();
    expect(pids).toHaveLength(1);
    const pid = pids[0]!;
    expect(pidAlive(pid)).toBe(true);

    await delay(1500);
    expect(pidAlive(pid)).toBe(true);
    const info = await (await request.get(`/api/sessions/${id}`)).json();
    expect(info.status).not.toBe("exited");
    expect(info).toMatchObject({ view: "chat", transition: null });

    await chatTurn(page, "after-idle");
    expect(await openPids()).toEqual([pid]);
    expect(await readFile(eventsPath, "utf8")).not.toContain(
      "call session/close",
    );

    expect((await request.delete(`/api/sessions/${id}`)).status()).toBe(204);
    await expect.poll(() => pidAlive(pid)).toBe(false);
    expect(await readFile(eventsPath, "utf8")).toContain("call session/close");
  });

  test("an unnamed chat session takes its title from the first prompt, then from the agent", async ({
    page,
    request,
    workDir,
  }) => {
    const configId = await hybridConfig(request, "E2E titles", {});
    const created = await request.post("/api/sessions", {
      data: { cwd: workDir, configId, view: "chat" },
    });
    expect(created.status(), await created.text()).toBe(201);
    const id: string = (await created.json()).session.id;
    const title = async () =>
      (await (await request.get(`/api/sessions/${id}`)).json()).title;
    await openHybrid(page, id, "chat");
    const task = "修复".repeat(40);
    const expectedTitle = `请 ${task.slice(0, 77)}…`;
    await chatTurn(page, `请   ${task}`);
    await expect.poll(title).toBe(expectedTitle);

    const viewport = page.viewportSize()!;
    await page.setViewportSize({ width: 667, height: 375 });
    await page.evaluate(() => document.fonts.ready);
    const header = sessionHeader(page);
    const trigger = header.getByRole("button", {
      name: expectedTitle,
      exact: true,
    });
    await expect
      .poll(() =>
        trigger.locator("span").evaluate((label) => label.clientWidth),
      )
      .toBeGreaterThan(24);
    await trigger.click();
    const details = page.getByRole("dialog", { name: "会话名称", exact: true });
    await expect(
      details.getByText("Agent：omp", { exact: true }),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    await expectSessionInputSide(page, "chat");
    await page.setViewportSize(viewport);

    await chatTurn(page, "name it /title");
    await expect.poll(title).toBe("fake title");

    await page.goto("/");
    await expect(
      page.getByRole("link", { name: "fake title", exact: true }),
    ).toBeVisible();
    expect((await request.delete(`/api/sessions/${id}`)).status()).toBe(204);
    const archived = page.getByRole("region", {
      name: `${basename(workDir)} 的已归档会话`,
    });
    await archived.getByRole("button", { name: /^已归档/ }).click();
    await expect(
      archived.locator('[data-slot="item"]').filter({ hasText: "fake title" }),
    ).toHaveCount(1);
  });

  test("archiving from the session page returns home with the archived section collapsed", async ({
    page,
    request,
    workDir,
  }) => {
    const root = join(workDir, "archive-repo");
    await mkdir(root);
    for (const args of [
      ["init", "-b", "main"],
      [
        "-c",
        "user.name=WebMux QA",
        "-c",
        "user.email=qa@example.invalid",
        "commit",
        "--allow-empty",
        "-m",
        "initial",
      ],
    ])
      expect(spawnSync("git", ["-C", root, ...args]).status).toBe(0);
    const registered = await request.post("/api/repositories", {
      data: { path: root },
    });
    expect(registered.status(), await registered.text()).toBe(201);
    const discardId = await createHybrid(request, root, "chat", {
      name: "E2E discard",
    });
    expect((await request.delete(`/api/sessions/${discardId}`)).status()).toBe(
      204,
    );
    const id = await createHybrid(request, root, "chat", {
      name: "E2E archive",
    });
    await openHybrid(page, id, "chat");
    await chatTurn(page, "keep-this");

    await page.getByRole("button", { name: "会话菜单", exact: true }).click();
    await page
      .getByRole("menuitem", { name: "停止会话并归档", exact: true })
      .click();
    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText("对话保留在 agent 中");
    await dialog
      .getByRole("button", { name: "停止并归档", exact: true })
      .click();

    await expect(page).toHaveURL(/\/$/);
    const archived = page.getByRole("region", { name: "main 的已归档会话" });
    await expect(archived).toBeVisible();
    const row = archived
      .locator('[data-slot="item"]')
      .filter({ hasText: "E2E archive" });
    const discardRow = archived
      .locator('[data-slot="item"]')
      .filter({ hasText: "E2E discard" });
    await expect(row).toBeHidden();
    await archived.getByRole("button", { name: /已归档/ }).click();
    await expect(row).toBeVisible();
    await expect(
      row.getByRole("button", { name: "更多操作 E2E archive", exact: true }),
    ).toHaveCount(0);
    await discardRow
      .getByRole("button", { name: "删除 E2E discard", exact: true })
      .click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "确认", exact: true })
      .click();
    await expect(discardRow).toHaveCount(0);

    await row.getByRole("button", { name: "恢复", exact: true }).click();
    await expect(row).toHaveCount(0);
    const resumed = await openSessionLink(page, "E2E archive");
    await expectSide(resumed, "chat");
    await expect(conversation(resumed)).toContainText("echo: keep-this");
  });

  for (const view of ["chat", "terminal"] as const) {
    for (const layout of ["queue", "workspaces"] as const) {
      test(`archived ${view} resumes its remembered view in the ${layout} layout`, async ({
        page,
        request,
        workDir,
      }) => {
        for (const args of [
          ["init", "-b", "main"],
          [
            "-c",
            "user.name=WebMux QA",
            "-c",
            "user.email=qa@example.invalid",
            "commit",
            "--allow-empty",
            "-m",
            "initial",
          ],
        ])
          expect(spawnSync("git", ["-C", workDir, ...args]).status).toBe(0);
        const registered = await request.post("/api/repositories", {
          data: { path: workDir },
        });
        expect(registered.status(), await registered.text()).toBe(201);
        const name = `Remember ${view}`;
        const initial = view === "chat" ? "terminal" : "chat";
        const id = await createHybrid(request, workDir, initial, { name });
        await openHybrid(page, id, initial);
        if (initial === "chat") await chatTurn(page, "remember-me");
        else await tuiTurn(page, "remember-me");
        await switchTo(page, view);
        const archived = await request.delete(`/api/sessions/${id}`);
        expect(archived.status(), await archived.text()).toBe(204);
        await page.goto("/");
        if (layout === "queue") {
          if (await useWorkbenchBranches(page, false))
            await page.keyboard.press("Escape");
          await openSessionQueue(page);
          const archivedSection = page
            .getByRole("region", { name: /的已归档会话$/ })
            .first();
          await archivedSection.getByRole("button", { name: /已归档/ }).click();
          await archivedSection
            .getByRole("button", { name: "恢复", exact: true })
            .click();
          await revealSidebar(page);
          await page
            .getByRole("navigation", { name: "导航" })
            .last()
            .getByRole("button", { name: new RegExp(`^${name}`) })
            .click();
        } else {
          if (await useWorkbenchBranches(page))
            await page.keyboard.press("Escape");
          const archivedSection = page.getByRole("region", {
            name: "main 的已归档会话",
          });
          await archivedSection.getByRole("button", { name: /已归档/ }).click();
          await archivedSection
            .getByRole("button", { name: "恢复", exact: true })
            .click();
          await openSessionLink(page, name);
        }
        await expect(page).toHaveURL(new RegExp(`/s/${id}$`));
        await expectSide(page, view);
        if (view === "chat")
          await expect(conversation(page)).toContainText("remember-me");
        else await expectTerminalLine(page, "> remember-me");
      });
    }
  }

  test("a terminal-only Kimi record offers its native conversations when resumed", async ({
    page,
    request,
    workDir,
  }, testInfo) => {
    const first = await createHybrid(request, workDir, "terminal", {
      name: "Kimi TUI one",
      agent: "kimi",
    });
    await openHybrid(page, first, "terminal");
    await tuiTurn(page, "first-tui");
    await expectSide(page, "terminal");
    const second = await createHybrid(request, workDir, "terminal", {
      name: "Kimi TUI two",
      agent: "kimi",
    });
    await openHybrid(page, second, "terminal");
    await tuiTurn(page, "second-tui");
    await expectSide(page, "terminal");

    for (const id of [first, second]) {
      const archived = await request.delete(`/api/sessions/${id}`);
      expect(archived.status(), await archived.text()).toBe(204);
    }
    await page.goto(`/s/${first}`);
    const resume = page.getByRole("button", { name: "恢复", exact: true });
    await expect(resume).toBeVisible();
    const evidence = process.env.WEBMUX_EVIDENCE;
    if (evidence) {
      await mkdir(evidence, { recursive: true });
      await page.screenshot({
        path: join(evidence, `${testInfo.project.name}-00-recovery.png`),
        fullPage: true,
      });
    }
    await resume.click();
    const question = page.getByRole("alertdialog", {
      name: "找不到原来的 agent 会话",
    });
    await expect(question).toBeVisible();
    await expect(question.getByRole("option")).toHaveCount(2);
    if (evidence)
      await page.screenshot({
        path: join(evidence, `${testInfo.project.name}-01-candidates.png`),
        fullPage: true,
      });
    await question
      .getByRole("combobox", { name: "选择要恢复的会话" })
      .selectOption({ index: 1 });
    await question.getByRole("button", { name: "确认" }).click();
    await expectSide(page, "terminal");
    await expectTerminalLine(page, "> first-tui");
    const info = await (await request.get(`/api/sessions/${first}`)).json();
    expect(info.agent.sessionId).not.toBeNull();
    if (evidence)
      await page.screenshot({
        path: join(evidence, `${testInfo.project.name}-02-resumed.png`),
        fullPage: true,
      });
  });

  test("stopping the open session from the sidebar leaves its page instead of offering to resume", async ({
    page,
    request,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat", {
      name: "E2E sidebar stop",
    });
    await openHybrid(page, id, "chat");
    await chatTurn(page, "stop-me");

    const open = page.getByRole("button", { name: "打开侧栏" }).first();
    if (await open.isVisible()) await open.click();
    await page
      .getByRole("button", { name: "会话操作：E2E sidebar stop" })
      .first()
      .click();
    await page
      .getByRole("menuitem", { name: "停止会话并归档", exact: true })
      .click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "停止并归档", exact: true })
      .click();

    await expect(page).not.toHaveURL(new RegExp(`/s/${id}`));
    await expect(page.getByRole("status", { name: "恢复会话" })).toHaveCount(0);
  });

  test("releasing an archived chat's worktree keeps the record, and resuming rebuilds it first", async ({
    page,
    request,
    workDir,
  }) => {
    const root = join(workDir, "release-repo");
    const tree = join(workDir, "release-repo-feature");
    await mkdir(root);
    await writeFile(join(root, ".gitignore"), "node_modules/\n");
    const git = (...args: string[]) =>
      expect(spawnSync("git", ["-C", root, ...args]).status).toBe(0);
    git("init", "-b", "main");
    git("add", ".gitignore");
    git(
      "-c",
      "user.name=WebMux QA",
      "-c",
      "user.email=qa@example.invalid",
      "commit",
      "-m",
      "initial",
    );
    git("worktree", "add", "-b", "feature-x", tree);
    // Ignored files never block a release; they go with the directory.
    await mkdir(join(tree, "node_modules", "left-pad"), { recursive: true });
    await writeFile(
      join(tree, "node_modules", "left-pad", "index.js"),
      "module.exports = 1;\n",
    );
    const registered = await request.post("/api/repositories", {
      data: { path: root },
    });
    expect(registered.status(), await registered.text()).toBe(201);
    const id = await createHybrid(request, tree, "chat", {
      name: "E2E release",
    });
    await openHybrid(page, id, "chat");
    await chatTurn(page, "before-release");
    const archived = await request.delete(`/api/sessions/${id}`);
    expect(archived.status(), await archived.text()).toBe(204);

    await page.goto("/");
    if (await useWorkbenchBranches(page, false))
      await page.keyboard.press("Escape");
    const archivedList = "**/api/sessions?state=archived";
    await page.route(archivedList, async (route) => {
      const response = await route.fetch();
      const records: { id: string; workspace?: unknown }[] =
        await response.json();
      for (const record of records) {
        if (record.id === id) record.workspace = null;
      }
      await route.fulfill({ response, json: records });
    });
    await page.reload();
    await openSessionQueue(page);
    const feature = page.getByRole("region", {
      name: "会话历史 的已归档会话",
    });
    await expect(feature).toBeVisible();
    const drawer = await revealSidebar(page);
    const navigation = page.getByRole("navigation", {
      name: "导航",
      exact: true,
    });
    await expect(
      navigation.getByRole("button", { name: /^已归档/ }),
    ).toHaveCount(0);
    if (drawer) await page.keyboard.press("Escape");
    await feature.getByRole("button", { name: /已归档/ }).click();
    await feature
      .getByRole("button", { name: "更多操作 E2E release", exact: true })
      .click();
    await page.unroute(archivedList);
    await page.getByRole("menuitem", { name: "释放空间", exact: true }).click();
    const release = page.getByRole("dialog", { name: "释放空间" });
    await expect(release).toContainText("重建工作树也无法找回");
    await release
      .getByRole("button", { name: "释放空间", exact: true })
      .click();
    await expect(release).toHaveCount(0);
    await expect(access(tree)).rejects.toThrow();
    git("rev-parse", "--verify", "refs/heads/feature-x");

    // The record stays archived, now under the unavailable workspaces.
    if (await useWorkbenchBranches(page)) await page.keyboard.press("Escape");
    const gone = page.getByRole("region", {
      name: "已不可用工作区 的已归档会话",
    });
    await gone.getByRole("button", { name: /已归档/ }).click();
    const row = gone.locator(`[data-archived-id="${id}"]`);
    await expect(row.getByText("已释放空间")).toBeVisible();

    await row.getByRole("button", { name: "恢复", exact: true }).click();
    const rebuild = page.getByRole("dialog", { name: "重建工作树后恢复" });
    await expect(rebuild).toContainText("将在原路径检出分支 feature-x");
    await rebuild
      .getByRole("button", { name: "重建并恢复", exact: true })
      .click();
    await expect(row).toHaveCount(0);
    await access(join(tree, ".gitignore"));
    const resumed = await openSessionLink(page, "E2E release");
    await expectSide(resumed, "chat");
    await expect(conversation(resumed)).toContainText("echo: before-release");
  });

  for (const view of ["chat", "terminal"] as const) {
    test(`deleting a worktree keeps its archived ${view} released, and the sidebar tree resumes it`, async ({
      page,
      request,
      workDir,
    }, testInfo) => {
      test.skip(!!testInfo.project.use.isMobile, "the desktop sidebar tree");
      const root = join(workDir, "delete-repo");
      const tree = join(workDir, "delete-repo-feature");
      await mkdir(root);
      await writeFile(join(root, ".gitignore"), "node_modules/\n");
      const git = (...args: string[]) =>
        expect(spawnSync("git", ["-C", root, ...args]).status).toBe(0);
      git("init", "-b", "main");
      git("add", ".gitignore");
      git(
        "-c",
        "user.name=WebMux QA",
        "-c",
        "user.email=qa@example.invalid",
        "commit",
        "-m",
        "initial",
      );
      git("worktree", "add", "-b", "feature-y", tree);
      const registered = await request.post("/api/repositories", {
        data: { path: root },
      });
      expect(registered.status(), await registered.text()).toBe(201);
      const id = await createHybrid(request, tree, "chat", {
        name: "E2E delete",
      });
      await openHybrid(page, id, "chat");
      await chatTurn(page, "before-delete");
      await switchTo(page, view);
      const archived = await request.delete(`/api/sessions/${id}`);
      expect(archived.status(), await archived.text()).toBe(204);

      await page.goto("/");
      await page
        .getByRole("button", { name: "工作树菜单 feature-y", exact: true })
        .click();
      await page
        .getByRole("menuitem", { name: "删除 worktree…", exact: true })
        .click();
      const removal = page.getByRole("dialog", { name: "删除 worktree" });
      await expect(removal).toContainText(
        "保留的已归档会话（之后可重建并恢复）",
      );
      await expect(removal).toContainText("E2E delete");
      await removal.getByRole("button", { name: "确认安全删除" }).click();
      await expect(removal).toHaveCount(0);
      await expect(access(tree)).rejects.toThrow();
      git("rev-parse", "--verify", "refs/heads/feature-y");

      // The record stays, released, under the repository's unavailable
      // workspaces in the sidebar tree; neither the repository nor the
      // unavailable workspace auto-expands when the only session is archived.
      const sidebarTree = page.getByRole("tree", { name: "仓库与会话" });
      await sidebarTree
        .getByRole("button", { name: "展开delete-repo", exact: true })
        .click();
      await sidebarTree
        .getByRole("button", { name: "展开已不可用工作区", exact: true })
        .click();
      const row = sidebarTree.getByRole("treeitem", {
        name: "E2E delete（已释放空间，已结束）",
      });
      await row.click();
      const rebuild = page.getByRole("dialog", { name: "重建工作树后恢复" });
      await expect(rebuild).toContainText("将在原路径检出分支 feature-y");
      await rebuild
        .getByRole("button", { name: "重建并恢复", exact: true })
        .click();
      await expectSide(page, view);
      if (view === "chat")
        await expect(conversation(page)).toContainText("echo: before-delete");
      else await expectTerminalLine(page, "> before-delete");
      await access(join(tree, ".gitignore"));
    });
  }

  test("after a backend restart the switcher lists agents without resuming them until opened", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    test.slow();
    const chat = await createHybrid(request, workDir, "chat", {
      name: "E2E resume chat",
      agent: "claude",
    });
    await openHybrid(page, chat, "chat");
    await chatTurn(page, "kept-in-chat");
    const terminal = await createHybrid(request, workDir, "terminal", {
      name: "E2E resume terminal",
      agent: "claude",
    });
    await openHybrid(page, terminal, "terminal");
    await tuiTurn(page, "kept-in-tui");
    // The terminal's agent session is known (read from its signals about
    // twice a second) once chat becomes available; a resume needs it.
    await expectChatInputAvailable(page);

    await page.goto("/");
    await server.restart();
    await page.reload();
    await expect(
      page.getByRole("link", { name: "E2E resume chat", exact: true }),
    ).toBeVisible();
    const homeSwitcher = await openSessionSwitcher(page);
    await expect(
      homeSwitcher.getByRole("option", {
        name: /E2E resume terminal.*打开时恢复/,
      }),
    ).toBeVisible();
    await homeSwitcher.getByRole("combobox").fill("E2E resume chat");
    const chatOption = homeSwitcher.getByRole("option", {
      name: /E2E resume chat.*打开时恢复/,
    });
    await expect(chatOption).toBeVisible();
    for (const id of [chat, terminal]) {
      const record = await (await request.get(`/api/sessions/${id}`)).json();
      expect(record.archive.resumeOnOpen).toBe(true);
    }
    await chatOption.click();
    await expect(page).toHaveURL(new RegExp(`/s/${chat}$`));
    await expectSide(page, "chat");
    await expect(conversation(page)).toContainText("kept-in-chat");
    await expect(conversation(page)).toContainText("echo: kept-in-chat");

    await page.goto("/settings");
    const settingsSwitcher = await openSessionSwitcher(page);
    const terminalOption = settingsSwitcher.getByRole("option", {
      name: /E2E resume terminal.*打开时恢复/,
    });
    await expect(terminalOption).toBeVisible();
    expect(
      (await (await request.get(`/api/sessions/${terminal}`)).json()).state,
    ).toBe("interrupted");
    await terminalOption.click();
    await expect(page).toHaveURL(new RegExp(`/s/${terminal}$`));
    await expectTerminalLine(page, "> kept-in-tui");
    await expectTerminalLine(page, "< echo: kept-in-tui");
    await expectSide(page, "terminal");
    await tuiTurn(page, "after-restart");
  });

  test("after restart pending sessions appear by default in chat history and both workbench lists", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    const repo = join(workDir, "restart-project");
    const branch = join(workDir, "restart-branch");
    const git = (...args: string[]) =>
      expect(spawnSync("git", args).status).toBe(0);
    git("init", "-b", "main", repo);
    git(
      "-C",
      repo,
      "-c",
      "user.name=WebMux QA",
      "-c",
      "user.email=qa@example.invalid",
      "commit",
      "--allow-empty",
      "-m",
      "Initial",
    );
    git("-C", repo, "worktree", "add", "-b", "feature-restart", branch);
    const registered = await request.post("/api/repositories", {
      data: { path: repo },
    });
    expect(registered.status(), await registered.text()).toBe(201);
    const chat = await createHybrid(request, workDir, "chat", {
      name: "Recent restart chat",
      agent: "claude",
    });
    await openHybrid(page, chat, "chat");
    await chatTurn(page, "recent-before-restart");
    const terminal = await createHybrid(request, branch, "terminal", {
      name: "Branch restart terminal",
      agent: "claude",
    });
    await openHybrid(page, terminal, "terminal");
    await tuiTurn(page, "branch-before-restart");
    await expectChatInputAvailable(page);
    await page.goto("/");
    if (await useWorkbenchBranches(page, false))
      await page.keyboard.press("Escape");
    await server.restart();
    await page.reload();

    await revealSidebar(page);
    const nav = page.getByRole("navigation", { name: "导航" }).last();
    const chatRow = nav.getByRole("button", {
      name: /Recent restart chat.*打开时恢复/,
    });
    await expect(chatRow).toBeVisible();
    await expect(
      nav.getByRole("button", {
        name: /Branch restart terminal.*打开时恢复/,
      }),
    ).toBeVisible();
    for (const id of [chat, terminal]) {
      const record = await (await request.get(`/api/sessions/${id}`)).json();
      expect(record.state).toBe("interrupted");
    }
    await chatRow.click();
    await expect(page).toHaveURL(`/s/${chat}`);
    await expect(conversation(page)).toContainText(
      "echo: recent-before-restart",
    );

    await page.goto("/");
    await useWorkbenchBranches(page);
    const tree = page.getByRole("tree", { name: "仓库与会话" });
    await expect(
      tree.getByRole("treeitem", { name: /^feature-restart/ }),
    ).toHaveAttribute("aria-expanded", "true");
    const terminalRow = tree.getByRole("treeitem", {
      name: /Branch restart terminal.*打开时恢复/,
    });
    await expect(terminalRow).toBeVisible();
    const record = await (
      await request.get(`/api/sessions/${terminal}`)
    ).json();
    expect(record.state).toBe("interrupted");

    await useWorkbenchBranches(page, false);
    const sidebar = page.getByRole("navigation", { name: "导航", exact: true });
    const project = sidebar.getByRole("list", { name: "restart-project" });
    const projectRow = project.getByRole("button", {
      name: /Branch restart terminal.*打开时恢复/,
    });
    await expect(projectRow).toBeVisible();
    await expect(projectRow).toHaveAccessibleDescription("feature-restart");
    const filter = sidebar.getByRole("radiogroup", { name: "会话范围" });
    await filter.getByRole("radio", { name: "待处理", exact: true }).click();
    await expect(projectRow).toHaveCount(0);
    await filter.getByRole("radio", { name: "全部", exact: true }).click();
    await expect(projectRow).toBeVisible();
    expect(
      (await (await request.get(`/api/sessions/${terminal}`)).json()).state,
    ).toBe("interrupted");
    await projectRow.click();
    await expect(page).toHaveURL(`/s/${terminal}`);
    await expectTerminalLine(page, "< echo: branch-before-restart");
  });

  test("a missing conversation asks once when a dormant session is opened", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "chat");
    const info = await (await request.get(`/api/sessions/${id}`)).json();
    await server.restart();
    await rm(
      join(
        server.env.FAKEAGENT_STORE,
        "sessions",
        info.agent.sessionId + ".json",
      ),
    );
    let attempts = 0;
    page.on("request", (req) => {
      if (req.url().endsWith(`/sessions/${id}/resume`)) attempts++;
    });
    await page.goto(`/s/${id}`);
    const question = page.getByRole("alertdialog", {
      name: "找不到原来的 agent 会话",
    });
    await expect(question).toBeVisible();
    await question.getByRole("button", { name: "取消" }).click();
    await expect(
      page.getByRole("button", { name: "恢复", exact: true }),
    ).toBeEnabled();
    expect(attempts).toBe(1);
  });

  test("Claude falls back to candidates when its process record is unavailable", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    test.slow();
    const id = await createHybrid(request, workDir, "terminal", {
      agent: "claude",
      name: "E2E Claude candidates",
    });
    await openHybrid(page, id, "terminal");
    await tuiTurn(page, "candidate-one");
    await expectChatInputAvailable(page);
    const info = await (await request.get(`/api/sessions/${id}`)).json();
    const sid = info.agent.sessionId;

    const other = await createHybrid(request, workDir, "chat", {
      agent: "claude",
      name: "E2E Claude other candidate",
    });
    await openHybrid(page, other, "chat");
    await chatTurn(page, "candidate-two");
    const stored = JSON.parse(
      await readFile(join(server.stateDir, "hybrid-sessions.json"), "utf8"),
    );
    const record = stored.records.find(
      (item: { id: string }) => item.id === id,
    );
    await rm(
      join(server.env.HOME, ".claude", "sessions", `${record.pid}.json`),
    );
    await page.goto(`/s/${id}`);
    await delay(2_600);
    await selectSessionInputSide(page, "chat");
    const picker = page.getByRole("combobox", { name: "选择要打开的会话" });
    await expect(picker).toBeVisible();
    await picker.selectOption(sid);
    await page.getByRole("button", { name: "确认", exact: true }).click();
    await expectSide(page, "chat");
    await expect(conversation(page)).toContainText("candidate-one");
  });

  test("Claude refuses an externally occupied session without forking it", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    const id = await createHybrid(request, workDir, "terminal", {
      agent: "claude",
      name: "E2E Claude external",
    });
    await openHybrid(page, id, "terminal");
    await tuiTurn(page, "external-one");
    await expectChatInputAvailable(page);
    const info = await (await request.get(`/api/sessions/${id}`)).json();
    const sid = info.agent.sessionId;
    expect((await request.delete(`/api/sessions/${id}`)).status()).toBe(204);
    // Closing sessions already report "closed". The archive appears once
    // the actor has finished shutting down and the session can be resumed.
    await expect
      .poll(async () => {
        const response = await request.get(`/api/sessions/${id}`);
        expect(response.status()).toBe(200);
        return response.json();
      })
      .toMatchObject({ state: "closed", archive: expect.any(Object) });

    const external = spawn(
      join(process.env.WEBMUX_E2E_AGENTS!, "claude"),
      ["--resume", sid],
      {
        cwd: workDir,
        env: server.env,
        stdio: ["pipe", "pipe", "pipe"],
      },
    );
    let output = "";
    external.stdout.on("data", (chunk) => (output += String(chunk)));
    external.stderr.on("data", (chunk) => (output += String(chunk)));
    try {
      await expect.poll(() => output).toContain("> external-one");
      const resumed = await request.post(`/api/sessions/${id}/resume`, {
        data: { clientRequestId: "e2e-claude-external", view: "chat" },
      });
      expect(resumed.status()).toBe(409);
      expect((await resumed.json()).reason).toBe("occupied_external");
    } finally {
      if (external.exitCode === null && external.signalCode === null) {
        const exited = once(external, "exit");
        external.kill("SIGTERM");
        await exited;
      }
    }
  });

  test("a Codex conversation round-trips through the codex-acp connector", async ({
    page,
    request,
    workDir,
  }) => {
    test.slow();
    const id = await createHybrid(request, workDir, "terminal", {
      name: "E2E Codex",
      agent: "codex",
    });
    await openHybrid(page, id, "terminal");
    await tuiTurn(page, "codex-one");
    await switchTo(page, "chat");
    await expect(conversation(page)).toContainText("codex-one");
    await chatTurn(page, "codex-two");
    await switchTo(page, "terminal");
    await expectTerminalLine(page, "> codex-two");
  });

  for (const row of [
    {
      agent: "codex",
      connector: "codex-acp",
      title: "Codex ACP 适配器",
      package: "@agentclientprotocol/codex-acp",
    },
    {
      agent: "claude",
      connector: "claude-agent-acp",
      title: "Claude Code ACP 适配器",
      package: "@agentclientprotocol/claude-agent-acp",
    },
  ] as const) {
    test(`a ${row.agent} session without ${row.connector} starts on the terminal and shows how to install it`, async ({
      page,
      request,
      workDir,
    }) => {
      const name = `E2E ${row.agent} without connector`;
      // The fake agent is named by its path; the config's PATH has no connector.
      const response = await request.post("/api/launch-configs", {
        data: {
          name,
          cmd: [join(process.env.WEBMUX_E2E_AGENTS!, row.agent)],
          env: { PATH: "/usr/bin:/bin" },
          chat: true,
        },
      });
      expect(response.status(), await response.text()).toBe(201);
      await page.goto("/");
      await page
        .getByRole("main")
        .getByRole("button", { name: "＋ 新建会话", exact: true })
        .first()
        .click();
      await chooseLaunch(page, name);
      await expect(
        page.getByText(`聊天端需要另外安装 ${row.connector}`),
      ).toBeVisible();
      await page
        .getByRole("radiogroup", { name: "起始端", exact: true })
        .getByRole("radio", { name: "从聊天开始", exact: true })
        .click();
      await useDirectory(page, workDir);
      await page
        .getByRole("button", { name: "创建并进入 →", exact: true })
        .click();
      await expect(
        page.getByText(`未安装 ${row.title}（${row.connector}）`),
      ).toBeVisible();
      await expect(
        page.getByText(`npm install -g ${row.package}`),
      ).toBeVisible();
      await page
        .getByRole("button", { name: "改为从终端开始", exact: true })
        .click();
      await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
      await expectSide(page, "terminal");
      await expectTerminalLine(page, "prompt>");
      await expectChatInputAvailable(page, false);
      await expect(page.getByText("安装后会自动重新检测")).toBeVisible();
    });
  }

  test("webmux attach detaches when the session moves to chat and refuses it there", async ({
    page,
    request,
    server,
    workDir,
  }) => {
    const python = spawnSync("python3", ["-c", "import pty"]);
    test.skip(
      python.status !== 0,
      "webmux attach needs a terminal; this runner has no python3 pty module",
    );
    const id = await createHybrid(request, workDir, "terminal");
    await openHybrid(page, id, "terminal");
    await tuiTurn(page, "before-attach");

    const attached = attach(server, id);
    await expect
      .poll(() => attached.output())
      .toContain("< echo: before-attach");
    await switchTo(page, "chat");
    expect(await attached.exit).toBe(0);
    expect(attached.output()).toContain("已切换到聊天视图");
    expect(attached.output()).toContain(`webmux attach ${id}`);

    const refused = attach(server, id);
    expect(await refused.exit).toBe(1);
    expect(refused.output()).toContain(
      "会话在聊天视图，请用 webmux view SESSION terminal 切回终端后重新附着，或在 Web 端操作",
    );
  });
});

// Runs `webmux attach` on an 80x24 pseudo-terminal from Python's pty module,
// with the backend's environment, and collects what it writes. A stuck
// client is killed after 30 seconds, which fails its exit code check.
function attach(server: E2EServer, id: string) {
  const script = `
import fcntl, os, pty, struct, sys, termios
pid, fd = pty.fork()
if pid == 0:
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
    os.execv(sys.argv[1], sys.argv[1:])
while True:
    try:
        data = os.read(fd, 65536)
    except OSError:
        break
    if not data:
        break
    os.write(1, data)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
`;
  const child = spawn(
    "python3",
    [
      "-c",
      script,
      process.env.WEBMUX_E2E_BINARY!,
      "attach",
      "--config",
      server.config,
      id,
    ],
    { env: server.env, stdio: ["ignore", "pipe", "pipe"], timeout: 30_000 },
  );
  let output = "";
  child.stdout.on("data", (chunk) => (output += chunk));
  child.stderr.on("data", (chunk) => (output += chunk));
  const exit = Promise.withResolvers<number | null>();
  child.on("error", exit.reject);
  // "close" follows the end of both pipes, so the output is complete.
  child.on("close", (code) => exit.resolve(code));
  return { exit: exit.promise, output: () => output };
}
