import { z } from "zod";
import { m } from "$lib/paraglide/messages.js";
import {
  placeArchived,
  recordTitle,
  resumesOnOpen,
} from "../sessions/archived";
import { homeLayout, worktreeTitle } from "./home-worktrees";
import { isWorktreePinned } from "./worktree-pins";
import type {
  ArchivedSession,
  HomeWorktrees,
  HostSummary,
  Repository,
  SessionInfo,
  Worktree,
  WorktreePins,
} from "../../contracts/schemas";
import { rowStatus } from "../sessions/session-status";

export type TreeNode = {
  key: string;
  level: number;
  parent?: string;
  kind:
    | "all"
    | "repository"
    | "direct"
    | "worktree"
    | "missing"
    | "session"
    | "archived";
  label: string;
  /** Repository or worktree ID; the session for session rows. */
  repositoryId?: string;
  worktreeId?: string;
  /** Aggregated host metadata when rendered in a unified multi-host tree. */
  hostId?: string;
  host?: HostSummary;
  baseUrl?: string | null;
  session?: SessionInfo;
  /** The archived record of an archived row. */
  record?: ArchivedSession;
  path?: string;
  /** The worktree of a worktree row, for its upstream indicator. */
  worktree?: Worktree;
  /** Whether a worktree row is pinned to the top of its repository. */
  pinned?: boolean;
  /** A linked worktree, which the row's menu can remove. */
  removable?: boolean;
  /** Why a repository is unavailable; "" when it is fine. */
  reason?: string;
  children: TreeNode[];
  /** Live sessions below the node, how many wait, and how many are unread. */
  count: number;
  waiting: number;
  unread: number;
};

// Newest first by creation, as the home cards: output never reorders rows.
const byCreation = (a: SessionInfo, b: SessionInfo) =>
  Date.parse(b.createdAt) - Date.parse(a.createdAt);

function sessionNodes(
  sessions: readonly SessionInfo[],
  parent: string,
  level: number,
  dormant: readonly ArchivedSession[] = [],
): TreeNode[] {
  const entries: { session: SessionInfo; record?: ArchivedSession }[] =
    sessions.map((session) => ({ session }));
  for (const record of dormant) entries.push({ session: record, record });
  return entries
    .sort(
      (a, b) =>
        byCreation(a.session, b.session) ||
        a.session.id.localeCompare(b.session.id),
    )
    .map(({ session, record }) => ({
      key: `s:${session.id}`,
      level,
      parent,
      kind: record ? "archived" : "session",
      label: record ? recordTitle(record) : session.title,
      ...(record ? { record } : { session }),
      children: [],
      count: 0,
      waiting: 0,
      unread: 0,
    }));
}

function counted(
  node: Omit<TreeNode, "count" | "waiting" | "unread">,
  sessions: readonly SessionInfo[],
): TreeNode {
  let waiting = 0;
  let unread = 0;
  for (const session of sessions) {
    const status = rowStatus(session);
    if (
      status === "waiting" ||
      (status === "failed" && session.status !== "exited")
    ) {
      waiting++;
    }
    if (session.unread) unread++;
  }
  return {
    ...node,
    count: sessions.length,
    waiting,
    unread,
  };
}

function archivedNodes(
  records: readonly ArchivedSession[],
  parent: string,
  level: number,
): TreeNode[] {
  return records.map((record) => ({
    key: `a:${record.id}`,
    level,
    parent,
    kind: "archived",
    label: recordTitle(record),
    record,
    children: [],
    count: 0,
    waiting: 0,
    unread: 0,
  }));
}

/**
 * The workbench tree: repositories, their shown worktrees and listed
 * sessions, then direct sessions. Pending restart records are listed with
 * live sessions; counts and waiting numbers cover live sessions only.
 */
export function workbenchTree(
  repositories: readonly Repository[],
  sessions: readonly SessionInfo[],
  home: HomeWorktrees,
  records: readonly ArchivedSession[],
  pins: WorktreePins = {},
): TreeNode[] {
  // The archived records that fit no existing worktree, such as those of
  // a removed or released one, sit under their repository's unavailable
  // workspaces; a live session wins over a record with its ID.
  const live = new Set(sessions.map((s) => s.id));
  const repoIds = new Set(repositories.map((r) => r.id));
  const sessionsByRepo = new Map<string, SessionInfo[]>();
  const direct: SessionInfo[] = [];
  for (const session of sessions) {
    const repoId = session.workspace?.repositoryId;
    if (repoId && repoIds.has(repoId)) {
      let bucket = sessionsByRepo.get(repoId);
      if (!bucket) {
        bucket = [];
        sessionsByRepo.set(repoId, bucket);
      }
      bucket.push(session);
    } else {
      direct.push(session);
    }
  }
  const placement = placeArchived(
    records.filter((record) => !live.has(record.id)),
    repositories.filter((repo) => repo.availability === "available"),
  );
  const nodes: TreeNode[] = [
    counted(
      {
        key: "all",
        level: 1,
        kind: "all",
        label: m.s8_tree_all_repos(),
        children: [],
      },
      sessions,
    ),
  ];
  for (const repo of repositories) {
    const key = `r:${repo.id}`;
    const own = sessionsByRepo.get(repo.id) ?? [];
    const reason =
      repo.availability === "available"
        ? ""
        : repo.error || m.s8_repo_currently_unavailable();
    const children: TreeNode[] = [];
    if (!reason) {
      const worktreeIds = new Set(repo.worktrees.map((t) => t.id));
      const sessionsByWorktree = new Map<string, SessionInfo[]>();
      const missing: SessionInfo[] = [];
      for (const session of own) {
        const wtId = session.workspace?.worktreeId;
        if (wtId && worktreeIds.has(wtId)) {
          let bucket = sessionsByWorktree.get(wtId);
          if (!bucket) {
            bucket = [];
            sessionsByWorktree.set(wtId, bucket);
          }
          bucket.push(session);
        } else {
          missing.push(session);
        }
      }
      const archived = placement.repositories.get(repo.id);
      const dormant = new Map<string, ArchivedSession[]>();
      for (const [id, records] of archived?.worktrees ?? []) {
        const shown = records.filter(resumesOnOpen);
        if (shown.length) dormant.set(id, shown);
      }
      for (const { tree } of homeLayout(home, repo, own, dormant, pins).shown) {
        const treeKey = `w:${tree.id}`;
        const inside = sessionsByWorktree.get(tree.id) ?? [];
        children.push(
          counted(
            {
              key: treeKey,
              level: 2,
              parent: key,
              kind: "worktree",
              label: worktreeTitle(tree),
              repositoryId: repo.id,
              worktreeId: tree.id,
              path: tree.path,
              pinned: isWorktreePinned(pins, repo.id, tree.id),
              removable: tree.kind === "linked",
              worktree: tree,
              children: sessionNodes(inside, treeKey, 3, dormant.get(tree.id)),
            },
            inside,
          ),
        );
      }
      const kept = archived?.missing ?? [];
      if (missing.length || kept.length)
        children.push(
          counted(
            {
              key: `m:${repo.id}`,
              level: 2,
              parent: key,
              kind: "missing",
              label: m.s8_unavailable_workspaces(),
              repositoryId: repo.id,
              children: [
                ...sessionNodes(
                  missing,
                  `m:${repo.id}`,
                  3,
                  kept.filter(resumesOnOpen),
                ),
                ...archivedNodes(
                  kept.filter((record) => !resumesOnOpen(record)),
                  `m:${repo.id}`,
                  3,
                ),
              ],
            },
            missing,
          ),
        );
    }
    nodes.push(
      counted(
        {
          key,
          level: 1,
          kind: "repository",
          label: repo.name,
          repositoryId: repo.id,
          path: repo.anchorPath,
          reason,
          children,
        },
        own,
      ),
    );
  }
  nodes.push(
    counted(
      {
        key: "direct",
        level: 1,
        kind: "direct",
        label: m.s8_tree_direct_sessions(),
        children: sessionNodes(
          direct,
          "direct",
          2,
          placement.direct.filter(resumesOnOpen),
        ),
      },
      direct,
    ),
  );
  return nodes;
}

const ExpandedSchema = z.record(z.string(), z.boolean());
const FolderMemorySchema = z.object({
  open: ExpandedSchema.default({}),
  sessions: z.record(z.string(), z.array(z.string())).default({}),
});
export type FolderMemory = z.infer<typeof FolderMemorySchema>;

/** Every expandable folder's sorted live or pending session IDs. */
function folderSessions(nodes: readonly TreeNode[]): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  const walk = (list: readonly TreeNode[]): string[] => {
    const all: string[] = [];
    for (const node of list) {
      if (node.session) {
        all.push(node.session.id);
        continue;
      }
      if (node.record && resumesOnOpen(node.record)) all.push(node.record.id);
      if (node.record || node.kind === "all") continue;
      const below = walk(node.children);
      out[node.key] = [...below].sort();
      all.push(...below);
    }
    return all;
  };
  walk(nodes);
  return out;
}

function sameIds(a: readonly string[] | undefined, b: readonly string[]) {
  return (
    a !== undefined &&
    a.length === b.length &&
    a.every((id, index) => id === b[index])
  );
}

export function readFolderMemory(raw: string): FolderMemory {
  try {
    const parsed: unknown = JSON.parse(raw);
    const memory = FolderMemorySchema.safeParse(parsed);
    if (
      memory.success &&
      typeof parsed === "object" &&
      parsed !== null &&
      ("open" in parsed || "sessions" in parsed)
    )
      return memory.data;
    const flat = ExpandedSchema.safeParse(parsed);
    if (flat.success) return { open: flat.data, sessions: {} };
  } catch {
    // Unreadable stored data starts fresh.
  }
  return { open: {}, sessions: {} };
}

/**
 * Reconciles saved folds with the sessions listed in each folder. Changes
 * between live and pending do not discard a manual fold when the IDs match.
 */
export function reconcileFolderMemory(
  memory: FolderMemory,
  nodes: readonly TreeNode[],
): FolderMemory {
  const sessions = folderSessions(nodes);
  let changed = false;
  const open = { ...memory.open };
  for (const [key, ids] of Object.entries(sessions)) {
    if (key in memory.sessions && !sameIds(memory.sessions[key], ids)) {
      changed = true;
      delete open[key];
    } else if (!(key in memory.sessions)) {
      changed = true;
    }
  }
  for (const key of Object.keys(memory.sessions)) {
    if (!(key in sessions)) changed = true;
  }
  return changed ? { open, sessions } : memory;
}

export function defaultNodeOpen(node: TreeNode): boolean {
  if (node.kind === "repository") return node.children.some(defaultNodeOpen);
  return (
    (node.kind !== "missing" && node.count > 0) ||
    node.children.some((child) => child.record && resumesOnOpen(child.record))
  );
}

export interface MultiHostTreeInput {
  host: HostSummary;
  baseUrl: string | null;
  repositories: readonly Repository[];
  sessions: readonly SessionInfo[];
  home: HomeWorktrees;
  records: readonly ArchivedSession[];
  pins: WorktreePins;
}

function namespaceNode(
  node: TreeNode,
  host: HostSummary,
  baseUrl: string | null,
): TreeNode {
  const prefix = `h:${host.id}:`;
  return {
    ...node,
    key: prefix + node.key,
    parent: node.parent ? prefix + node.parent : undefined,
    hostId: host.id,
    host,
    baseUrl,
    children: node.children.map((child) => namespaceNode(child, host, baseUrl)),
  };
}

/**
 * Composes a unified workbench tree across all online hosts: one combined "all"
 * root, every host's repositories (tagged with host metadata), then each host's
 * direct sessions.
 */
export function multiHostWorkbenchTree(
  inputs: readonly MultiHostTreeInput[],
): TreeNode[] {
  let count = 0;
  let waiting = 0;
  let unread = 0;
  const repoNodes: TreeNode[] = [];
  const directNodes: TreeNode[] = [];
  for (const input of inputs) {
    const nodes = workbenchTree(
      input.repositories,
      input.sessions,
      input.home,
      input.records,
      input.pins,
    );
    for (const node of nodes) {
      if (node.kind === "all") {
        count += node.count;
        waiting += node.waiting;
        unread += node.unread;
      } else if (node.kind === "repository") {
        repoNodes.push(namespaceNode(node, input.host, input.baseUrl));
      } else if (node.kind === "direct") {
        directNodes.push(namespaceNode(node, input.host, input.baseUrl));
      }
    }
  }
  return [
    {
      key: "all",
      level: 1,
      kind: "all",
      label: m.s8_tree_all_repos(),
      children: [],
      count,
      waiting,
      unread,
    },
    ...repoNodes,
    ...directNodes,
  ];
}
