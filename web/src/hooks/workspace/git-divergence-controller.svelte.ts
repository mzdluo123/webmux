import { m } from "$lib/paraglide/messages.js";
import {
  gitAbortOperation,
  gitAbortOperationPreview,
  gitCherryPickPreview,
  gitContinueOperation,
  gitExecuteDivergence,
  gitMergePreview,
  gitOperationState,
  gitRebasePreview,
  gitRevertPreview,
} from "../../platform/git-conflict-api";
import type {
  GitAbortOperationPreview,
  GitDivergenceKind,
  GitDivergencePreview,
  GitDivergenceResult,
  GitInProgressOperation,
} from "../../contracts/schemas";
import type { GitWorkbenchViewState } from "../../contracts/git-workbench-schemas";
import {
  generateGitClientRequestId,
  gitOperationKindLabel,
  isRecoverableNetworkFailure,
} from "../../domains/workspace/git-operations-model";
import { LatestRequest } from "../shared/remote-request.svelte";
import type { GitOperationsController } from "./git-operations-controller.svelte";
import {
  parseGitManageError,
  runLatestGitPreview,
} from "./git-remotes-controller.svelte";

export interface GitDivergenceControllerDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  getView: () => GitWorkbenchViewState;
  patchView: (patch: Partial<GitWorkbenchViewState>) => void;
  operations: GitOperationsController;
  onAfterMutation: () => Promise<void>;
  onOpenConflictResolver?: (path?: string) => void;
  onCloseConflictResolver?: () => void;
}

export function createGitDivergenceController(
  deps: GitDivergenceControllerDeps,
) {
  let inProgress = $state<GitInProgressOperation | null>(null);
  let previewOpen = $state(false);
  let previewKind = $state<GitDivergenceKind>("merge");
  let preview = $state<GitDivergencePreview | null>(null);
  let abortOpen = $state(false);
  let abortPreview = $state<GitAbortOperationPreview | null>(null);
  let loadingPreview = $state(false);
  let submitting = $state(false);
  let dialogError = $state("");
  let acknowledgeSessions = $state(false);

  const stateReq = new LatestRequest();
  const previewReq = new LatestRequest();
  let disposed = false;

  function syncContextOperation(next: GitInProgressOperation | null) {
    inProgress = next;
    const cur = deps.getView();
    const nextOp = next?.active ? (next.kind ?? "merge") : null;
    if (cur.context.operationInProgress !== nextOp) {
      deps.patchView({
        context: {
          ...cur.context,
          operationInProgress: nextOp,
        },
      });
    }
  }

  function dispose() {
    disposed = true;
    stateReq.dispose();
    previewReq.dispose();
  }

  function resetTarget() {
    stateReq.cancel();
    previewReq.cancel();
    inProgress = null;
    previewOpen = false;
    preview = null;
    abortOpen = false;
    abortPreview = null;
    loadingPreview = false;
    submitting = false;
    dialogError = "";
    acknowledgeSessions = false;
  }

  async function refreshState(
    repoId = deps.getRepoId(),
    wtId = deps.getWorktreeId(),
    signal?: AbortSignal,
  ): Promise<GitInProgressOperation | null> {
    if (!repoId || !wtId || disposed) {
      syncContextOperation(null);
      return null;
    }
    const req = stateReq.begin();
    const effectiveSignal = signal ?? req.signal;
    try {
      const res = await gitOperationState(repoId, wtId, effectiveSignal);
      if (
        !req.current() ||
        disposed ||
        effectiveSignal.aborted ||
        repoId !== deps.getRepoId() ||
        wtId !== deps.getWorktreeId()
      ) {
        return res;
      }
      syncContextOperation(res);
      return res;
    } catch {
      return inProgress;
    }
  }

  function isSameTarget(repoId: string, wtId: string | undefined): boolean {
    return (
      !disposed && repoId === deps.getRepoId() && wtId === deps.getWorktreeId()
    );
  }

  async function runOpenPreview(
    kind: GitDivergenceKind,
    loader: (
      repoId: string,
      wtId: string,
      signal: AbortSignal,
    ) => Promise<GitDivergencePreview>,
  ) {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || !wtId) {
      deps.patchView({
        statusBanner: m.s7_div_select_writable_wt(),
      });
      return;
    }
    previewKind = kind;
    previewOpen = true;
    preview = null;
    acknowledgeSessions = false;
    await runLatestGitPreview({
      tracker: previewReq,
      isActive: () => previewOpen && isSameTarget(repoId, wtId),
      setLoading: (busy) => (loadingPreview = busy),
      setDialogError: (msg) => (dialogError = msg),
      load: (signal) => loader(repoId, wtId, signal),
      onLoaded: (res) => {
        preview = res;
      },
      onCleared: () => {
        preview = null;
        acknowledgeSessions = false;
      },
    });
  }

  function openMergePreview(refKind: "local" | "remote", refName: string) {
    return runOpenPreview("merge", (repoId, wtId, signal) =>
      gitMergePreview(repoId, wtId, { refKind, refName }, signal),
    );
  }

  function openRebasePreview(refKind: "local" | "remote", refName: string) {
    return runOpenPreview("rebase", (repoId, wtId, signal) =>
      gitRebasePreview(repoId, wtId, { refKind, refName }, signal),
    );
  }

  function openCherryPickPreview(commitOid: string) {
    return runOpenPreview("cherry_pick", (repoId, wtId, signal) =>
      gitCherryPickPreview(repoId, wtId, { commitOid }, signal),
    );
  }

  function openRevertPreview(commitOid: string) {
    return runOpenPreview("revert", (repoId, wtId, signal) =>
      gitRevertPreview(repoId, wtId, { commitOid }, signal),
    );
  }

  function closePreview() {
    if (submitting) return;
    previewReq.cancel();
    loadingPreview = false;
    previewOpen = false;
    preview = null;
    dialogError = "";
    acknowledgeSessions = false;
  }

  async function applyDivergenceResult(
    repoId: string,
    wtId: string,
    res: GitDivergenceResult,
  ) {
    if (!isSameTarget(repoId, wtId)) return;
    syncContextOperation(res.inProgress);
    deps.patchView({ statusBanner: res.summary });
    await deps.onAfterMutation();
    if (!isSameTarget(repoId, wtId)) return;
    await deps.operations.refreshOperations(repoId, wtId);
    if (!isSameTarget(repoId, wtId)) return;
    if (res.outcome === "conflicted" || res.inProgress.conflictedCount > 0) {
      deps.onOpenConflictResolver?.(res.inProgress.conflictedFiles[0]?.path);
    } else if (!res.inProgress.active) {
      deps.onCloseConflictResolver?.();
    }
  }

  function beginConfirmedAction(
    kind: GitDivergenceKind | "abort" | "continue",
    label: string,
  ): { repoId: string; wtId: string; clientRequestId: string } | null {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || !wtId || submitting) return null;
    submitting = true;
    dialogError = "";
    const clientRequestId = generateGitClientRequestId(kind);
    deps.operations.setPhase("running", kind, label, { clientRequestId });
    return { repoId, wtId, clientRequestId };
  }

  async function confirmDivergence() {
    const cur = preview;
    if (
      !previewOpen ||
      loadingPreview ||
      submitting ||
      !cur?.confirmationId ||
      cur.kind !== previewKind ||
      cur.blockers.length > 0 ||
      cur.alreadyUpToDate ||
      (cur.sessions.length > 0 && !acknowledgeSessions)
    ) {
      return;
    }
    const ack = acknowledgeSessions;
    const ctx = beginConfirmedAction(
      cur.kind,
      m.s7_op_running_kind({ kind: gitOperationKindLabel(cur.kind) }),
    );
    if (!ctx) return;
    const { repoId, wtId, clientRequestId } = ctx;
    try {
      const res = await gitExecuteDivergence(repoId, wtId, cur.kind, {
        confirmationId: cur.confirmationId,
        acknowledgeSessions: ack,
        clientRequestId,
      });
      if (!isSameTarget(repoId, wtId)) return;
      previewOpen = false;
      preview = null;
      acknowledgeSessions = false;
      await applyDivergenceResult(repoId, wtId, res);
    } catch (err) {
      if (isSameTarget(repoId, wtId)) {
        preview = null;
        acknowledgeSessions = false;
      }
      if (isRecoverableNetworkFailure(err)) {
        const recovered = await deps.operations.recoverByClientRequest({
          repositoryId: repoId,
          worktreeId: wtId,
          kind: cur.kind,
          clientRequestId,
        });
        const latestState = await refreshState(repoId, wtId);
        if (!isSameTarget(repoId, wtId)) return;
        if (recovered || latestState?.active) {
          previewOpen = false;
          preview = null;
          deps.patchView({
            statusBanner:
              recovered?.summary || m.s7_div_recovered_in_progress(),
          });
          await deps.onAfterMutation();
          if (
            isSameTarget(repoId, wtId) &&
            latestState &&
            latestState.conflictedCount > 0
          ) {
            deps.onOpenConflictResolver?.(latestState.conflictedFiles[0]?.path);
          }
          return;
        }
      }
      if (isSameTarget(repoId, wtId)) {
        dialogError = parseGitManageError(err);
      }
    } finally {
      if (isSameTarget(repoId, wtId)) {
        deps.operations.clearActive();
        submitting = false;
      }
    }
  }

  async function continueOperation() {
    const cur = inProgress;
    if (!cur?.active || !cur.kind) return;
    const ctx = beginConfirmedAction("continue", m.s7_div_continuing_phase());
    if (!ctx) return;
    const { repoId, wtId, clientRequestId } = ctx;
    try {
      const res = await gitContinueOperation(repoId, wtId, {
        kind: cur.kind,
        clientRequestId,
      });
      await applyDivergenceResult(repoId, wtId, res);
    } catch (err) {
      if (isSameTarget(repoId, wtId)) {
        deps.patchView({
          statusBanner: m.s7_div_continue_failed({
            error: parseGitManageError(err),
          }),
        });
        await refreshState(repoId, wtId);
        await deps.operations.refreshOperations(repoId, wtId);
      }
    } finally {
      if (isSameTarget(repoId, wtId)) {
        deps.operations.clearActive();
        submitting = false;
      }
    }
  }

  async function openAbortPreview() {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || !wtId) return;
    abortOpen = true;
    abortPreview = null;
    acknowledgeSessions = false;
    await runLatestGitPreview({
      tracker: previewReq,
      isActive: () => abortOpen && isSameTarget(repoId, wtId),
      setLoading: (busy) => (loadingPreview = busy),
      setDialogError: (msg) => (dialogError = msg),
      load: (signal) => gitAbortOperationPreview(repoId, wtId, signal),
      onLoaded: (res) => {
        abortPreview = res;
      },
      onCleared: () => {
        abortPreview = null;
        acknowledgeSessions = false;
      },
    });
  }

  function closeAbortPreview() {
    if (submitting) return;
    previewReq.cancel();
    loadingPreview = false;
    abortOpen = false;
    abortPreview = null;
    dialogError = "";
    acknowledgeSessions = false;
  }

  async function confirmAbort() {
    const cur = abortPreview;
    if (
      !abortOpen ||
      loadingPreview ||
      submitting ||
      !cur?.confirmationId ||
      cur.blockers.length > 0 ||
      (cur.sessions.length > 0 && !acknowledgeSessions)
    ) {
      return;
    }
    const ack = acknowledgeSessions;
    const ctx = beginConfirmedAction("abort", m.s7_div_aborting_phase());
    if (!ctx) return;
    const { repoId, wtId, clientRequestId } = ctx;
    try {
      const res = await gitAbortOperation(repoId, wtId, {
        confirmationId: cur.confirmationId,
        acknowledgeSessions: ack,
        clientRequestId,
      });
      if (!isSameTarget(repoId, wtId)) return;
      abortOpen = false;
      abortPreview = null;
      acknowledgeSessions = false;
      await applyDivergenceResult(repoId, wtId, res);
    } catch (err) {
      if (isSameTarget(repoId, wtId)) {
        abortPreview = null;
        acknowledgeSessions = false;
        dialogError = parseGitManageError(err);
        await refreshState(repoId, wtId);
      }
    } finally {
      if (isSameTarget(repoId, wtId)) {
        deps.operations.clearActive();
        submitting = false;
      }
    }
  }

  return {
    get inProgress() {
      return inProgress;
    },
    get previewOpen() {
      return previewOpen;
    },
    get previewKind() {
      return previewKind;
    },
    get preview() {
      return preview;
    },
    get abortOpen() {
      return abortOpen;
    },
    get abortPreview() {
      return abortPreview;
    },
    get loadingPreview() {
      return loadingPreview;
    },
    get submitting() {
      return submitting;
    },
    get dialogError() {
      return dialogError;
    },
    get acknowledgeSessions() {
      return acknowledgeSessions;
    },
    setAcknowledgeSessions(next: boolean) {
      acknowledgeSessions = next;
    },
    setInProgressExternal: syncContextOperation,
    dispose,
    resetTarget,
    refreshState,
    openMergePreview,
    openRebasePreview,
    openCherryPickPreview,
    openRevertPreview,
    closePreview,
    confirmDivergence,
    applyResult: applyDivergenceResult,
    continueOperation,
    openAbortPreview,
    closeAbortPreview,
    confirmAbort,
  };
}
