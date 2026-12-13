import { z } from "zod";
import { api, APIError, hostApi, store, stored } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import {
  ProjectCloneOperationSchema,
  ProjectCloneRequestSchema,
  type ProjectCloneOperation,
} from "../../contracts/schemas";

const PendingRepositoryCloneSchema = ProjectCloneRequestSchema.extend({
  operationId: z
    .string()
    .regex(/^[a-f0-9]{32}$/)
    .optional(),
  hostId: z.string(),
  baseUrl: z.string().nullable().optional(),
});

type PendingRepositoryClone = z.infer<typeof PendingRepositoryCloneSchema>;

interface CloneTargetHost {
  readonly hostId: string;
  readonly baseUrl?: string | null;
}

interface CloneTargetOverride {
  readonly baseUrl: string | null | undefined;
}

const pendingStorageKey = "pendingRepositoryClone";
const pollIntervalMs = 750;
const definitiveRejectStatuses = new Set([400, 404, 409, 413, 422]);

function readSavedClone(): PendingRepositoryClone | null {
  try {
    return (
      PendingRepositoryCloneSchema.safeParse(
        JSON.parse(stored(pendingStorageKey)),
      ).data ?? null
    );
  } catch {
    return null;
  }
}

function callTarget<T extends z.ZodType>(
  baseUrl: string | null | undefined,
  path: string,
  schema: T,
  method: "GET" | "POST",
  signal: AbortSignal,
  body?: unknown,
  bodySchema?: z.ZodType,
): Promise<z.output<T>> {
  if (baseUrl !== undefined) {
    return hostApi(baseUrl, path, schema, method, body, signal, {
      bodySchema,
      ignoreAuthEvent: true,
    });
  }
  return api(path, schema, method, body, signal, bodySchema);
}

/**
 * Coordinates idempotent Git URL cloning for AddRepositoryDialog across the
 * active host and peer hosts. Closing the dialog stops browser polling while
 * keeping the durable pending record so reopening resumes the same operation.
 */
export function createRepositoryClone(oncomplete: () => void) {
  let submitting = $state(false);
  let error = $state("");
  let operation = $state.raw<ProjectCloneOperation | null>(null);
  let pending = $state.raw<PendingRepositoryClone | null>(readSavedClone());
  let disposed = false;
  let epoch = 0;
  let activePollEpoch: number | null = null;
  let requestAbort = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;

  function persist(next: PendingRepositoryClone | null) {
    pending = next;
    store(pendingStorageKey, next ? JSON.stringify(next) : null);
  }

  function resetObservation() {
    epoch += 1;
    requestAbort.abort();
    requestAbort = new AbortController();
    if (timer) clearTimeout(timer);
    timer = undefined;
  }

  function handleResult(
    op: ProjectCloneOperation,
    runEpoch: number,
    baseUrl: string | null | undefined,
  ) {
    if (disposed || runEpoch !== epoch) return;
    operation = op;
    if (op.state === "succeeded") {
      persist(null);
      oncomplete();
      return;
    }
    if (op.state === "failed" || op.state === "interrupted") {
      // Terminal failures free the form for a fresh requestId while retaining
      // the server error message on screen until the user edits or retries.
      persist(null);
      return;
    }
    if (op.state === "running" || op.state === "registering") {
      if (timer) clearTimeout(timer);
      timer = setTimeout(
        () => void poll(op.id, baseUrl, runEpoch),
        pollIntervalMs,
      );
    }
  }

  async function poll(
    operationId: string,
    baseUrl: string | null | undefined,
    runEpoch = epoch,
  ) {
    if (
      disposed ||
      runEpoch !== epoch ||
      activePollEpoch === runEpoch ||
      !pending
    ) {
      return;
    }
    if (timer) clearTimeout(timer);
    timer = undefined;
    activePollEpoch = runEpoch;
    try {
      const op = await callTarget(
        baseUrl,
        `/projects/operations/${encodeURIComponent(operationId)}`,
        ProjectCloneOperationSchema,
        "GET",
        requestAbort.signal,
      );
      if (disposed || runEpoch !== epoch) return;
      error = "";
      handleResult(op, runEpoch, baseUrl);
    } catch (err) {
      if (!disposed && runEpoch === epoch) error = errorMessage(err);
    } finally {
      if (activePollEpoch === runEpoch) activePollEpoch = null;
    }
  }

  async function submit(record: PendingRepositoryClone) {
    if (
      submitting ||
      disposed ||
      (pending && pending.requestId !== record.requestId)
    ) {
      return;
    }
    resetObservation();
    const runEpoch = epoch;
    submitting = true;
    error = "";
    operation = null;
    persist(record);
    let admitted: ProjectCloneOperation | null = null;
    try {
      admitted = await callTarget(
        record.baseUrl,
        "/projects/clone",
        ProjectCloneOperationSchema,
        "POST",
        requestAbort.signal,
        {
          requestId: record.requestId,
          url: record.url,
          path: record.path,
        },
        ProjectCloneRequestSchema,
      );
      if (!disposed && runEpoch === epoch) {
        persist({ ...record, operationId: admitted.id });
      }
    } catch (err) {
      if (!disposed && runEpoch === epoch) {
        error = errorMessage(err);
        if (
          err instanceof APIError &&
          definitiveRejectStatuses.has(err.status)
        ) {
          persist(null);
        }
      }
    } finally {
      if (!disposed && runEpoch === epoch) submitting = false;
    }
    if (admitted) handleResult(admitted, runEpoch, record.baseUrl);
  }

  return {
    get submitting() {
      return submitting;
    },
    get error() {
      return error;
    },
    get operation() {
      return operation;
    },
    get pending() {
      return pending;
    },
    start(url: string, path: string, target: CloneTargetHost) {
      return submit({
        requestId: crypto.randomUUID(),
        url: url.trim(),
        path: path.trim(),
        hostId: target.hostId,
        baseUrl: target.baseUrl,
      });
    },
    resume(hostId?: string, target?: CloneTargetOverride) {
      if (!pending || submitting) return Promise.resolve();
      if (hostId !== undefined && pending.hostId !== hostId) {
        return Promise.resolve();
      }
      const baseUrl = target ? target.baseUrl : pending.baseUrl;
      return pending.operationId
        ? poll(pending.operationId, baseUrl)
        : submit({ ...pending, baseUrl });
    },
    async retryRegistration(target?: CloneTargetOverride) {
      if (!operation || !pending || submitting) return;
      const runEpoch = epoch;
      const baseUrl = target ? target.baseUrl : pending.baseUrl;
      submitting = true;
      error = "";
      let op: ProjectCloneOperation | undefined;
      try {
        op = await callTarget(
          baseUrl,
          `/projects/operations/${encodeURIComponent(operation.id)}/register`,
          ProjectCloneOperationSchema,
          "POST",
          requestAbort.signal,
        );
      } catch (err) {
        if (!disposed && runEpoch === epoch) error = errorMessage(err);
      } finally {
        if (!disposed && runEpoch === epoch) submitting = false;
      }
      if (op) handleResult(op, runEpoch, baseUrl);
    },
    clearFeedback() {
      if (submitting || pending) return;
      error = "";
      operation = null;
    },
    stopTracking() {
      if (submitting) return;
      resetObservation();
      persist(null);
      operation = null;
      error = "";
    },
    dispose() {
      disposed = true;
      resetObservation();
    },
  };
}
