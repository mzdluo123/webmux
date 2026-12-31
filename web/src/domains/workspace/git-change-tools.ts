import type { GitChangelist, GitLineSelection } from "../../contracts/schemas";

/** Shelving and patch export for the changes shown in the Commit pane. */
export interface GitPatchTools {
  shelveFiles: (changeIds: readonly string[]) => void;
  shelveHunk: (changeId: string, hunkId: string) => void;
  shelveLines: (
    changeId: string,
    selections: readonly GitLineSelection[],
  ) => void;
  exportFiles: (changeIds: readonly string[]) => void;
}

/** The changelist grouping of the current worktree. */
export interface GitChangelistTools {
  readonly lists: readonly GitChangelist[];
  /** Whether changes are shown by changelist instead of by Git state. */
  readonly grouped: boolean;
  readonly saving: boolean;
  readonly error: string;
  setGrouped: (grouped: boolean) => void;
  /** Asks for the target list, or for a name while there is no list yet. */
  openMove: (paths: readonly string[]) => void;
  openCreate: () => void;
  openRename: (list: GitChangelist) => void;
  openDelete: (list: GitChangelist) => void;
  removeIdle: (listId: string, paths: readonly string[]) => void;
}

/** Staging, discarding, shelving and grouping of the listed changes. */
export interface GitChangeListActions {
  onStageChange: (changeId: string) => void;
  onStageGroup?: (
    op: "stage" | "unstage",
    group: "staged" | "unstaged" | "untracked",
  ) => void;
  onDiscardChanges?: (
    changeIds: readonly string[],
    paths: readonly string[],
  ) => void;
  patchTools?: GitPatchTools;
  changelists?: GitChangelistTools;
}
