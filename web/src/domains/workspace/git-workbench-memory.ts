import { z } from "zod";
import {
  GitHistoryScopeSchema,
  GitReviewScopeSchema,
  GitWorkbenchModeSchema,
  type GitHistoryScope,
  type GitReviewScope,
  type GitWorkbenchMode,
} from "../../contracts/git-workbench-schemas";
import { activeHostId, store, stored } from "../../platform/storage";

const GitDeviceClassSchema = z.enum(["desktop", "compact", "tablet", "phone"]);
export type GitDeviceClass = z.infer<typeof GitDeviceClassSchema>;

const GitTargetMemorySchema = z.object({
  mode: GitWorkbenchModeSchema,
  scope: GitHistoryScopeSchema,
  reviewScope: GitReviewScopeSchema.default("uncommitted"),
  branchFilter: z.string().max(256).nullable(),
  searchQuery: z.string().max(512),
  authorFilter: z.string().max(256).default(""),
  sinceFilter: z.string().max(64).default(""),
  untilFilter: z.string().max(64).default(""),
  pathFilter: z.string().max(512),
  selectedCommitOid: z.string().max(64).nullable(),
  selectedParentByCommit: z.record(z.string().max(64), z.string().max(64)),
  selectedCommitFilePath: z.string().max(1024).nullable(),
  activeChangeId: z.string().max(1024).nullable(),
  reviewedPaths: z.array(z.string().max(1024)).max(200),
  commitMessage: z.string().max(8000),
  logListScrollTop: z.number().nonnegative(),
  logDiffScrollTop: z.number().nonnegative(),
  commitListScrollTop: z.number().nonnegative(),
  commitDiffScrollTop: z.number().nonnegative(),
  updatedAt: z.number(),
});
export type GitTargetMemory = z.infer<typeof GitTargetMemorySchema>;

const GitTargetMemoryMapSchema = z.record(
  z.string().min(1).max(200),
  GitTargetMemorySchema,
);

const MEMORY_STORAGE_KEY = "gitWorkbenchState";
const MAX_STORED_TARGETS = 24;

// Session-lifetime cache keyed by `${hostKey}::${repoId}::${worktreeId || "__repo__"}`
// so scroll positions and drafts round-trip with zero latency even in private mode.
const memoryCache = new Map<string, GitTargetMemory>();
// Host-scoped cache of the parsed storage blob so writes skip repeated JSON/Zod parsing
// while still picking up external storage mutations (detected via raw string equality).
const storedMapCache = new Map<
  string,
  { raw: string; map: Record<string, GitTargetMemory> }
>();

// Active debounced memory writers registered so cache clears cancel pending timers.
const pendingMemoryCancels = new Set<() => void>();

export function clearGitWorkbenchMemoryCache(): void {
  for (const cancel of pendingMemoryCancels) cancel();
  pendingMemoryCancels.clear();
  memoryCache.clear();
  storedMapCache.clear();
}

export interface GitPaneScrollCallbacks {
  listScrollTop?: number;
  onListScrollChange?: (top: number) => void;
}

export function syncElementScrollTop(
  el: HTMLElement | null | undefined,
  targetTop: number,
): void {
  if (el && Math.abs(el.scrollTop - targetTop) > 1) {
    el.scrollTop = targetTop;
  }
}

export function resolveGitDeviceClass(width: number): GitDeviceClass {
  if (width >= 1280) return "desktop";
  if (width >= 1024) return "compact";
  if (width >= 640) return "tablet";
  return "phone";
}

function gitTargetKey(repositoryId: string, worktreeId?: string): string {
  return `${repositoryId}::${worktreeId?.trim() || "__repo__"}`;
}

function cacheKey(repositoryId: string, worktreeId?: string): string {
  const host = activeHostId() ?? "__default__";
  return `${host}::${gitTargetKey(repositoryId, worktreeId)}`;
}

function defaultGitTargetMemory(): GitTargetMemory {
  return {
    mode: "log",
    scope: "all",
    reviewScope: "uncommitted",
    branchFilter: null,
    searchQuery: "",
    authorFilter: "",
    sinceFilter: "",
    untilFilter: "",
    pathFilter: "",
    selectedCommitOid: null,
    selectedParentByCommit: {},
    selectedCommitFilePath: null,
    activeChangeId: null,
    reviewedPaths: [],
    commitMessage: "",
    logListScrollTop: 0,
    logDiffScrollTop: 0,
    commitListScrollTop: 0,
    commitDiffScrollTop: 0,
    updatedAt: 0,
  };
}

function currentHostKey(): string {
  return activeHostId() ?? "__default__";
}

function readStoredMemoryMap(): Record<string, GitTargetMemory> {
  const host = currentHostKey();
  const raw = stored(MEMORY_STORAGE_KEY, "");
  const cached = storedMapCache.get(host);
  if (cached && cached.raw === raw) return cached.map;
  if (!raw) {
    const empty: Record<string, GitTargetMemory> = {};
    storedMapCache.set(host, { raw, map: empty });
    return empty;
  }
  try {
    const parsed =
      GitTargetMemoryMapSchema.safeParse(JSON.parse(raw)).data ?? {};
    storedMapCache.set(host, { raw, map: parsed });
    return parsed;
  } catch {
    const empty: Record<string, GitTargetMemory> = {};
    storedMapCache.set(host, { raw, map: empty });
    return empty;
  }
}

export function readGitTargetMemory(
  repositoryId: string,
  worktreeId?: string,
): GitTargetMemory {
  if (!repositoryId) return defaultGitTargetMemory();
  const cKey = cacheKey(repositoryId, worktreeId);
  const tKey = gitTargetKey(repositoryId, worktreeId);
  const storedMap = readStoredMemoryMap();
  const fromStorage = storedMap[tKey];
  const fromCache = memoryCache.get(cKey);
  if (
    fromCache &&
    (!fromStorage || fromCache.updatedAt >= fromStorage.updatedAt)
  ) {
    return {
      ...fromCache,
      selectedParentByCommit: { ...fromCache.selectedParentByCommit },
      reviewedPaths: [...fromCache.reviewedPaths],
    };
  }
  if (fromStorage) {
    memoryCache.set(cKey, fromStorage);
    return {
      ...fromStorage,
      selectedParentByCommit: { ...fromStorage.selectedParentByCommit },
      reviewedPaths: [...fromStorage.reviewedPaths],
    };
  }
  return defaultGitTargetMemory();
}

export function writeGitTargetMemory(
  repositoryId: string,
  worktreeId: string | undefined,
  patch: Partial<Omit<GitTargetMemory, "updatedAt">>,
): GitTargetMemory {
  if (!repositoryId) return defaultGitTargetMemory();
  const hasWorktree = Boolean(worktreeId?.trim());
  const prev = readGitTargetMemory(repositoryId, worktreeId);
  const candidate: GitTargetMemory = {
    ...prev,
    ...patch,
    reviewScope: hasWorktree
      ? ((patch.reviewScope as GitReviewScope | undefined) ?? prev.reviewScope)
      : "uncommitted",
    // Repository-only views never persist worktree-bound drafts or review marks.
    reviewedPaths: hasWorktree
      ? (patch.reviewedPaths ?? prev.reviewedPaths).slice(0, 200)
      : [],
    commitMessage: hasWorktree
      ? (patch.commitMessage ?? prev.commitMessage).slice(0, 8000)
      : "",
    activeChangeId: hasWorktree
      ? patch.activeChangeId !== undefined
        ? patch.activeChangeId
        : prev.activeChangeId
      : null,
    updatedAt: Date.now(),
  };
  const next =
    GitTargetMemorySchema.safeParse(candidate).data ?? defaultGitTargetMemory();

  memoryCache.set(cacheKey(repositoryId, worktreeId), next);

  const map = { ...readStoredMemoryMap() };
  const tKey = gitTargetKey(repositoryId, worktreeId);
  map[tKey] = next;

  const entries = Object.entries(map).sort(
    (a, b) => b[1].updatedAt - a[1].updatedAt,
  );
  const trimmed = Object.fromEntries(entries.slice(0, MAX_STORED_TARGETS));
  const serialized = JSON.stringify(trimmed);
  store(MEMORY_STORAGE_KEY, serialized);
  storedMapCache.set(currentHostKey(), { raw: serialized, map: trimmed });
  return next;
}

export function createDebouncedMemoryWriter(delayMs = 250) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pending:
    | {
        host: string;
        repoId: string;
        worktreeId: string | undefined;
        patch: Partial<Omit<GitTargetMemory, "updatedAt">>;
      }
    | undefined;

  const cancel = () => {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
    pending = undefined;
    pendingMemoryCancels.delete(cancel);
  };

  const flush = () => {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
    pendingMemoryCancels.delete(cancel);
    if (!pending) return;
    const { host, repoId, worktreeId, patch } = pending;
    pending = undefined;
    if (currentHostKey() !== host) return;
    writeGitTargetMemory(repoId, worktreeId, patch);
  };

  return {
    schedule(
      repoId: string,
      worktreeId: string | undefined,
      patch: Partial<Omit<GitTargetMemory, "updatedAt">>,
    ) {
      if (!repoId) return;
      const host = currentHostKey();
      if (
        pending &&
        (pending.host !== host ||
          pending.repoId !== repoId ||
          pending.worktreeId !== worktreeId)
      ) {
        flush();
      }
      pending = {
        host,
        repoId,
        worktreeId,
        patch: { ...pending?.patch, ...patch },
      };
      if (timer !== undefined) clearTimeout(timer);
      pendingMemoryCancels.add(cancel);
      timer = setTimeout(flush, delayMs);
    },
    flush,
  };
}

export interface GitQueryOverrides {
  view?: GitWorkbenchMode;
  scope?: GitHistoryScope;
  branch?: string;
  commit?: string;
  q?: string;
  author?: string;
  since?: string;
  until?: string;
  path?: string;
}

/**
 * Applies explicit URL deep-link query parameters over stored target memory.
 * Explicit URL parameters ALWAYS win over remembered state (`U12`).
 */
export function applyGitQueryOverrides(
  memory: GitTargetMemory,
  query: GitQueryOverrides,
): GitTargetMemory {
  const next: GitTargetMemory = {
    ...memory,
    selectedParentByCommit: { ...memory.selectedParentByCommit },
    reviewedPaths: [...memory.reviewedPaths],
  };
  if (query.view) next.mode = query.view;
  if (query.scope) {
    if (query.view === "commit" && query.scope === "task") {
      next.reviewScope = "task";
    } else {
      next.scope = query.scope;
    }
  }
  if (query.branch !== undefined) next.branchFilter = query.branch;
  if (query.commit) {
    next.selectedCommitOid = query.commit;
    if (!query.view) next.mode = "log";
  }
  if (query.q !== undefined) next.searchQuery = query.q;
  if (query.author !== undefined) next.authorFilter = query.author;
  if (query.since !== undefined) next.sinceFilter = query.since;
  if (query.until !== undefined) next.untilFilter = query.until;
  if (query.path !== undefined) next.pathFilter = query.path;
  return next;
}
