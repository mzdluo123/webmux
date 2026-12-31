import { m } from "$lib/paraglide/messages.js";
import type {
  GitBranchItem,
  GitWorktreeContext,
} from "../../contracts/git-workbench-schemas";

type GitBranchUpstreamKind =
  | "none"
  | "gone"
  | "uncounted"
  | "synced"
  | "ahead"
  | "behind"
  | "diverged";

export interface GitBranchUpstreamSummary {
  kind: GitBranchUpstreamKind;
  badgeText: string;
  detailText: string;
  ahead?: number;
  behind?: number;
}

/**
 * Classifies a branch's upstream tracking state without ever inventing `0` when
 * upstream is missing, deleted, or uncounted (`UI-05`).
 */
export function resolveGitBranchUpstream(
  item: GitBranchItem,
): GitBranchUpstreamSummary {
  if (item.kind !== "local") {
    return { kind: "none", badgeText: "", detailText: "" };
  }
  if (!item.upstream) {
    return {
      kind: "none",
      badgeText: m.s7_upstream_none_badge(),
      detailText: m.s7_upstream_none_detail(),
    };
  }
  if (item.upstreamGone) {
    return {
      kind: "gone",
      badgeText: m.s7_upstream_gone_badge(),
      detailText: m.s7_upstream_gone_detail({ upstream: item.upstream }),
    };
  }
  if (item.ahead === undefined || item.behind === undefined) {
    return {
      kind: "uncounted",
      badgeText: m.s7_upstream_uncounted_badge(),
      detailText: m.s7_upstream_uncounted_detail({ upstream: item.upstream }),
    };
  }
  if (item.ahead > 0 && item.behind > 0) {
    return {
      kind: "diverged",
      badgeText: `↑${item.ahead} ↓${item.behind}`,
      detailText: m.s7_upstream_diverged_detail({
        upstream: item.upstream,
        ahead: String(item.ahead),
        behind: String(item.behind),
      }),
      ahead: item.ahead,
      behind: item.behind,
    };
  }
  if (item.ahead > 0) {
    return {
      kind: "ahead",
      badgeText: `↑${item.ahead}`,
      detailText: m.s7_upstream_ahead_detail({
        upstream: item.upstream,
        ahead: String(item.ahead),
      }),
      ahead: item.ahead,
      behind: 0,
    };
  }
  if (item.behind > 0) {
    return {
      kind: "behind",
      badgeText: `↓${item.behind}`,
      detailText: m.s7_upstream_behind_detail({
        upstream: item.upstream,
        behind: String(item.behind),
      }),
      ahead: 0,
      behind: item.behind,
    };
  }
  return {
    kind: "synced",
    badgeText: m.s7_upstream_synced_badge(),
    detailText: m.s7_upstream_synced_detail({ upstream: item.upstream }),
    ahead: 0,
    behind: 0,
  };
}

export interface GroupedGitBranches {
  current: GitBranchItem[];
  favorites: GitBranchItem[];
  local: GitBranchItem[];
  remote: GitBranchItem[];
  tags: GitBranchItem[];
}

export function groupAndSortGitBranches(
  branches: readonly GitBranchItem[],
  checkedOutBranch: string | null,
  query = "",
): GroupedGitBranches {
  const q = query.trim().toLowerCase();
  const filtered = q
    ? branches.filter(
        (b) =>
          b.name.toLowerCase().includes(q) ||
          b.shortHead.toLowerCase().includes(q) ||
          b.subject.toLowerCase().includes(q) ||
          (b.upstream?.toLowerCase().includes(q) ?? false),
      )
    : branches;

  const current: GitBranchItem[] = [];
  const favorites: GitBranchItem[] = [];
  const local: GitBranchItem[] = [];
  const remote: GitBranchItem[] = [];
  const tags: GitBranchItem[] = [];

  for (const item of filtered) {
    if (item.kind === "tag") {
      tags.push(item);
      continue;
    }
    const isCurrent = item.kind === "local" && item.name === checkedOutBranch;
    if (isCurrent) {
      current.push(item);
      continue;
    }
    if (item.favorite) {
      favorites.push(item);
    }
    if (item.kind === "local") {
      local.push(item);
    } else {
      remote.push(item);
    }
  }

  return { current, favorites, local, remote, tags };
}

export type GitSharedBranchActionKind =
  | "filter-log"
  | "clear-filter"
  | "toggle-favorite"
  | "compare"
  | "compare-head"
  | "open-occupied-worktree"
  | "checkout"
  | "create-branch-from"
  | "open-new-worktree"
  | "merge-into-current"
  | "rebase-onto"
  | "fetch"
  | "fast-forward"
  | "push"
  | "force-push"
  | "rename-branch"
  | "set-upstream"
  | "create-tag"
  | "delete-tag"
  | "delete"
  | "delete-remote";

export interface GitSharedBranchActionItem {
  kind: GitSharedBranchActionKind;
  label: string;
  disabled?: boolean;
  disabledReason?: string;
  destructive?: boolean;
  separatorBefore?: boolean;
}

export function resolveGitBranchActions(options: {
  item: GitBranchItem;
  context: GitWorktreeContext;
  branchFilter?: string | null;
  compareTargetLabel?: string | null;
  compareBaseOid?: string | null;
}): GitSharedBranchActionItem[] {
  const { item, context, branchFilter, compareTargetLabel, compareBaseOid } =
    options;
  const isCurrent =
    item.kind === "local" && item.name === context.checkedOutBranch;
  const hasWritableWorktree =
    context.headState !== "readonly" && Boolean(context.worktreePath);
  const actions: GitSharedBranchActionItem[] = [];
  const isLocal = item.kind === "local";
  const isTag = item.kind === "tag";
  const occupied = item.occupiedBy;

  if (occupied) {
    actions.push({
      kind: "open-occupied-worktree",
      label:
        occupied.activeSessions > 0
          ? m.s7_branch_action_open_occupied_sessions({
              count: String(occupied.activeSessions),
            })
          : m.s7_branch_action_open_occupied(),
    });
  } else if (!isTag && !isCurrent && hasWritableWorktree) {
    actions.push({
      kind: "checkout",
      label: isLocal
        ? m.s7_branch_action_checkout()
        : m.s7_branch_action_checkout_remote(),
    });
  }

  if (!isTag) {
    // Without a writable checkout, creating a branch already opens a new
    // worktree. Offer a second action only when it can reuse the local branch.
    const reuseBranch = isLocal && !isCurrent && !occupied;
    actions.push({
      kind: "create-branch-from",
      label: hasWritableWorktree
        ? m.s7_branch_action_create_from()
        : m.s7_branch_action_create_wt_from(),
      separatorBefore: actions.length > 0,
    });
    if (hasWritableWorktree || reuseBranch) {
      actions.push({
        kind: "open-new-worktree",
        label: reuseBranch
          ? m.s7_branch_action_open_new_wt()
          : m.s7_branch_action_new_wt_from_commit(),
      });
    }
  }

  const navigationStart = actions.length;
  if (context.headOid && context.headOid !== item.head) {
    actions.push({ kind: "compare-head", label: m.s6_compare_with_head() });
  }
  if (
    compareBaseOid &&
    compareBaseOid !== context.headOid &&
    compareBaseOid !== item.head
  ) {
    actions.push({
      kind: "compare",
      label: compareTargetLabel || m.s7_compare_with_base(),
    });
  }
  actions.push({
    kind: "filter-log",
    label: isTag
      ? m.s7_branch_action_filter_tag()
      : m.s7_branch_action_filter_branch(),
  });
  if (branchFilter === item.name) {
    actions.push({
      kind: "clear-filter",
      label: m.s7_branch_action_clear_filter(),
    });
  }
  if (navigationStart > 0) actions[navigationStart]!.separatorBefore = true;

  const current = context.checkedOutBranch;
  const upstream = isCurrent && !item.upstreamGone ? item.upstream : null;
  if (
    !isTag &&
    hasWritableWorktree &&
    context.headState === "branch" &&
    current &&
    (!isCurrent || upstream)
  ) {
    const disabledReason = context.operationInProgress
      ? m.s7_branch_disabled_op_in_progress({ op: context.operationInProgress })
      : undefined;
    actions.push(
      {
        kind: "merge-into-current",
        label: upstream
          ? m.s7_branch_action_merge_upstream({ upstream })
          : m.s7_branch_action_merge_into_named({ branch: current }),
        disabled: Boolean(disabledReason),
        disabledReason,
        separatorBefore: true,
      },
      {
        kind: "rebase-onto",
        label: upstream
          ? m.s7_branch_action_rebase_upstream({ upstream })
          : m.s7_branch_action_rebase_named_onto({ branch: current }),
        disabled: Boolean(disabledReason),
        disabledReason,
      },
    );
  }

  if (isLocal) {
    const tracking = resolveGitBranchUpstream(item).kind;
    actions.push({
      kind: "fetch",
      label: m.s7_branch_action_fetch(),
      separatorBefore: true,
    });
    if (tracking === "behind" || tracking === "uncounted") {
      actions.push({
        kind: "fast-forward",
        label: m.s7_branch_action_fast_forward(),
      });
    }
    const publish = tracking === "none" || tracking === "gone";
    if (publish || tracking === "ahead" || tracking === "uncounted") {
      actions.push({
        kind: "push",
        label: publish
          ? m.s7_branch_action_publish()
          : m.s7_branch_action_push(),
      });
    }
    // Only a diverged branch has remote commits to replace; everything else
    // goes through the ordinary push.
    if (tracking === "diverged" && hasWritableWorktree) {
      actions.push({
        kind: "force-push",
        label: m.s7_branch_action_force_push(),
        destructive: true,
      });
    }
    actions.push(
      {
        kind: "rename-branch",
        label: m.s7_branch_action_rename(),
        separatorBefore: true,
      },
      {
        kind: "set-upstream",
        label: item.upstream
          ? m.s7_branch_action_edit_upstream()
          : m.s7_branch_action_set_upstream(),
      },
    );
  }
  if (!isTag) {
    actions.push({
      kind: "toggle-favorite",
      label: item.favorite
        ? m.s7_branch_action_unfavorite()
        : m.s7_branch_action_favorite(),
      separatorBefore: !isLocal,
    });
  }
  actions.push({
    kind: "create-tag",
    label: isTag
      ? m.s7_branch_action_create_another_tag()
      : m.s7_branch_action_create_tag(),
    separatorBefore: isTag,
  });

  if (isLocal) {
    const disabledReason = isCurrent
      ? m.s7_branch_disabled_delete_current()
      : occupied
        ? m.s7_branch_disabled_delete_occupied()
        : undefined;
    actions.push({
      kind: "delete",
      label: m.s7_branch_action_delete(),
      destructive: true,
      disabled: Boolean(disabledReason),
      disabledReason,
      separatorBefore: true,
    });
  } else if (isTag) {
    actions.push({
      kind: "delete-tag",
      label: m.s7_branch_action_delete_tag(),
      destructive: true,
      separatorBefore: true,
    });
  } else if (hasWritableWorktree) {
    actions.push({
      kind: "delete-remote",
      label: m.s7_branch_action_delete_remote(),
      destructive: true,
      separatorBefore: true,
    });
  }

  return actions;
}
