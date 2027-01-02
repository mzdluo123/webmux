import { m } from "$lib/paraglide/messages.js";
import type {
  GitResetKind,
  GitResetMode,
  GitResetPreview,
  GitResetResult,
  GitUndoDraftAction,
} from "../../contracts/schemas";
import { canConfirmPreviewModel } from "../../domains/workspace/git-v2-adapter";
import {
  gitReset,
  gitResetPreview,
  gitUndoCommit,
  gitUndoCommitPreview,
} from "../../platform/git-reset-api";
import {
  GitConfirmedDialog,
  type GitConfirmedDialogDeps,
} from "./git-confirmed-dialog.svelte";

export interface GitResetControllerDeps extends GitConfirmedDialogDeps {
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
  const dialog = new GitConfirmedDialog(deps);
  let kind = $state<GitResetKind | null>(null);
  let mode = $state<GitResetMode>("mixed");
  let targetOid = $state("");
  let preview = $state<GitResetPreview | null>(null);
  let result = $state<GitResetResult | null>(null);
  let acknowledged = $state({ ...NONE_ACKNOWLEDGED });
  let draftAction = $state<GitUndoDraftAction | undefined>(undefined);

  const pushedRisk = $derived(
    preview !== null &&
      (preview.leaving.pushed > 0 ||
        (preview.leaving.total > 0 && preview.push.state === "unknown")),
  );
  const canConfirm = $derived(
    canConfirmPreviewModel(
      preview,
      dialog.loading,
      dialog.submitting,
      acknowledged.sessions,
    ) &&
      (!pushedRisk || acknowledged.pushed) &&
      (preview?.mode !== "hard" || acknowledged.hard) &&
      (preview?.draft?.state !== "conflict" || draftAction !== undefined),
  );

  function clearPreview() {
    preview = null;
    acknowledged = { ...NONE_ACKNOWLEDGED };
    draftAction = undefined;
  }

  function resetTarget() {
    dialog.reset();
    kind = null;
    result = null;
    clearPreview();
  }

  async function refreshPreview() {
    const current = kind;
    if (!current || dialog.submitting) return;
    clearPreview();
    await dialog.preview({
      isActive: () => kind === current,
      load: async ({ repositoryId, worktreeId }, signal) => {
        if (current === "reset")
          return gitResetPreview(
            repositoryId,
            worktreeId,
            { targetOid, mode },
            signal,
          );
        // The server compares the undone message with the draft it stores.
        if (!(await deps.flushCommitDraft()))
          throw new Error(m.s7_reset_draft_unsaved());
        return gitUndoCommitPreview(repositoryId, worktreeId, signal);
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
    if (dialog.submitting || next === mode) return;
    mode = next;
    void refreshPreview();
  }

  function close() {
    if (!dialog.submitting) resetTarget();
  }

  async function confirm() {
    const confirmed = preview;
    if (!confirmed || !canConfirm) return;
    const request = {
      confirmationId: confirmed.confirmationId,
      acknowledgeSessions: acknowledged.sessions,
      acknowledgePushed: acknowledged.pushed,
    };
    const undo = { ...request, ...(draftAction ? { draftAction } : {}) };
    const reset = {
      ...request,
      acknowledgeHard: confirmed.mode === "hard" && acknowledged.hard,
    };
    await dialog.run({
      kind: confirmed.kind,
      send: ({ repositoryId, worktreeId }, clientRequestId) =>
        confirmed.kind === "reset"
          ? gitReset(repositoryId, worktreeId, { ...reset, clientRequestId })
          : gitUndoCommit(repositoryId, worktreeId, {
              ...undo,
              clientRequestId,
            }),
      onDone: async (done) => {
        clearPreview();
        result = done;
        deps.onStatusBanner(done.summary);
        await deps.onAfterReset(done);
      },
      onFailed: clearPreview,
    });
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
      return dialog.loading;
    },
    get submitting() {
      return dialog.submitting;
    },
    get dialogError() {
      return dialog.error;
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
    dispose: () => dialog.dispose(),
  };
}
