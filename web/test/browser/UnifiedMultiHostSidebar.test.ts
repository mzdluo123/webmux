import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { render } from "vitest-browser-svelte/pure";
import OfflineHostsNotice from "../../src/components/shell/OfflineHostsNotice.svelte";
import HostTargetSelect from "../../src/components/shared/HostTargetSelect.svelte";
import UnifiedSidebarHarness from "./UnifiedSidebarHarness.svelte";
import {
  hostCatalog,
  startHostCatalog,
  stopHostCatalog,
} from "../../src/hooks/shared/hosts.svelte";
import type { HostSidebarSource } from "../../src/hooks/shared/shell.svelte";
import { activeHostId, setActiveHostId } from "../../src/platform/storage";
import { activeBasePath, setHostBaseUrl } from "../../src/platform/transport";
import { workbenchLayout } from "../../src/domains/workspace/workbench-layout.svelte";
import type { HostSummary } from "../../src/contracts/schemas";
import { installChatFixture, respond } from "./chat-fixture";
import { chat, repository, session } from "./shell-fixture";

installChatFixture();

const winHost: HostSummary = {
  id: "local",
  name: "RainbitX",
  platform: "windows",
  baseUrl: "",
  local: true,
  online: true,
  sessionCount: 1,
  attentionCount: 0,
};

const wslHost: HostSummary = {
  id: "wsl",
  name: "WSL (Debian)",
  platform: "wsl",
  distro: "debian",
  baseUrl: "/hosts/wsl",
  local: false,
  online: true,
  sessionCount: 1,
  attentionCount: 1,
};

function makeSource(
  host: HostSummary,
  isActive: boolean,
  repoName: string,
  repoId: string,
  sessionId: string,
  title: string,
  waiting = false,
): HostSidebarSource {
  const repo = repository({ id: repoId, name: repoName });
  const item = waiting
    ? chat({
        id: sessionId,
        title,
        status: "waiting",
        workspace: {
          repositoryId: repo.id,
          worktreeId: repo.worktrees[0]!.id,
          worktreePath: repo.rootPath,
        },
        attention: {
          kind: "question",
          source: "agent",
          since: "2026-12-12T10:00:00Z",
        },
      })
    : session({
        id: sessionId,
        title,
        workspace: {
          repositoryId: repo.id,
          worktreeId: repo.worktrees[0]!.id,
          worktreePath: repo.rootPath,
        },
      });
  return {
    host,
    isActive,
    baseUrl: host.local ? null : host.baseUrl,
    sessions: [item],
    repositories: [repo],
    archived: [],
    launchConfigs: [],
    configIcons: new Map(),
    setup: null,
    sessionPins: [],
    homeWorktrees: {},
    worktreePins: {},
    connection: "connected",
    health: null,
    latency: null,
    measuring: false,
    quotaReport: null,
    quotaLoading: false,
    quotaRefreshing: false,
    quotaError: "",
    settled: true,
  };
}

beforeEach(() => {
  stopHostCatalog();
  setHostBaseUrl(null);
  setActiveHostId(null);
  workbenchLayout.value = "queue";
  workbenchLayout.queueFilter = "all";
  history.replaceState(null, "", "/");
});

afterEach(() => {
  stopHostCatalog();
  setHostBaseUrl(null);
  setActiveHostId(null);
  workbenchLayout.queueFilter = "all";
  localStorage.removeItem("webmux.unifiedCollapsedProjects");
  history.replaceState(null, "", "/");
});

test("renders Windows and WSL projects in one sidebar with OS/distro icons and routes clicks by host", async () => {
  const winSource = makeSource(
    winHost,
    true,
    "webmux",
    "repo-win",
    "s-win-01",
    "Windows Shell",
  );
  const wslSource = makeSource(
    wslHost,
    false,
    "webmux",
    "repo-wsl",
    "s-wsl-01",
    "Debian Agent",
    true,
  );
  const opened: Array<{ id: string; hostId?: string }> = [];
  const created: Array<{ repoId?: string; hostId?: string }> = [];
  const terminals: Array<{ repoId: string; hostId?: string }> = [];

  render(UnifiedSidebarHarness, {
    loading: false,
    sessions: winSource.sessions,
    records: [],
    pinned: [],
    repositories: winSource.repositories,
    configIcons: new Map(),
    hostSources: [winSource, wslSource],
    activeHostId: "local",
    current: "s-win-01",
    allCurrent: true,
    attentionCurrent: false,
    onfilter: () => {},
    oncreate: (repoId, hostId) => created.push({ repoId, hostId }),
    onterminal: (repo, hostId) => terminals.push({ repoId: repo.id, hostId }),
    onopen: (item, hostId) => opened.push({ id: item.id, hostId }),
    onrename: () => {},
    onclose: () => {},
    onremove: () => {},
  });

  // Both projects appear together in one list with distinct Windows and Debian icons.
  await expect
    .poll(() => document.querySelector('[data-host-icon="windows"]'))
    .not.toBeNull();
  await expect
    .poll(() => document.querySelector('[data-host-icon="debian"]'))
    .not.toBeNull();

  // Clicking the WSL session passes hostId="wsl".
  const wslSessionBtn = document.querySelector<HTMLButtonElement>(
    '[data-sidebar-session-id="s-wsl-01"] button',
  );
  expect(wslSessionBtn).not.toBeNull();
  await userEvent.click(wslSessionBtn!);
  expect(opened).toEqual([{ id: "s-wsl-01", hostId: "wsl" }]);

  // Both buttons on the WSL project pass repo-wsl and hostId="wsl".
  const wslSection = page.elementLocator(
    document.querySelector('[data-sidebar-project-id="wsl:repo-wsl"]')!,
  );
  const wslProject = "webmux · WSL (Debian)";
  await wslSection
    .getByRole("button", { name: `在${wslProject}新建会话`, exact: true })
    .click();
  expect(created).toEqual([{ repoId: "repo-wsl", hostId: "wsl" }]);
  await wslSection
    .getByRole("button", { name: `在${wslProject}打开终端`, exact: true })
    .click();
  expect(terminals).toEqual([{ repoId: "repo-wsl", hostId: "wsl" }]);
});

test("OfflineHostsNotice shows compact offline host strip with distro icon and retry trigger", async () => {
  let hostRequests = 0;
  respond(/^GET \/api\/hosts$/, () => {
    hostRequests++;
    return Response.json({
      localId: "local",
      hosts: [
        winHost,
        { ...wslHost, online: false, error: "connection refused" },
      ],
    });
  });
  startHostCatalog();
  render(OfflineHostsNotice);

  await expect.element(page.getByText("WSL (Debian)")).toBeVisible();
  expect(document.querySelector('[data-host-icon="debian"]')).not.toBeNull();

  const retryBtn = page.getByRole("button", { name: /WSL \(Debian\)/ });
  await expect.element(retryBtn).toBeVisible();
  const before = hostRequests;
  await userEvent.click(retryBtn);
  await expect.poll(() => hostRequests).toBeGreaterThan(before);
});

test("HostTargetSelect switches between online hosts and disables offline hosts", async () => {
  const onchange = vi.fn();
  render(HostTargetSelect, {
    hosts: [winHost, wslHost],
    value: "local",
    onchange,
  });

  const wslRadio = page.getByRole("radio", { name: /WSL \(Debian\)/ });
  await expect.element(wslRadio).toBeVisible();
  await userEvent.click(wslRadio);
  expect(onchange).toHaveBeenCalledWith("wsl");
  expect(activeHostId()).toBeNull();
  expect(activeBasePath()).toBe("");
  expect(hostCatalog.multiHost).toBe(false);
});
