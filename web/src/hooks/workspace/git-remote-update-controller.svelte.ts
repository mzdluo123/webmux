import { m } from "$lib/paraglide/messages.js";
import type {
  FetchResult,
  GitForcePushPreview,
  GitRemoteBranchDeletePreview,
  GitRemoteUpdateResult,
} from "../../contracts/schemas";
import { canConfirmPreviewModel } from "../../domains/workspace/git-v2-adapter";
import {
  gitForcePush,
  gitForcePushPreview,
  gitRemoteBranchDelete,
  gitRemoteBranchDeletePreview,
} from "../../platform/git-remote-update-api";
import {
  GitConfirmedDialog,
  type GitConfirmedDialogDeps,
} from "./git-confirmed-dialog.svelte";

interface GitRemoteUpdateControllerDeps extends GitConfirmedDialogDeps {
  /** Fetches every remote; null when that did not finish. */
  fetchRemotes: () => Promise<readonly FetchResult[] | null>;
  onUpdated: (result: GitRemoteUpdateResult) => Promise<void>;
}

type GitRemoteUpdateTarget =
  | { kind: "force_push"; branch: string }
  | { kind: "remote_branch_delete"; trackingRef: string };

interface GitRemoteUpdateAcknowledgements {
  /** The update itself. */
  update: boolean;
  /** Commits that are unknown here or that only the remote branch holds. */
  loss: boolean;
  sessions: boolean;
}
const NONE_ACKNOWLEDGED: GitRemoteUpdateAcknowledgements = {
  update: false,
  loss: false,
  sessions: false,
};

export type GitRemoteUpdateController = ReturnType<
  typeof createGitRemoteUpdateController
>;

/** Replacing a diverged remote branch and deleting one share a dialog. */
export function createGitRemoteUpdateController(
  deps: GitRemoteUpdateControllerDeps,
) {
  const dialog = new GitConfirmedDialog(deps);
  let target = $state<GitRemoteUpdateTarget | null>(null);
  let forcePush = $state<GitForcePushPreview | null>(null);
  let deletion = $state<GitRemoteBranchDeletePreview | null>(null);
  let result = $state<GitRemoteUpdateResult | null>(null);
  let acknowledged = $state({ ...NONE_ACKNOWLEDGED });
  let branchName = $state("");
  let fetching = $state(false);

  const losesCommits = $derived(
    forcePush
      ? forcePush.replaced === null
      : deletion !== null && deletion.unmerged?.total !== 0,
  );
  const mustTypeName = $derived(Boolean(forcePush?.protection));
  const canConfirm = $derived(
    canConfirmPreviewModel(
      forcePush ?? deletion,
      dialog.loading || fetching,
      dialog.submitting,
      acknowledged.sessions,
    ) &&
      acknowledged.update &&
      (!losesCommits || acknowledged.loss) &&
      (!mustTypeName || branchName === forcePush?.target),
  );

  function clearPreview() {
    forcePush = null;
    deletion = null;
    acknowledged = { ...NONE_ACKNOWLEDGED };
    branchName = "";
  }

  function resetTarget() {
    dialog.reset();
    target = null;
    result = null;
    fetching = false;
    clearPreview();
  }

  async function refreshPreview() {
    const current = target;
    if (!current || dialog.submitting) return;
    result = null;
    clearPreview();
    const isActive = () => target === current;
    if (current.kind === "force_push") {
      await dialog.preview({
        isActive,
        load: ({ repositoryId }, signal) =>
          gitForcePushPreview(repositoryId, current.branch, signal),
        onLoaded: (next) => (forcePush = next),
        onCleared: clearPreview,
      });
    } else {
      await dialog.preview({
        isActive,
        load: ({ repositoryId }, signal) =>
          gitRemoteBranchDeletePreview(
            repositoryId,
            current.trackingRef,
            signal,
          ),
        onLoaded: (next) => (deletion = next),
        onCleared: clearPreview,
      });
    }
  }

  /**
   * The only way on after the remote moved: the user looks at the fetched
   * commits and confirms again from the start.
   */
  async function fetchAndReview() {
    const current = target;
    const remote = result?.remote ?? (forcePush ?? deletion)?.remote;
    if (!current || !remote || fetching || dialog.submitting) return;
    fetching = true;
    dialog.error = "";
    const results = await deps.fetchRemotes();
    if (target !== current) return;
    fetching = false;
    const own = results?.find((item) => item.remote === remote);
    if (own?.status !== "ok") {
      dialog.error = m.s6_remote_update_fetch_failed({
        remote,
        error: own?.message || m.s6_remote_update_fetch_unfinished(),
      });
      return;
    }
    await refreshPreview();
  }

  async function confirm() {
    if (!canConfirm) return;
    const force = forcePush;
    const confirmationId = (force ?? deletion)!.confirmationId;
    const acknowledgeSessions = acknowledged.sessions;
    const acknowledgeLoss = losesCommits && acknowledged.loss;
    const typed = branchName;
    await dialog.run({
      kind: force ? "force_push" : "remote_branch_delete",
      send: ({ repositoryId, worktreeId }, clientRequestId) => {
        const request = {
          confirmationId,
          clientRequestId,
          worktreeId,
          acknowledgeSessions,
        };
        return force
          ? gitForcePush(repositoryId, {
              ...request,
              acknowledgeReplaced: true,
              acknowledgeUnknown: acknowledgeLoss,
              ...(force.protection ? { branchName: typed } : {}),
            })
          : gitRemoteBranchDelete(repositoryId, {
              ...request,
              acknowledgeDelete: true,
              acknowledgeUnmerged: acknowledgeLoss,
            });
      },
      onDone: async (done) => {
        clearPreview();
        result = done;
        await deps.onUpdated(done);
      },
      onFailed: clearPreview,
    });
  }

  function open(next: GitRemoteUpdateTarget) {
    resetTarget();
    target = next;
    return refreshPreview();
  }

  return {
    /** Request state shown by the dialog. */
    dialog,
    /** What the open dialog does; null while it is closed. */
    get kind() {
      return target?.kind ?? null;
    },
    get forcePush() {
      return forcePush;
    },
    get deletion() {
      return deletion;
    },
    /** Set once the remote answered, or did not. */
    get result() {
      return result;
    },
    get acknowledged() {
      return acknowledged;
    },
    get branchName() {
      return branchName;
    },
    get losesCommits() {
      return losesCommits;
    },
    get mustTypeName() {
      return mustTypeName;
    },
    get fetching() {
      return fetching;
    },
    get canConfirm() {
      return canConfirm;
    },
    openForcePush: (branch: string) => open({ kind: "force_push", branch }),
    openRemoteDelete: (trackingRef: string) =>
      open({ kind: "remote_branch_delete", trackingRef }),
    acknowledge(what: keyof GitRemoteUpdateAcknowledgements, checked: boolean) {
      acknowledged = { ...acknowledged, [what]: checked };
    },
    setBranchName(next: string) {
      branchName = next;
    },
    refreshPreview,
    fetchAndReview,
    confirm,
    close() {
      if (!dialog.submitting) resetTarget();
    },
    resetTarget,
    dispose: () => dialog.dispose(),
  };
}
