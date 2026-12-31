import { m } from "$lib/paraglide/messages.js";
import type {
  GitResetKind,
  GitResetMode,
  GitResetPreview,
  GitResetResult,
  GitUndoDraftAction,
} from "../../contracts/schemas";
import {
  generateGitClientRequestId,
  gitOperationKindLabel,
  isRecoverableNetworkFailure,
} from "../../domains/workspace/git-operations-model";
import { canConfirmPreviewModel } from "../../domains/workspace/git-v2-adapter";
import {
  gitReset,
  gitResetPreview,
  gitUndoCommit,
  gitUndoCommitPreview,
} from "../../platform/git-reset-api";
import { LatestRequest } from "../shared/remote-request.svelte";
import type { GitOperationsController } from "./git-operations-controller.svelte";
import {
  parseGitManageError,
  runLatestGitPreview,
} from "./git-remotes-controller.svelte";

export interface GitResetControllerDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  operations: GitOperationsController;
  /** Saves pending draft edits; false when they are not on the server. */
  flushCommitDraft: () => Promise<boolean>;
  onStatusBanner: (banner: string) => void;
  onAfterReset: (result: GitResetResult) => Promise<void>;
}

interface GitResetAcknowledgements {
  sessions: boolean;
  pushed: boolean;
  hard: boolean;
}
const NONE_ACKNOWLEDGED: GitResetAcknowledgements = {
  sessions: false,
  pushed: false,
  hard: false,
};

/** Undo of the last commit and reset to a chosen commit share one dialog. */
export interface GitResetController {
  /** What the open dialog does; null while it is closed. */
  readonly kind: GitResetKind | null;
  readonly mode: GitResetMode;
  readonly preview: GitResetPreview | null;
  /** Set once the reset ran; the dialog then shows how to recover. */
  readonly result: GitResetResult | null;
  readonly loading: boolean;
  readonly submitting: boolean;
  readonly dialogError: string;
  readonly acknowledged: GitResetAcknowledgements;
  readonly draftAction: GitUndoDraftAction | undefined;
  readonly pushedRisk: boolean;
  readonly canConfirm: boolean;
  acknowledge(what: keyof GitResetAcknowledgements, checked: boolean): void;
  setDraftAction(next: GitUndoDraftAction): void;
  openUndo(): Promise<void>;
  openReset(oid: string): Promise<void>;
  setMode(next: GitResetMode): void;
  refreshPreview(): Promise<void>;
  confirm(): Promise<void>;
  close(): void;
  resetTarget(): void;
  dispose(): void;
}

export function createGitResetController(
  deps: GitResetControllerDeps,
): GitResetController {
  let kind = $state<GitResetKind | null>(null);
  let mode = $state<GitResetMode>("mixed");
  let targetOid = $state("");
  let preview = $state<GitResetPreview | null>(null);
  let result = $state<GitResetResult | null>(null);
  let loading = $state(false);
  let submitting = $state(false);
  let dialogError = $state("");
  let acknowledged = $state({ ...NONE_ACKNOWLEDGED });
  let draftAction = $state<GitUndoDraftAction | undefined>(undefined);
  const previewReq = new LatestRequest();
  /** Changes when the dialog runs again or closes. */
  let runs = 0;
  let disposed = false;

  const pushedRisk = $derived(
    preview !== null &&
      (preview.leaving.pushed > 0 ||
        (preview.leaving.total > 0 && preview.push.state === "unknown")),
  );
  const canConfirm = $derived(
    canConfirmPreviewModel(
      preview,
      loading,
      submitting,
      acknowledged.sessions,
    ) &&
      (!pushedRisk || acknowledged.pushed) &&
      (preview?.mode !== "hard" || acknowledged.hard) &&
      (preview?.draft?.state !== "conflict" || draftAction !== undefined),
  );

  const sameTarget = (repoId: string, wtId: string) =>
    !disposed && repoId === deps.getRepoId() && wtId === deps.getWorktreeId();

  function clearPreview() {
    preview = null;
    acknowledged = { ...NONE_ACKNOWLEDGED };
    draftAction = undefined;
  }

  function resetTarget() {
    runs++;
    previewReq.cancel();
    kind = null;
    result = null;
    loading = false;
    submitting = false;
    dialogError = "";
    clearPreview();
  }

  async function refreshPreview() {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    const current = kind;
    if (!repoId || !wtId || !current || submitting) return;
    clearPreview();
    await runLatestGitPreview({
      tracker: previewReq,
      isActive: () => kind === current && sameTarget(repoId, wtId),
      setLoading: (busy) => (loading = busy),
      setDialogError: (message) => (dialogError = message),
      load: async (signal) => {
        if (current === "reset")
          return gitResetPreview(repoId, wtId, { targetOid, mode }, signal);
        // The server compares the undone message with the draft it stores.
        if (!(await deps.flushCommitDraft()))
          throw new Error(m.s7_reset_draft_unsaved());
        return gitUndoCommitPreview(repoId, wtId, signal);
      },
      onLoaded: (next) => (preview = next),
      onCleared: clearPreview,
    });
  }

  function openUndo() {
    resetTarget();
    kind = "undo_commit";
    return refreshPreview();
  }

  function openReset(oid: string) {
    resetTarget();
    kind = "reset";
    targetOid = oid;
    mode = "mixed";
    return refreshPreview();
  }

  function setMode(next: GitResetMode) {
    if (submitting || next === mode) return;
    mode = next;
    void refreshPreview();
  }

  function close() {
    if (!submitting) resetTarget();
  }

  function execute(
    repoId: string,
    wtId: string,
    confirmed: GitResetPreview,
    clientRequestId: string,
  ) {
    const request = {
      confirmationId: confirmed.confirmationId,
      clientRequestId,
      acknowledgeSessions: acknowledged.sessions,
      acknowledgePushed: acknowledged.pushed,
    };
    return confirmed.kind === "reset"
      ? () =>
          gitReset(repoId, wtId, {
            ...request,
            acknowledgeHard: confirmed.mode === "hard" && acknowledged.hard,
          })
      : () =>
          gitUndoCommit(repoId, wtId, {
            ...request,
            ...(draftAction ? { draftAction } : {}),
          });
  }

  async function confirm() {
    const confirmed = preview;
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!confirmed || !canConfirm || !repoId || !wtId) return;
    const started = ++runs;
    submitting = true;
    dialogError = "";
    let refreshed: Promise<void> | undefined;
    const clientRequestId = generateGitClientRequestId(confirmed.kind);
    deps.operations.setPhase(
      "running",
      confirmed.kind,
      m.s7_op_running_kind({ kind: gitOperationKindLabel(confirmed.kind) }),
      { clientRequestId },
    );
    const run = execute(repoId, wtId, confirmed, clientRequestId);
    try {
      const done = await run().catch(async (err: unknown) => {
        if (!isRecoverableNetworkFailure(err)) throw err;
        const recorded = await deps.operations.recoverByClientRequest({
          repositoryId: repoId,
          worktreeId: wtId,
          kind: confirmed.kind,
          clientRequestId,
        });
        if (!recorded) throw new Error(m.s7_reset_unconfirmed());
        // The recorded request ID makes the server return that outcome
        // instead of resetting again.
        return run();
      });
      if (!sameTarget(repoId, wtId)) return;
      clearPreview();
      result = done;
      deps.onStatusBanner(done.summary);
      // The dialog is free again once the server answered, so it can be closed
      // while the page behind it refreshes.
      refreshed = deps.onAfterReset(done);
    } catch (err) {
      if (!sameTarget(repoId, wtId)) return;
      clearPreview();
      dialogError = parseGitManageError(err);
    } finally {
      if (sameTarget(repoId, wtId)) {
        deps.operations.clearActive();
        submitting = false;
        void deps.operations.refreshOperations(repoId, wtId);
      }
    }
    try {
      await refreshed;
    } catch (err) {
      if (started === runs && sameTarget(repoId, wtId))
        dialogError = parseGitManageError(err);
    }
  }

  return {
    get kind() {
      return kind;
    },
    get mode() {
      return mode;
    },
    get preview() {
      return preview;
    },
    get result() {
      return result;
    },
    get loading() {
      return loading;
    },
    get submitting() {
      return submitting;
    },
    get dialogError() {
      return dialogError;
    },
    get acknowledged() {
      return acknowledged;
    },
    get draftAction() {
      return draftAction;
    },
    get pushedRisk() {
      return pushedRisk;
    },
    get canConfirm() {
      return canConfirm;
    },
    acknowledge(what, checked) {
      acknowledged = { ...acknowledged, [what]: checked };
    },
    setDraftAction(next) {
      draftAction = next;
    },
    openUndo,
    openReset,
    setMode,
    refreshPreview,
    confirm,
    close,
    resetTarget,
    dispose() {
      disposed = true;
      previewReq.dispose();
    },
  };
}
