import type {
  GitDivergenceResult,
  GitRebasePlanAction,
  GitRebasePlanPreview,
} from "../../contracts/schemas";
import {
  createRebasePlan,
  moveRebaseItem,
  rebasePlanSteps,
  reviewRebasePlan,
  sameRebaseRange,
  type RebasePlanItem,
} from "../../domains/workspace/git-rebase-plan-model";
import { canConfirmPreviewModel } from "../../domains/workspace/git-v2-adapter";
import {
  gitExecuteRebasePlan,
  gitRebasePlanPreview,
} from "../../platform/git-rebase-plan-api";
import {
  GitConfirmedDialog,
  type GitConfirmedDialogDeps,
} from "./git-confirmed-dialog.svelte";

interface GitRebasePlanControllerDeps extends GitConfirmedDialogDeps {
  /** Refreshes the page; opens the conflict resolver when the plan stopped. */
  onResult: (
    repositoryId: string,
    worktreeId: string,
    result: GitDivergenceResult,
  ) => Promise<void>;
}

export type GitRebasePlanController = ReturnType<
  typeof createGitRebasePlanController
>;

/** The plan dialog for the commits after one base commit. */
export function createGitRebasePlanController(
  deps: GitRebasePlanControllerDeps,
) {
  const dialog = new GitConfirmedDialog(deps);
  let baseOid = $state("");
  let preview = $state<GitRebasePlanPreview | null>(null);
  // Edits outlive the confirmation: an expired or refused preview is taken
  // again without starting over, as long as the commits are the same.
  let items = $state.raw<RebasePlanItem[]>([]);
  let replaced = $state(false);
  let result = $state<GitDivergenceResult | null>(null);
  let acknowledgedSessions = $state(false);
  // The consequence that was accepted; editing the plan can change it.
  let acknowledgedPushed = $state<string | null>(null);

  const review = $derived(
    reviewRebasePlan(
      items,
      preview?.commits ?? [],
      preview?.push.state === "unknown",
      preview?.upstream?.commits,
    ),
  );
  const pushedOutcome = $derived(review.upstreamAfter ?? "kept");
  const acknowledged = $derived({
    sessions: acknowledgedSessions,
    pushed: acknowledgedPushed === pushedOutcome,
  });
  const canConfirm = $derived(
    canConfirmPreviewModel(
      preview,
      dialog.loading,
      dialog.submitting,
      acknowledged.sessions,
    ) &&
      !dialog.error &&
      review.runnable &&
      (!review.rewritesPushed || acknowledged.pushed),
  );

  function resetTarget() {
    dialog.reset();
    baseOid = "";
    preview = null;
    items = [];
    replaced = false;
    result = null;
    clearAcknowledged();
  }

  function clearAcknowledged() {
    acknowledgedSessions = false;
    acknowledgedPushed = null;
  }

  async function refreshPreview() {
    const base = baseOid;
    if (!base) return;
    clearAcknowledged();
    await dialog.preview({
      isActive: () => baseOid === base,
      load: ({ repositoryId, worktreeId }, signal) =>
        gitRebasePlanPreview(
          repositoryId,
          worktreeId,
          { baseOid: base },
          signal,
        ),
      onLoaded: (next) => {
        preview = next;
        if (next.blockers.length > 0 || sameRebaseRange(items, next.commits))
          return;
        replaced = items.length > 0;
        items = createRebasePlan(next.commits);
      },
    });
  }

  function patch(hash: string, change: Partial<RebasePlanItem>) {
    if (dialog.submitting) return;
    items = items.map((item) =>
      item.commit.hash === hash ? { ...item, ...change } : item,
    );
  }

  async function confirm() {
    if (!preview || !canConfirm) return;
    const request = {
      confirmationId: preview.confirmationId,
      steps: rebasePlanSteps(review),
      acknowledgeSessions: acknowledged.sessions,
      acknowledgePushed: acknowledged.pushed,
    };
    await dialog.run({
      kind: "interactive_rebase",
      send: ({ repositoryId, worktreeId }, clientRequestId) =>
        gitExecuteRebasePlan(repositoryId, worktreeId, {
          ...request,
          clientRequestId,
        }),
      onDone: async (done, { repositoryId, worktreeId }) => {
        // A stopped plan goes on in the page's bar and conflict resolver.
        if (done.inProgress.active) resetTarget();
        else result = done;
        await deps.onResult(repositoryId, worktreeId, done);
      },
    });
  }

  return {
    /** Request state shown by the dialog. */
    dialog,
    get open() {
      return baseOid !== "";
    },
    get preview() {
      return preview;
    },
    get review() {
      return review;
    },
    /** The commits changed since the last preview and the plan started over. */
    get replaced() {
      return replaced;
    },
    /** Set once the plan finished; the dialog then shows how to recover. */
    get result() {
      return result;
    },
    get acknowledged() {
      return acknowledged;
    },
    get canConfirm() {
      return canConfirm;
    },
    openPlan(oid: string) {
      resetTarget();
      baseOid = oid;
      return refreshPreview();
    },
    refreshPreview,
    move(hash: string, offset: -1 | 1) {
      if (!dialog.submitting) items = moveRebaseItem(items, hash, offset);
    },
    setAction: (hash: string, action: GitRebasePlanAction) =>
      patch(hash, { action }),
    setMessage: (hash: string, message: string) => patch(hash, { message }),
    acknowledge(what: "sessions" | "pushed", checked: boolean) {
      if (what === "sessions") acknowledgedSessions = checked;
      else acknowledgedPushed = checked ? pushedOutcome : null;
    },
    confirm,
    close() {
      if (!dialog.submitting) resetTarget();
    },
    resetTarget,
    dispose: () => dialog.dispose(),
  };
}
