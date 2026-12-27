import type { BranchOperation } from "../domains/workspace/branch-actions";
import { createArchiveSignal } from "../domains/sessions/archive-signal";
import { sessionRuntime } from "../domains/sessions/session-runtime";
import {
  resolveLaunchScope,
  type LaunchEntry,
  type LaunchScope,
} from "../domains/sessions/new-session-defaults";
import type { Route } from "../hooks/shared/route";
import type {
  ArchivedSession,
  Repository,
  SessionInfo,
  Worktree,
} from "../contracts/schemas";
import {
  openPage,
  shellUi,
  type RepositoryTab,
  type Shell,
  type SplitPane,
} from "../hooks/shared/shell.svelte";
import { createQuickTerminal } from "../hooks/shared/quick-terminal.svelte";
import { selectHostPath } from "../hooks/shared/hosts.svelte";
import { workbenchLayout } from "../domains/workspace/workbench-layout.svelte";
import type { TerminalDrafts } from "../domains/terminal/terminal-draft.svelte";
import type { ShellHostFleet } from "./shell-host-fleet.svelte";

export interface ShellDialogState {
  creating: {
    entry?: LaunchEntry;
    scope?: LaunchScope;
    hostId?: string | null;
  } | null;
  renaming: { session: SessionInfo; hostId?: string | null } | null;
  closing: { session: SessionInfo; hostId?: string | null } | null;
  removingWorktree: {
    worktree: Worktree;
    onremoved?: () => void;
    forgetRecords?: readonly ArchivedSession[];
  } | null;
  choosingHome: Repository | null;
  viewingRepository: { repository: Repository; tab: RepositoryTab } | null;
  viewingWorktree: Worktree | null;
  switchingBranch: {
    worktree: Worktree;
    initialBranch?: string;
    initialMode?: "existing" | "new";
    initialStartPoint?: string;
  } | null;
  releasingWorktree: Worktree | null;
  operating: { repositoryId: string; operation: BranchOperation } | null;
  forwarding: boolean | string;
  adding: boolean | string;
  configuring: Repository | null;
}

/** Builds the Shell context object and mutable dialog targets for AppShell. */
export function createShellController(options: {
  drafts: TerminalDrafts;
  fleet: ShellHostFleet;
  route: () => Extract<
    Route,
    { name: "sessions" | "terminal" | "handoff" | "git" }
  >;
  onPendingHostAction: (hostId: string, run: () => void) => void;
  /** Reports a shell action that failed outside any dialog. */
  onNotice: (message: string) => void;
}) {
  const { drafts, fleet, route, onPendingHostAction } = options;
  const archiveSignal = createArchiveSignal();
  let activePane = $state("");
  let splitPane = $state.raw<SplitPane>();
  const quickTerminal = createQuickTerminal({
    route,
    pane: () => splitPane,
    repositories: () => fleet.active.repositories,
    hostSources: () => fleet.hostSources,
    activeHostId: () => fleet.activeHostId,
    refreshRepositories: () => void fleet.refreshAllRepositories(true),
    notify: options.onNotice,
  });

  const dialogs = $state<ShellDialogState>({
    creating: null,
    renaming: null,
    closing: null,
    removingWorktree: null,
    choosingHome: null,
    viewingRepository: null,
    viewingWorktree: null,
    switchingBranch: null,
    releasingWorktree: null,
    operating: null,
    forwarding: false,
    adding: false,
    configuring: null,
  });

  const settingsRepository = $derived.by(() => {
    const currentRoute = route();
    const setup = fleet.active.setup;
    const repositories = fleet.active.repositories;
    if (currentRoute.name !== "sessions" || !setup.value.registryReady) {
      return undefined;
    }
    return (
      repositories?.list.find((repo) => repo.id === repositories.choice) ??
      ((repositories?.choice ?? "all") === "all" &&
      repositories?.list.length === 1
        ? repositories.list[0]
        : undefined)
    );
  });

  const activeSessionId = $derived.by(() => {
    const currentRoute = route();
    return currentRoute.name === "terminal"
      ? activePane || currentRoute.id
      : "";
  });

  const activeChat = $derived.by(() => {
    const currentRoute = route();
    if (currentRoute.name !== "terminal") return undefined;
    return fleet.active.sessions.sessions.find(
      (session) =>
        session.id === activePane &&
        sessionRuntime(session).capabilities.promptQueue,
    );
  });

  const shell: Shell = {
    drafts,
    get activeChat() {
      return activeChat;
    },
    setActivePane(id, pane) {
      // Cached pages take over in tree order: the page being left may
      // report after its successor.
      if (!id && pane && pane !== splitPane) return;
      activePane = id;
      splitPane = pane;
    },
    quickTerminal,
    get sessions() {
      return fleet.active.sessions;
    },
    get repositories() {
      return fleet.active.repositories;
    },
    get archived() {
      return fleet.active.archived;
    },
    archiveSignal,
    get setup() {
      return fleet.active.setup;
    },
    get hostHealth() {
      return fleet.active.hostHealth;
    },
    get launchConfigs() {
      return fleet.active.launchConfigs;
    },
    get agentQuotas() {
      return fleet.active.agentQuotas;
    },
    get hostSources() {
      return fleet.hostSources;
    },
    get activeHostId() {
      return fleet.activeHostId;
    },
    refreshAllRepositories: (force) => fleet.refreshAllRepositories(force),
    refreshHostArchived: (hostId) => fleet.refreshHostArchived(hostId),
    measureAllHostHealth: () => fleet.measureAllHostHealth(),
    loadAllAgentQuotas: (refresh) => fleet.loadAllAgentQuotas(refresh),
    start(entry, hostId) {
      shellUi.drawerOpen = false;
      const targetHostId = hostId ?? fleet.activeHostId;
      const targetSource = fleet.hostSources.find(
        (source) => source.host.id === targetHostId,
      );
      const repositories = fleet.active.repositories;
      const launchConfigs = fleet.active.launchConfigs;
      const targetRepos =
        targetHostId === fleet.activeHostId
          ? repositories?.list
          : targetSource?.repositories;
      dialogs.creating = {
        entry,
        hostId: targetHostId,
        scope: targetRepos
          ? resolveLaunchScope({
              entry,
              home: route().name === "sessions",
              choice:
                targetHostId === fleet.activeHostId
                  ? (repositories?.choice ?? null)
                  : "all",
              worktreeId:
                targetHostId === fleet.activeHostId
                  ? (repositories?.worktree ?? null)
                  : null,
              repositories: targetRepos,
            })
          : undefined,
      };
      if (targetHostId === fleet.activeHostId) {
        if (launchConfigs) void launchConfigs.load();
        if (repositories) void repositories.refresh();
      } else {
        void fleet.refreshAllRepositories();
      }
    },
    rename(session, hostId) {
      shellUi.drawerOpen = false;
      dialogs.renaming = { session, hostId: hostId ?? fleet.activeHostId };
    },
    close(session, hostId) {
      shellUi.drawerOpen = false;
      dialogs.closing = { session, hostId: hostId ?? fleet.activeHostId };
    },
    selectHostScope(hostId, nextScope, worktreeId) {
      const targetHost = hostId ?? fleet.activeHostId;
      workbenchLayout.queueFilter = "all";
      workbenchLayout.queueView = "queue";
      if (targetHost !== fleet.activeHostId) {
        onPendingHostAction(targetHost, () => {
          fleet.active.repositories?.select(nextScope, worktreeId);
        });
        selectHostPath(targetHost, "/");
        return;
      }
      fleet.active.repositories?.select(nextScope, worktreeId);
      openPage("/");
    },
    runHostWorkspaceAction(hostId, action) {
      const targetHost = hostId ?? fleet.activeHostId;
      if (targetHost !== fleet.activeHostId) {
        onPendingHostAction(targetHost, action);
        selectHostPath(targetHost, "/");
        return;
      }
      action();
    },
    removeWorktree(worktree, opts) {
      shellUi.drawerOpen = false;
      dialogs.removingWorktree = { worktree, ...opts };
    },
    chooseHomeWorktrees(repository) {
      shellUi.drawerOpen = false;
      dialogs.choosingHome = repository;
      if (fleet.active.repositories) void fleet.active.repositories.refresh();
    },
    repositoryDetails(repository, tab = "overview") {
      shellUi.drawerOpen = false;
      dialogs.viewingRepository = { repository, tab };
      if (fleet.active.repositories) void fleet.active.repositories.refresh();
    },
    worktreeDetails(worktree) {
      shellUi.drawerOpen = false;
      dialogs.viewingWorktree = worktree;
      if (fleet.active.repositories) void fleet.active.repositories.refresh();
    },
    switchBranch(worktree, initial) {
      shellUi.drawerOpen = false;
      if (typeof initial === "string" || initial === undefined) {
        dialogs.switchingBranch = { worktree, initialBranch: initial };
      } else {
        dialogs.switchingBranch = {
          worktree,
          initialBranch: initial.branch,
          initialMode: initial.mode,
          initialStartPoint: initial.startPoint,
        };
      }
    },
    releaseWorktree(worktree) {
      shellUi.drawerOpen = false;
      dialogs.releasingWorktree = worktree;
    },
    branchOperation(repositoryId, operation) {
      shellUi.drawerOpen = false;
      dialogs.operating = { repositoryId, operation };
    },
    forward() {
      shellUi.drawerOpen = false;
      dialogs.forwarding = true;
    },
    addRepository() {
      shellUi.drawerOpen = false;
      dialogs.adding = true;
    },
    get settingsRepository() {
      return settingsRepository;
    },
    openRepositorySettings(repository) {
      shellUi.drawerOpen = false;
      dialogs.configuring = repository;
    },
  };

  return {
    shell,
    dialogs,
    get activeSessionId() {
      return activeSessionId;
    },
  };
}
