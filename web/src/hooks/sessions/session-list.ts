import { m } from "$lib/paraglide/messages.js";
import {
  matchesArchivedQuery,
  placeArchived,
  repositoryRecords,
} from "../../domains/sessions/archived";
import {
  homeLayout,
  worktreeTitle,
} from "../../domains/workspace/home-worktrees";
import type {
  ArchivedSession,
  Repository,
  SessionInfo,
  Worktree,
} from "../../contracts/schemas";
import { matchesSessionQuery } from "../../domains/sessions/session-location";
import {
  matchesStatusFilter,
  type StatusFilter,
} from "../../domains/sessions/session-status";

function indexRepositories(repositories: readonly Repository[]) {
  const byId = new Map<string, Repository>();
  for (const repo of repositories) byId.set(repo.id, repo);
  return byId;
}

/**
 * The repositories and worktrees that live sessions name but the repository
 * list does not contain yet. A session started elsewhere (`webmux run
 * --new-worktree`, another browser) creates its worktree after this page
 * read the list, and `/ws/sessions` carries no workspace events, so the
 * sidebar would show it under "已不可用工作区" until something refreshed.
 */
export function unknownWorkspaces(
  sessions: readonly SessionInfo[],
  repositories: readonly Repository[],
): string[] {
  const reposById = indexRepositories(repositories);
  const worktreesByRepo = new Map<string, Set<string>>();
  const unknown = new Set<string>();
  for (const { workspace } of sessions) {
    if (!workspace) continue;
    const repository = reposById.get(workspace.repositoryId);
    if (!repository) {
      unknown.add(`r:${workspace.repositoryId}`);
      continue;
    }
    let trees = worktreesByRepo.get(repository.id);
    if (!trees) {
      trees = new Set(repository.worktrees.map((t) => t.id));
      worktreesByRepo.set(repository.id, trees);
    }
    if (!trees.has(workspace.worktreeId))
      unknown.add(`w:${workspace.worktreeId}`);
  }
  return [...unknown];
}

function indexRepositoryWorktrees(repositories: readonly Repository[]) {
  const byRepo = new Map<
    string,
    { repo: Repository; worktrees: Map<string, Worktree> }
  >();
  for (const repo of repositories) {
    const worktrees = new Map<string, Worktree>();
    for (const tree of repo.worktrees) worktrees.set(tree.id, tree);
    byRepo.set(repo.id, { repo, worktrees });
  }
  return byRepo;
}

export function filterVisibleSessions(
  scopedSessions: readonly SessionInfo[],
  repositories: readonly Repository[],
  statusFilter: StatusFilter,
  search: string,
): SessionInfo[] {
  const indexed = search ? indexRepositoryWorktrees(repositories) : undefined;
  return scopedSessions.filter((session) => {
    if (!matchesStatusFilter(session.status, statusFilter, session.unread))
      return false;
    if (!search) return true;
    const entry = session.workspace
      ? indexed?.get(session.workspace.repositoryId)
      : undefined;
    const tree = session.workspace
      ? entry?.worktrees.get(session.workspace.worktreeId)
      : undefined;
    return matchesSessionQuery(session, search, entry?.repo.name, tree?.branch);
  });
}

// Archived records the filters keep: the archived status or none, and the
// search over their titles, agent, directory, repository and branch.
export function filterVisibleArchiveIds(
  recoverable: readonly ArchivedSession[],
  repositories: readonly Repository[],
  filtering: boolean,
  statusFilter: StatusFilter,
  search: string,
): Set<string> | undefined {
  if (!filtering) return undefined;
  if (statusFilter !== "all" && statusFilter !== "archived")
    return new Set<string>();
  const indexed = search ? indexRepositoryWorktrees(repositories) : undefined;
  return new Set(
    recoverable
      .filter((record) => {
        if (!search) return true;
        const entry = record.workspace
          ? indexed?.get(record.workspace.repositoryId)
          : undefined;
        const tree = record.workspace
          ? entry?.worktrees.get(record.workspace.worktreeId)
          : undefined;
        return matchesArchivedQuery(
          record,
          search,
          entry?.repo.name,
          tree?.branch,
        );
      })
      .map((record) => record.id),
  );
}

export function resolveScopedArchive(
  selectedRepository: string,
  selectedWorktree: Worktree | undefined,
  recoverable: readonly ArchivedSession[],
  placement: ReturnType<typeof placeArchived>,
): readonly ArchivedSession[] {
  if (selectedRepository === "all") return recoverable;
  if (selectedRepository === "direct") return placement.direct;
  const entry = placement.repositories.get(selectedRepository);
  if (selectedWorktree)
    return [...(entry?.worktrees.get(selectedWorktree.id) ?? [])];
  if (!entry) return [];
  // Preserve the archive feed's order across worktree and missing groups.
  const recordIds = new Set(repositoryRecords(entry).map(({ id }) => id));
  return recoverable.filter(({ id }) => recordIds.has(id));
}

export function resolveScopedSessions(
  selectedRepository: string,
  selectedWorktree: Worktree | undefined,
  list: readonly SessionInfo[],
  direct: readonly SessionInfo[],
): readonly SessionInfo[] {
  if (selectedRepository === "all") return list;
  if (selectedRepository === "direct") return direct;
  return list.filter(
    (session) =>
      session.workspace?.repositoryId === selectedRepository &&
      (!selectedWorktree ||
        session.workspace.worktreeId === selectedWorktree.id),
  );
}

export function deriveRepositoryExpanded(
  repositories: readonly Repository[],
  expansionOverrides: Readonly<Record<string, boolean>>,
  sessions: readonly SessionInfo[],
  placement: ReturnType<typeof placeArchived>,
): Record<string, boolean> {
  const activeRepos = new Set<string>();
  for (const session of sessions) {
    if (session.workspace) activeRepos.add(session.workspace.repositoryId);
  }
  return Object.fromEntries(
    repositories.map((repo) => [
      repo.id,
      expansionOverrides[repo.id] ??
        (activeRepos.has(repo.id) || placement.repositories.has(repo.id)),
    ]),
  );
}

export function reconcileSelectedRepository(input: {
  loading: boolean;
  initializing: boolean;
  repositoriesSettled: boolean;
  repositoryError: string;
  repositoryChoice: string | null;
  selectedRepository: string;
  selectedWorktreeId: string | null;
  repositories: readonly Repository[];
  list: readonly SessionInfo[];
  select: (repositoryId: string) => void;
}) {
  if (
    input.loading ||
    input.initializing ||
    !input.repositoriesSettled ||
    input.repositoryError
  )
    return;
  if (!input.repositoryChoice) {
    if (input.repositories.length > 1) {
      const activeRepos = new Set<string>();
      for (const session of input.list) {
        if (session.workspace) activeRepos.add(session.workspace.repositoryId);
      }
      input.select(
        (
          input.repositories.find((repo) => activeRepos.has(repo.id)) ??
          input.repositories[0]
        )?.id ?? "all",
      );
    } else {
      input.select("all");
    }
  } else if (
    input.repositoryChoice !== "all" &&
    input.repositoryChoice !== "direct" &&
    !input.repositories.some((repo) => repo.id === input.repositoryChoice)
  ) {
    input.select("all");
  } else if (
    input.selectedWorktreeId &&
    input.selectedRepository !== "all" &&
    input.selectedRepository !== "direct"
  ) {
    const repo = input.repositories.find(
      (r) => r.id === input.selectedRepository,
    );
    if (
      repo &&
      repo.availability === "available" &&
      !repo.error &&
      !repo.worktrees.some((t) => t.id === input.selectedWorktreeId)
    ) {
      input.select(input.selectedRepository);
    }
  }
}

export function resolveScopeLabel(
  selectedRepository: string,
  selectedWorktree: Worktree | undefined,
  repositories: readonly Repository[],
): string {
  const repoName = repositories.find(
    (repo) => repo.id === selectedRepository,
  )?.name;
  if (selectedWorktree) {
    return `${repoName} · ${worktreeTitle(selectedWorktree)}`;
  }
  if (selectedRepository === "direct") return m.s3_scope_direct_sessions();
  return repoName ?? m.s3_scope_workspace();
}

export function hasVisibleArchivedInRepository(
  placement: ReturnType<typeof placeArchived>,
  id: string,
  visibleArchiveIds: Set<string> | undefined,
): boolean {
  const entry = placement.repositories.get(id);
  return Boolean(
    entry &&
    repositoryRecords(entry).some(
      (record) => !visibleArchiveIds || visibleArchiveIds.has(record.id),
    ),
  );
}

export function isSelectedWorktreePinned(
  homeValue: Parameters<typeof homeLayout>[0],
  repositories: readonly Repository[],
  selectedRepository: string,
  selectedWorktree: Worktree | undefined,
): boolean {
  const repo = repositories.find((r) => r.id === selectedRepository);
  return Boolean(
    repo &&
    selectedWorktree &&
    homeLayout(homeValue, repo, []).shown.some(
      (entry) => entry.tree.id === selectedWorktree.id,
    ),
  );
}

export function isRepositoryGroupOpen(input: {
  repoId: string;
  filtering: boolean;
  visible: readonly SessionInfo[];
  hasArchived: boolean;
  filterExpanded: Readonly<Record<string, boolean>>;
  selectedRepository: string;
  focusedExpanded: Readonly<Record<string, boolean>>;
  expanded: Readonly<Record<string, boolean>>;
}): boolean {
  if (input.filtering) {
    return (
      (input.visible.some(
        (session) => session.workspace?.repositoryId === input.repoId,
      ) ||
        input.hasArchived) &&
      (input.filterExpanded[input.repoId] ?? true)
    );
  }
  if (input.selectedRepository === input.repoId) {
    return input.focusedExpanded[input.repoId] ?? true;
  }
  return input.expanded[input.repoId] ?? false;
}

export function isSessionListEmpty(input: {
  filtering: boolean;
  visibleCount: number;
  archivedMatches: number;
  repositoriesCount: number;
  listCount: number;
  recoverableCount: number;
  selectedRepository: string;
  directCount: number;
  directArchiveCount: number;
}): boolean {
  return (
    (input.filtering && !input.visibleCount && !input.archivedMatches) ||
    (!input.repositoriesCount && !input.listCount && !input.recoverableCount) ||
    (input.selectedRepository === "direct" &&
      !input.directCount &&
      !input.directArchiveCount)
  );
}

export function mountSessionListPolling(
  refreshRepositories: () => void,
  onTick: (now: number) => void,
  onDispose: () => void,
) {
  refreshRepositories();
  const visible = () => {
    if (!document.hidden) {
      onTick(Date.now());
    }
  };
  document.addEventListener("visibilitychange", visible);
  window.addEventListener("pageshow", visible);
  const clock = setInterval(() => onTick(Date.now()), 30000);
  return () => {
    onDispose();
    clearInterval(clock);
    document.removeEventListener("visibilitychange", visible);
    window.removeEventListener("pageshow", visible);
  };
}

export async function removeRecordAfterWorktree(
  record: ArchivedSession | null,
  removeRecordFn: (id: string) => Promise<void>,
  removeDraft: (id: string) => void,
  refreshArchive: () => Promise<unknown>,
  setRecordError: (msg: string) => void,
  clearRemovingRecord: () => void,
  formatError: (err: unknown) => string,
) {
  if (!record) return;
  setRecordError("");
  try {
    await removeRecordFn(record.id);
    removeDraft(record.id);
  } catch (err) {
    setRecordError(
      m.s3_worktree_removed_record_failed({
        title: record.title,
        error: formatError(err),
      }),
    );
  } finally {
    clearRemovingRecord();
    await refreshArchive();
  }
}

export function resolveSelectedRepository(
  repositoryChoice: string | null,
  repositories: readonly Repository[],
): string {
  return repositoryChoice &&
    (repositoryChoice === "direct" ||
      repositories.some((repo) => repo.id === repositoryChoice))
    ? repositoryChoice
    : "all";
}

export function filterDirectSessions(
  list: readonly SessionInfo[],
  repositories: readonly Repository[],
): SessionInfo[] {
  return list.filter(
    (s) =>
      !s.workspace ||
      !repositories.some((r) => r.id === s.workspace?.repositoryId),
  );
}
