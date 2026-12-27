<script lang="ts">
  import { provideSidebarProjectAvatars } from "../src/hooks/shared/sidebar-project-avatars";
  import WorkbenchSidebarSessions from "../src/components/shell/WorkbenchSidebarSessions.svelte";
  import WorkbenchTree from "../src/components/shell/WorkbenchTree.svelte";
  import HostTargetSelect from "../src/components/shared/HostTargetSelect.svelte";
  import HostPlatformIcon from "../src/components/shared/HostPlatformIcon.svelte";
  import { Button } from "$lib/components/ui/button";
  import IconRefresh from "~icons/tabler/refresh";
  import type {
    HostSummary,
    Repository,
    SessionInfo,
    Worktree,
  } from "../src/contracts/schemas";
  import type { HostSidebarSource } from "../src/hooks/shared/shell.svelte";
  import {
    workbenchLayout,
    type QueueFilter,
  } from "../src/domains/workspace/workbench-layout.svelte";
  import { session as fixture, worktree as worktreeFixture } from "./fixtures";

  provideSidebarProjectAvatars();

  let {
    mode = "queue",
    showOffline = false,
  }: { mode?: "queue" | "tree"; showOffline?: boolean } = $props();

  let activeHostId = $state("local");
  let activeSessionId = $state("win-01");
  let selectedTarget = $state("local");
  let filter = $state<QueueFilter>("all");
  let lastAction = $state("");

  const winHost: HostSummary = {
    id: "local",
    name: "RainbitX",
    platform: "windows",
    baseUrl: "",
    local: true,
    online: true,
    sessionCount: 2,
    attentionCount: 0,
  };
  const debianHost: HostSummary = {
    id: "wsl-debian",
    name: "WSL (Debian)",
    platform: "wsl",
    distro: "debian",
    baseUrl: "/hosts/wsl-debian",
    local: false,
    online: true,
    sessionCount: 2,
    attentionCount: 1,
  };
  const ubuntuHost = $derived<HostSummary>({
    id: "wsl-ubuntu",
    name: "WSL (Ubuntu)",
    platform: "wsl",
    distro: "ubuntu",
    baseUrl: "/hosts/wsl-ubuntu",
    local: false,
    online: !showOffline,
    sessionCount: showOffline ? 0 : 1,
    attentionCount: 0,
    error: showOffline ? "connection refused" : undefined,
  });

  function makeRepo(
    id: string,
    name: string,
    path: string,
    branch: string,
  ): Repository {
    const wt: Worktree = {
      ...worktreeFixture,
      id: `wt-${id}`,
      repositoryId: id,
      path,
      branch,
      available: true,
      locked: false,
      lockReason: "",
      prunable: false,
      dirty: false,
      hasUntracked: false,
      hasIgnored: false,
      error: "",
      upstream: null,
      ahead: null,
      behind: null,
      upstreamGone: false,
      lastCommit: null,
      changes: { staged: 0, unstaged: 0, untracked: 0, conflicted: 0 },
      operation: null,
    };
    return {
      id,
      name,
      commonDir: `${path}/.git`,
      anchorPath: path,
      availability: "available",
      error: "",
      checkedAt: "2026-12-12T10:00:00Z",
      lastFetchedAt: null,
      initInstruction: "",
      worktrees: [wt],
    };
  }

  function makeSession(
    id: string,
    title: string,
    repo: Repository,
    opts: {
      status?: SessionInfo["status"];
      attention?: boolean;
      icon?: string;
    } = {},
  ): SessionInfo {
    return {
      ...fixture,
      id,
      title,
      cwd: repo.anchorPath,
      status: opts.status ?? "running",
      workspace: {
        repositoryId: repo.id,
        worktreeId: repo.worktrees[0]!.id,
        worktreePath: repo.anchorPath,
      },
      attention: opts.attention
        ? {
            kind: "question",
            source: "agent",
            since: "2026-12-12T10:05:00Z",
            message: "等待确认",
          }
        : null,
      unread: Boolean(opts.attention),
      agent: opts.icon
        ? {
            name: "Claude Code",
            title: "Claude Code",
            icon: opts.icon,
            sessionId: id,
          }
        : null,
    };
  }

  const winRepo = makeRepo(
    "repo-win-webmux",
    "webmux",
    "C:\\sources\\webmux",
    "main",
  );
  const wslRepo = makeRepo(
    "repo-wsl-webmux",
    "webmux",
    "/home/dev/sources/webmux",
    "feat/unified-sidebar",
  );
  const ubuntuRepo = makeRepo(
    "repo-ubuntu-api",
    "relay-edge",
    "/home/dev/relay-edge",
    "main",
  );

  const winSource: HostSidebarSource = {
    host: winHost,
    isActive: true,
    baseUrl: null,
    repositories: [winRepo],
    sessions: [
      makeSession("win-01", "PowerShell · 本地托盘联调", winRepo),
      makeSession("win-02", "Codex · Windows 打包", winRepo, {
        status: "idle",
        icon: "codex",
      }),
    ],
    archived: [],
    launchConfigs: [],
    configIcons: new Map(),
    setup: null,
    sessionPins: [],
    homeWorktrees: {},
    worktreePins: {},
    connection: "connected",
    health: null,
    latency: 8,
    measuring: false,
    quotaReport: null,
    quotaLoading: false,
    quotaRefreshing: false,
    quotaError: "",
    settled: true,
  };

  const debianSource: HostSidebarSource = {
    ...winSource,
    host: debianHost,
    isActive: false,
    baseUrl: "/hosts/wsl-debian",
    repositories: [wslRepo],
    sessions: [
      makeSession("wsl-01", "Claude Code · 重构多主机侧栏", wslRepo, {
        status: "waiting",
        attention: true,
        icon: "claudecode",
      }),
      makeSession("wsl-02", "bash · go test -race", wslRepo),
    ],
  };

  const ubuntuSource = $derived<HostSidebarSource>({
    ...winSource,
    host: ubuntuHost,
    isActive: false,
    baseUrl: "/hosts/wsl-ubuntu",
    repositories: [ubuntuRepo],
    sessions: [makeSession("ub-01", "systemd · relay-edge", ubuntuRepo)],
  });

  const sources = $derived(
    showOffline
      ? [winSource, debianSource]
      : [winSource, debianSource, ubuntuSource],
  );
</script>

<div class="mx-auto flex max-w-4xl flex-col gap-6 p-4 sm:flex-row sm:p-6">
  <aside
    class="w-full shrink-0 rounded-lg border bg-sidebar p-2 sm:w-72"
    aria-label="统一多主机侧边栏预览"
  >
    {#if showOffline}
      <div
        class="mb-2 flex items-center gap-1.5 rounded-md border border-border/70 bg-muted/40 px-2 py-1 text-xs text-muted-foreground"
      >
        <HostPlatformIcon
          platform={ubuntuHost.platform}
          distro={ubuntuHost.distro}
          name={ubuntuHost.name}
          size="xs"
        />
        <span class="min-w-0 flex-1 truncate text-foreground/80"
          >{ubuntuHost.name}</span
        >
        <span class="status-dot status-idle shrink-0" aria-hidden="true"></span>
        <span class="shrink-0">离线</span>
        <Button
          variant="quiet"
          size="icon-xs"
          aria-label="重试连接 · WSL (Ubuntu)"
          title="重试连接 · WSL (Ubuntu)"
          onclick={() => (lastAction = "触发重试：WSL (Ubuntu)")}
        >
          <IconRefresh aria-hidden="true" />
        </Button>
      </div>
    {/if}

    {#if mode === "queue"}
      <WorkbenchSidebarSessions
        loading={false}
        sessions={winSource.sessions}
        records={[]}
        pinned={[]}
        repositories={winSource.repositories}
        configIcons={new Map()}
        hostSources={sources}
        {activeHostId}
        current={activeSessionId}
        allCurrent={filter === "all"}
        unreadCurrent={filter === "unread"}
        attentionCurrent={filter === "attention"}
        onfilter={(next) => {
          filter = next;
          workbenchLayout.queueFilter = next;
        }}
        oncreate={(repoId, hostId) =>
          (lastAction = `新建会话：host=${hostId ?? "local"} repo=${repoId ?? "direct"}`)}
        onterminal={(repo, hostId) =>
          (lastAction = `打开终端：host=${hostId ?? "local"} repo=${repo.id}`)}
        onopen={(item, hostId) => {
          activeHostId = hostId ?? "local";
          activeSessionId = item.id;
          lastAction = `打开会话：${item.title} (${hostId ?? "local"})`;
        }}
        onrename={() => {}}
        onclose={() => {}}
        onremove={() => {}}
      />
    {:else}
      <WorkbenchTree
        repositories={winSource.repositories}
        sessions={winSource.sessions}
        records={[]}
        hostSources={sources}
        {activeHostId}
        home={{}}
        scope=""
        worktree=""
        current={activeSessionId}
        canCreate
        configIcons={new Map()}
        onscope={(scope, wt, hostId) =>
          (lastAction = `切换视图：host=${hostId ?? "local"} scope=${scope} wt=${wt ?? ""}`)}
        onterminal={(repoId, worktreeId, hostId) =>
          (lastAction = `打开终端：host=${hostId ?? "local"} repo=${repoId} wt=${worktreeId}`)}
        onopen={(item, hostId) => {
          activeHostId = hostId ?? "local";
          activeSessionId = item.id;
          lastAction = `打开会话：${item.title} (${hostId ?? "local"})`;
        }}
        onnewworktree={() => {}}
        onhomeworktrees={() => {}}
        onmanageworktrees={() => {}}
        onrepositorydetails={() => {}}
        onworktreedetails={() => {}}
        onremoveworktree={() => {}}
        onswitchbranch={() => {}}
        onrename={() => {}}
        onclose={() => {}}
        onresume={() => {}}
        onremove={() => {}}
      />
    {/if}
  </aside>

  <section class="min-w-0 flex-1 space-y-4 rounded-lg border bg-card p-4">
    <div class="space-y-2">
      <h2 class="text-base font-semibold">
        目标主机选择器（新建会话 / 添加仓库 / 设置）
      </h2>
      <HostTargetSelect
        hosts={[winHost, debianHost, ubuntuHost]}
        value={selectedTarget}
        onchange={(next) => {
          selectedTarget = next;
          lastAction = `目标主机切换为：${next}`;
        }}
      />
    </div>
    <div class="space-y-2">
      <h3 class="text-sm font-medium text-muted-foreground">
        内置系统与 WSL 发行版图标
      </h3>
      <div class="flex flex-wrap gap-3 text-xs text-muted-foreground">
        {#each [{ label: "Windows", platform: "windows" }, { label: "macOS", platform: "darwin" }, { label: "Debian", platform: "wsl", distro: "debian" }, { label: "Ubuntu", platform: "wsl", distro: "ubuntu" }, { label: "Arch", platform: "wsl", distro: "arch" }, { label: "Fedora", platform: "wsl", distro: "fedora" }, { label: "Alpine", platform: "wsl", distro: "alpine" }, { label: "openSUSE", platform: "wsl", distro: "opensuse" }, { label: "Kali", platform: "wsl", distro: "kali" }, { label: "NixOS", platform: "wsl", distro: "nixos" }, { label: "RedHat", platform: "wsl", distro: "redhat" }, { label: "Linux", platform: "wsl" }] as item (item.label)}
          <span
            class="inline-flex items-center gap-1.5 rounded-sm border px-2 py-1"
          >
            <HostPlatformIcon
              platform={item.platform}
              distro={item.distro}
              size="sm"
              class="text-foreground"
            />
            <span>{item.label}</span>
          </span>
        {/each}
      </div>
    </div>
    {#if lastAction}
      <p role="status" class="text-xs text-muted-foreground">{lastAction}</p>
    {/if}
  </section>
</div>
