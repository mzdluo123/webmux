import { spawnSync } from "node:child_process";
import { mkdir } from "node:fs/promises";
import { basename, join } from "node:path";
import type { APIRequestContext, Page } from "@playwright/test";
import {
  expect,
  expectSessionInputSide,
  expectTerminalLine,
  openSessionQueue,
  revealSidebar,
  selectSessionInputSide,
  test,
} from "./fixtures";

// Quick start over the fake agent (internal/acp/testdata/fakeagent), which
// global-setup puts on PATH as claude and claude-agent-acp: its chat side
// answers "echo: text". Each test registers its own temporary repository.

// Keep the original failed attempt, not only its retry, for actionability hangs.
test.use({ trace: "retain-on-failure" });

async function repository(
  request: APIRequestContext,
  root: string,
  initInstruction = "",
) {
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
  const response = await request.post("/api/repositories", {
    data: { path: root },
  });
  expect(response.status(), await response.text()).toBe(201);
  const repo = (await response.json()) as { id: string };
  if (initInstruction) {
    const patch = await request.patch(`/api/repositories/${repo.id}`, {
      data: { initInstruction },
    });
    expect(patch.status(), await patch.text()).toBe(200);
  }
  return repo;
}

async function hybridConfig(request: APIRequestContext, name: string) {
  const response = await request.post("/api/launch-configs", {
    data: { name, icon: "claudecode", cmd: ["claude"], env: {}, chat: true },
  });
  expect(response.status(), await response.text()).toBe(201);
}

const phone = (page: Page) => (page.viewportSize()?.width ?? 1280) < 640;

// The sidebar: always shown on desktop, a drawer opened from the top bar on
// phones. The drawer stays open when only the mode changes.
async function sidebar(page: Page) {
  await revealSidebar(page);
  return page.getByRole("navigation", { name: "导航" }).last();
}

const conversation = (page: Page) =>
  page.getByRole("list", { name: "对话", exact: true });

test("one send creates a worktree and starts the chat; the result is an ordinary hybrid session", async ({
  page,
  request,
  workDir,
}, info) => {
  test.slow();
  await page.setViewportSize(
    info.project.use.isMobile
      ? { width: 390, height: 844 }
      : { width: 1280, height: 720 },
  );
  const root = join(workDir, "qs-repo");
  const repo = await repository(request, root, "先读 AGENTS.md");
  await hybridConfig(request, "Claude Code");

  await page.goto("/");
  const navigation = await sidebar(page);
  await expect(
    navigation.getByRole("button", { name: "新聊天", exact: true }),
  ).toHaveCount(0);
  await navigation
    .getByRole("button", { name: "新建会话", exact: true })
    .click();
  await expect(page).toHaveURL(/\/$/);
  await expect(
    page.getByRole("dialog", { name: "导航", exact: true }),
  ).toBeHidden();

  const toolbar = page.getByRole("toolbar", { name: "仓库与分支" });
  const input = page.getByRole("textbox", { name: "任务描述" });
  if (phone(page)) {
    await input.click();
  }
  await expect(
    toolbar.getByRole("button", { name: "仓库：qs-repo" }),
  ).toBeVisible();
  await expect(
    toolbar.getByRole("button", { name: "基准分支：main" }),
  ).toBeVisible();
  await expect(
    page.getByRole("checkbox", { name: "使用初始化指令" }),
  ).toBeChecked();
  if (!phone(page)) {
    const main = (await page.getByRole("main").last().boundingBox())!;
    const card = (await page.locator("[data-composer-card]").boundingBox())!;
    expect(
      Math.abs(card.x + card.width / 2 - (main.x + main.width / 2)),
    ).toBeLessThan(4);
    expect(
      Math.abs(card.y + card.height / 2 - (main.y + main.height / 2)),
    ).toBeLessThan(50);
  }
  await input.fill("修复首页排序");
  await page.getByRole("button", { name: "发送", exact: true }).click();

  await expect(page).toHaveURL(/\/s\/[a-z2-7]{8}$/, { timeout: 30_000 });
  const id = page.url().split("/").at(-1)!;
  // The first message is the instruction, a blank line and the task.
  await expect(conversation(page)).toContainText("先读 AGENTS.md");
  await expect(conversation(page)).toContainText("修复首页排序");
  await expect(conversation(page)).toContainText("echo: 先读 AGENTS.md");
  // A new linked worktree holds the session.
  const listed = await (
    await request.get(`/api/repositories/${repo.id}/worktrees`)
  ).json();
  expect(listed.worktrees).toHaveLength(2);
  const session = await (await request.get(`/api/sessions/${id}`)).json();
  expect(session.view).toBe("chat");
  expect(session.workspace.worktreeId).not.toBe(listed.worktrees[0].id);
  // The chat shows where it runs above the input, read-only (expanded on focus on phones).
  const where = page.getByRole("group", { name: "会话位置" });
  if (phone(page)) {
    await expect(where).toBeHidden();
    await page.getByRole("textbox", { name: "消息" }).click();
  }
  await expect(where).toContainText("qs-repo");
  await expect(where).toContainText(/wt\/[a-z]+-[a-z]+/);
  await expect(where.getByRole("button")).toHaveCount(0);

  // The unified sidebar lists it as the current session.
  const chats = await sidebar(page);
  await expect(chats.locator('[aria-current="page"]')).toHaveCount(1);
  if (phone(page)) await page.keyboard.press("Escape");

  // Echoed text can arrive while the first turn is still running. Like
  // hybrid.spec.ts's chatTurn, wait for completion before the idle switch;
  // an active turn correctly asks for interruption confirmation instead.
  await expect(
    page.getByRole("status").filter({ hasText: "正在工作…" }),
  ).toHaveCount(0);
  await selectSessionInputSide(page, "terminal");
  await expectTerminalLine(page, "> 先读 AGENTS.md");
  await expectSessionInputSide(page, "terminal");
  await selectSessionInputSide(page, "chat");
  await expect(conversation(page)).toContainText("echo: 先读 AGENTS.md");
  await expectSessionInputSide(page, "chat");

  // Archived, it stays in the conversation timeline on `/` and resumes from there.
  await page.getByRole("button", { name: "会话菜单", exact: true }).click();
  await page
    .getByRole("menuitem", { name: "停止会话并归档", exact: true })
    .click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "停止并归档", exact: true })
    .click();
  await expect(page).toHaveURL(/\/$/);
  await openSessionQueue(page);
  const archivedRegion = page
    .getByRole("region", { name: /的已归档会话$/ })
    .first();
  await expect(archivedRegion).toBeVisible();
  await archivedRegion.getByRole("button", { name: /^已归档/ }).click();
  // Deleting the record and its linked worktree opens the worktree
  // confirmation dialog; deleting only the record would keep the worktree.
  await archivedRegion.getByRole("button", { name: /^更多操作 / }).click();
  await page
    .getByRole("menuitem", { name: "删除记录和工作树", exact: true })
    .click();
  await expect(
    page.getByRole("dialog", { name: "删除 worktree" }),
  ).toBeVisible();
  await page
    .getByRole("dialog", { name: "删除 worktree" })
    .getByRole("button", { name: "取消", exact: true })
    .click();
  await expect(
    page.getByRole("dialog", { name: "删除 worktree" }),
  ).toBeHidden();
  // Collapsed rail "新建会话" and legacy `/new` both land on `/` with the composer ready.
  if (phone(page)) {
    await page.goto("/new");
    await expect(page).toHaveURL(/\/$/);
  } else {
    await page.getByRole("button", { name: "收起侧栏", exact: true }).click();
    await page
      .getByRole("navigation", { name: "窄栏导航", exact: true })
      .getByRole("button", { name: "新建会话", exact: true })
      .press("Enter");
    await expect(page).toHaveURL(/\/$/);
    await expect(input).toBeVisible();
  }
  await openSessionQueue(page);
  const archivedRegion2 = page
    .getByRole("region", { name: /的已归档会话$/ })
    .first();
  if (
    !(await archivedRegion2
      .getByRole("button", { name: "恢复", exact: true })
      .isVisible())
  ) {
    await archivedRegion2.getByRole("button", { name: /^已归档/ }).click();
  }
  await archivedRegion2
    .getByRole("button", { name: "恢复", exact: true })
    .click();
  const nav3 = await sidebar(page);
  await nav3
    .getByRole("button", { name: /修复首页排序/ })
    .first()
    .click();
  await expect(page).toHaveURL(new RegExp(`/s/${id}$`));
  await expect(conversation(page)).toContainText("修复首页排序");
  expect(basename(root)).toBe("qs-repo");
});

test("phone drawer: the conversation list switches chat sessions and closes", async ({
  page,
  request,
  workDir,
}, info) => {
  test.skip(!info.project.use.isMobile, "the drawer is the phone sidebar");
  await page.setViewportSize({ width: 390, height: 844 });
  await hybridConfig(request, "Claude Code");
  const configs = await (await request.get("/api/launch-configs")).json();
  const ids: string[] = [];
  for (const name of ["第一个聊天", "第二个聊天"]) {
    const response = await request.post("/api/sessions", {
      data: { cwd: workDir, configId: configs[0].id, view: "chat", name },
    });
    expect(response.status(), await response.text()).toBe(201);
    ids.push((await response.json()).session.id);
  }
  await page.goto(`/s/${ids[0]}`);
  await revealSidebar(page);
  const drawer = page.getByRole("dialog", { name: "导航" });
  await expect(drawer).toBeVisible();
  await drawer.getByRole("button", { name: /^第二个聊天/ }).click();
  await expect(drawer).toBeHidden();
  await expect(page).toHaveURL(new RegExp(`/s/${ids[1]}$`));
  // The top bar stays on one line.
  const header = page.locator(".terminal-header").first();
  expect((await header.boundingBox())!.height).toBeLessThanOrEqual(48);
});

test("the quick command menu inserts a preset as written and the server fills the placeholders", async ({
  page,
  request,
  workDir,
}) => {
  test.slow();
  await repository(request, join(workDir, "qs-quick-repo"));
  await hybridConfig(request, "Claude Code");

  await page.goto("/new");
  await expect(page).toHaveURL(/\/$/);
  const input = page.getByRole("textbox", { name: "任务描述" });
  await input.fill("读手册：");
  await page.getByRole("button", { name: "快捷指令", exact: true }).click();
  await page
    .getByRole("menuitem", { name: /WebMux 工具/ })
    .first()
    .click();
  // The page does not expand it: the placeholder is in the box, unsent.
  await expect(input).toHaveValue("读手册：{{webmux}}");
  await expect(page).toHaveURL(/\/$/);
  await input.press("End");
  await input.pressSequentially(" 文件放 {{dir}}");
  await page.getByRole("button", { name: "发送", exact: true }).click();

  await expect(page).toHaveURL(/\/s\/[a-z2-7]{8}$/, { timeout: 30_000 });
  // The reply echoes the whole message over several paragraphs.
  await expect(conversation(page)).toContainText("llms.txt");
  await expect(conversation(page)).not.toContainText("{{");
});

test("picking an existing worktree starts the chat directly in it without creating a new worktree", async ({
  page,
  request,
  workDir,
}, info) => {
  test.slow();
  await page.setViewportSize(
    info.project.use.isMobile
      ? { width: 390, height: 844 }
      : { width: 1280, height: 720 },
  );
  const root = join(workDir, "qs-existing-repo");
  const repo = await repository(request, root);
  await hybridConfig(request, "Claude Code");

  await page.goto("/new");
  await expect(page).toHaveURL(/\/$/);
  const toolbar = page.getByRole("toolbar", { name: "仓库与分支" });
  const input = page.getByRole("textbox", { name: "任务描述" });
  if (phone(page)) {
    await input.click();
  }
  await toolbar.getByRole("button", { name: "基准分支：main" }).click();
  const modeGroup = page.getByRole("radiogroup", { name: "工作树方式" });
  await modeGroup.getByRole("radio", { name: "已有工作树" }).click();
  await page
    .getByRole("listbox", { name: "工作树列表" })
    .getByRole("option", { name: /主工作区 · main/ })
    .click();
  await expect(
    toolbar.getByRole("button", { name: "工作树：主工作区 · main" }),
  ).toBeVisible();
  await input.fill("run in main worktree");
  await page.getByRole("button", { name: "发送", exact: true }).click();

  await expect(page).toHaveURL(/\/s\/[a-z2-7]{8}$/, { timeout: 30_000 });
  const id = page.url().split("/").at(-1)!;
  await expect(conversation(page)).toContainText("echo: run in main worktree");
  const listed = await (
    await request.get(`/api/repositories/${repo.id}/worktrees`)
  ).json();
  expect(listed.worktrees).toHaveLength(1);
  const session = await (await request.get(`/api/sessions/${id}`)).json();
  expect(session.workspace.worktreeId).toBe(listed.worktrees[0].id);
});

test("legacy new replaces the entry and preserves back navigation", async ({
  page,
  request,
  workDir,
  isMobile,
}) => {
  await repository(request, join(workDir, "legacy"));
  await hybridConfig(request, "Claude Code");
  await page.goto("/settings");
  await page.goto("/new");
  await expect(page).toHaveURL(/\/$/);
  const input = page.getByRole("textbox", { name: "任务描述" });
  await expect(input).toBeVisible();
  if (isMobile) await expect(input).not.toBeFocused();
  else await expect(input).toBeFocused();
  await page.reload();
  await expect(input).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/settings$/);
});
