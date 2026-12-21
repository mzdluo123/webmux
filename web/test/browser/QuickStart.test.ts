import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-svelte/pure";
import { openSession } from "../../src/hooks/shared/shell.svelte";
import { workbenchLayout } from "../../src/domains/workspace/workbench-layout.svelte";
import { createTerminalDrafts } from "../../src/domains/terminal/terminal-draft.svelte";
import {
  commands,
  installChatFixture,
  respond,
  socketAt,
} from "./chat-fixture";
import ShellHarness from "./ShellHarness.svelte";
import {
  base,
  branch,
  chat,
  launchConfig,
  repository,
  worktree,
} from "./shell-fixture";

installChatFixture();

const effort = {
  id: "effort",
  name: "思考",
  category: "thought_level",
  type: "select" as const,
  value: "medium",
  options: [
    { value: "medium", name: "中" },
    { value: "high", name: "高" },
  ],
};
const branches = {
  branches: [
    branch("main", "a".repeat(40), ["/repos/webmux"]),
    // Shares main's commit: branches are told apart by name.
    branch("release", "a".repeat(40)),
    branch("feature", "b".repeat(40)),
  ],
  bases: [
    base("refs/remotes/origin/HEAD", "a".repeat(40), "init"),
    base("refs/remotes/origin/upstream-fix", "c".repeat(40), "upstream fix"),
  ],
  tags: [],
  defaultBase: "a".repeat(40),
  defaultBaseSubject: "init",
  defaultBranch: "main",
  defaultParent: "/repos/webmux.worktrees",
};

beforeEach(() => {
  workbenchLayout.value = "queue";
  workbenchLayout.attentionOnly = false;
  workbenchLayout.queueView = "composer";
  history.replaceState(null, "", "/new");
  respond(/^GET \/api\/repositories$/, () =>
    Response.json([
      repository({
        id: "gone",
        name: "legacy-api",
        availability: "unavailable",
        error: "路径不可用",
        worktrees: [],
      }),
      repository({ initInstruction: "先读 AGENTS.md" }),
    ]),
  );
  respond(/^GET \/api\/repositories\/repo1\/branches$/, () =>
    Response.json(branches),
  );
  respond(/^GET \/api\/launch-configs$/, () =>
    Response.json([
      launchConfig({ id: "cfgplain", name: "Shell", chat: false }),
      launchConfig({ chatOptions: [effort] }),
      launchConfig({ id: "cfgcodex", name: "Codex", icon: "codex" }),
    ]),
  );
  respond(/^GET \/api\/sessions$/, () => Response.json([]));
});
afterEach(() => {
  for (const key of [
    "workbenchLayout",
    "quickStart",
    "quickStartSide",
    "ternStartSide:cfgternx",
    "quick-start-draft",
    "recentDirs",
  ])
    localStorage.removeItem(`webmux.${key}`);
  workbenchLayout.value = "queue";
  workbenchLayout.attentionOnly = false;
  workbenchLayout.queueView = "composer";
  history.replaceState(null, "", "/");
});

async function open() {
  render(ShellHarness, { drafts: createTerminalDrafts() });
  const socket = await socketAt("/ws/sessions");
  socket.frame({ type: "snapshot", sessions: [], forwards: [] } as never);
  const input = page.getByRole("textbox", { name: "任务描述" });
  await expect.element(input).toHaveFocus();
  const toolbar = page.getByRole("toolbar", { name: "启动选项" });
  // Repository and branch sit above the input.
  const place = page.getByRole("toolbar", { name: "仓库与分支" });
  // Branches arrive after the repository list.
  await expect
    .element(place.getByRole("button", { name: "基准分支：main" }))
    .toBeVisible();
  return { input, toolbar, place };
}

test("defaults skip what is unusable, and the first send goes in one request", async () => {
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        session: chat({ id: "chataaaa" }),
        worktree: worktree({ id: "otter", kind: "linked" }),
        configWarnings: [],
      },
      { status: 201 },
    ),
  );
  const { input, toolbar, place } = await open();
  // The unavailable repository is skipped; only hybrid configs are agents.
  await expect
    .element(place.getByRole("button", { name: "仓库：webmux" }))
    .toBeVisible();
  await expect
    .element(toolbar.getByRole("button", { name: "Agent：Claude Code" }))
    .toBeVisible();
  await toolbar.getByRole("button", { name: "Agent：Claude Code" }).click();
  await expect
    .element(page.getByRole("menuitemradio", { name: /Codex/ }))
    .toBeVisible();
  expect(page.getByRole("menuitemradio").elements()).toHaveLength(2);
  await userEvent.keyboard("{Escape}");
  // The init instruction is an explicit, default-ticked choice above the input.
  await expect
    .element(page.getByRole("checkbox", { name: "使用初始化指令" }))
    .toBeChecked();
  // The remembered option catalog is editable before the agent starts.
  await toolbar.getByRole("button", { name: "思考：中" }).click();
  await page.getByRole("menuitemradio", { name: "高" }).click();

  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toEqual({
    clientRequestId: expect.stringMatching(/\S/),
    newWorktree: {
      repositoryId: "repo1",
      mode: "new",
      latestUpstream: true,
      base: "refs/heads/main",
      branch: expect.stringMatching(/^wt\/[a-z]+-[a-z]+$/),
    },
    configId: "cfgclaud",
    view: "chat",
    prompt: "修复首页排序",
    agentConfig: { effort: "high" },
    permissionMode: "auto",
    useInitInstruction: true,
    expandPrompt: true,
  });
  expect(JSON.parse(localStorage.getItem("webmux.quickStart")!)).toEqual({
    repositoryId: "repo1",
    configId: "cfgclaud",
  });
  expect(localStorage.getItem("webmux.quick-start-draft")).toBeNull();
});

test("long option labels leave both ends of the startup toolbar reachable", async () => {
  await page.viewport(667, 720);
  try {
    const longOptions = Array.from({ length: 4 }, (_, index) => ({
      id: `model-${index}`,
      name: `模型 ${index + 1}`,
      category: "model",
      type: "select" as const,
      value: "default",
      options: [
        { value: "default", name: "Long Provider / High Capability Model" },
        { value: "other", name: "Fast Model" },
      ],
    }));
    respond(/^GET \/api\/launch-configs$/, () =>
      Response.json([launchConfig({ chatOptions: longOptions })]),
    );
    respond(/^POST \/api\/launch-configs\/\w+\/options$/, () =>
      Response.json(longOptions),
    );
    const { toolbar } = await open();
    const agent = toolbar.getByRole("button", { name: "Agent：Claude Code" });
    await expect.element(agent).toBeEnabled();
    const row = toolbar.element();
    expect(row.scrollWidth).toBeGreaterThan(row.clientWidth);
    expect(agent.element().getBoundingClientRect().left).toBeGreaterThanOrEqual(
      row.getBoundingClientRect().left,
    );
    await agent.click();
    await expect
      .element(page.getByRole("menuitemradio", { name: /Claude Code/ }))
      .toBeVisible();
    await userEvent.keyboard("{Escape}");

    const last = toolbar.getByRole("button", { name: /^模型 4：/ });
    await last.click();
    expect(row.scrollLeft).toBeGreaterThan(0);
    const search = page.getByRole("combobox", { name: "模型 4" });
    await expect.element(search).toBeVisible();
    await search.fill("fast");
    await expect
      .element(page.getByRole("option", { name: "Fast Model" }))
      .toBeVisible();
    await expect
      .element(
        page.getByRole("option", {
          name: "Long Provider / High Capability Model",
        }),
      )
      .not.toBeInTheDocument();
  } finally {
    await page.viewport(1024, 900);
  }
});

test("switching pages away from /new and back keeps all composer choices, attachments and text", async () => {
  StagingXHR.sent = [];
  vi.stubGlobal("XMLHttpRequest", StagingXHR);
  const { input, toolbar, place } = await open();
  await input.fill("先看别的会话再回来");

  await place.getByRole("button", { name: "基准分支：main" }).click();
  await page.getByRole("option", { name: "feature", exact: true }).click();
  await expect
    .element(place.getByRole("button", { name: "基准分支：feature" }))
    .toBeVisible();

  const box = page.getByRole("checkbox", { name: "使用初始化指令" });
  await box.click();
  await expect.element(box).not.toBeChecked();

  await toolbar.getByRole("button", { name: "权限：全部接受" }).click();
  await page.getByRole("menuitemradio", { name: /每次询问/ }).click();
  await userEvent.keyboard("{Escape}");

  await toolbar.getByRole("button", { name: "思考：中" }).click();
  await page.getByRole("menuitemradio", { name: /高/ }).click();
  await userEvent.keyboard("{Escape}");

  const picker = page
    .getByLabelText("选择上传文件")
    .element() as HTMLInputElement;
  const transfer = new DataTransfer();
  transfer.items.add(
    new File(["# 笔记"], "note.md", { type: "text/markdown" }),
  );
  picker.files = transfer.files;
  picker.dispatchEvent(new Event("change", { bubbles: true }));
  await expect.poll(() => StagingXHR.sent.length).toBe(1);
  const { xhr } = StagingXHR.sent[0]!;
  xhr.status = 201;
  xhr.response = { path: "/tmp/staging/note.md" };
  xhr.onload?.();
  await expect
    .element(page.getByRole("list", { name: "待发送附件" }))
    .toHaveTextContent("note.md");

  // Switch away to an open session page and back to home (via legacy /new redirect).
  openSession({ id: "chataaaa" });
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  await expect.element(page.getByTestId("session-page")).toBeVisible();
  history.pushState(null, "", "/new");
  window.dispatchEvent(new PopStateEvent("popstate"));
  await expect.poll(() => location.pathname).toBe("/");

  await expect
    .element(page.getByRole("textbox", { name: "任务描述" }))
    .toHaveValue("先看别的会话再回来");
  await expect
    .element(place.getByRole("button", { name: "基准分支：feature" }))
    .toBeVisible();
  await expect
    .element(page.getByRole("checkbox", { name: "使用初始化指令" }))
    .not.toBeChecked();
  await expect
    .element(toolbar.getByRole("button", { name: "权限：每次询问" }))
    .toBeVisible();
  await expect
    .element(toolbar.getByRole("button", { name: "思考：高" }))
    .toBeVisible();
  await expect
    .element(page.getByRole("list", { name: "待发送附件" }))
    .toHaveTextContent("note.md");
});

const created = () =>
  Response.json(
    {
      session: chat({ id: "chataaaa" }),
      worktree: worktree({ id: "otter", kind: "linked" }),
      configWarnings: [],
    },
    { status: 201 },
  );

test("enhanced chat sends the first prompt without probing or overriding ACP options", async () => {
  localStorage.setItem("webmux.quickStartSide", "terminal");
  respond(/^GET \/api\/launch-configs$/, () =>
    Response.json([
      launchConfig({
        id: "cfgternx",
        name: "omp",
        cmd: ["omp"],
        chatSupport: { supported: true, supportedAgents: [], agent: "omp" },
        chatOptions: [effort],
        ternChat: true,
      }),
    ]),
  );
  respond(/^POST \/api\/sessions$/, created);
  const { input, toolbar } = await open();
  await expect
    .element(toolbar.getByRole("button", { name: "启动方式：增强聊天" }))
    .toBeEnabled();
  expect(
    toolbar.getByRole("button", { name: /^(思考|权限)：/ }).elements(),
  ).toHaveLength(0);
  await input.fill("运行检查");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  expect(commands().some((c) => c.path.endsWith("/cfgternx/options"))).toBe(
    false,
  );
  const sent = commands().filter((c) => c.path === "/api/sessions");
  expect(sent).toHaveLength(1);
  expect(sent[0]?.body).toMatchObject({
    configId: "cfgternx",
    view: "chat",
    useInitInstruction: true,
    prompt: "运行检查",
  });
  expect(sent[0]?.body).not.toHaveProperty("agentConfig");
  expect(sent[0]?.body).not.toHaveProperty("permissionMode");
  expect(localStorage.getItem("webmux.quickStartSide")).toBe("terminal");
});

test("starting in the terminal drops chat-only controls, keeps attachments and is remembered", async () => {
  StagingXHR.sent = [];
  vi.stubGlobal("XMLHttpRequest", StagingXHR);
  respond(/^POST \/api\/sessions$/, created);
  const { input, toolbar } = await open();
  await expect
    .element(toolbar.getByRole("button", { name: "思考：中" }))
    .toBeVisible();
  const box = page.getByRole("checkbox", { name: "使用初始化指令" });
  await expect.element(box).toBeChecked();
  await toolbar.getByRole("button", { name: "启动方式：聊天" }).click();
  await page.getByRole("menuitemradio", { name: "终端" }).click();
  await userEvent.keyboard("{Escape}");
  await expect
    .element(toolbar.getByRole("button", { name: "启动方式：终端" }))
    .toHaveAttribute("aria-expanded", "false");
  // The instruction is usually natural language, so a terminal start leaves
  // it off unless the user asks for it.
  await expect.element(box).not.toBeChecked();
  expect(
    toolbar.getByRole("button", { name: "思考：中" }).elements(),
  ).toHaveLength(0);
  await expect
    .element(page.getByRole("button", { name: "上传文件" }))
    .toBeVisible();
  const picker = page
    .getByLabelText("选择上传文件")
    .element() as HTMLInputElement;
  const transfer = new DataTransfer();
  transfer.items.add(new File(["png"], "shot.png", { type: "image/png" }));
  picker.files = transfer.files;
  picker.dispatchEvent(new Event("change", { bubbles: true }));
  await expect.poll(() => StagingXHR.sent.length).toBe(1);
  const { xhr } = StagingXHR.sent[0]!;
  xhr.status = 201;
  xhr.response = { path: "/tmp/staging/shot.png" };
  xhr.onload?.();
  await expect
    .element(page.getByRole("list", { name: "待发送附件" }))
    .toHaveTextContent("shot.png");
  await input.click();
  await input.fill("修复首页排序");
  await expect.element(input).toHaveFocus();
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({
    view: "terminal",
    attachments: [{ path: "/tmp/staging/shot.png" }],
    useInitInstruction: false,
  });
  expect(sent?.body).not.toHaveProperty("agentConfig");
  expect(sent?.body).not.toHaveProperty("permissionMode");
  expect(localStorage.getItem("webmux.quickStartSide")).toBe("terminal");
});

test("a terminal start can still send the init instruction when ticked", async () => {
  respond(/^POST \/api\/sessions$/, created);
  const { input, toolbar } = await open();
  await toolbar.getByRole("button", { name: "启动方式：聊天" }).click();
  await page.getByRole("menuitemradio", { name: "终端" }).click();
  await userEvent.keyboard("{Escape}");
  const box = page.getByRole("checkbox", { name: "使用初始化指令" });
  await expect.element(box).not.toBeChecked();
  await box.click();
  await expect.element(box).toBeChecked();
  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({
    view: "terminal",
    useInitInstruction: true,
  });
});

test("unticking the init instruction applies to that send only", async () => {
  respond(/^POST \/api\/sessions$/, created);
  const { input } = await open();
  const box = page.getByRole("checkbox", { name: "使用初始化指令" });
  await box.click();
  await expect.element(box).not.toBeChecked();
  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({ useInitInstruction: false });
});

test("the quick command menu inserts at the caret as written, keeps the draft, and never sends", async () => {
  respond(/^POST \/api\/sessions$/, created);
  const { input } = await open();
  await input.fill("前后");
  const area = input.element() as HTMLTextAreaElement;
  area.setSelectionRange(1, 1);
  await page.getByRole("button", { name: "快捷指令" }).click();
  await page.getByRole("menuitem", { name: /WebMux 工具/ }).click();
  await expect.element(input).toHaveValue("前{{webmux}}后");
  await expect.element(input).toHaveFocus();
  expect(area.selectionStart).toBe("前{{webmux}}".length);
  expect(commands().some((c) => c.path === "/api/sessions")).toBe(false);
  // The placeholder note appears while the text holds one.
  await expect
    .poll(() => document.body.textContent)
    .toContain("会在会话创建后替换为 WebMux 工具说明");
  expect(JSON.parse(localStorage.getItem("webmux.quick-start-draft")!)).toEqual(
    expect.objectContaining({ text: "前{{webmux}}后" }),
  );

  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  expect(
    commands().find((c) => c.path === "/api/sessions")?.body,
  ).toMatchObject({
    prompt: "前{{webmux}}后",
    expandPrompt: true,
  });
});

test("a quick command replaces the selection, and managing keeps the draft", async () => {
  const { input } = await open();
  await input.fill("甲乙丙");
  (input.element() as HTMLTextAreaElement).setSelectionRange(1, 2);
  await page.getByRole("button", { name: "快捷指令" }).click();
  await page.getByRole("menuitem", { name: /恢复会话/ }).click();
  await expect.element(input).toHaveValue("甲/resume丙");
  // `enter` does not apply: the message is not sent.
  expect(commands().some((c) => c.path === "/api/sessions")).toBe(false);

  await page.getByRole("button", { name: "快捷指令" }).click();
  await page.getByRole("menuitem", { name: /管理快捷指令/ }).click();
  expect(location.pathname + location.hash).toBe("/settings#quick-commands");
  expect(JSON.parse(localStorage.getItem("webmux.quick-start-draft")!)).toEqual(
    expect.objectContaining({ text: "甲/resume丙" }),
  );
});

test("the quick command menu is off while the session is being created", async () => {
  const pending = Promise.withResolvers<Response>();
  respond(/^POST \/api\/sessions$/, () => pending.promise);
  const { input } = await open();
  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect
    .element(page.getByRole("button", { name: "快捷指令" }))
    .toBeDisabled();
  pending.resolve(created());
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
});

test("the preview expands quick command references and flags unknown ones", async () => {
  respond(/^GET \/api\/repositories$/, () =>
    Response.json([
      repository({ initInstruction: "先 {{恢复会话}}，再 {{没有}}\n{{dir}}" }),
    ]),
  );
  await open();
  await page.getByRole("button", { name: "预览" }).click();
  await expect
    .element(page.getByText(/先 \/resume，再 \{\{没有\}\}/))
    .toBeVisible();
  await expect
    .element(page.getByText(/找不到快捷指令：\{\{没有\}\}/))
    .toBeVisible();
  await expect.element(page.getByText(/创建后替换/)).toBeVisible();
});

test("the control is hidden and false is sent without an instruction", async () => {
  respond(/^GET \/api\/repositories$/, () => Response.json([repository()]));
  respond(/^POST \/api\/sessions$/, created);
  const { input } = await open();
  expect(
    page.getByRole("checkbox", { name: "使用初始化指令" }).elements(),
  ).toEqual([]);
  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({ useInitInstruction: false });
});

test("the base branch is searched and picked by name", async () => {
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        session: chat({ id: "chataaaa" }),
        worktree: worktree({ id: "otter", kind: "linked" }),
        configWarnings: [],
      },
      { status: 201 },
    ),
  );
  const { input, place } = await open();
  await place.getByRole("button", { name: "基准分支：main" }).click();
  const list = page.getByRole("listbox", { name: "本地分支列表" });
  await expect.poll(() => list.getByRole("option").elements()).toHaveLength(4);
  await page.getByRole("combobox", { name: "基准分支" }).fill("upstream");
  await page
    .getByRole("option", { name: "origin/upstream-fix", exact: true })
    .click();
  await expect
    .element(
      place.getByRole("button", { name: "基准分支：origin/upstream-fix" }),
    )
    .toBeVisible();
  await place
    .getByRole("button", { name: "基准分支：origin/upstream-fix" })
    .click();
  await page.getByRole("combobox", { name: "基准分支" }).fill("feat");
  await page.getByRole("option", { name: "feature", exact: true }).click();
  await expect
    .element(place.getByRole("button", { name: "基准分支：feature" }))
    .toBeVisible();
  await input.fill("修复首页排序");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({
    newWorktree: { base: "refs/heads/feature" },
  });
});

test("switching to an existing worktree starts directly in it, remembers the choice and falls back when gone", async () => {
  respond(/^GET \/api\/repositories$/, () =>
    Response.json([
      repository({
        worktrees: [
          worktree(),
          worktree({
            id: "feat-tree",
            kind: "linked",
            branch: "feature",
            path: "/repos/webmux.worktrees/feature",
          }),
          worktree({
            id: "broken-tree",
            kind: "linked",
            branch: "broken",
            path: "/repos/webmux.worktrees/broken",
            available: false,
            error: "目录不存在",
          }),
        ],
      }),
    ]),
  );
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        session: chat({ id: "chataaaa" }),
        configWarnings: [],
      },
      { status: 201 },
    ),
  );
  const { input, place } = await open();
  await place.getByRole("button", { name: "基准分支：main" }).click();
  const modeGroup = page.getByRole("radiogroup", { name: "工作树方式" });
  await expect
    .element(modeGroup.getByRole("radio", { name: "新建 worktree" }))
    .toHaveAttribute("aria-checked", "true");
  await modeGroup.getByRole("radio", { name: "已有工作树" }).click();
  await expect
    .element(place.getByRole("button", { name: "工作树：主工作区 · main" }))
    .toBeVisible();
  const list = page.getByRole("listbox", { name: "工作树列表" });
  await expect.poll(() => list.getByRole("option").elements()).toHaveLength(3);
  await expect
    .element(list.getByRole("option", { name: /broken/ }))
    .toHaveAttribute("aria-disabled", "true");
  await page.getByRole("combobox", { name: "工作树" }).fill("feat");
  await list.getByRole("option", { name: /feature/ }).click();
  await expect
    .element(place.getByRole("button", { name: "工作树：feature" }))
    .toBeVisible();
  await expect
    .element(input)
    .toHaveAttribute("placeholder", "描述任务，发送后在所选工作树中开始");

  await input.fill("直接在当前分支修改");
  await userEvent.keyboard("{Enter}");
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({
    workspace: {
      repositoryId: "repo1",
      worktreeId: "feat-tree",
    },
    configId: "cfgclaud",
    view: "chat",
    prompt: "直接在当前分支修改",
  });
  expect(sent?.body).not.toHaveProperty("newWorktree");
  expect(JSON.parse(localStorage.getItem("webmux.quickStart")!)).toEqual({
    repositoryId: "repo1",
    configId: "cfgclaud",
    targetMode: "existing",
    worktreeChoice: {
      repositoryId: "repo1",
      worktreeId: "feat-tree",
    },
  });
});

test("a remembered worktree that is gone falls back to the repository's main worktree", async () => {
  localStorage.setItem(
    "webmux.quickStart",
    JSON.stringify({
      repositoryId: "repo1",
      configId: "cfgclaud",
      targetMode: "existing",
      worktreeChoice: {
        repositoryId: "repo1",
        worktreeId: "removed-tree",
      },
    }),
  );
  render(ShellHarness, { drafts: createTerminalDrafts() });
  const socket = await socketAt("/ws/sessions");
  socket.frame({ type: "snapshot", sessions: [], forwards: [] } as never);
  const place = page.getByRole("toolbar", { name: "仓库与分支" });
  await expect
    .element(place.getByRole("button", { name: "工作树：主工作区 · main" }))
    .toBeVisible();
});

test("a confirmed missing connector shows installation guidance beside quick start", async () => {
  respond(/^POST \/api\/launch-configs\/\w+\/options$/, () =>
    Response.json(
      {
        error: "ACP connector unavailable",
        reason: "connector_missing",
        connector: {
          executable: "claude-agent-acp",
          title: "Claude ACP 适配器",
          installCommand: "npm install -g @zed-industries/claude-agent-acp",
          docsUrl: "https://github.com/zed-industries/claude-agent-acp",
        },
      },
      { status: 409 },
    ),
  );
  await open();
  await expect
    .element(page.getByText("npm install -g @zed-industries/claude-agent-acp"))
    .toBeVisible();
});

test("choosing an agent reads its options and holds the row until done", async () => {
  const pending = Promise.withResolvers<Response>();
  respond(/^POST \/api\/launch-configs\/\w+\/options$/, (request) =>
    request.path === "/api/launch-configs/cfgcodex/options"
      ? pending.promise
      : Response.json({ error: "agent 已退出" }, { status: 502 }),
  );
  const { input, toolbar } = await open();
  // A failed read keeps the remembered options and offers no retry.
  await expect
    .element(toolbar.getByRole("button", { name: "思考：中" }))
    .toBeEnabled();
  expect(toolbar.getByRole("button", { name: /重新读取/ }).elements()).toEqual(
    [],
  );

  await toolbar.getByRole("button", { name: "Agent：Claude Code" }).click();
  await page.getByRole("menuitemradio", { name: /Codex/ }).click();
  await userEvent.keyboard("{Escape}");
  expect(
    commands().findLast(
      (c) => c.path === "/api/launch-configs/cfgcodex/options",
    )?.body,
  ).toEqual({ repositoryId: "repo1" });
  await expect
    .element(toolbar.getByRole("status"))
    .toHaveTextContent("正在读取配置…");
  await expect
    .element(toolbar.getByRole("button", { name: "Agent：Codex" }))
    .toBeDisabled();
  await page.viewport(390, 844);
  try {
    await page.getByRole("button", { name: "会话选项" }).click();
    await expect
      .element(
        page.getByRole("dialog", { name: "会话选项" }).getByRole("status"),
      )
      .toHaveTextContent("正在读取配置…");
    await userEvent.keyboard("{Escape}");
  } finally {
    await page.viewport(1024, 900);
  }
  await input.fill("修复首页排序");
  await expect
    .element(page.getByRole("button", { name: "发送", exact: true }))
    .toBeDisabled();

  pending.resolve(Response.json([effort]));
  await expect
    .element(toolbar.getByRole("button", { name: "思考：中" }))
    .toBeEnabled();
  await expect
    .element(toolbar.getByRole("button", { name: "Agent：Codex" }))
    .toBeEnabled();
  await expect
    .element(page.getByRole("button", { name: "发送", exact: true }))
    .toBeEnabled();
});

test("a remembered agent that is gone falls back to the first hybrid config", async () => {
  localStorage.setItem(
    "webmux.quickStart",
    JSON.stringify({ repositoryId: "gone", configId: "cfgdeled" }),
  );
  const { toolbar, place } = await open();
  await expect
    .element(toolbar.getByRole("button", { name: "Agent：Claude Code" }))
    .toBeVisible();
  await expect
    .element(place.getByRole("button", { name: "仓库：webmux" }))
    .toBeVisible();
});

test("a failed step keeps the text and offers what was created", async () => {
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        error: "claude-agent-acp 在初始化阶段退出（exit 1）",
        step: "session",
        worktree: worktree({
          id: "otter",
          kind: "linked",
          path: "/repos/webmux.worktrees/brisk-otter",
        }),
      },
      { status: 502 },
    ),
  );
  const { input } = await open();
  await input.fill("修复首页排序");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  const alert = page.getByRole("alert");
  await expect
    .element(alert)
    .toMatchTextContent(/启动 agent 失败：claude-agent-acp 在初始化阶段退出/);
  await expect
    .element(alert)
    .toMatchTextContent(
      /已创建 worktree：\/repos\/webmux.worktrees\/brisk-otter/,
    );
  await expect
    .element(alert.getByRole("button", { name: "在此 worktree 新建会话" }))
    .toBeVisible();
  await expect.element(input).toHaveValue("修复首页排序");
  expect(location.pathname).toBe("/");
});

test("worktree branch conflict retries with a fresh suggested branch without flashing an error", async () => {
  const second = Promise.withResolvers<Response>();
  let calls = 0;
  respond(/^POST \/api\/sessions$/, () => {
    calls += 1;
    if (calls === 1) {
      return Response.json(
        { error: "分支已存在", step: "worktree", reason: "conflict" },
        { status: 409 },
      );
    }
    return second.promise;
  });
  const { input } = await open();
  await input.fill("修复首页排序");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await expect
    .poll(() => commands().filter((c) => c.path === "/api/sessions").length)
    .toBe(2);
  expect(page.getByRole("alert").elements()).toHaveLength(0);
  second.resolve(created());
  await expect.poll(() => location.pathname).toBe("/s/chataaaa");
  const sessionCalls = commands().filter((c) => c.path === "/api/sessions");
  expect(sessionCalls).toHaveLength(2);
  const firstBranch = (
    sessionCalls[0]!.body as { newWorktree: { branch: string } }
  ).newWorktree.branch;
  const secondBranch = (
    sessionCalls[1]!.body as { newWorktree: { branch: string } }
  ).newWorktree.branch;
  expect(firstBranch).toMatch(/^wt\/[a-z]+-[a-z]+$/);
  expect(secondBranch).toMatch(/^wt\/[a-z]+-[a-z]+$/);
  expect(secondBranch).not.toBe(firstBranch);
});

// The quick start's uploads go to the staging endpoint; record where.
class StagingXHR {
  static sent: { url: string; xhr: StagingXHR }[] = [];
  upload = { onprogress: null as ((event: ProgressEvent) => void) | null };
  status = 0;
  statusText = "";
  response: unknown;
  responseType = "";
  timeout = 0;
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;
  ontimeout: (() => void) | null = null;
  url = "";
  open(_method: string, url: string) {
    this.url = url;
  }
  setRequestHeader() {}
  send() {
    StagingXHR.sent.push({ url: this.url, xhr: this });
  }
  abort() {
    this.onabort?.();
  }
}

test("files attached before the session exist go with the first message", async () => {
  StagingXHR.sent = [];
  vi.stubGlobal("XMLHttpRequest", StagingXHR);
  let step = "precheck";
  respond(/^POST \/api\/sessions$/, () =>
    Response.json({ error: "不行", step }, { status: 409 }),
  );
  const { input } = await open();
  const picker = page
    .getByLabelText("选择上传文件")
    .element() as HTMLInputElement;
  const transfer = new DataTransfer();
  transfer.items.add(
    new File(["# 规格"], "spec.md", { type: "text/markdown" }),
  );
  picker.files = transfer.files;
  picker.dispatchEvent(new Event("change", { bubbles: true }));
  await expect.poll(() => StagingXHR.sent.length).toBe(1);
  expect(StagingXHR.sent[0]!.url).toBe("/api/uploads");
  const { xhr } = StagingXHR.sent[0]!;
  xhr.status = 201;
  xhr.response = { path: "/tmp/staging/spec.md" };
  xhr.onload?.();
  const chips = page.getByRole("list", { name: "待发送附件" });
  await expect.element(chips).toHaveTextContent("spec.md");

  // A failure before the first message keeps the attachment for a retry.
  await input.fill("按附件修复");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await expect.element(page.getByRole("alert")).toBeVisible();
  expect(
    commands().findLast((c) => c.path === "/api/sessions")?.body,
  ).toMatchObject({
    attachments: [{ path: "/tmp/staging/spec.md" }],
  });
  await expect.element(chips).toHaveTextContent("spec.md");

  // Once the first message failed, the files belong to the new session.
  step = "prompt";
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await expect.element(chips).not.toBeInTheDocument();
});

test("without hybrid configs the send stays off and says why", async () => {
  respond(/^GET \/api\/launch-configs$/, () =>
    Response.json([launchConfig({ id: "cfgplain", chat: false })]),
  );
  render(ShellHarness, { drafts: createTerminalDrafts() });
  await expect
    .element(page.getByText(/还没有勾选混合模式的启动配置/))
    .toBeVisible();
  await page.getByRole("textbox", { name: "任务描述" }).fill("修复");
  await expect
    .element(page.getByRole("button", { name: "发送", exact: true }))
    .toBeDisabled();
  await expect
    .element(page.getByRole("link", { name: "新建启动配置" }))
    .toBeVisible();
});

test("narrow screens start compact and expand the composer when focused", async () => {
  await page.viewport(390, 844);
  try {
    render(ShellHarness, { drafts: createTerminalDrafts() });
    const socket = await socketAt("/ws/sessions");
    socket.frame({ type: "snapshot", sessions: [], forwards: [] } as never);
    const input = page.getByRole("textbox", { name: "任务描述" });
    await expect.element(input).toBeVisible();
    await expect.element(input).not.toHaveFocus();

    const place = page.getByRole("toolbar", {
      name: "仓库与分支",
      includeHidden: true,
    });
    const initCheckbox = page.getByRole("checkbox", {
      name: "使用初始化指令",
      includeHidden: true,
    });
    const uploadButton = page.getByRole("button", {
      name: "上传文件",
      includeHidden: true,
    });
    await expect.element(place).not.toBeVisible();
    await expect.element(initCheckbox).not.toBeVisible();
    await expect.element(uploadButton).not.toBeVisible();
    await expect
      .element(
        page.getByRole("button", {
          name: "会话选项",
          exact: true,
          includeHidden: true,
        }),
      )
      .not.toBeVisible();
    await expect
      .element(page.getByRole("button", { name: "发送", exact: true }))
      .toBeVisible();

    await input.click();
    await expect
      .element(place.getByRole("button", { name: "基准分支：main" }))
      .toBeVisible();
    await expect.element(initCheckbox).toBeVisible();
    await expect.element(uploadButton).toBeVisible();
    await expect
      .element(
        page.getByRole("toolbar", { name: "启动选项", includeHidden: true }),
      )
      .not.toBeVisible();
    await page.getByRole("button", { name: "会话选项", exact: true }).click();
    const sheet = page.getByRole("dialog", { name: "会话选项", exact: true });
    const effort = sheet.getByRole("button", { name: "思考", exact: true });
    await expect.element(effort).toHaveTextContent("中");
    await effort.click();
    await sheet.getByRole("option", { name: "高", exact: true }).click();
    await expect.element(effort).toHaveTextContent("高");
    await sheet.getByRole("button", { name: "关闭选项", exact: true }).click();
    await page.getByRole("button", { name: "会话选项", exact: true }).click();
    await expect.element(effort).toHaveTextContent("高");
    await userEvent.keyboard("{Escape}");
    await input.click();

    // Blurring while empty returns to the compact bar.
    (input.element() as HTMLTextAreaElement).blur();
    await expect.element(place).not.toBeVisible();
    await expect.element(initCheckbox).not.toBeVisible();

    // The input itself is the pointer and keyboard target; the card is not a
    // second, non-semantic button containing other interactive controls.
    const card = document.querySelector<HTMLElement>("[data-composer-card]")!;
    await input.click();
    await userEvent.keyboard("键盘");
    await expect.element(input).toHaveValue("键盘");
    await expect.element(input).toHaveFocus();
    await expect.element(place).toBeVisible();

    // Shrinking the visual viewport for an on-screen keyboard keeps the
    // expanded composer card above the bottom of the visible viewport.
    await page.viewport(390, 480);
    await expect
      .poll(() => Math.round(card.getBoundingClientRect().bottom))
      .toBeLessThanOrEqual(480);
    await expect.element(input).toHaveFocus();
  } finally {
    await page.viewport(1024, 900);
  }
});

test("desktop startup toolbar aligns flush to the right edge at rest and mobile sheet omits blank loading space", async () => {
  const pending = Promise.withResolvers<Response>();
  respond(/^POST \/api\/launch-configs\/\w+\/options$/, (request) =>
    request.path === "/api/launch-configs/cfgcodex/options"
      ? pending.promise
      : Response.json([effort]),
  );
  const { input, toolbar } = await open();
  const row = toolbar.element();
  const lastControl = toolbar.getByRole("button", { name: "思考：中" });
  await expect.element(lastControl).toBeEnabled();
  const restingHeight = row.getBoundingClientRect().height;
  expect(
    row.getBoundingClientRect().right -
      lastControl.element().getBoundingClientRect().right,
  ).toBeLessThanOrEqual(8);
  expect(toolbar.getByRole("status").elements()).toHaveLength(0);

  await toolbar.getByRole("button", { name: "Agent：Claude Code" }).click();
  await page.getByRole("menuitemradio", { name: /Codex/ }).click();
  await userEvent.keyboard("{Escape}");
  await expect
    .element(toolbar.getByRole("status"))
    .toHaveTextContent("正在读取配置…");
  expect(
    Math.abs(row.getBoundingClientRect().height - restingHeight),
  ).toBeLessThanOrEqual(1);

  pending.resolve(Response.json([effort]));
  await expect
    .element(toolbar.getByRole("button", { name: "Agent：Codex" }))
    .toBeEnabled();
  expect(toolbar.getByRole("status").elements()).toHaveLength(0);
  expect(
    row.getBoundingClientRect().right -
      lastControl.element().getBoundingClientRect().right,
  ).toBeLessThanOrEqual(8);

  await page.viewport(390, 844);
  try {
    await input.click();
    await page.getByRole("button", { name: "会话选项", exact: true }).click();
    const sheet = page.getByRole("dialog", { name: "会话选项", exact: true });
    expect(sheet.getByRole("status").elements()).toHaveLength(0);
    const closeBtn = sheet
      .getByRole("button", { name: "关闭选项", exact: true })
      .element();
    const headerRow = closeBtn.parentElement!;
    const permissionBtn = sheet
      .getByRole("button", { name: "权限", exact: true })
      .element();
    expect(
      permissionBtn.getBoundingClientRect().top -
        headerRow.getBoundingClientRect().bottom,
    ).toBeLessThanOrEqual(12);
    await userEvent.keyboard("{Escape}");
  } finally {
    await page.viewport(1024, 900);
  }
});

test("hides uninstalled hybrid agents in quick start and defaults to the installed agent", async () => {
  respond(/^GET \/api\/launch-configs$/, () =>
    Response.json([
      launchConfig({ id: "cfgclaud", name: "Claude Code", cmd: ["claude"] }),
      launchConfig({
        id: "cfgcodex",
        name: "Codex",
        icon: "codex",
        cmd: ["codex"],
      }),
    ]),
  );
  respond(/^GET \/api\/agent-tools$/, () =>
    Response.json({
      checkedAt: "2026-04-15T08:30:00Z",
      shell: "/bin/bash",
      tools: [
        {
          id: "claudecode",
          title: "Claude Code",
          icon: "claudecode",
          kind: "hybrid",
          installed: false,
          executable: "claude",
          executables: ["claude"],
          updateStatus: "not_installed",
        },
        {
          id: "codex",
          title: "Codex CLI",
          icon: "codex",
          kind: "hybrid",
          installed: true,
          executable: "codex",
          executables: ["codex"],
          path: "/usr/local/bin/codex",
          installedVersion: "0.165.0",
          updateStatus: "unchecked",
        },
      ],
    }),
  );

  render(ShellHarness, { drafts: createTerminalDrafts() });
  const socket = await socketAt("/ws/sessions");
  socket.frame({ type: "snapshot", sessions: [], forwards: [] } as never);

  const toolbar = page.getByRole("toolbar", { name: "启动选项", exact: true });
  const agentTrigger = toolbar.getByRole("button", {
    name: "Agent：Codex",
    exact: true,
  });
  await expect.element(agentTrigger).toBeVisible();
  await agentTrigger.click();
  await expect
    .element(page.getByRole("menuitemradio", { name: /Codex/ }))
    .toBeVisible();
  expect(
    page.getByRole("menuitemradio", { name: /Claude Code/ }).elements(),
  ).toHaveLength(0);
  await userEvent.keyboard("{Escape}");
});

test("direct directory mode sends cwd without workspace and remembers the choice", async () => {
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        session: chat({ id: "chatdira", cwd: "/tmp/direct-proj" }),
        configWarnings: [],
      },
      { status: 201 },
    ),
  );
  const { input, place } = await open();
  await place.getByRole("button", { name: "仓库：webmux" }).click();
  await page.getByRole("menuitemradio", { name: "直接目录" }).click();
  await userEvent.keyboard("{Escape}");
  await expect.element(page.getByRole("menu")).not.toBeInTheDocument();

  await expect
    .element(place.getByRole("button", { name: "仓库：直接目录" }))
    .toBeVisible();
  expect(
    page.getByRole("checkbox", { name: "使用初始化指令" }).elements(),
  ).toHaveLength(0);
  await expect
    .element(
      page.getByText(
        "发送后会在所选目录中以聊天方式启动 agent 并发出这条消息。",
      ),
    )
    .toBeVisible();

  await place.getByRole("button", { name: /^目录：/ }).click();
  const dirInput = page.getByRole("textbox", { name: "工作目录" });
  await dirInput.fill("/tmp/direct-proj");
  await userEvent.keyboard("{Enter}");
  await expect
    .element(place.getByRole("button", { name: "目录：/tmp/direct-proj" }))
    .toBeVisible();

  await input.fill("检查构建脚本");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await expect.poll(() => location.pathname).toBe("/s/chatdira");

  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toEqual({
    clientRequestId: expect.stringMatching(/\S/),
    cwd: "/tmp/direct-proj",
    configId: "cfgclaud",
    view: "chat",
    prompt: "检查构建脚本",
    useInitInstruction: false,
    expandPrompt: true,
    agentConfig: { effort: "medium" },
    permissionMode: "auto",
  });
  expect(JSON.parse(localStorage.getItem("webmux.quickStart") ?? "{}")).toEqual(
    {
      targetMode: "direct",
      cwd: "/tmp/direct-proj",
      configId: "cfgclaud",
    },
  );
  expect(
    JSON.parse(localStorage.getItem("webmux.recentDirs") ?? "[]"),
  ).toContain("/tmp/direct-proj");
});

test("without repositories quick start defaults to direct directory and picks from recent dirs", async () => {
  localStorage.setItem(
    "webmux.recentDirs",
    JSON.stringify(["/tmp/work-a", "/tmp/work-b"]),
  );
  respond(/^GET \/api\/repositories$/, () => Response.json([]));
  respond(/^POST \/api\/sessions$/, () =>
    Response.json(
      {
        session: chat({ id: "chatdir2", cwd: "/tmp/work-b" }),
        configWarnings: [],
      },
      { status: 201 },
    ),
  );

  render(ShellHarness, { drafts: createTerminalDrafts() });
  const socket = await socketAt("/ws/sessions");
  socket.frame({ type: "snapshot", sessions: [], forwards: [] } as never);

  const place = page.getByRole("toolbar", { name: "仓库与分支" });
  await expect
    .element(place.getByRole("button", { name: "仓库：直接目录" }))
    .toBeVisible();
  await expect
    .element(place.getByRole("button", { name: "目录：/tmp/work-a" }))
    .toBeVisible();

  await place.getByRole("button", { name: "目录：/tmp/work-a" }).click();
  await page.getByRole("option", { name: /work-b/ }).click();
  await expect
    .element(place.getByRole("button", { name: "目录：/tmp/work-b" }))
    .toBeVisible();

  await page.getByRole("textbox", { name: "任务描述" }).fill("查看日志");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await expect.poll(() => location.pathname).toBe("/s/chatdir2");

  const sent = commands().find((c) => c.path === "/api/sessions");
  expect(sent?.body).toMatchObject({
    cwd: "/tmp/work-b",
    configId: "cfgclaud",
    view: "chat",
    prompt: "查看日志",
    useInitInstruction: false,
  });
});
