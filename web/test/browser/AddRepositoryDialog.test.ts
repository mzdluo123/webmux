import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import AddRepositoryDialog from "../../src/components/workspace/AddRepositoryDialog.svelte";
import {
  clearCachedHostCapabilities,
  setCachedHostCapabilities,
  setFeatureCapabilities,
} from "../../src/platform/feature-host.svelte";
import { setHostBaseUrl } from "../../src/platform/transport";
import type { HostSidebarSource } from "../../src/hooks/shared/shell.svelte";
import { commands, installChatFixture, respond } from "./chat-fixture";

installChatFixture();

const operationId = "a".repeat(32);

function setCloneCapability(available: boolean) {
  setFeatureCapabilities({
    version: 2,
    features: [
      { id: "workspace", enabled: true, status: "ready" },
      { id: "files", enabled: true, status: "ready" },
    ],
    capabilities: [
      { id: "workspace.manage", available: true },
      { id: "workspace.projects", available: true },
      {
        id: "workspace.clone",
        available,
        ...(available ? {} : { reason: "command_unavailable" as const }),
      },
      { id: "files.upload", available: true },
    ],
  });
}

beforeEach(() => {
  localStorage.clear();
  setCloneCapability(true);
});

afterEach(() => {
  setHostBaseUrl(null);
  clearCachedHostCapabilities();
  localStorage.clear();
});

function peerHostSources(): HostSidebarSource[] {
  const base = {
    sessions: [],
    repositories: [],
    archived: [],
    launchConfigs: [],
    configIcons: new Map<string, string>(),
    sessionPins: [],
    homeWorktrees: { version: 1 as const, repositories: {} },
    worktreePins: { version: 1 as const, repositories: {} },
    connection: { state: "open" as const, attempt: 0 },
    health: null,
    latency: null,
    measuring: false,
    quotaReport: null,
    quotaLoading: false,
    quotaRefreshing: false,
    quotaError: "",
    settled: true,
  };
  return [
    {
      ...base,
      host: {
        id: "local",
        name: "Local",
        kind: "local",
        status: "online",
      },
      isActive: true,
      baseUrl: null,
      setup: { cwd: "/local/repos", registryReady: true },
    },
    {
      ...base,
      host: {
        id: "peer-1",
        name: "Build box",
        kind: "remote",
        status: "online",
      },
      isActive: false,
      baseUrl: "/h/peer-1",
      setup: { cwd: "/srv/repos", registryReady: true },
    },
  ];
}

test("switches to Git URL clone, auto-suggests target path, polls until succeeded, and refreshes", async () => {
  let polls = 0;
  respond(/^POST \/api\/projects\/clone$/, ({ body }) => {
    const req = body as { requestId: string; url: string; path: string };
    return Response.json(
      {
        id: operationId,
        state: "running",
        path: req.path,
        error: "",
        projectId: "",
      },
      { status: 202 },
    );
  });
  respond(new RegExp(`^GET /api/projects/operations/${operationId}$`), () => {
    polls += 1;
    return Response.json({
      id: operationId,
      state: polls >= 1 ? "succeeded" : "running",
      path: "/home/demo/webmux",
      error: "",
      projectId: polls >= 1 ? "repository:repo1" : "",
    });
  });

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange,
    onclose,
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("/home/demo/webmux");

  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();

  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1), {
    timeout: 4000,
  });
  expect(onchange).toHaveBeenCalledTimes(1);
  expect(
    commands().find(
      (c) => c.method === "POST" && c.path === "/api/projects/clone",
    )?.body,
  ).toMatchObject({
    url: "https://github.com/rainchan/webmux.git",
    path: "/home/demo/webmux",
  });
  expect(localStorage.getItem("webmux.pendingRepositoryClone")).toBeNull();
});

test("preserves manual target path when URL changes and resumes an admitted clone on reopen", async () => {
  let state: "running" | "succeeded" = "running";
  respond(/^POST \/api\/projects\/clone$/, ({ body }) =>
    Response.json(
      {
        id: operationId,
        state: "running",
        path: (body as { path: string }).path,
        error: "",
        projectId: "",
      },
      { status: 202 },
    ),
  );
  respond(new RegExp(`^GET /api/projects/operations/${operationId}$`), () =>
    Response.json({
      id: operationId,
      state,
      path: "/home/demo/custom-name",
      error: "",
      projectId: state === "succeeded" ? "repository:repo2" : "",
    }),
  );

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange,
    onclose,
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await page.getByLabelText("克隆到新目录").fill("/home/demo/custom-name");
  await page
    .getByLabelText("Git 仓库地址")
    .fill("git@github.com:rainchan/webmux.git");
  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("/home/demo/custom-name");

  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();
  await expect.element(page.getByText("正在克隆或登记仓库…")).toBeVisible();
  await expect
    .poll(() => localStorage.getItem("webmux.pendingRepositoryClone"))
    .toContain(operationId);

  await cleanup();
  state = "succeeded";
  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange,
    onclose,
  });

  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));
  expect(
    commands().filter((c) => c.path === "/api/projects/clone"),
  ).toHaveLength(1);
  expect(onchange).toHaveBeenCalledTimes(1);
});

test("retries registration without re-cloning when registration fails", async () => {
  localStorage.setItem(
    "webmux.pendingRepositoryClone",
    JSON.stringify({
      requestId: "req-register-retry",
      url: "https://github.com/rainchan/webmux.git",
      path: "/home/demo/webmux",
      hostId: "",
      baseUrl: null,
      operationId,
    }),
  );
  respond(new RegExp(`^GET /api/projects/operations/${operationId}$`), () =>
    Response.json({
      id: operationId,
      state: "registration_failed",
      path: "/home/demo/webmux",
      error: "仓库已克隆，但项目登记失败；目录已保留，可重试登记",
      projectId: "",
    }),
  );
  respond(
    new RegExp(`^POST /api/projects/operations/${operationId}/register$`),
    () =>
      Response.json(
        {
          id: operationId,
          state: "succeeded",
          path: "/home/demo/webmux",
          error: "",
          projectId: "repository:repo3",
        },
        { status: 202 },
      ),
  );

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange,
    onclose,
  });

  await expect
    .element(page.getByRole("alert"))
    .toHaveTextContent("仓库已克隆，但项目登记失败；目录已保留，可重试登记");
  await page.getByRole("button", { name: "重试仓库登记", exact: true }).click();
  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));
  expect(onchange).toHaveBeenCalledTimes(1);
  expect(
    commands().filter((c) => c.path === "/api/projects/clone"),
  ).toHaveLength(0);
  expect(
    commands().filter(
      (c) => c.path === `/api/projects/operations/${operationId}/register`,
    ),
  ).toHaveLength(1);
});

test("clears terminal failure state so user can edit and submit a fresh clone request", async () => {
  let attempts = 0;
  respond(/^POST \/api\/projects\/clone$/, ({ body }) => {
    attempts += 1;
    const req = body as { path: string };
    if (attempts === 1) {
      return Response.json(
        {
          id: operationId,
          state: "failed",
          path: req.path,
          error: "克隆失败，请检查仓库地址、网络与服务端 Git 凭据",
          projectId: "",
        },
        { status: 202 },
      );
    }
    return Response.json(
      {
        id: "b".repeat(32),
        state: "succeeded",
        path: req.path,
        error: "",
        projectId: "repository:repo4",
      },
      { status: 202 },
    );
  });

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange,
    onclose,
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://example.invalid/bad.git");
  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();

  await expect
    .element(page.getByRole("alert"))
    .toHaveTextContent("克隆失败，请检查仓库地址、网络与服务端 Git 凭据");
  expect(localStorage.getItem("webmux.pendingRepositoryClone")).toBeNull();

  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();
  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));

  const posts = commands().filter((c) => c.path === "/api/projects/clone");
  expect(posts).toHaveLength(2);
  const firstId = (posts[0]?.body as { requestId?: string } | undefined)
    ?.requestId;
  const secondId = (posts[1]?.body as { requestId?: string } | undefined)
    ?.requestId;
  expect(firstId).toBeTruthy();
  expect(firstId).not.toBe(secondId);
});

test("disables Git URL clone and shows a notice when workspace.clone is unavailable", async () => {
  setCloneCapability(false);

  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange: vi.fn(),
    onclose: vi.fn(),
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await expect
    .element(page.getByRole("status"))
    .toMatchTextContent(/当前主机暂不支持 Git 克隆/);
  await expect
    .element(page.getByRole("button", { name: "克隆并添加", exact: true }))
    .toBeDisabled();
});

test("stopping tracking clears local pending state and unlocks the form", async () => {
  localStorage.setItem(
    "webmux.pendingRepositoryClone",
    JSON.stringify({
      requestId: "req-stop",
      url: "https://github.com/rainchan/webmux.git",
      path: "/home/demo/webmux",
      hostId: "",
      baseUrl: null,
      operationId,
    }),
  );
  respond(new RegExp(`^GET /api/projects/operations/${operationId}$`), () =>
    Response.json({
      id: operationId,
      state: "running",
      path: "/home/demo/webmux",
      error: "",
      projectId: "",
    }),
  );

  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange: vi.fn(),
    onclose: vi.fn(),
  });

  await expect.element(page.getByText("正在克隆或登记仓库…")).toBeVisible();
  await page
    .getByRole("button", { name: "暂不跟踪此克隆", exact: true })
    .click();
  expect(localStorage.getItem("webmux.pendingRepositoryClone")).toBeNull();
  await expect
    .element(page.getByRole("button", { name: "克隆并添加", exact: true }))
    .toBeEnabled();
});

test("browsing parent directory rebases the suggested clone path", async () => {
  respond(/^GET \/api\/projects\/directories$/, ({ query }) => {
    const prefix = new URLSearchParams(query ?? "").get("prefix") ?? "";
    if (prefix === "/home/demo/") return Response.json(["/home/demo/work"]);
    return Response.json([]);
  });

  render(AddRepositoryDialog, {
    defaultCwd: "/home/demo",
    onchange: vi.fn(),
    onclose: vi.fn(),
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("/home/demo/webmux");

  await page.getByRole("button", { name: "浏览目录", exact: true }).click();
  await page.getByRole("option", { name: "work" }).click();
  await page.getByRole("button", { name: "选择当前目录", exact: true }).click();

  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("/home/demo/work/webmux");
});

test("routes Git URL clone requests through the selected peer host proxy", async () => {
  setCachedHostCapabilities("peer-1", {
    version: 2,
    features: [{ id: "workspace", enabled: true, status: "ready" }],
    capabilities: [{ id: "workspace.clone", available: true }],
  });
  respond(/^POST \/h\/peer-1\/api\/projects\/clone$/, ({ body }) =>
    Response.json(
      {
        id: operationId,
        state: "succeeded",
        path: (body as { path: string }).path,
        error: "",
        projectId: "repository:peer-repo",
      },
      { status: 202 },
    ),
  );

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/local/repos",
    hostSources: peerHostSources(),
    initialHostId: "peer-1",
    onchange,
    onclose,
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("/srv/repos/webmux");

  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();
  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));
  expect(onchange).toHaveBeenCalledTimes(1);
  expect(
    commands().some(
      (c) => c.method === "POST" && c.path === "/h/peer-1/api/projects/clone",
    ),
  ).toBe(true);
});

test("routes primary Windows host browse, local add, and Git clone to primary API when a WSL peer is active", async () => {
  setHostBaseUrl("/hosts/wsl");
  const sources = peerHostSources();
  const windowsPrimary: HostSidebarSource = {
    ...sources[0]!,
    host: {
      id: "local",
      name: "Windows",
      platform: "windows",
      baseUrl: "",
      local: true,
      online: true,
      sessionCount: 0,
      attentionCount: 0,
    },
    isActive: false,
    baseUrl: null,
    setup: { cwd: "C:\\Users\\RuabbitX", registryReady: true },
  };
  const wslActive: HostSidebarSource = {
    ...sources[1]!,
    host: {
      id: "wsl",
      name: "Ubuntu",
      platform: "linux",
      baseUrl: "/hosts/wsl",
      local: false,
      online: true,
      sessionCount: 0,
      attentionCount: 0,
    },
    isActive: true,
    baseUrl: "/hosts/wsl",
    setup: { cwd: "/home/RuabbitX", registryReady: true },
  };

  setCachedHostCapabilities("local", {
    version: 2,
    features: [{ id: "workspace", enabled: true, status: "ready" }],
    capabilities: [{ id: "workspace.clone", available: true }],
  });

  const browsedPrefixes: string[] = [];
  const wslRequests: string[] = [];
  respond(/\/hosts\/wsl\//, ({ path }) => {
    wslRequests.push(path);
    return Response.json(
      { error: "unexpected request to active WSL host" },
      { status: 500 },
    );
  });
  respond(/^GET \/api\/projects\/directories$/, ({ query }) => {
    const prefix = new URLSearchParams(query ?? "").get("prefix") ?? "";
    browsedPrefixes.push(prefix);
    if (prefix === "C:\\Users\\RuabbitX\\") {
      return Response.json([
        "C:\\Users\\RuabbitX\\sources",
        "C:\\Users\\RuabbitX\\.hidden",
      ]);
    }
    if (prefix === "C:\\Users\\RuabbitX\\sources\\") {
      return Response.json(["C:\\Users\\RuabbitX\\sources\\existing"]);
    }
    return Response.json([]);
  });
  respond(/^POST \/api\/projects\/clone$/, ({ body }) =>
    Response.json(
      {
        id: operationId,
        state: "succeeded",
        path: (body as { path: string }).path,
        error: "",
        projectId: "repository:win-repo",
      },
      { status: 202 },
    ),
  );

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/RuabbitX",
    hostSources: [windowsPrimary, wslActive],
    initialHostId: "local",
    onchange,
    onclose,
  });

  await page.getByRole("radio", { name: "Git 链接克隆", exact: true }).click();
  await page
    .getByLabelText("Git 仓库地址")
    .fill("https://github.com/rainchan/webmux.git");
  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("C:\\Users\\RuabbitX\\webmux");

  await page.getByRole("button", { name: "浏览目录", exact: true }).click();
  await expect
    .element(page.getByRole("option", { name: "sources", exact: true }))
    .toBeVisible();
  await page.getByRole("option", { name: "sources", exact: true }).click();
  await expect
    .element(page.getByRole("option", { name: "existing", exact: true }))
    .toBeVisible();
  await page.getByRole("button", { name: "上一级目录", exact: true }).click();
  await expect
    .element(page.getByRole("option", { name: "sources", exact: true }))
    .toBeVisible();
  await page.getByRole("option", { name: "sources", exact: true }).click();
  await page.getByRole("button", { name: "选择当前目录", exact: true }).click();

  await expect
    .element(page.getByLabelText("克隆到新目录"))
    .toHaveValue("C:\\Users\\RuabbitX\\sources\\webmux");

  await page.getByRole("button", { name: "克隆并添加", exact: true }).click();
  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));
  expect(onchange).toHaveBeenCalledTimes(1);
  expect(browsedPrefixes).toEqual([
    "C:\\Users\\RuabbitX\\",
    "C:\\Users\\RuabbitX\\sources\\",
    "C:\\Users\\RuabbitX\\",
    "C:\\Users\\RuabbitX\\sources\\",
  ]);
  expect(
    commands().some(
      (c) => c.method === "POST" && c.path === "/api/projects/clone",
    ),
  ).toBe(true);
  expect(wslRequests).toEqual([]);
  expect(commands().some((c) => c.path.startsWith("/hosts/wsl/"))).toBe(false);
});

test("routes primary Windows host local directory add to primary API when a WSL peer is active", async () => {
  setHostBaseUrl("/hosts/wsl");
  const sources = peerHostSources();
  const windowsPrimary: HostSidebarSource = {
    ...sources[0]!,
    host: {
      id: "local",
      name: "Windows",
      platform: "windows",
      baseUrl: "",
      local: true,
      online: true,
      sessionCount: 0,
      attentionCount: 0,
    },
    isActive: false,
    baseUrl: null,
    setup: { cwd: "C:\\Users\\RuabbitX", registryReady: true },
  };
  const wslActive: HostSidebarSource = {
    ...sources[1]!,
    host: {
      id: "wsl",
      name: "Ubuntu",
      platform: "linux",
      baseUrl: "/hosts/wsl",
      local: false,
      online: true,
      sessionCount: 0,
      attentionCount: 0,
    },
    isActive: true,
    baseUrl: "/hosts/wsl",
    setup: { cwd: "/home/RuabbitX", registryReady: true },
  };

  respond(/^POST \/api\/repositories$/, ({ body }) =>
    Response.json(
      {
        id: "repo-win-local",
        name: "webmux",
        commonDir: `${(body as { path: string }).path}\\.git`,
        anchorPath: (body as { path: string }).path,
        availability: "available",
        error: "",
        checkedAt: "2026-12-13T15:00:00Z",
        lastFetchedAt: null,
        initInstruction: "",
        worktrees: [],
      },
      { status: 201 },
    ),
  );

  const onchange = vi.fn();
  const onclose = vi.fn();
  render(AddRepositoryDialog, {
    defaultCwd: "/home/RuabbitX",
    hostSources: [windowsPrimary, wslActive],
    initialHostId: "local",
    onchange,
    onclose,
  });

  await page
    .getByLabelText("仓库目录")
    .fill("C:\\Users\\RuabbitX\\sources\\webmux");
  await page.getByRole("button", { name: "添加仓库", exact: true }).click();

  await vi.waitFor(() => expect(onclose).toHaveBeenCalledTimes(1));
  expect(onchange).toHaveBeenCalledTimes(1);
  expect(
    commands().some(
      (c) => c.method === "POST" && c.path === "/api/repositories",
    ),
  ).toBe(true);
  expect(commands().some((c) => c.path.startsWith("/hosts/wsl/"))).toBe(false);
});
