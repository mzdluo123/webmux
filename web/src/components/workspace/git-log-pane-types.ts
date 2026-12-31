import type {
  GitBranchItem,
  GitHistoryRow,
  GitHistoryScope,
  GitWorkbenchViewState,
  GitWorktreeContext,
} from "../../contracts/git-workbench-schemas";
import type { GitSharedBranchActionKind } from "../../domains/workspace/git-branches-model";
import type { GitPaneScrollCallbacks } from "../../domains/workspace/git-workbench-memory";
import type { GitFileInspectorTab } from "../../hooks/workspace/git-file-inspector-controller.svelte";
import type { GitLogDiffController } from "../../hooks/workspace/git-log-diff.svelte";

export type GitLogFilterFields = Pick<
  GitWorkbenchViewState,
  | "scope"
  | "branchFilter"
  | "searchQuery"
  | "authorFilter"
  | "sinceFilter"
  | "untilFilter"
  | "pathFilter"
  | "refsChanged"
  | "selectionNotice"
  | "compareBaseMarkOid"
>;

export interface GitLogFilterCallbacks {
  onRefreshHistory?: () => void;
  onScopeChange: (scope: GitHistoryScope) => void;
  onSearchChange: (q: string) => void;
  onAuthorChange?: (author: string) => void;
  onSinceChange?: (since: string) => void;
  onUntilChange?: (until: string) => void;
  onPathFilterChange: (path: string) => void;
  onClearFilters?: () => void;
  onJumpToHead?: () => void;
  onDismissSelectionNotice?: () => void;
}

/** Actions on one commit that change the checked-out branch. */
export interface GitLogCommitActions {
  onCherryPickCommit?: (oid: string) => void;
  onRevertCommit?: (oid: string) => void;
  /** Offered only on the checked-out branch's last commit. */
  onUndoLastCommit?: () => void;
  onResetToCommit?: (oid: string) => void;
  /** Rearranges the commits after this one; not offered on the last commit. */
  onPlanAfterCommit?: (oid: string) => void;
}

export interface GitLogPaneProps
  extends
    GitLogCommitActions,
    GitPaneScrollCallbacks,
    GitLogFilterFields,
    GitLogFilterCallbacks,
    Pick<
      GitWorkbenchViewState,
      | "historyState"
      | "nextCursor"
      | "historyLoadingMore"
      | "commitDetails"
      | "selectedCommitOid"
      | "selectedParentByCommit"
      | "selectedCommitFilePath"
      | "compareMode"
    > {
  context?: GitWorktreeContext;
  storageKey?: string;
  historyReason?: string;
  taskBaseline?: GitWorkbenchViewState["taskBaseline"];
  liveFiltered?: boolean;
  detailLoading?: boolean;
  commits: readonly GitHistoryRow[];
  branches: readonly GitBranchItem[];
  checkedOutBranch: string | null;
  logDiff?: GitLogDiffController;
  onBranchFilterChange: (branch: string | null) => void;
  onBranchAction?: (
    kind: GitSharedBranchActionKind,
    branch: GitBranchItem,
  ) => void;
  onLoadMoreHistory?: () => void;
  onToggleFavorite?: (branch: string) => void;
  onSelectCommit: (oid: string) => void;
  onSelectParent: (commitOid: string, parentOid: string) => void;
  onSelectCommitFile: (path: string) => void;
  onMarkCompareBase?: (oid: string | null) => void;
  onStartCompare?: (baseOid: string, targetOid: string) => void;
  onLoadMoreCompareFiles?: () => void;
  onSwapCompareDirection?: () => void;
  onExitCompare?: () => void;
  onSetTaskBaseline?: (baseOid?: string) => void;
  onCreateBranchFromCommit?: (oid: string) => void;
  onCreateTagCommit?: (oid: string, subject: string) => void;
  onInspectCommitFile?: (path: string, tab: GitFileInspectorTab) => void;
  onRequestCheckout: (branch: string) => void;
  onOpenOccupiedWorktree: (worktreeId: string, path: string) => void;
}
