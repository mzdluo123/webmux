import type { GitWorkbenchViewState } from "../../contracts/git-workbench-schemas";
import type {
  Repository,
  SessionInfo,
  Worktree,
} from "../../contracts/schemas";
import type { writeGitTargetMemory } from "../../domains/workspace/git-workbench-memory";
import type { buildGitRouteHref } from "../shared/route";
import { createGitChangelistsController } from "./git-changelists-controller.svelte";
import { createGitCommitDraftController } from "./git-commit-draft.svelte";
import { createGitCommitOptionsController } from "./git-commit-options.svelte";
import { createGitConflictController } from "./git-conflict-controller.svelte";
import { createGitDiscardController } from "./git-discard-controller.svelte";
import { createGitDivergenceController } from "./git-divergence-controller.svelte";
import { createGitFileInspectorController } from "./git-file-inspector-controller.svelte";
import { createGitLogCompareController } from "./git-log-compare.svelte";
import { createGitLogDiffController } from "./git-log-diff.svelte";
import { createGitLogHistoryController } from "./git-log-history.svelte";
import { createGitOperationsController } from "./git-operations-controller.svelte";
import { createGitPushController } from "./git-push-controller.svelte";
import { createGitRefsManageController } from "./git-refs-manage-controller.svelte";
import { createGitRebasePlanController } from "./git-rebase-plan-controller.svelte";
import { createGitRemoteUpdateController } from "./git-remote-update-controller.svelte";
import { createGitResetController } from "./git-reset-controller.svelte";
import { createGitReviewSyncController } from "./git-review-sync.svelte";
import { createGitShelfController } from "./git-shelf-controller.svelte";
import { createGitStashController } from "./git-stash-controller.svelte";
import { createGitTaskReviewController } from "./git-task-review.svelte";
import { createGitStagingController } from "./git-workbench-staging.svelte";

export interface GitSubControllersBindings {
  getRepoId: () => string;
  getEffectiveWorktreeId: () => string | undefined;
  getWorktreeTargetId: () => string | undefined;
  getDefaultBranch: () => string | null;
  getRepository: () => Repository | undefined;
  getSessions: () => readonly SessionInfo[];
  getView: () => GitWorkbenchViewState;
  patchView: (patch: Partial<GitWorkbenchViewState>) => void;
  persist: (patch: Parameters<typeof writeGitTargetMemory>[2]) => void;
  updateUrl: (
    mode: "push" | "replace",
    overrides?: Partial<Parameters<typeof buildGitRouteHref>[0]>,
  ) => void;
  onSelectChange: (changeId: string) => void;
  onReloadTarget: (
    repo?: Repository,
    wt?: Worktree,
    sessions?: readonly SessionInfo[],
  ) => Promise<void>;
  onRepositoryUpdated?: (repo: Repository) => void;
  onRefreshRepositories?: () => void;
}

export function createGitWorkbenchSubControllers(
  deps: GitSubControllersBindings,
) {
  const commitDraft = createGitCommitDraftController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
  });
  const commitOptions = createGitCommitOptionsController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    onUpdateDraftMessage: (msg) => commitDraft.updateLocalMessage(msg),
  });
  const operations = createGitOperationsController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    onOutcomeRestored: (lastCommitOutcome) => {
      if (lastCommitOutcome) deps.patchView({ lastCommitOutcome });
    },
    onStatusBanner: (statusBanner) => deps.patchView({ statusBanner }),
    onRepositoryUpdated: deps.onRepositoryUpdated,
    onReloadTarget: (repo, wt, sessions = []) =>
      deps.onReloadTarget(repo, wt, sessions),
    onFollowedSettled: async () => {
      const repo = deps.getRepository();
      const id = deps.getEffectiveWorktreeId();
      const wt = repo?.worktrees.find((tree) => tree.id === id);
      deps.onRefreshRepositories?.();
      await deps.onReloadTarget(repo, wt, deps.getSessions());
    },
  });
  const logDiff = createGitLogDiffController({
    getRepoId: deps.getRepoId,
    getEffectiveWorktreeId: deps.getEffectiveWorktreeId,
    getView: deps.getView,
    patchView: deps.patchView,
    persistFileSelection: (path) =>
      deps.persist({ selectedCommitFilePath: path }),
  });
  const logCompare = createGitLogCompareController({
    getRepoId: deps.getRepoId,
    getEffectiveWorktreeId: deps.getEffectiveWorktreeId,
    getView: deps.getView,
    patchView: deps.patchView,
    logDiff,
  });
  const logHistory = createGitLogHistoryController({
    getRepoId: deps.getRepoId,
    getEffectiveWorktreeId: deps.getEffectiveWorktreeId,
    getDefaultBranch: deps.getDefaultBranch,
    getView: deps.getView,
    patchView: deps.patchView,
    persist: deps.persist,
    updateUrl: deps.updateUrl,
    logDiff,
  });
  const reviews = createGitReviewSyncController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    persistReviewedPaths: (reviewedPaths) => deps.persist({ reviewedPaths }),
    onSelectChange: deps.onSelectChange,
    onSelectTaskFile: (path) => taskReview.selectFile(path),
    onStaleRejectedRefresh: () => {
      void staging.refreshActiveSnapshot();
      void taskReview.refresh();
    },
  });
  const taskReview = createGitTaskReviewController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    persist: deps.persist,
    onBaselineChanged: () => {
      if (deps.getView().scope === "task") {
        void logHistory.reloadHistory("refresh");
      }
      void reviews.refreshScope("task");
    },
    onTaskRefreshed: (repoId, wtId, sig) => {
      void reviews.refreshScope("task", repoId, wtId, sig);
    },
  });
  const staging = createGitStagingController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    operations,
    commitOptions,
    onRefreshRepositories: deps.onRefreshRepositories,
    onAfterCommitRefresh: () => {
      void logHistory.reloadHistory("refresh");
      void taskReview.refresh();
    },
    onStagingRefreshed: (repoId, wtId, sig) => {
      void reviews.refreshScope("uncommitted", repoId, wtId, sig);
    },
    onBeforeOpenPreview: () => commitDraft.flushSave(),
    onCommitDraftCleared: () => commitDraft.markClearedAfterCommit(),
  });
  const push = createGitPushController({
    getRepoId: deps.getRepoId,
    getRepoName: () => deps.getView().context.repositoryName,
    getWorktreeId: deps.getWorktreeTargetId,
    operations,
    onRepositoryUpdated: deps.onRepositoryUpdated,
    onRefreshAfterPush: () => {
      deps.onRefreshRepositories?.();
      void logHistory.reloadHistory("refresh");
      void taskReview.refresh();
    },
    onStatusBanner: (statusBanner) => deps.patchView({ statusBanner }),
  });
  const divergence = createGitDivergenceController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    operations,
    onAfterMutation: async () => {
      deps.onRefreshRepositories?.();
      await Promise.all([
        staging.refreshActiveSnapshot(),
        logHistory.reloadHistory("refresh"),
        taskReview.refresh(),
      ]);
    },
    onOpenConflictResolver: (path) => {
      void conflict.openResolver(path);
    },
    onCloseConflictResolver: () => {
      conflict.closeResolver();
    },
  });
  const conflict = createGitConflictController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getInProgress: () => divergence.inProgress,
    onInProgressUpdated: (next) => divergence.setInProgressExternal(next),
    onRefreshStaging: () => staging.refreshActiveSnapshot(),
    onStatusBanner: (statusBanner) => deps.patchView({ statusBanner }),
  });
  const stash = createGitStashController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getView: deps.getView,
    patchView: deps.patchView,
    operations,
    onAfterStashMutation: async () => {
      deps.onRefreshRepositories?.();
      await Promise.all([
        staging.refreshActiveSnapshot(),
        logHistory.reloadHistory("refresh"),
        taskReview.refresh(),
      ]);
    },
    onInProgressUpdated: (next) => divergence.setInProgressExternal(next),
    onOpenConflictResolver: (path) => {
      void conflict.openResolver(path);
    },
  });
  const refsManage = createGitRefsManageController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getRepository: deps.getRepository,
    getSessions: deps.getSessions,
    getView: deps.getView,
    patchView: deps.patchView,
    operations,
    onRefreshRepositories: deps.onRefreshRepositories,
    onAfterRefsChanged: () => {
      void logHistory.reloadHistory("refresh");
    },
  });
  const reset = createGitResetController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    operations,
    flushCommitDraft: () => commitDraft.flushSave(),
    onStatusBanner: (statusBanner) => deps.patchView({ statusBanner }),
    onAfterReset: async (result) => {
      // Amending would now rewrite a different commit than the one chosen.
      void commitOptions.toggleAmend(false);
      deps.onRefreshRepositories?.();
      await Promise.all([
        commitDraft.load(),
        staging.refreshActiveSnapshot(),
        logHistory.reloadHistory("refresh", result.headOid),
        taskReview.refresh(),
      ]);
    },
  });
  const rebasePlan = createGitRebasePlanController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    operations,
    onResult: async (repoId, wtId, result) => {
      // Amending would now rewrite a different commit than the one chosen.
      void commitOptions.toggleAmend(false);
      await divergence.applyResult(repoId, wtId, result);
    },
  });
  const remoteUpdate = createGitRemoteUpdateController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    operations,
    fetchRemotes: () => {
      const repository = deps.getRepository();
      const worktreeId = deps.getWorktreeTargetId();
      return operations.runFetch(
        repository?.worktrees.find((tree) => tree.id === worktreeId),
        deps.getSessions(),
      );
    },
    onUpdated: async ({ repository, summary }) => {
      const worktreeId = deps.getWorktreeTargetId();
      deps.onRepositoryUpdated?.(repository);
      deps.patchView({ statusBanner: summary });
      // The branch list and the counts in the top bar follow the remote.
      await deps.onReloadTarget(
        repository,
        repository.worktrees.find((tree) => tree.id === worktreeId),
        deps.getSessions(),
      );
    },
  });
  const fileInspector = createGitFileInspectorController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    getBranches: () => deps.getView().branches,
    getHeadOid: () => deps.getView().context.headOid,
    onStatusBanner: (statusBanner) => deps.patchView({ statusBanner }),
  });
  const discard = createGitDiscardController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    patchView: deps.patchView,
    getEntryIdentity: (changeId) => staging.getEntry(changeId)?.identity,
    operations,
    onAfterDiscard: async () => {
      deps.onRefreshRepositories?.();
      await Promise.all([
        staging.refreshActiveSnapshot(),
        taskReview.refresh(),
      ]);
    },
  });
  const changelists = createGitChangelistsController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
  });
  const shelf = createGitShelfController({
    onPathsStaged: (paths) => staging.recordStagedPaths(paths),
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeTargetId,
    patchView: deps.patchView,
    getEntryIdentity: (changeId) => staging.getEntry(changeId)?.identity,
    operations,
    onRefreshChanges: async () => {
      deps.onRefreshRepositories?.();
      await Promise.all([
        staging.refreshActiveSnapshot(),
        taskReview.refresh(),
        changelists.refresh(),
      ]);
    },
  });

  function disposeAll() {
    commitDraft.dispose();
    commitOptions.dispose();
    reviews.dispose();
    operations.dispose();
    staging.dispose();
    taskReview.dispose();
    logHistory.dispose();
    logCompare.dispose();
    logDiff.dispose();
    push.dispose();
    divergence.dispose();
    conflict.dispose();
    stash.dispose();
    refsManage.dispose();
    reset.dispose();
    rebasePlan.dispose();
    remoteUpdate.dispose();
    fileInspector.dispose();
    discard.dispose();
    changelists.dispose();
    shelf.dispose();
  }

  function resetAllTargets() {
    commitDraft.resetTarget();
    commitOptions.resetTarget();
    reviews.resetTarget();
    operations.resetTarget();
    staging.resetTarget();
    taskReview.resetTarget();
    logHistory.resetTarget();
    logCompare.resetTarget();
    logDiff.resetTarget();
    push.resetTarget();
    divergence.resetTarget();
    conflict.resetTarget();
    stash.resetTarget();
    refsManage.resetTarget();
    reset.resetTarget();
    rebasePlan.resetTarget();
    remoteUpdate.resetTarget();
    fileInspector.resetTarget();
    discard.resetTarget();
    changelists.resetTarget();
    shelf.resetTarget();
  }

  return {
    commitDraft,
    commitOptions,
    reviews,
    operations,
    staging,
    taskReview,
    logHistory,
    logCompare,
    logDiff,
    push,
    divergence,
    conflict,
    stash,
    refsManage,
    reset,
    rebasePlan,
    remoteUpdate,
    fileInspector,
    discard,
    changelists,
    shelf,
    disposeAll,
    resetAllTargets,
  };
}
