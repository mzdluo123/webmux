import { m } from "$lib/paraglide/messages.js";
import { api, hostApi } from "../../platform/api";
import { newRequestId } from "../../platform/ids";
import {
  CreateSessionRequestSchema,
  CreateSessionResultSchema,
  type Repository,
  type SessionInfo,
  type Worktree,
} from "../../contracts/schemas";
import { defaultWorktree, selectableWorktree } from "./new-session-defaults";

/** Where a login shell starts. */
export type ShellLocation =
  | { kind: "session"; session: Pick<SessionInfo, "cwd" | "workspace"> }
  | { kind: "worktree"; repositoryId: string; worktreeId: string }
  | { kind: "default" };

/** The page the quick terminal is asked for on. */
export type QuickTerminalPage =
  /** `missing`: the server has no such session, so none will be read. */
  | {
      kind: "session";
      session?: SessionInfo;
      missing?: boolean;
      full: boolean;
    }
  | { kind: "git"; repositoryId: string; worktreeId?: string }
  | { kind: "home"; choice: string | null; worktreeId: string | null }
  | { kind: "other" };

export type QuickTerminalPlan =
  | { kind: "split" }
  /** `label` names a worktree; `full` marks a session page without room. */
  | { kind: "open"; location: ShellLocation; label?: string; full?: boolean }
  | { kind: "blocked"; reason: "loading" }
  | { kind: "blocked"; reason: "worktree"; label: string };

/** The one place that decides what the quick terminal does on a page. */
export function resolveQuickTerminal(input: {
  page: QuickTerminalPage;
  repositories: readonly Repository[];
  /** A repository read has finished; an absent repository is really gone. */
  settled: boolean;
}): QuickTerminalPlan {
  const { page, repositories, settled } = input;
  const fallback = { kind: "open", location: { kind: "default" } } as const;
  if (page.kind === "session") {
    if (!page.session)
      return page.missing ? fallback : { kind: "blocked", reason: "loading" };
    if (!page.full) return { kind: "split" };
    return {
      kind: "open",
      location: { kind: "session", session: page.session },
      full: true,
    };
  }
  if (page.kind === "other") return fallback;
  const repositoryId = page.kind === "git" ? page.repositoryId : page.choice;
  if (
    !repositoryId ||
    (page.kind === "home" && /^(all|direct)$/.test(repositoryId))
  )
    return fallback;
  const repository = repositories.find((item) => item.id === repositoryId);
  if (!repository) {
    if (!settled) return { kind: "blocked", reason: "loading" };
    // The home page drops a remembered repository that is gone; a Git
    // address still names it.
    return page.kind === "home"
      ? fallback
      : { kind: "blocked", reason: "worktree", label: repositoryId };
  }
  const named = repository.worktrees.find(
    (tree) => tree.id === page.worktreeId,
  );
  if (page.kind === "git" && page.worktreeId && !named)
    return settled
      ? { kind: "blocked", reason: "worktree", label: repository.name }
      : { kind: "blocked", reason: "loading" };
  return openWorktree(repository, named);
}

/** Opens in a worktree, or in the repository's default one. */
export function openWorktree(
  repository: Repository,
  worktree = defaultWorktree(repository),
): Extract<QuickTerminalPlan, { kind: "open" | "blocked" }> {
  if (
    repository.availability !== "available" ||
    !worktree ||
    !selectableWorktree(worktree)
  )
    return {
      kind: "blocked",
      reason: "worktree",
      label: worktree ? shellLabel(repository, worktree) : repository.name,
    };
  return {
    kind: "open",
    location: {
      kind: "worktree",
      repositoryId: repository.id,
      worktreeId: worktree.id,
    },
    label: shellLabel(repository, worktree),
  };
}

function shellLabel(repository: Repository, tree: Worktree) {
  const ref =
    tree.branch || tree.head?.slice(0, 12) || m.s3_worktree_no_commits();
  return `${repository.name} · ${ref}`;
}

/** Why nothing can be opened. */
export function quickTerminalBlocked(
  plan: Extract<QuickTerminalPlan, { kind: "blocked" }>,
) {
  return plan.reason === "loading"
    ? m.quick_terminal_blocked_loading()
    : m.quick_terminal_blocked_worktree({ location: plan.label });
}

/** The button's tooltip: where the terminal opens, or why it cannot. */
export function quickTerminalHint(
  plan: QuickTerminalPlan,
  defaultCwd: string,
  shortcut: string,
) {
  if (plan.kind === "blocked") return quickTerminalBlocked(plan);
  if (plan.kind === "split") return m.quick_terminal_hint_split({ shortcut });
  if (plan.full) return m.quick_terminal_hint_full({ shortcut });
  return m.quick_terminal_hint_open({
    location: plan.label ?? defaultCwd,
    shortcut,
  });
}

/**
 * Starts the server's default login shell. The remembered launch and the
 * recent directories belong to the new-session dialog and stay as they are.
 */
export async function createShellSession(
  location: ShellLocation,
  baseUrl?: string | null,
): Promise<SessionInfo> {
  const reference =
    location.kind === "session" ? location.session.workspace : location;
  const body = {
    clientRequestId: newRequestId(),
    ...(location.kind === "session" ? { cwd: location.session.cwd } : {}),
    ...(reference && "worktreeId" in reference
      ? {
          workspace: {
            repositoryId: reference.repositoryId,
            worktreeId: reference.worktreeId,
          },
        }
      : {}),
  };
  const { session } = baseUrl
    ? await hostApi(
        baseUrl,
        "/sessions",
        CreateSessionResultSchema,
        "POST",
        body,
        undefined,
        { bodySchema: CreateSessionRequestSchema, ignoreAuthEvent: true },
      )
    : await api(
        "/sessions",
        CreateSessionResultSchema,
        "POST",
        body,
        undefined,
        CreateSessionRequestSchema,
      );
  return session;
}
