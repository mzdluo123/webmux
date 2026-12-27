import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-svelte/pure";
import { workbenchLayout } from "../../src/domains/workspace/workbench-layout.svelte";
import { createTerminalDrafts } from "../../src/domains/terminal/terminal-draft.svelte";
import {
  createQuickTerminal,
  quickTerminalShortcut,
} from "../../src/hooks/shared/quick-terminal.svelte";
import {
  shellUi,
  type HostSidebarSource,
  type Shell,
  type SplitPane,
} from "../../src/hooks/shared/shell.svelte";
import {
  commands,
  installChatFixture,
  respond,
  socketAt,
} from "./chat-fixture";
import { enableHostFeatures } from "./feature-fixture";
import ShellHarness from "./ShellHarness.svelte";
import { launchConfig, repository, session, worktree } from "./shell-fixture";

installChatFixture();
beforeEach(() => {
  workbenchLayout.value = "queue";
  workbenchLayout.queueView = "queue";
  workbenchLayout.queueFilter = "all";
  shellUi.setCollapsed(false);
  history.replaceState(null, "", "/");
  respond(/^GET \/api\/repositories$/, () => Response.json([repository()]));
  respond(/^GET \/api\/launch-configs$/, () => Response.json([launchConfig()]));
  respond(/^GET \/api\/sessions$/, () => Response.json([]));
});
afterEach(() => {
  workbenchLayout.queueView = "composer";
  localStorage.removeItem("webmux.sidebarCollapsed");
  localStorage.removeItem("webmux.homeRepository");
  localStorage.removeItem("webmux.lastLaunch");
  localStorage.removeItem("webmux.recentDirs");
  history.replaceState(null, "", "/");
});

const sidebar = () => page.getByRole("complementary", { name: "侧栏" });
const trigger = () =>
  sidebar().getByRole("button", { name: "快速终端", exact: true });
const inRepo = {
  repositoryId: "repo1",
  worktreeId: "main",
  worktreePath: "/repos/webmux",
};

/** Holds creation until the returned function answers it. */
function holdCreation() {
  const reply = Promise.withResolvers<Response>();
  respond(/^POST \/api\/sessions$/, () => reply.promise);
  return reply.resolve;
}
const created = (id = "newshell") =>
  Response.json(
    { session: session({ id }), configWarnings: [] },
    { status: 201 },
  );

async function open(props: { exposeShell?: (shell: Shell) => void } = {}) {
  const onNotice = vi.fn();
  render(ShellHarness, { drafts: createTerminalDrafts(), onNotice, ...props });
  const socket = await socketAt("/ws/sessions");
  socket.frame({
    type: "snapshot",
    sessions: [session({ title: "pnpm dev", workspace: inRepo })],
    forwards: [],
  } as never);
  await expect
    .element(sidebar().getByRole("heading", { name: /webmux/ }))
    .toBeVisible();
  return onNotice;
}

const press = (init: KeyboardEventInit = {}) => {
  const [modifier] = quickTerminalShortcut.keys.split("+");
  const event = new KeyboardEvent("keydown", {
    key: "j",
    bubbles: true,
    cancelable: true,
    ...(modifier === "Meta"
      ? { metaKey: true }
      : { ctrlKey: true, altKey: true }),
    ...init,
  });
  (document.activeElement ?? document.body).dispatchEvent(event);
  return event;
};

test("one click opens one default shell and leaves the remembered launch alone", async () => {
  localStorage.setItem("webmux.lastLaunch", "config:cfgclaud");
  const answer = holdCreation();
  await open();
  await expect
    .element(trigger())
    .toHaveAttribute(
      "title",
      expect.stringContaining(quickTerminalShortcut.label),
    );
  await trigger().click();
  await expect.element(trigger()).toHaveAttribute("aria-busy", "true");
  await expect.element(trigger()).toHaveFocus();
  await trigger().click();
  press();
  answer(created());
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(
    commands().map(({ method, path, body }) => [method, path, body]),
  ).toEqual([
    ["POST", "/api/sessions", { clientRequestId: expect.any(String) }],
  ]);
  expect(localStorage.getItem("webmux.lastLaunch")).toBe("config:cfgclaud");
  expect(localStorage.getItem("webmux.recentDirs")).toBeNull();
});

test("a project row opens its own worktree and a chosen scope names the target", async () => {
  respond(/^POST \/api\/sessions$/, () => created());
  await open();
  await sidebar()
    .getByRole("button", { name: "在webmux打开终端", exact: true })
    .click();
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(commands().at(-1)?.body).toMatchObject({
    workspace: { repositoryId: "repo1", worktreeId: "main" },
  });
});

test("a repository without a usable worktree explains itself and creates nothing", async () => {
  localStorage.setItem("webmux.homeRepository", "repo1");
  respond(/^GET \/api\/repositories$/, () =>
    Response.json([
      repository({ worktrees: [worktree({ available: false })] }),
    ]),
  );
  const onNotice = await open();
  await expect.element(trigger()).toBeDisabled();
  await expect
    .element(trigger())
    .toHaveAttribute("title", "快速终端不可用：webmux 没有可用工作树");
  await expect
    .element(
      sidebar().getByRole("button", { name: "在webmux打开终端", exact: true }),
    )
    .toBeDisabled();
  press();
  expect(onNotice).toHaveBeenLastCalledWith(
    "快速终端不可用：webmux 没有可用工作树",
  );
  expect(commands()).toEqual([]);
});

test("a failure is reported in place and can be retried", async () => {
  respond(/^POST \/api\/sessions$/, () =>
    Response.json({ error: "目录不存在" }, { status: 400 }),
  );
  const onNotice = await open();
  await trigger().click();
  await expect
    .poll(() => onNotice.mock.lastCall)
    .toEqual(["打开终端失败：目录不存在"]);
  expect(location.pathname).toBe("/");
  await expect.element(trigger()).toHaveFocus();
  respond(/^POST \/api\/sessions$/, () => created());
  await trigger().click();
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(onNotice.mock.lastCall).toEqual([""]);
});

test("leaving the page before the shell exists keeps the new page", async () => {
  const answer = holdCreation();
  await open();
  await trigger().click();
  await sidebar()
    .getByRole("button", { name: /^pnpm dev/ })
    .click();
  expect(location.pathname).toBe("/s/shellzzz");
  answer(created());
  await expect.element(trigger()).toHaveAttribute("aria-busy", "false");
  expect(location.pathname).toBe("/s/shellzzz");
});

test("a session page splits beside its pane, and opens a page once full", async () => {
  history.replaceState(null, "", "/s/shellzzz");
  let shell!: Shell;
  respond(/^POST \/api\/sessions$/, () => created());
  await open({ exposeShell: (value) => (shell = value) });
  // The page has not read its session yet.
  await expect.element(trigger()).toBeDisabled();
  const split = vi.fn();
  const pane = (full: boolean): SplitPane => ({
    source: session({
      cwd: "/work/app",
      reportedCwd: { path: "/tmp", host: "", remote: false, since: "" },
    }),
    full,
    busy: false,
    split,
  });
  const first = pane(false);
  const second = pane(true);
  shell.setActivePane("shellzzz", first);
  await expect.element(trigger()).toBeEnabled();
  await trigger().click();
  expect(split).toHaveBeenCalledOnce();
  expect(commands()).toEqual([]);

  // A cached page that is being left reports after its successor.
  shell.setActivePane("shellzzz", second);
  shell.setActivePane("", first);
  await expect
    .element(trigger())
    .toHaveAttribute("title", expect.stringContaining("窗格已满"));
  await trigger().click();
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(commands().at(-1)?.body).toMatchObject({ cwd: "/work/app" });
  expect(split).toHaveBeenCalledOnce();
});

test("the shortcut ignores composition, repeats, AltGr and open overlays", async () => {
  respond(/^POST \/api\/sessions$/, () => created());
  await open();
  for (const init of [
    { isComposing: true },
    { keyCode: 229 },
    { repeat: true },
    { shiftKey: true },
    { modifierAltGraph: true },
    { key: "k" },
  ])
    expect(press(init).defaultPrevented).toBe(false);
  await sidebar()
    .getByRole("button", { name: "在webmux新建会话", exact: true })
    .click();
  const dialog = page.getByRole("dialog", { name: "新建会话" });
  await expect.element(dialog).toBeVisible();
  expect(press().defaultPrevented).toBe(false);
  await userEvent.keyboard("{Escape}");
  await expect.element(dialog).not.toBeInTheDocument();
  expect(commands()).toEqual([]);
  expect(press().defaultPrevented).toBe(true);
  await expect.poll(() => location.pathname).toBe("/s/newshell");
});

test("the collapsed rail offers the same action", async () => {
  respond(/^POST \/api\/sessions$/, () => created());
  await open();
  shellUi.setCollapsed(true);
  await page
    .getByRole("navigation", { name: "窄栏导航" })
    .getByRole("button", { name: "快速终端", exact: true })
    .click();
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(shellUi.collapsed).toBe(true);
});

test("an instance without optional features opens the default directory", async () => {
  await enableHostFeatures([]);
  respond(/^POST \/api\/sessions$/, () => created());
  render(ShellHarness, { drafts: createTerminalDrafts() });
  await socketAt("/ws/sessions");
  await trigger().click();
  await expect.poll(() => location.pathname).toBe("/s/newshell");
  expect(commands().map(({ body }) => body)).toEqual([
    { clientRequestId: expect.any(String) },
  ]);
});

test("another host's worktree starts there, or says that host is offline", async () => {
  const notify = vi.fn();
  let sources: HostSidebarSource[] = [];
  const terminal = createQuickTerminal({
    route: () => ({ name: "sessions" }),
    pane: () => undefined,
    repositories: () => undefined,
    hostSources: () => sources,
    activeHostId: () => "local",
    refreshRepositories: vi.fn(),
    notify,
  });
  terminal.openAt(repository(), "main", "peer");
  await expect.poll(() => terminal.busy).toBe(false);
  expect(notify.mock.lastCall).toEqual(["打开终端失败：主机当前离线"]);
  expect(commands()).toEqual([]);

  sources = [
    { host: { id: "peer" }, baseUrl: "/hosts/peer" } as HostSidebarSource,
  ];
  respond(/^POST \/hosts\/peer\/api\/sessions$/, () => created());
  terminal.openAt(repository(), "main", "peer");
  await expect.poll(() => location.pathname).toMatch(/peer\/s\/newshell$/);
  expect(commands().map(({ path }) => path)).toEqual([
    "/hosts/peer/api/sessions",
  ]);
});
