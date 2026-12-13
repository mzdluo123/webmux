import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import MultiHostStatusPopoverHarness from "./MultiHostStatusPopoverHarness.svelte";
import type {
  AgentQuotaReport,
  Health,
  HostSummary,
} from "../../src/contracts/schemas";
import type { HostSidebarSource } from "../../src/hooks/shared/shell.svelte";

afterEach(async () => {
  vi.restoreAllMocks();
  await cleanup();
  await userEvent.cleanup();
});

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

const wslHost: HostSummary = {
  id: "wsl",
  name: "WSL (Debian)",
  platform: "wsl",
  distro: "debian",
  baseUrl: "/hosts/wsl",
  local: false,
  online: true,
  sessionCount: 3,
  attentionCount: 1,
};

const offlineHost: HostSummary = {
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

function makeSource(
  host: HostSummary,
  opts: {
    isActive?: boolean;
    hostname?: string;
    health?: Health | null;
    latency?: number | null;
    quotaReport?: AgentQuotaReport | null;
    quotaError?: string;
  } = {},
): HostSidebarSource {
  return {
    host,
    isActive: Boolean(opts.isActive),
    baseUrl: host.local ? null : host.baseUrl,
    sessions: [],
    repositories: [],
    archived: [],
    launchConfigs: [],
    configIcons: new Map(),
    setup: opts.hostname
      ? {
          cwd: "~",
          hostname: opts.hostname,
          pendingUpdate: undefined,
          gitReady: true,
          registryReady: true,
          capabilityError: "",
          portDetection: true,
          voice: false,
        }
      : null,
    sessionPins: [],
    homeWorktrees: {},
    worktreePins: {},
    connection: "connected",
    health: opts.health ?? null,
    latency: opts.latency ?? null,
    measuring: false,
    quotaReport: opts.quotaReport ?? null,
    quotaLoading: false,
    quotaRefreshing: false,
    quotaError: opts.quotaError ?? "",
    settled: true,
  };
}

test("renders unified entry connection, Windows CPU/memory, WSL load/memory, and cross-host agent quota filter without duplicate headers", async () => {
  const nowIso = new Date().toISOString();
  const futureReset = new Date(Date.now() + 2 * 60 * 60 * 1000).toISOString();
  const onrefreshquotas = vi.fn();

  const winSource = makeSource(winHost, {
    isActive: false,
    hostname: "RainbitX",
    latency: 4,
    health: {
      ok: true,
      sessions: 2,
      cpu: { percent: 24.5, cpus: 16 },
      memory: { total: 32 * 1024 ** 3, available: 18.4 * 1024 ** 3 },
      swap: { total: 8 * 1024 ** 3, used: 1.2 * 1024 ** 3 },
    },
    quotaReport: {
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
              inputTokens: 8000,
              outputTokens: 2000,
              turns: 4,
              sessions: 1,
            },
          ],
        },
      ],
    },
  });

  const wslSource = makeSource(wslHost, {
    isActive: true,
    hostname: "debian-dev",
    latency: 9,
    health: {
      ok: true,
      sessions: 3,
      load: { one: 0.85, five: 0.72, fifteen: 0.64, cpus: 8 },
      memory: { total: 16 * 1024 ** 3, available: 10.5 * 1024 ** 3 },
    },
    quotaReport: {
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
              usedPercent: 32,
              remainingPercent: 68,
              resetsAt: futureReset,
            },
          ],
        },
      ],
    },
  });

  render(MultiHostStatusPopoverHarness, {
    hosts: [winHost, wslHost, offlineHost],
    sources: [winSource, wslSource],
    p2p: {
      mode: "p2p",
      p2pRttMs: 3,
      candidateType: "host",
      ipFamily: "ipv4",
      streams: [],
    },
    onrefreshquotas,
  });

  // Single header and single transport path row (not repeated per host).
  expect(document.querySelectorAll('[data-slot="popover-header"]').length).toBe(
    1,
  );
  await expect.element(page.getByText(/P2P 直连|P2P direct/i)).toBeVisible();

  // Windows section shows Primary badge, sampled CPU%, memory, and swap.
  const winSection = document.querySelector(
    '[data-multi-host-section="local"]',
  );
  expect(winSection).not.toBeNull();
  expect(winSection?.textContent).toMatch(/24\.5%/);
  expect(winSection?.textContent).toMatch(/18\.4 GB/);
  expect(winSection?.textContent).toMatch(/1\.2 GB/);

  // WSL section shows distinct OS hostname, load average, and memory.
  const wslSection = document.querySelector('[data-multi-host-section="wsl"]');
  expect(wslSection).not.toBeNull();
  expect(wslSection?.textContent).toContain("debian-dev");
  expect(wslSection?.textContent).toContain("0.85 / 0.72 / 0.64");
  expect(wslSection?.textContent).toMatch(/10\.5 GB/);

  // Offline host displays error message.
  const offlineSection = document.querySelector(
    '[data-multi-host-section="wsl-ubuntu"]',
  );
  expect(offlineSection?.textContent).toContain("connection refused");

  // Unified quota section has ONE refresh button and shows both hosts' agents.
  const quotaSections = document.querySelectorAll("[data-agent-quota-details]");
  expect(quotaSections.length).toBe(1);
  const agyCard = document.querySelector('[data-agent-quota-card="agy"]');
  const codexCard = document.querySelector('[data-agent-quota-card="codex"]');
  expect(agyCard?.textContent).toContain("Antigravity");
  expect(agyCard?.textContent).toContain("RainbitX");
  expect(codexCard?.textContent).toContain("Codex CLI");
  expect(codexCard?.textContent).toContain("WSL (Debian)");

  // Filter quotas to WSL only using the SegmentedControl radio.
  const wslFilter = page.getByRole("radio", { name: /WSL \(Debian\)/ });
  await userEvent.click(wslFilter);
  await expect
    .poll(() => document.querySelector('[data-agent-quota-card="agy"]'))
    .toBeNull();
  expect(
    document.querySelector('[data-agent-quota-card="codex"]'),
  ).not.toBeNull();

  // Single refresh button triggers unified refresh callback.
  await userEvent.click(
    page.getByRole("button", { name: /立即刷新|Refresh now/i }),
  );
  expect(onrefreshquotas).toHaveBeenCalledTimes(1);
  expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
    window.innerWidth,
  );
});

test("suppresses empty host quota notices when another host provides quotas and surfaces per-host errors", async () => {
  const nowIso = new Date().toISOString();
  const winSource = makeSource(winHost, {
    isActive: true,
    latency: 5,
    health: {
      ok: true,
      sessions: 1,
      cpu: { percent: 88, cpus: 16 },
    },
    quotaReport: { checkedAt: nowIso, agents: [] },
  });
  const wslSource = makeSource(wslHost, {
    isActive: false,
    latency: 11,
    health: {
      ok: true,
      sessions: 1,
      load: { one: 0.5, five: 0.4, fifteen: 0.3, cpus: 8 },
    },
    quotaError: "probe timeout",
  });

  render(MultiHostStatusPopoverHarness, {
    hosts: [winHost, wslHost],
    sources: [winSource, wslSource],
  });

  // High Windows CPU flags strain on the Windows section.
  const winSection = document.querySelector(
    '[data-multi-host-section="local"]',
  );
  expect(winSection?.textContent).toMatch(/负载偏高|high load/i);

  // Per-host quota error appears without rendering an empty-quota wall for Windows.
  await expect
    .element(
      page.getByText(/WSL \(Debian\).*(配额加载失败|failed to load quotas)/i),
    )
    .toBeVisible();
  expect(document.body.textContent).not.toMatch(
    /暂无可用配额数据|No agent quota/i,
  );
});
