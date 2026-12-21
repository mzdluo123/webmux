import { untrack } from "svelte";
import { SvelteMap } from "svelte/reactivity";
import type { HostSummary } from "../contracts/schemas";
import { sessionPins } from "../domains/sessions/session-pins.svelte";
import type { TerminalDrafts } from "../domains/terminal/terminal-draft.svelte";
import { hostCatalog } from "../hooks/shared/hosts.svelte";
import {
  createPeerHostsPool,
  type PeerHostSeed,
} from "../hooks/shared/peer-hosts.svelte";
import type { HostSidebarSource } from "../hooks/shared/shell.svelte";
import { featureContributions } from "./registry.svelte";
import {
  createShellSessionResources,
  type ShellSessionResources,
} from "./shell-resources";

function fallbackLocalHost(activeId: string, hostname: string): HostSummary {
  return {
    id: activeId,
    name: hostname || activeId,
    platform: "",
    baseUrl: "",
    local: true,
    online: true,
    sessionCount: 0,
    attentionCount: 0,
  };
}

function captureActiveSeed(resources: ShellSessionResources): PeerHostSeed {
  const workspace = featureContributions.entries.workspace;
  return {
    sessions: resources.sessions.sessions,
    repositories: resources.repositories?.list,
    archived: resources.archived?.records,
    launchConfigs:
      resources.launchConfigs?.state.status === "ready"
        ? resources.launchConfigs.state.configs
        : undefined,
    setup: resources.setup.settled ? resources.setup.value : null,
    sessionPins: sessionPins
      .ordered(resources.sessions.sessions)
      .map((session) => session.id),
    homeWorktrees: workspace?.homeWorktrees.value,
    worktreePins: workspace?.worktreePins.value,
  };
}

export interface ShellHostFleet {
  readonly active: ShellSessionResources;
  readonly activeHostId: string;
  readonly hostSources: readonly HostSidebarSource[];
  syncHost(activeId: string, hosts: readonly HostSummary[]): void;
  refreshAllRepositories(force?: boolean): Promise<void>;
  refreshHostArchived(hostId: string): Promise<void>;
  measureAllHostHealth(): Promise<void>;
  loadAllAgentQuotas(refresh?: boolean): Promise<void>;
  dispose(): void;
}

/**
 * Keeps the active host's full ShellSessionResources alongside live peer-host
 * feeds so the unified sidebar stays mounted and populated across host switches.
 */
export function createShellHostFleet(
  drafts: TerminalDrafts,
  currentSession: () => string | undefined,
): ShellHostFleet {
  const peers = createPeerHostsPool();
  let currentHostId = $state(untrack(() => hostCatalog.activeId));
  let active = $state.raw<ShellSessionResources>(
    createShellSessionResources(drafts, currentSession, currentHostId),
  );
  let disposed = false;

  const activeConfigIcons = $derived(
    featureContributions.entries.launch &&
      active.launchConfigs?.state.status === "ready"
      ? new SvelteMap(
          active.launchConfigs.state.configs.map((config) => [
            config.id,
            config.icon ?? "",
          ]),
        )
      : new SvelteMap<string, string>(),
  );

  function buildActiveSource(host: HostSummary): HostSidebarSource {
    const workspace = featureContributions.entries.workspace;
    return {
      host,
      isActive: true,
      baseUrl: host.local ? null : host.baseUrl || `/hosts/${host.id}`,
      sessions: active.sessions.sessions,
      repositories: active.repositories?.list ?? [],
      archived: active.archived?.records ?? [],
      launchConfigs:
        active.launchConfigs?.state.status === "ready"
          ? active.launchConfigs.state.configs
          : [],
      configIcons: activeConfigIcons,
      setup: active.setup.settled ? active.setup.value : null,
      sessionPins: sessionPins
        .ordered(active.sessions.sessions)
        .map((session) => session.id),
      homeWorktrees: workspace?.homeWorktrees.value ?? {},
      worktreePins: workspace?.worktreePins.value ?? {},
      connection: active.sessions.connection,
      health: active.hostHealth.health,
      latency: active.hostHealth.latency,
      measuring: active.hostHealth.measuring,
      quotaReport: active.agentQuotas?.report ?? null,
      quotaLoading: active.agentQuotas?.loading ?? false,
      quotaRefreshing: active.agentQuotas?.refreshing ?? false,
      quotaError: active.agentQuotas?.error ?? "",
      settled:
        active.sessions.ready ||
        Boolean(
          active.repositories?.settled || active.repositories?.list.length,
        ),
    };
  }

  const hostSources = $derived.by<HostSidebarSource[]>(() => {
    const catalog = hostCatalog.hosts;
    const activeId = currentHostId;
    if (catalog.length <= 1) {
      const host =
        catalog.find((item) => item.id === activeId) ??
        catalog[0] ??
        fallbackLocalHost(activeId, active.setup.value.hostname);
      return [buildActiveSource(host)];
    }
    const list: HostSidebarSource[] = [];
    for (const host of catalog) {
      if (host.id === activeId) {
        if (host.online) list.push(buildActiveSource(host));
        continue;
      }
      if (!host.online) continue;
      const peer = peers.get(host.id);
      if (peer) {
        list.push({
          host,
          isActive: false,
          baseUrl: peer.baseUrl,
          sessions: peer.sessions,
          repositories: peer.repositories,
          archived: peer.archived,
          launchConfigs: peer.launchConfigs,
          configIcons: peer.configIcons,
          setup: peer.setup,
          sessionPins: peer.sessionPins,
          homeWorktrees: peer.homeWorktrees,
          worktreePins: peer.worktreePins,
          connection: peer.connection,
          health: peer.health,
          latency: peer.latency,
          measuring: peer.measuring,
          quotaReport: peer.quotaReport,
          quotaLoading: peer.quotaLoading,
          quotaRefreshing: peer.quotaRefreshing,
          quotaError: peer.quotaError,
          settled: peer.settled,
        });
      }
    }
    if (list.length === 0) {
      const host =
        catalog.find((item) => item.id === activeId) ??
        fallbackLocalHost(activeId, active.setup.value.hostname);
      list.push(buildActiveSource(host));
    }
    return list;
  });

  function syncHost(activeId: string, hosts: readonly HostSummary[]) {
    if (disposed) return;
    if (activeId !== currentHostId) {
      const outgoing = {
        hostId: currentHostId,
        seed: captureActiveSeed(active),
      };
      const previous = active;
      currentHostId = activeId;
      // Dispose the previous active host's streams before connecting the next
      // active host so global registries stay clean.
      previous.dispose();
      active = createShellSessionResources(drafts, currentSession, activeId);
      peers.sync(hosts, activeId, outgoing);
      return;
    }
    peers.sync(hosts, activeId);
  }

  return {
    get active() {
      return active;
    },
    get activeHostId() {
      return currentHostId;
    },
    get hostSources() {
      return hostSources;
    },
    syncHost,
    async refreshAllRepositories(force = false) {
      await Promise.all([
        active.repositories?.refresh(force),
        peers.refreshRepositories(undefined, force),
      ]);
    },
    async refreshHostArchived(hostId: string) {
      if (hostId === currentHostId) {
        await active.archived?.refresh();
        return;
      }
      await peers.get(hostId)?.refreshArchived();
    },
    async measureAllHostHealth() {
      await Promise.all([
        active.hostHealth.measure(),
        peers.measureAllHealth(),
      ]);
    },
    async loadAllAgentQuotas(refresh = false) {
      await Promise.all([
        active.agentQuotas?.load(refresh),
        peers.loadAllQuotas(refresh),
      ]);
    },
    dispose() {
      disposed = true;
      peers.dispose();
      active.dispose();
    },
  };
}
