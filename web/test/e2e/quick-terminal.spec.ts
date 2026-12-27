import { execFileSync } from "node:child_process";
import { mkdir, readFile, rm } from "node:fs/promises";
import { join } from "node:path";
import type { APIRequestContext, Locator, Page } from "@playwright/test";
import {
  chooseDockPanel,
  createShell,
  expect,
  expectConnected,
  quote,
  recordInput,
  revealSidebar,
  runCommand,
  test,
} from "./fixtures";

const shortcut = async (page: Page) =>
  page.keyboard.press(
    /Macintosh|iPhone|iPad/.test(await page.evaluate(() => navigator.userAgent))
      ? "Meta+J"
      : "Control+Alt+J",
  );

async function clickQuickTerminal(page: Page) {
  await revealSidebar(page);
  await page
    .getByRole("navigation", { name: "导航", exact: true })
    .getByRole("button", { name: "快速终端", exact: true })
    .click();
}

/** The directory the login shell in `scope` really runs in. */
async function expectDirectory(
  scope: Locator,
  workDir: string,
  directory: string,
) {
  const path = join(workDir, `pwd-${Date.now()}`);
  await runCommand(scope, `pwd -P > ${quote(path)}`);
  await expect
    .poll(() => readFile(path, "utf8").catch(() => ""))
    .toBe(`${directory}\n`);
}

async function addRepository(request: APIRequestContext, path: string) {
  const git = (...args: string[]) =>
    execFileSync("git", ["-C", path, ...args], { stdio: "pipe" });
  await mkdir(join(path, "packages"), { recursive: true });
  git("init", "-q", "-b", "main");
  git("config", "user.name", "WebMux QA");
  git("config", "user.email", "qa@example.invalid");
  git("commit", "--allow-empty", "-qm", "Seed");
  const response = await request.post("/api/repositories", { data: { path } });
  expect(response.status()).toBe(201);
  const repository = await response.json();
  return {
    repositoryId: repository.id as string,
    worktreeId: repository.worktrees[0].id as string,
  };
}

const sessionCount = async (request: APIRequestContext) =>
  (await (await request.get("/api/sessions")).json()).length;

test("opens a shell beside an agent chat without disturbing the chat", async ({
  page,
  request,
  workDir,
}, { project }) => {
  const repo = join(workDir, "demo");
  const workspace = await addRepository(request, repo);
  const config = await request.post("/api/launch-configs", {
    data: { name: "Chat agent", cmd: ["omp"], env: {}, chat: true },
  });
  const created = await request.post("/api/sessions", {
    data: {
      cwd: join(repo, "packages"),
      workspace,
      configId: (await config.json()).id,
      view: "chat",
      name: "Chat agent",
    },
  });
  expect(created.status()).toBe(201);
  const chatId = (await created.json()).session.id;
  await page.goto(`/s/${chatId}`);
  const message = page.getByRole("textbox", { name: "消息", exact: true });
  await expect(message).toBeEditable();
  await message.fill("half-written question");
  if (project.use.isMobile) await clickQuickTerminal(page);
  else await shortcut(page);

  const terminal = page.locator(
    `[data-session-id]:not([data-session-id="${chatId}"])`,
  );
  await expect(terminal).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/s/${chatId}$`));
  await expectConnected(page);
  if (project.use.isMobile) {
    await expect(message).toBeHidden();
    await expect(page.locator(".xterm-helper-textarea:focus")).toHaveCount(0);
  } else {
    await expect(terminal.locator(".xterm-helper-textarea")).toBeFocused();
    await expect(message).toBeVisible();
  }
  await expectDirectory(terminal, workDir, join(repo, "packages"));
  if (project.use.isMobile) await chooseDockPanel(page, "Chat agent");
  await expect(message).toHaveValue("half-written question");
  const sessions = await (await request.get("/api/sessions")).json();
  expect(sessions).toHaveLength(2);
  for (const session of sessions)
    expect(session.workspace).toMatchObject(workspace);
});

test("opens full pages from home, a project row and the Git workbench", async ({
  page,
  request,
  workDir,
}, { project }) => {
  const repo = join(workDir, "demo");
  const workspace = await addRepository(request, repo);
  // Left session pages stay cached; only the shown one is the main landmark.
  const main = page.getByRole("main");
  await page.goto("/");
  await clickQuickTerminal(page);
  await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
  await expectConnected(page);
  if (!project.use.isMobile)
    await expect(main.locator(".xterm-helper-textarea")).toBeFocused();

  const git = `/git/${workspace.repositoryId}/worktrees/${workspace.worktreeId}`;
  await page.goto(git);
  await clickQuickTerminal(page);
  await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
  await expectConnected(page);
  await expectDirectory(main, workDir, repo);
  const opened = page.url();

  // The project now has a session, so its row is in the sidebar.
  await page.goBack();
  await expect(page).toHaveURL(new RegExp(git));
  await revealSidebar(page);
  await page
    .getByRole("navigation", { name: "导航", exact: true })
    .getByRole("button", { name: "在demo打开终端", exact: true })
    .click();
  await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
  expect(page.url()).not.toBe(opened);
  await expectConnected(page);
  await expectDirectory(main, workDir, repo);
});

test("the shortcut splits a running terminal and keeps its input clean", async ({
  page,
  request,
  workDir,
}, { project }) => {
  const id = await createShell(page, "Busy shell", workDir);
  const recording = await recordInput(page, workDir);
  await page.locator(".xterm-helper-textarea").focus();
  // Hold the first shell's request: presses while it starts add nothing.
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/api/sessions", async (route) => {
    if (route.request().method() === "POST") await held;
    await route.continue();
  });
  const requested = page.waitForRequest(
    (request) =>
      request.method() === "POST" && request.url().endsWith("/api/sessions"),
  );
  await shortcut(page);
  await requested;
  await shortcut(page);
  await shortcut(page);
  release();
  await expect(page.locator(".split-terminal")).toHaveCount(2);
  await expect(page).toHaveURL(new RegExp(`/s/${id}$`));
  expect(await sessionCount(request)).toBe(2);
  expect(await readFile(recording, "utf8")).toBe("");
  if (!project.use.isMobile)
    await expect(
      page.locator(
        `[data-session-id]:not([data-session-id="${id}"]) .xterm-helper-textarea`,
      ),
    ).toBeFocused();
});

test("a deleted starting directory is reported and opens nothing elsewhere", async ({
  page,
  request,
  workDir,
}) => {
  const directory = join(workDir, "short-lived");
  await mkdir(directory);
  await createShell(page, "Orphan", directory);
  await rm(directory, { recursive: true });
  await clickQuickTerminal(page);
  await expect(page.getByText(/^分屏失败：/)).toBeVisible();
  await expect(page.locator(".split-terminal")).toHaveCount(1);
  expect(await sessionCount(request)).toBe(1);
});

test("a removed session's page opens the default directory instead", async ({
  page,
  request,
}) => {
  await page.goto("/s/zzzzzzzz");
  await expect(page.getByText("会话不存在或已被移除。")).toBeVisible();
  await clickQuickTerminal(page);
  await expect(page).not.toHaveURL(/zzzzzzzz$/);
  await expect(page).toHaveURL(/\/s\/[a-z0-9]+$/);
  await expectConnected(page);
  expect(await sessionCount(request)).toBe(1);
});
