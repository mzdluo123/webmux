import { m } from "$lib/paraglide/messages.js";
import type { GitOperationKind } from "../../contracts/schemas";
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

export interface GitConfirmedDialogDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  operations: GitOperationsController;
}

interface GitDialogTarget {
  repositoryId: string;
  worktreeId: string;
}

/**
 * The requests of a dialog that previews a history change of one worktree and
 * then runs it. Answers for a worktree that is no longer shown are dropped.
 */
export class GitConfirmedDialog {
  loading = $state(false);
  submitting = $state(false);
  error = $state("");
  #deps: GitConfirmedDialogDeps;
  #previewReq = new LatestRequest();
  #disposed = false;

  constructor(deps: GitConfirmedDialogDeps) {
    this.#deps = deps;
  }

  /** The worktree shown now, null while a change runs. */
  #target(): GitDialogTarget | null {
    const repositoryId = this.#deps.getRepoId();
    const worktreeId = this.#deps.getWorktreeId();
    return repositoryId && worktreeId && !this.submitting
      ? { repositoryId, worktreeId }
      : null;
  }

  #shows(target: GitDialogTarget): boolean {
    return (
      !this.#disposed &&
      target.repositoryId === this.#deps.getRepoId() &&
      target.worktreeId === this.#deps.getWorktreeId()
    );
  }

  async preview<T>(options: {
    isActive: () => boolean;
    load: (target: GitDialogTarget, signal: AbortSignal) => Promise<T>;
    onLoaded: (preview: T) => void;
    onCleared?: () => void;
  }): Promise<void> {
    const target = this.#target();
    if (!target) return;
    await runLatestGitPreview({
      tracker: this.#previewReq,
      isActive: () => options.isActive() && this.#shows(target),
      setLoading: (busy) => (this.loading = busy),
      setDialogError: (message) => (this.error = message),
      load: (signal) => options.load(target, signal),
      onLoaded: options.onLoaded,
      onCleared: () => options.onCleared?.(),
    });
  }

  async run<T>(options: {
    kind: GitOperationKind;
    send: (target: GitDialogTarget, clientRequestId: string) => Promise<T>;
    onDone: (result: T, target: GitDialogTarget) => Promise<void>;
    onFailed?: () => void;
  }): Promise<void> {
    const target = this.#target();
    if (!target) return;
    this.submitting = true;
    this.error = "";
    try {
      const result = await this.#sendOnce(target, options.kind, (id) =>
        options.send(target, id),
      );
      if (this.#shows(target)) await options.onDone(result, target);
    } catch (err) {
      if (!this.#shows(target)) return;
      options.onFailed?.();
      this.error = parseGitManageError(err);
    } finally {
      if (this.#shows(target)) {
        this.#deps.operations.clearActive();
        this.submitting = false;
        void this.#deps.operations.refreshOperations(
          target.repositoryId,
          target.worktreeId,
        );
      }
    }
  }

  /**
   * When the answer got lost, the ledger tells whether the server recorded the
   * change; the repeated request then carries the same ID, so the server
   * returns that outcome instead of running again.
   */
  async #sendOnce<T>(
    target: GitDialogTarget,
    kind: GitOperationKind,
    send: (clientRequestId: string) => Promise<T>,
  ): Promise<T> {
    const clientRequestId = generateGitClientRequestId(kind);
    this.#deps.operations.setPhase(
      "running",
      kind,
      m.s7_op_running_kind({ kind: gitOperationKindLabel(kind) }),
      { clientRequestId },
    );
    try {
      return await send(clientRequestId);
    } catch (err) {
      if (!isRecoverableNetworkFailure(err)) throw err;
      const recorded = await this.#deps.operations.recoverByClientRequest({
        ...target,
        kind,
        clientRequestId,
      });
      if (!recorded) throw new Error(m.s7_reset_unconfirmed(), { cause: err });
      return send(clientRequestId);
    }
  }

  reset() {
    this.#previewReq.cancel();
    this.loading = false;
    this.submitting = false;
    this.error = "";
  }

  dispose() {
    this.#disposed = true;
    this.#previewReq.dispose();
  }
}
