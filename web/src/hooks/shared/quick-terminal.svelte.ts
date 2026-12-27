import { m } from "$lib/paraglide/messages.js";
import {
  createShellSession,
  openWorktree,
  quickTerminalBlocked,
  resolveQuickTerminal,
  type QuickTerminalPage,
  type ShellLocation,
} from "../../domains/sessions/quick-terminal";
import type { Repository, SessionInfo } from "../../contracts/schemas";
import { APIError } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import type { Repositories } from "../workspace/repositories.svelte";
import { globalShortcut } from "./global-shortcut";
import { hostCatalog } from "./hosts.svelte";
import type { Route } from "./route";
import {
  openHostSession,
  shellUi,
  type HostSidebarSource,
  type QuickTerminal,
  type SplitPane,
} from "./shell.svelte";

export const quickTerminalShortcut = globalShortcut("j");

/** Starts a login shell where the user is, without a dialog. */
export function createQuickTerminal(options: {
  route: () => Route;
  /** The active session page's focused pane; undefined elsewhere. */
  pane: () => SplitPane | undefined;
  repositories: () => Repositories | undefined;
  hostSources: () => readonly HostSidebarSource[];
  activeHostId: () => string;
  refreshRepositories: () => void;
  /** Shows why nothing opened; "" clears it. */
  notify: (message: string) => void;
}): QuickTerminal {
  let opening = $state(false);

  function currentPage(): QuickTerminalPage {
    const route = options.route();
    if (route.name === "terminal") {
      const pane = options.pane();
      return {
        kind: "session",
        session: pane?.source,
        missing: pane?.missing,
        full: !!pane?.full,
      };
    }
    if (route.name === "git")
      return {
        kind: "git",
        repositoryId: route.repositoryId,
        worktreeId: route.worktreeId,
      };
    const repositories = options.repositories();
    return route.name === "sessions"
      ? {
          kind: "home",
          choice: repositories?.choice ?? null,
          worktreeId: repositories?.worktree ?? null,
        }
      : { kind: "other" };
  }

  const plan = $derived.by(() => {
    const repositories = options.repositories();
    return resolveQuickTerminal({
      page: currentPage(),
      repositories: repositories?.list ?? [],
      settled: repositories?.initialSettled ?? true,
    });
  });
  const busy = $derived(opening || !!options.pane()?.busy);

  async function open(location: ShellLocation, hostId?: string | null) {
    opening = true;
    options.notify("");
    const target =
      hostId && hostId !== options.activeHostId() ? hostId : undefined;
    const here = () => `${hostCatalog.activeId} ${window.location.pathname}`;
    const origin = here();
    try {
      let baseUrl: string | null = null;
      if (target) {
        const source = options
          .hostSources()
          .find((item) => item.host.id === target);
        if (!source?.baseUrl) throw new Error(m.quick_terminal_host_offline());
        baseUrl = source.baseUrl;
      }
      const session: SessionInfo = await createShellSession(location, baseUrl);
      // Someone who moved on keeps their page; the list shows the session.
      if (here() === origin) openHostSession(target, session);
    } catch (error) {
      // The server found the worktree gone before the list did.
      if (error instanceof APIError && error.status === 409)
        options.refreshRepositories();
      options.notify(m.quick_terminal_failed({ error: errorMessage(error) }));
    } finally {
      opening = false;
    }
  }

  return {
    get plan() {
      return plan;
    },
    get busy() {
      return busy;
    },
    run() {
      if (busy) return;
      if (plan.kind === "blocked") {
        options.notify(quickTerminalBlocked(plan));
        return;
      }
      shellUi.drawerOpen = false;
      if (plan.kind === "split") options.pane()?.split();
      else void open(plan.location);
    },
    openAt(repository: Repository, worktreeId, hostId) {
      if (busy) return;
      const target = openWorktree(
        repository,
        worktreeId
          ? repository.worktrees.find((tree) => tree.id === worktreeId)
          : undefined,
      );
      shellUi.drawerOpen = false;
      if (target.kind === "blocked")
        options.notify(quickTerminalBlocked(target));
      else void open(target.location, hostId);
    },
  };
}
