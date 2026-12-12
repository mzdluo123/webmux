import { SvelteMap } from "svelte/reactivity";
import {
  AgentQuotaReportSchema,
  ArchivedSessionsSchema,
  ConfigSchema,
  HealthSchema,
  LaunchConfigsSchema,
  RepositoriesEventSchema,
  RepositoriesSchema,
  SessionEventSchema,
  SettingsEventSchema,
  SettingsSnapshotSchema,
  type AgentQuotaReport,
  type ArchivedSession,
  type Health,
  type HomeWorktrees,
  type HostSummary,
  type LaunchConfigSummary,
  type Repository,
  type SessionInfo,
  type SettingsValues,
  type WorktreePins,
} from "../../contracts/schemas";
import type { HomeSetup } from "../../domains/workspace/home-cache";
import { applySessionEvent } from "../../domains/sessions/session-events";
import type { HostSidebarSource } from "./shell.svelte";
import { homeSetupFromConfig } from "./server-setup.svelte";
import { errorMessage } from "../../platform/error";
import { hostApi } from "../../platform/primary-api";
import { relayBlocked } from "../../platform/relay-auth.svelte";
import { hostBrowserTransport } from "../../platform/transport";
import { connect } from "../../platform/ws";
import type { Connection, SocketConnection } from "../../platform/ws-contracts";

export interface PeerHostSeed {
  sessions?: readonly SessionInfo[];
  repositories?: readonly Repository[];
  archived?: readonly ArchivedSession[];
  launchConfigs?: readonly LaunchConfigSummary[];
  setup?: HomeSetup | null;
  sessionPins?: readonly string[];
  homeWorktrees?: HomeWorktrees;
  worktreePins?: WorktreePins;
}

export interface PeerHostEntry extends Omit<HostSidebarSource, "isActive"> {
  refreshRepositories(force?: boolean): Promise<void>;
  refreshArchived(): Promise<void>;
  refreshLaunchConfigs(): Promise<void>;
  measureHealth(): Promise<void>;
  loadQuotas(refresh?: boolean): Promise<void>;
}

export interface InternalPeerHost extends PeerHostEntry {
  updateHost(host: HostSummary): void;
  seedSnapshot(): PeerHostSeed;
  dispose(): void;
}

const STREAM_COALESCE_MS = 80;
const REQUEST_TIMEOUT_MS = 10_000;

function hostHasCapability(host: HostSummary, id: string): boolean {
  if (!host.capabilities || host.capabilities.length === 0) return true;
  return host.capabilities.includes(id);
}

/** Opens live background HTTP and WebSocket feeds for one non-active online host. */
export function createPeerHost(
  initialHost: HostSummary,
  seed?: PeerHostSeed,
): InternalPeerHost {
  let host = $state<HostSummary>(initialHost);
  const baseUrl = initialHost.local
    ? null
    : initialHost.baseUrl || `/hosts/${initialHost.id}`;
  const transport = hostBrowserTransport(baseUrl);

  let sessions = $state.raw<SessionInfo[]>([...(seed?.sessions ?? [])]);
  let repositories = $state.raw<Repository[]>([...(seed?.repositories ?? [])]);
  let archived = $state.raw<ArchivedSession[]>([...(seed?.archived ?? [])]);
  let launchConfigs = $state.raw<LaunchConfigSummary[]>([
    ...(seed?.launchConfigs ?? []),
  ]);
  const configIcons = $derived(
    new SvelteMap(
      launchConfigs.map((config) => [config.id, config.icon ?? ""]),
    ),
  );
  let setup = $state.raw<HomeSetup | null>(seed?.setup ?? null);
  let sessionPins = $state.raw<string[]>([...(seed?.sessionPins ?? [])]);
  let homeWorktrees = $state.raw<HomeWorktrees>(seed?.homeWorktrees ?? {});
  let worktreePins = $state.raw<WorktreePins>(seed?.worktreePins ?? {});
  let connection = $state<Connection>("connecting");
  let health = $state<Health | null>(null);
  let latency = $state<number | null>(null);
  let measuring = $state(false);
  let quotaReport = $state<AgentQuotaReport | null>(null);
  let quotaLoading = $state(false);
  let quotaRefreshing = $state(false);
  let quotaError = $state("");
  let settled = $state(Boolean(seed?.sessions || seed?.repositories));

  let disposed = false;
  let healthGen = 0;
  let quotaGen = 0;
  let healthController: AbortController | null = null;
  let quotaController: AbortController | null = null;
  let repoCoalesceTimer: ReturnType<typeof setTimeout> | undefined;
  const abort = new AbortController();

  async function refreshRepositories(force = false) {
    if (disposed || !hostHasCapability(host, "workspace")) return;
    try {
      const list = await hostApi(
        baseUrl,
        force ? "/repositories" : "/repositories?stale=1",
        RepositoriesSchema,
        "GET",
        undefined,
        abort.signal,
        { ignoreAuthEvent: true },
      );
      if (!disposed) repositories = list;
    } catch {
      // Peer refresh failures stay silent; host catalog tracks overall reachability.
    } finally {
      if (!disposed) settled = true;
    }
  }

  async function refreshArchived() {
    if (disposed || !hostHasCapability(host, "chat")) return;
    try {
      const list = await hostApi(
        baseUrl,
        "/sessions?state=archived",
        ArchivedSessionsSchema,
        "GET",
        undefined,
        abort.signal,
        { ignoreAuthEvent: true },
      );
      if (!disposed) archived = list;
    } catch {
      // Ignore transient peer errors.
    }
  }

  async function refreshLaunchConfigs() {
    if (disposed || !hostHasCapability(host, "launch")) return;
    try {
      const list = await hostApi(
        baseUrl,
        "/launch-configs",
        LaunchConfigsSchema,
        "GET",
        undefined,
        abort.signal,
        { ignoreAuthEvent: true },
      );
      if (!disposed) launchConfigs = list;
    } catch {
      // Ignore transient peer errors.
    }
  }

  async function loadSetup() {
    if (disposed) return;
    try {
      const config = await hostApi(
        baseUrl,
        "/config",
        ConfigSchema,
        "GET",
        undefined,
        abort.signal,
        { ignoreAuthEvent: true },
      );
      if (disposed) return;
      setup = homeSetupFromConfig(config);
    } catch {
      // Ignore transient peer errors.
    }
  }

  function applySettingsValues(values: Partial<SettingsValues>) {
    if ("sessionPins" in values) sessionPins = values.sessionPins ?? [];
    if ("homeWorktrees" in values) homeWorktrees = values.homeWorktrees ?? {};
    if ("worktreePins" in values) worktreePins = values.worktreePins ?? {};
  }

  async function loadSettings() {
    if (disposed) return;
    try {
      const res = await hostApi(
        baseUrl,
        "/settings",
        SettingsSnapshotSchema,
        "GET",
        undefined,
        abort.signal,
        { ignoreAuthEvent: true },
      );
      if (!disposed) applySettingsValues(res.values);
    } catch {
      // Ignore transient peer errors.
    }
  }

  async function measureHealth() {
    if (disposed || measuring || relayBlocked()) return;
    measuring = true;
    const gen = ++healthGen;
    healthController?.abort();
    const controller = new AbortController();
    healthController = controller;
    const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
    const started = performance.now();
    try {
      const next = await hostApi(
        baseUrl,
        "/health",
        HealthSchema,
        "GET",
        undefined,
        controller.signal,
        { ignoreAuthEvent: true },
      );
      if (disposed || gen !== healthGen) return;
      latency = Math.max(0, Math.round(performance.now() - started));
      health = next;
    } catch {
      if (disposed || gen !== healthGen) return;
      latency = null;
      health = null;
    } finally {
      clearTimeout(timeout);
      if (healthController === controller) healthController = null;
      if (gen === healthGen) measuring = false;
    }
  }

  async function loadQuotas(refresh = false) {
    if (disposed || !hostHasCapability(host, "launch") || relayBlocked())
      return;
    if (!refresh && (quotaLoading || quotaRefreshing)) return;
    const gen = ++quotaGen;
    quotaController?.abort();
    const controller = new AbortController();
    quotaController = controller;
    if (quotaReport === null) quotaLoading = true;
    else quotaRefreshing = true;
    const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
    try {
      const next = await hostApi(
        baseUrl,
        refresh ? "/agent-quotas?refresh=1" : "/agent-quotas",
        AgentQuotaReportSchema,
        "GET",
        undefined,
        controller.signal,
        { ignoreAuthEvent: true },
      );
      if (disposed || gen !== quotaGen) return;
      quotaReport = next;
      quotaError = "";
    } catch (err: unknown) {
      if (disposed || gen !== quotaGen) return;
      quotaError = errorMessage(err);
    } finally {
      clearTimeout(timeout);
      if (quotaController === controller) quotaController = null;
      if (gen === quotaGen) {
        quotaLoading = false;
        quotaRefreshing = false;
      }
    }
  }

  function scheduleRepoRefresh() {
    if (disposed || repoCoalesceTimer !== undefined) return;
    repoCoalesceTimer = setTimeout(() => {
      repoCoalesceTimer = undefined;
      void refreshRepositories(false);
    }, STREAM_COALESCE_MS);
  }

  const sockets: SocketConnection[] = [];
  sockets.push(
    connect(
      "/ws/sessions",
      (raw) => {
        if (disposed || typeof raw !== "string") return;
        try {
          const event = SessionEventSchema.parse(JSON.parse(raw));
          const previous = sessions;
          sessions = applySessionEvent(sessions, event);
          settled = true;
          if (event.type === "snapshot") {
            void refreshArchived();
          } else if (event.type === "removed") {
            const removed = previous.find((s) => s.id === event.id);
            if (!removed || removed.views.includes("chat")) {
              void refreshArchived();
            }
          } else if (
            event.type !== "forwards" &&
            event.session.views.includes("chat") &&
            (event.type === "created" || event.session.state !== "active")
          ) {
            void refreshArchived();
          }
        } catch {
          // Ignore malformed peer frames.
        }
      },
      (state) => {
        const reconnected =
          state === "connected" && connection === "reconnecting";
        connection = state;
        if (reconnected) {
          void measureHealth();
          void refreshRepositories(false);
          void refreshLaunchConfigs();
        }
      },
      () => undefined,
      { transport, ignoreAuthEvent: true },
    ),
  );

  if (hostHasCapability(initialHost, "workspace")) {
    sockets.push(
      connect(
        "/ws/repositories",
        (raw) => {
          if (disposed || typeof raw !== "string") return;
          try {
            const parsed = RepositoriesEventSchema.safeParse(JSON.parse(raw));
            if (parsed.success) scheduleRepoRefresh();
          } catch {
            // Ignore malformed peer frames.
          }
        },
        (state) => {
          if (state === "connected") scheduleRepoRefresh();
        },
        () => undefined,
        { transport, ignoreAuthEvent: true },
      ),
    );
  }

  sockets.push(
    connect(
      "/ws/settings",
      (raw) => {
        if (disposed || typeof raw !== "string") return;
        try {
          const parsed = SettingsEventSchema.safeParse(JSON.parse(raw));
          if (parsed.success) {
            if (parsed.data.type === "settings") {
              applySettingsValues(parsed.data.settings.values);
            } else {
              applySettingsValues(parsed.data.changes);
            }
          }
        } catch {
          // Ignore malformed peer frames.
        }
      },
      () => undefined,
      () => undefined,
      { transport, ignoreAuthEvent: true },
    ),
  );

  void loadSetup();
  void loadSettings();
  void measureHealth();
  void refreshRepositories(false);
  void refreshLaunchConfigs();

  return {
    get host() {
      return host;
    },
    get baseUrl() {
      return baseUrl;
    },
    get sessions() {
      return sessions;
    },
    get repositories() {
      return repositories;
    },
    get archived() {
      return archived;
    },
    get launchConfigs() {
      return launchConfigs;
    },
    get configIcons() {
      return configIcons;
    },
    get setup() {
      return setup;
    },
    get sessionPins() {
      return sessionPins;
    },
    get homeWorktrees() {
      return homeWorktrees;
    },
    get worktreePins() {
      return worktreePins;
    },
    get connection() {
      return connection;
    },
    get health() {
      return health;
    },
    get latency() {
      return latency;
    },
    get measuring() {
      return measuring;
    },
    get quotaReport() {
      return quotaReport;
    },
    get quotaLoading() {
      return quotaLoading;
    },
    get quotaRefreshing() {
      return quotaRefreshing;
    },
    get quotaError() {
      return quotaError;
    },
    get settled() {
      return settled;
    },
    refreshRepositories,
    refreshArchived,
    refreshLaunchConfigs,
    measureHealth,
    loadQuotas,
    updateHost(next) {
      host = next;
    },
    seedSnapshot() {
      return {
        sessions,
        repositories,
        archived,
        launchConfigs,
        setup,
        sessionPins,
        homeWorktrees,
        worktreePins,
      };
    },
    dispose() {
      disposed = true;
      healthGen++;
      quotaGen++;
      healthController?.abort();
      healthController = null;
      quotaController?.abort();
      quotaController = null;
      if (repoCoalesceTimer !== undefined) {
        clearTimeout(repoCoalesceTimer);
        repoCoalesceTimer = undefined;
      }
      abort.abort();
      for (const s of sockets) s.close();
    },
  };
}
