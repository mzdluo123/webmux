<script lang="ts">
  import { createArchiveSignal } from "../../src/domains/sessions/archive-signal";
  import { createTerminalDrafts } from "../../src/domains/terminal/terminal-draft.svelte";
  import type { AgentQuotas } from "../../src/hooks/settings/agent-quotas.svelte";
  import type { HostHealth } from "../../src/hooks/shared/host-health.svelte";
  import type { SessionList } from "../../src/hooks/sessions/session-list.svelte";
  import { createServerSetup } from "../../src/hooks/shared/server-setup.svelte";
  import { setShell, type Shell } from "../../src/hooks/shared/shell.svelte";
  import type { AgentQuotaReport, Health } from "../../src/contracts/schemas";
  import OverviewStatusStrip from "../../src/components/shared/OverviewStatusStrip.svelte";

  let {
    health = null,
    report = null,
    quotaError = "",
    onrefresh = () => {},
  }: {
    health?: Health | null;
    report?: AgentQuotaReport | null;
    quotaError?: string;
    onrefresh?: (refresh?: boolean) => void;
  } = $props();

  const drafts = createTerminalDrafts();
  const archiveSignal = createArchiveSignal();
  const setup = createServerSetup();
  const sessions: SessionList = {
    sessions: [],
    loading: false,
    ready: true,
    connection: "connected",
    error: "",
    subscribeRemoved: () => () => {},
    close: () => {},
  };
  const hostHealth: HostHealth = {
    get health() {
      return health;
    },
    latency: 18,
    measuring: false,
    p2p: {
      mode: "ws",
      p2pRttMs: null,
      candidateType: "",
      ipFamily: "",
      streams: [],
    },
    measure: async () => {},
    dispose: () => {},
  };
  const agentQuotas: AgentQuotas = {
    get report() {
      return report;
    },
    loading: false,
    refreshing: false,
    get error() {
      return quotaError;
    },
    load: async (refresh?: boolean) => {
      onrefresh(refresh);
    },
    mountOverview: () => () => {},
    dispose: () => {},
  };

  const shell: Shell = {
    drafts,
    setActivePane: () => {},
    sessions,
    archiveSignal,
    setup,
    hostHealth,
    agentQuotas,
    start: () => {},
    rename: () => {},
    close: () => {},
    removeWorktree: () => {},
    chooseHomeWorktrees: () => {},
    repositoryDetails: () => {},
    worktreeDetails: () => {},
    switchBranch: () => {},
    releaseWorktree: () => {},
    branchOperation: () => {},
    forward: () => {},
    addRepository: () => {},
    settingsRepository: undefined,
    openRepositorySettings: () => {},
  };
  setShell(shell);
</script>

<OverviewStatusStrip />
