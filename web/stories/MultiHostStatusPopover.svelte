<script lang="ts">
  import * as Popover from "$lib/components/ui/popover";
  import HostPlatformIcon from "../src/components/shared/HostPlatformIcon.svelte";
  import MultiHostStatusPopover from "../src/components/shared/MultiHostStatusPopover.svelte";
  import type { AgentQuotaReport, HostSummary } from "../src/contracts/schemas";
  import type { HostSidebarSource } from "../src/hooks/shared/shell.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    scenario = "healthy",
  }: {
    scenario?: "healthy" | "strained-and-offline";
  } = $props();

  let refreshCount = $state(0);
  const nowIso = "2026-12-12T14:20:00Z";
  const resetsAt = "2026-12-12T16:45:00Z";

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
    sessionCount: 3,
    attentionCount: 1,
  };

  const ubuntuHost: HostSummary = {
    id: "wsl-ubuntu",
    name: "WSL (Ubuntu)",
    platform: "wsl",
    distro: "ubuntu",
    baseUrl: "/hosts/wsl-ubuntu",
    local: false,
    online: false,
    sessionCount: 0,
    attentionCount: 0,
    error: "connection refused",
  };

  const winQuota: AgentQuotaReport = {
    checkedAt: nowIso,
    agents: [
      {
        id: "agy",
        title: "Antigravity",
        icon: "antigravity",
        mode: "local_usage",
        status: "available",
        sampledAt: nowIso,
        windows: [
          {
            id: "5h",
            windowMinutes: 300,
            inputTokens: 14_000,
            outputTokens: 4_200,
            cacheReadTokens: 82_000,
            turns: 6,
            sessions: 1,
          },
        ],
      },
    ],
  };

  const debianQuota: AgentQuotaReport = {
    checkedAt: nowIso,
    agents: [
      {
        id: "codex",
        title: "Codex CLI",
        icon: "codex",
        mode: "exact_quota",
        status: "available",
        sampledAt: nowIso,
        windows: [
          {
            id: "5h",
            windowMinutes: 300,
            usedPercent: 34,
            remainingPercent: 66,
            resetsAt,
          },
        ],
      },
      {
        id: "claudecode",
        title: "Claude Code",
        icon: "claudecode",
        mode: "local_usage",
        status: "available",
        sampledAt: nowIso,
        windows: [
          {
            id: "5h",
            windowMinutes: 300,
            inputTokens: 18_500,
            outputTokens: 5_100,
            cacheReadTokens: 162_000,
            turns: 11,
            sessions: 2,
          },
        ],
      },
      {
        id: "omp",
        title: "omp",
        icon: "pi",
        mode: "exact_quota",
        status: "available",
        sampledAt: nowIso,
        windows: [
          {
            id: "openai-codex/openai-codex:primary",
            group: "openai-codex",
            label: "30 days",
            windowMinutes: 43_200,
            usedPercent: 4,
            remainingPercent: 96,
            resetsAt: "2027-01-03T17:03:00Z",
          },
          {
            id: "anthropic/anthropic:7d",
            group: "anthropic",
            label: "Claude 7 Day",
            windowMinutes: 10_080,
            usedPercent: 27,
            remainingPercent: 73,
            resetsAt: "2026-12-16T04:00:00Z",
          },
          {
            id: "anthropic/anthropic:7d:opus",
            group: "anthropic",
            label: "Claude 7 Day (Opus)",
            windowMinutes: 10_080,
            usedPercent: 85,
            remainingPercent: 15,
            resetsAt: "2026-12-16T04:00:00Z",
          },
        ],
      },
    ],
  };

  function makeSource(
    host: HostSummary,
    overrides: Partial<HostSidebarSource>,
  ): HostSidebarSource {
    return {
      host,
      isActive: false,
      baseUrl: host.local ? null : host.baseUrl,
      sessions: [],
      repositories: [],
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
      ...overrides,
    };
  }

  const hosts = $derived(
    scenario === "strained-and-offline"
      ? [winHost, debianHost, ubuntuHost]
      : [winHost, debianHost],
  );

  const sources = $derived<HostSidebarSource[]>([
    makeSource(winHost, {
      isActive: false,
      setup: {
        cwd: "C:\\Users\\dev",
        hostname: "RainbitX",
        pendingUpdate: undefined,
        gitReady: true,
        registryReady: true,
        capabilityError: "",
        portDetection: true,
        voice: false,
      },
      latency: 4,
      health: {
        ok: true,
        sessions: 2,
        cpu: {
          percent: scenario === "strained-and-offline" ? 88.5 : 24.5,
          cpus: 16,
        },
        memory: {
          total: 32 * 1024 ** 3,
          available:
            (scenario === "strained-and-offline" ? 5.2 : 18.4) * 1024 ** 3,
        },
        swap: {
          total: 8 * 1024 ** 3,
          used: (scenario === "strained-and-offline" ? 4.8 : 1.2) * 1024 ** 3,
        },
      },
      quotaReport: winQuota,
    }),
    makeSource(debianHost, {
      isActive: true,
      setup: {
        cwd: "/home/dev",
        hostname: "debian-wsl",
        pendingUpdate: undefined,
        gitReady: true,
        registryReady: true,
        capabilityError: "",
        portDetection: true,
        voice: false,
      },
      latency: 8,
      health: {
        ok: true,
        sessions: 3,
        load: {
          one: 0.85,
          five: 0.72,
          fifteen: 0.64,
          cpus: 8,
        },
        memory: {
          total: 16 * 1024 ** 3,
          available: 10.6 * 1024 ** 3,
        },
        swap: {
          total: 4 * 1024 ** 3,
          used: 0.4 * 1024 ** 3,
        },
      },
      quotaReport: debianQuota,
    }),
  ]);

  const onlineCount = $derived(hosts.filter((h) => h.online).length);
  const offlineCount = $derived(hosts.length - onlineCount);
  const footerText = $derived(
    offlineCount > 0
      ? m.host_footer_offline_summary({
          online: String(onlineCount),
          total: String(hosts.length),
          offline: String(offlineCount),
        })
      : m.host_footer_summary({
          online: String(onlineCount),
          total: String(hosts.length),
        }),
  );
</script>

<div class="mx-auto flex max-w-2xl flex-col gap-4 p-4">
  <div
    class="@container/host-status w-[min(22rem,calc(100vw-2rem))] rounded-lg border bg-popover p-4 text-popover-foreground shadow-md"
  >
    <Popover.Root open>
      <MultiHostStatusPopover
        connection="connected"
        {hosts}
        {sources}
        p2p={{
          mode: "p2p",
          p2pRttMs: 3,
          candidateType: "host",
          ipFamily: "ipv4",
          streams: [],
        }}
        onrefreshquotas={() => refreshCount++}
      />
    </Popover.Root>
  </div>

  <div
    class="flex w-[min(18rem,calc(100vw-2rem))] items-center gap-2 rounded-md border bg-sidebar px-3 py-2 text-xs text-muted-foreground"
  >
    <span
      class={`status-dot shrink-0 ${scenario === "strained-and-offline" ? "status-waiting" : "status-running"}`}
    ></span>
    <span class="inline-flex shrink-0 items-center gap-0.5">
      {#each hosts as host (host.id)}
        <HostPlatformIcon
          platform={host.platform}
          distro={host.distro}
          name={host.name}
          size="xs"
          class={host.online
            ? "text-foreground/80"
            : "text-muted-foreground/50"}
        />
      {/each}
    </span>
    <span class="truncate">{footerText}</span>
    {#if refreshCount > 0}
      <span class="ml-auto shrink-0 tabular-nums">#{refreshCount}</span>
    {/if}
  </div>
</div>
