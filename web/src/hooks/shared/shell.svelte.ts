import { getContext, setContext } from "svelte";
import { z } from "zod";
import { m } from "$lib/paraglide/messages.js";
import { navigate, store, stored } from "../../platform/api";
import { hostRoutePath } from "../../platform/host-path";
import { buildGitRouteHref, type GitRouteTarget } from "./route";
import type { ArchiveSignal } from "../../domains/sessions/archive-signal";
import type { BranchOperation } from "../../domains/workspace/branch-actions";
import type { Archived } from "../sessions/archived.svelte";
import type { LaunchConfigs } from "../settings/launch-configs.svelte";
import type { AgentQuotas } from "../settings/agent-quotas.svelte";
import type { Repositories } from "../workspace/repositories.svelte";
import type { ServerSetup } from "./server-setup.svelte";
import type { HostHealth } from "./host-health.svelte";
import type { SessionList } from "../sessions/session-list.svelte";
import type { LaunchEntry } from "../../domains/sessions/new-session-defaults";
import type { QuickTerminalPlan } from "../../domains/sessions/quick-terminal";
import type {
  ArchivedSession,
  AgentQuotaReport,
  Health,
  HomeWorktrees,
  HostSummary,
  LaunchConfigSummary,
  Repository,
  SessionInfo,
  Worktree,
  WorktreePins,
} from "../../contracts/schemas";
import type { HomeSetup } from "../../domains/workspace/home-cache";
import type { Connection } from "../../platform/ws-contracts";
import { hostCatalog, selectHostPath } from "./hosts.svelte";
import type { TerminalDrafts } from "../../domains/terminal/terminal-draft.svelte";

// Sidebar size and the route context shared by the app shell and session pages.
// Width and collapse survive reloads.

/** The sections of the repository panel. */
export type RepositoryTab = "overview" | "worktrees" | "branches" | "remotes";
type QuickStartFocusReason = "explicit" | "auto";
const CollapsedSchema = z.enum(["true", "false"]);

let collapsed = $state(
  CollapsedSchema.safeParse(stored("sidebarCollapsed")).data === "true",
);
/** The full sidebar's width bounds in CSS pixels. */
export const sidebarWidthMin = 256;
export const sidebarWidthMax = 480;
const sidebarWidthDefault = 288;
function clampWidth(width: number) {
  return Math.round(
    Math.max(sidebarWidthMin, Math.min(sidebarWidthMax, width)),
  );
}
// stored() answers "" for a missing key; only a saved pixel width counts.
const storedWidth = z
  .string()
  .regex(/^\d{1,4}$/)
  .transform(Number)
  .safeParse(stored("sidebarWidth")).data;
let width = $state(
  storedWidth === undefined ? sidebarWidthDefault : clampWidth(storedWidth),
);
let drawerOpen = $state(false);
let quickStartFocusReason = $state<QuickStartFocusReason | null>(null);

export const shellUi = {
  get collapsed() {
    return collapsed;
  },
  setCollapsed(next: boolean) {
    collapsed = next;
    store("sidebarCollapsed", String(next));
  },
  get width() {
    return width;
  },
  /** Sets the full sidebar's width, kept within its bounds. */
  setWidth(next: number) {
    width = clampWidth(next);
    store("sidebarWidth", String(width));
  },
  get drawerOpen() {
    return drawerOpen;
  },
  set drawerOpen(next: boolean) {
    drawerOpen = next;
  },
  get quickStartFocusReason() {
    return quickStartFocusReason;
  },
  requestQuickStartFocus(reason: QuickStartFocusReason = "explicit") {
    quickStartFocusReason = reason;
  },
  consumeQuickStartFocus() {
    const reason = quickStartFocusReason;
    quickStartFocusReason = null;
    return reason;
  },
};

/** One online host's live sidebar/status state for unified multi-host views. */
export interface HostSidebarSource {
  readonly host: HostSummary;
  readonly isActive: boolean;
  readonly baseUrl: string | null;
  readonly sessions: readonly SessionInfo[];
  readonly repositories: readonly Repository[];
  readonly archived: readonly ArchivedSession[];
  readonly launchConfigs: readonly LaunchConfigSummary[];
  readonly configIcons: ReadonlyMap<string, string>;
  readonly setup: HomeSetup | null;
  readonly sessionPins: readonly string[];
  readonly homeWorktrees: HomeWorktrees;
  readonly worktreePins: WorktreePins;
  readonly connection: Connection;
  readonly health: Health | null;
  readonly latency: number | null;
  readonly measuring: boolean;
  readonly quotaReport: AgentQuotaReport | null;
  readonly quotaLoading: boolean;
  readonly quotaRefreshing: boolean;
  readonly quotaError: string;
  readonly settled: boolean;
}

/** The focused pane of the open session page, as the shell sees it. */
export interface SplitPane {
  /** Its session; undefined until the page has read it. */
  readonly source: SessionInfo | undefined;
  /** The server has no such session. */
  readonly missing: boolean;
  /** The page has no room for another pane. */
  readonly full: boolean;
  readonly busy: boolean;
  /** Starts a login shell beside this pane. */
  split(): void;
}

/** One action that starts a login shell where the user is. */
export interface QuickTerminal {
  /** What `run` does on this page. */
  readonly plan: QuickTerminalPlan;
  readonly busy: boolean;
  run(): void;
  /** Opens a full page in a worktree, or in the repository's default one. */
  openAt(
    repository: Repository,
    worktreeId?: string,
    hostId?: string | null,
  ): void;
}

/** The shell's shared data and the actions its sidebar and pages offer. */
export interface Shell {
  readonly drafts: TerminalDrafts;
  readonly activeChat?: SessionInfo;
  /** Reports a page's focused pane; an empty ID withdraws that `pane`. */
  setActivePane(id: string, pane?: SplitPane): void;
  readonly quickTerminal: QuickTerminal;
  readonly sessions: SessionList;
  readonly repositories?: Repositories;
  readonly archived?: Archived;
  /** The user archived a session from the shell; open pages may leave it. */
  readonly archiveSignal: ArchiveSignal;
  readonly setup: ServerSetup;
  readonly hostHealth: HostHealth;
  readonly launchConfigs?: LaunchConfigs;
  readonly agentQuotas?: AgentQuotas;
  /** Ordered live snapshots for every online host (single entry in single-host mode). */
  readonly hostSources: readonly HostSidebarSource[];
  readonly activeHostId: string;
  /** Refreshes repositories across the active host and all online peer hosts. */
  refreshAllRepositories(force?: boolean): Promise<void>;
  /** Refreshes archived records for a specific host (active or peer). */
  refreshHostArchived(hostId: string): Promise<void>;
  /** Measures health across all online hosts (used by the multi-host status popover). */
  measureAllHostHealth(): Promise<void>;
  /** Loads agent quotas across all online hosts. */
  loadAllAgentQuotas(refresh?: boolean): Promise<void>;
  /** Opens the new-session dialog, optionally at a contextual entry or target host. */
  start(entry?: LaunchEntry, hostId?: string | null): void;
  /** Opens the shared rename dialog for a live session (on active or peer host). */
  rename(session: SessionInfo, hostId?: string | null): void;
  /** Opens the shared close, archive or remove dialog for a session (on active or peer host). */
  close(session: SessionInfo, hostId?: string | null): void;
  /** Switches to a host and selects a repository/worktree scope on its home page. */
  selectHostScope(
    hostId: string | null,
    scope: string,
    worktreeId?: string,
  ): void;
  /** Runs a workspace action on a repository/worktree belonging to hostId. */
  runHostWorkspaceAction(
    hostId: string | null | undefined,
    action: () => void,
  ): void;
  /**
   * Opens the shared worktree removal confirmation dialog. `forgetRecords`
   * are archived records the caller deletes with the worktree; `onremoved`
   * runs after a successful removal, before the dialog closes.
   */
  removeWorktree(
    worktree: Worktree,
    options?: {
      onremoved?: () => void;
      forgetRecords?: readonly ArchivedSession[];
    },
  ): void;
  /** Opens the choice of which worktrees a repository's home page lists. */
  chooseHomeWorktrees(repository: Repository): void;
  /**
   * Opens a repository's panel at a section (the overview by default) and
   * reads the repositories again, as the home page does.
   */
  repositoryDetails(repository: Repository, tab?: RepositoryTab): void;
  /** Opens a worktree's details outside the repository panel. */
  worktreeDetails(worktree: Worktree): void;
  /**
   * Opens the switch of a worktree's branch outside the repository panel,
   * which shows the same flow as one of its subviews.
   */
  switchBranch(
    worktree: Worktree,
    initial?:
      | string
      | {
          branch?: string;
          mode?: "existing" | "new";
          startPoint?: string;
        },
  ): void;
  /** Opens the shared release preview of an archived record's worktree. */
  releaseWorktree(worktree: Worktree): void;
  /**
   * Opens a branch operation (fast-forward, push, delete) outside the
   * repository panel, which shows the same flow as one of its subviews.
   */
  branchOperation(repositoryId: string, operation: BranchOperation): void;
  /** Opens the port-forwarding dialog. */
  forward(): void;
  /** Opens the add-repository dialog. */
  addRepository(): void;
  /**
   * The repository the home view is narrowed to (or the only one), whose
   * settings the sidebar footer opens; undefined elsewhere.
   */
  readonly settingsRepository: Repository | undefined;
  /** Opens the settings of `settingsRepository`. */
  openRepositorySettings(repository: Repository): void;
}

const key = Symbol("shell");
export function setShell(shell: Shell) {
  setContext(key, shell);
}
/** The shell, or undefined for a page rendered outside it (pop-outs, tests). */
export function findShell(): Shell | undefined {
  return getContext<Shell | undefined>(key);
}
export function getShell(): Shell {
  const shell = getContext<Shell | undefined>(key);
  if (!shell) throw new Error(m.s1_page_requires_app_shell());
  return shell;
}

/** Opens a session from the sidebar or a home card; the mode stays. */
export function openSession(session: Pick<SessionInfo, "id">) {
  drawerOpen = false;
  navigate(`/s/${session.id}`);
}

/** Opens a session on a specific aggregated host, switching hosts when needed. */
export function openHostSession(
  hostId: string | null | undefined,
  session: Pick<SessionInfo, "id">,
) {
  drawerOpen = false;
  if (hostId && hostId !== hostCatalog.activeId) {
    selectHostPath(hostId, `/s/${session.id}`);
    return;
  }
  navigate(`/s/${session.id}`);
}

/** Opens a page of the shell (a home page or a scope) and closes the drawer. */
export function openPage(path: string) {
  drawerOpen = false;
  const target = new URL(hostRoutePath(path), location.origin);
  if (
    location.pathname === target.pathname &&
    location.search === target.search &&
    location.hash === target.hash
  )
    return;
  navigate(path);
}

/** Opens a path on a specific aggregated host, switching hosts when needed. */
export function openHostPage(hostId: string | null | undefined, path: string) {
  drawerOpen = false;
  if (hostId && hostId !== hostCatalog.activeId) {
    selectHostPath(hostId, path);
    return;
  }
  openPage(path);
}

/** Opens the standalone `/git` workbench for a repository or worktree. */
export function openGitWorkbench(
  target: GitRouteTarget,
  hostId?: string | null,
) {
  openHostPage(hostId, buildGitRouteHref(target));
}
