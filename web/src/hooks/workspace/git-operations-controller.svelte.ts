import { m } from "$lib/paraglide/messages.js";
import { SvelteSet } from "svelte/reactivity";
import { fetchRepositoryRemotes } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { gitOperation, gitOperations } from "../../platform/git-api";
import type {
  GitActiveOperationPhase,
  GitActiveOperationState,
  GitCommitOutcome,
  GitOperation,
  GitOperationKind,
} from "../../contracts/git-workbench-schemas";
import type {
  FetchResult,
  Repository,
  SessionInfo,
  Worktree,
} from "../../contracts/schemas";
import {
  findRestorableAttentionOperation,
  generateGitClientRequestId,
  gitOperationKindLabel,
  isRecoverableNetworkFailure,
  isTerminalGitOperationStatus,
  mapGitOperationToCommitOutcome,
} from "../../domains/workspace/git-operations-model";
import { LatestRequest } from "../shared/remote-request.svelte";

export interface GitOperationsControllerDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  onOutcomeRestored: (outcome: GitCommitOutcome | null) => void;
  onStatusBanner: (banner: string) => void;
  onRepositoryUpdated?: (repo: Repository) => void;
  onReloadTarget?: (
    repo?: Repository,
    wt?: Worktree,
    sessions?: readonly SessionInfo[],
  ) => Promise<void>;
  /** An operation this page only followed has settled; HEAD may have moved. */
  onFollowedSettled?: () => Promise<void>;
}

const POLL_DELAYS_MS = [150, 300, 600, 1000, 1500, 2000];
/** Interval for an operation the server still reports as unfinished. */
const UNFINISHED_POLL_MS = 2000;

function delayMs(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener(
      "abort",
      () => {
        clearTimeout(timer);
        resolve();
      },
      { once: true },
    );
  });
}

export function createGitOperationsController(
  deps: GitOperationsControllerDeps,
) {
  let operations = $state<GitOperation[]>([]);
  let active = $state<GitActiveOperationState | null>(null);
  let fetching = $state(false);
  const acknowledgedIds = new SvelteSet<string>();
  const listReq = new LatestRequest();
  let activeFetchSeq = 0;
  let disposed = false;
  let unfinishedTimer: ReturnType<typeof setTimeout> | undefined;

  function isSameTarget(repoId: string, wtId: string | undefined): boolean {
    return (
      !disposed && repoId === deps.getRepoId() && wtId === deps.getWorktreeId()
    );
  }

  function dispose() {
    disposed = true;
    clearTimeout(unfinishedTimer);
    activeFetchSeq += 1;
    listReq.dispose();
  }

  function resetTarget() {
    clearTimeout(unfinishedTimer);
    activeFetchSeq += 1;
    listReq.cancel();
    operations = [];
    active = null;
    fetching = false;
  }

  function setPhase(
    phase: GitActiveOperationPhase,
    kind: GitOperationKind,
    summary: string,
    extra: { operationId?: string; clientRequestId?: string } = {},
  ) {
    if (phase === "idle") {
      active = null;
      return;
    }
    active = {
      phase,
      kind,
      operationId: extra.operationId,
      clientRequestId: extra.clientRequestId,
      summary,
    };
  }

  function clearActive() {
    active = null;
  }

  /**
   * Follows an operation this page did not start (another device, or a Git
   * command that outlived a server restart) until the server settles it.
   */
  function pollUnfinished(operationId: string, repoId: string, wtId?: string) {
    clearTimeout(unfinishedTimer);
    const poll = async () => {
      if (!isSameTarget(repoId, wtId)) return;
      const next = (await refreshOperations(repoId, wtId)).find(
        (op) => op.id === operationId,
      );
      if (!next || !isSameTarget(repoId, wtId)) return;
      if (!isTerminalGitOperationStatus(next.status)) {
        pollUnfinished(operationId, repoId, wtId);
        return;
      }
      if (active?.operationId === operationId) active = null;
      await deps.onFollowedSettled?.();
    };
    unfinishedTimer = setTimeout(() => void poll(), UNFINISHED_POLL_MS);
  }

  async function refreshOperations(
    repoId = deps.getRepoId(),
    wtId = deps.getWorktreeId(),
    signal?: AbortSignal,
  ): Promise<GitOperation[]> {
    if (!repoId || disposed) return [];
    const req = listReq.begin();
    const effectiveSignal = signal ?? req.signal;
    try {
      const res = await gitOperations(
        repoId,
        { worktreeId: wtId, limit: 20 },
        effectiveSignal,
      );
      if (
        !req.current() ||
        disposed ||
        effectiveSignal.aborted ||
        repoId !== deps.getRepoId() ||
        wtId !== deps.getWorktreeId()
      ) {
        return res.operations;
      }
      operations = res.operations;
      const inFlight = res.operations.find(
        (op) => op.status === "pending" || op.status === "running",
      );
      if (inFlight && !active) {
        active = {
          phase: inFlight.status === "pending" ? "validating" : "running",
          kind: inFlight.kind,
          operationId: inFlight.id,
          clientRequestId: inFlight.clientRequestId,
          summary:
            inFlight.summary ||
            m.s7_op_running_kind({
              kind: gitOperationKindLabel(inFlight.kind),
            }),
        };
      }
      if (inFlight) pollUnfinished(inFlight.id, repoId, wtId);
      const attention = findRestorableAttentionOperation(
        res.operations,
        acknowledgedIds,
      );
      if (attention) {
        const mapped = mapGitOperationToCommitOutcome(attention);
        if (mapped) deps.onOutcomeRestored(mapped);
      }
      return res.operations;
    } catch {
      return operations;
    }
  }

  function acknowledgeAttention(operationId?: string) {
    if (operationId) {
      acknowledgedIds.add(operationId);
    } else {
      for (const op of operations) {
        if (op.status === "uncertain" || op.status === "needs_review") {
          acknowledgedIds.add(op.id);
        }
      }
    }
  }

  const hasUncertainUnresolved = $derived.by(() =>
    operations.some(
      (op) => op.status === "uncertain" && !acknowledgedIds.has(op.id),
    ),
  );

  /**
   * Queries recent/specific operations after a timeout or network drop to recover
   * an already-recorded operation without blind re-execution.
   */
  async function recoverByClientRequest(options: {
    repositoryId: string;
    worktreeId?: string;
    kind: GitOperationKind;
    clientRequestId: string;
    operationId?: string;
    signal?: AbortSignal;
  }): Promise<GitOperation | null> {
    const sameTarget = () =>
      !disposed &&
      options.repositoryId === deps.getRepoId() &&
      (options.worktreeId === undefined ||
        options.worktreeId === deps.getWorktreeId());
    if (sameTarget()) {
      setPhase(
        "reconciling",
        options.kind,
        m.s7_op_reconciling({ kind: gitOperationKindLabel(options.kind) }),
        {
          operationId: options.operationId,
          clientRequestId: options.clientRequestId,
        },
      );
    }

    let unfinished = false;
    for (
      let attempt = 0;
      attempt < POLL_DELAYS_MS.length || (unfinished && sameTarget());
      attempt += 1
    ) {
      if (disposed || options.signal?.aborted) break;
      unfinished = false;
      try {
        let matched: GitOperation | undefined;
        if (options.operationId) {
          matched = await gitOperation(
            options.repositoryId,
            options.operationId,
            options.signal,
          );
        } else {
          const res = await gitOperations(
            options.repositoryId,
            { worktreeId: options.worktreeId, limit: 20 },
            options.signal,
          );
          if (sameTarget()) {
            operations = res.operations;
          }
          matched = res.operations.find(
            (op) => op.clientRequestId === options.clientRequestId,
          );
        }
        if (matched) {
          if (isTerminalGitOperationStatus(matched.status)) {
            if (sameTarget()) {
              await refreshOperations(
                options.repositoryId,
                options.worktreeId,
                options.signal,
              );
              clearActive();
            }
            return matched;
          }
          unfinished = true;
          if (sameTarget()) {
            setPhase(
              "running",
              options.kind,
              matched.summary ||
                m.s7_op_server_completing({
                  kind: gitOperationKindLabel(options.kind),
                }),
              {
                operationId: matched.id,
                clientRequestId: options.clientRequestId,
              },
            );
          }
        }
      } catch {
        /* Network may still be reconnecting; wait for next poll */
      }
      await delayMs(
        POLL_DELAYS_MS[attempt] ?? UNFINISHED_POLL_MS,
        options.signal,
      );
    }
    if (sameTarget()) {
      clearActive();
    }
    return null;
  }

  /** Answers with each remote's outcome, null when the fetch did not finish. */
  async function runFetch(
    wt?: Worktree,
    sessions: readonly SessionInfo[] = [],
  ): Promise<readonly FetchResult[] | null> {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || fetching) return null;
    const fetchSeq = ++activeFetchSeq;
    fetching = true;
    const clientRequestId = generateGitClientRequestId("fetch");
    setPhase("running", "fetch", m.s7_op_fetching_phase(), { clientRequestId });
    try {
      const res = await fetchRepositoryRemotes(repoId, {
        clientRequestId,
        worktreeId: wtId,
      });
      deps.onRepositoryUpdated?.(res.repository);
      if (fetchSeq !== activeFetchSeq || !isSameTarget(repoId, wtId))
        return null;
      const okCount = res.results.filter((r) => r.status === "ok").length;
      const failCount = res.results.length - okCount;
      const banner =
        failCount === 0
          ? m.s7_op_fetched_all({ count: okCount })
          : m.s7_op_fetched_partial({ ok: okCount, fail: failCount });
      deps.onStatusBanner(banner);
      const nextTree = wt?.id
        ? res.repository.worktrees.find((w) => w.id === wt.id)
        : wt;
      await deps.onReloadTarget?.(res.repository, nextTree, sessions);
      if (fetchSeq !== activeFetchSeq || !isSameTarget(repoId, wtId))
        return null;
      await refreshOperations(repoId, wtId);
      return res.results;
    } catch (err) {
      if (fetchSeq !== activeFetchSeq || !isSameTarget(repoId, wtId))
        return null;
      if (isRecoverableNetworkFailure(err)) {
        const recovered = await recoverByClientRequest({
          repositoryId: repoId,
          worktreeId: wtId,
          kind: "fetch",
          clientRequestId,
        });
        if (fetchSeq !== activeFetchSeq || !isSameTarget(repoId, wtId))
          return null;
        if (recovered && recovered.status === "succeeded") {
          deps.onStatusBanner(recovered.summary || m.s7_op_fetch_recovered());
          await deps.onReloadTarget?.(undefined, wt, sessions);
          return recovered.fetchResults;
        }
      }
      if (fetchSeq !== activeFetchSeq || !isSameTarget(repoId, wtId))
        return null;
      deps.onStatusBanner(m.s7_op_fetch_failed({ error: errorMessage(err) }));
      await refreshOperations(repoId, wtId);
      return null;
    } finally {
      if (fetchSeq === activeFetchSeq) {
        if (isSameTarget(repoId, wtId)) {
          clearActive();
        }
        fetching = false;
      }
    }
  }

  return {
    get operations() {
      return operations;
    },
    get active() {
      return active;
    },
    get fetching() {
      return fetching;
    },
    get hasUncertainUnresolved() {
      return hasUncertainUnresolved;
    },
    dispose,
    resetTarget,
    setPhase,
    clearActive,
    refreshOperations,
    acknowledgeAttention,
    recoverByClientRequest,
    runFetch,
  };
}

export type GitOperationsController = ReturnType<
  typeof createGitOperationsController
>;
