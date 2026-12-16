import { api, APIError, hostApi } from "../../platform/api";
import { newRequestId } from "../../platform/ids";
import { sessionConflict } from "./session-conflict";
import {
  ArchivedSessionSchema,
  ArchivedSessionsSchema,
  EmptyRequestSchema,
  NoContentSchema,
  RebuildPreviewSchema,
  RebuildRequestSchema,
  ReleasePreviewSchema,
  ReleaseResultSchema,
  ReleaseWorktreeRequestSchema,
  SessionInfoSchema,
  WorktreeSchema,
  type AgentCandidate,
  type AgentConnector,
  type ArchivedSession,
  type RebuildPreview,
  type SessionInfo,
  type SessionView,
  type Worktree,
} from "../../contracts/schemas";

// Archived sessions that can be resumed: closed or interrupted sessions
// whose agent conversation lives on in the agent's own store.

export function loadRecoverable(signal?: AbortSignal) {
  return api(
    "/sessions?state=archived",
    ArchivedSessionsSchema,
    "GET",
    undefined,
    signal,
  );
}

/** Distinguish a real 404 from an archived or still-present session. */
export async function lookupSessionRecord(
  id: string,
  signal?: AbortSignal,
): Promise<
  | { kind: "record"; record: ArchivedSession }
  | { kind: "present"; session: SessionInfo }
  | { kind: "missing" }
> {
  let session: SessionInfo;
  try {
    session = await api(
      `/sessions/${id}`,
      SessionInfoSchema,
      "GET",
      undefined,
      signal,
    );
  } catch (err) {
    if (err instanceof APIError && err.status === 404)
      return { kind: "missing" };
    throw err;
  }
  const archived = ArchivedSessionSchema.safeParse(session);
  return archived.success
    ? { kind: "record", record: archived.data }
    : { kind: "present", session };
}

export type ResumeChoice = {
  /** Picks an agent session from missing or ambiguous recovery candidates. */
  agentSessionId?: string;
  /** Accepts resuming after the launch config (and its env) was deleted. */
  confirmWithoutEnv?: boolean;
};

export type ResumeOutcome =
  | { status: "resumed"; session: SessionInfo }
  | { status: "candidates"; message: string; candidates: AgentCandidate[] }
  | { status: "config_missing"; message: string }
  | { status: "connector_missing"; message: string; connector: AgentConnector };

/** Resumes an archived session on one view; 409s that need a user choice are returned. */
export async function resumeSession(
  id: string,
  view: SessionView,
  choice: ResumeChoice = {},
  baseUrl?: string | null,
): Promise<ResumeOutcome> {
  try {
    const body = { clientRequestId: newRequestId(), view, ...choice };
    const session = baseUrl
      ? await hostApi(
          baseUrl,
          `/sessions/${id}/resume`,
          SessionInfoSchema,
          "POST",
          body,
          undefined,
          { ignoreAuthEvent: true },
        )
      : await api(`/sessions/${id}/resume`, SessionInfoSchema, "POST", body);
    return { status: "resumed", session };
  } catch (err) {
    const conflict = sessionConflict(err);
    if (
      conflict?.reason === "session_missing" ||
      conflict?.reason === "session_ambiguous"
    )
      return {
        status: "candidates",
        message: conflict.error,
        candidates: conflict.candidates ?? [],
      };
    if (conflict?.reason === "config_missing")
      return { status: "config_missing", message: conflict.error };
    if (conflict?.reason === "connector_missing" && conflict.connector)
      return {
        status: "connector_missing",
        message: conflict.error,
        connector: conflict.connector,
      };
    throw err;
  }
}

/** Archives a dormant (resume-on-open) session without resuming it. */
export async function archiveRecord(id: string, baseUrl?: string | null) {
  try {
    if (baseUrl) {
      await hostApi(
        baseUrl,
        `/sessions/${id}`,
        NoContentSchema,
        "DELETE",
        undefined,
        undefined,
        { ignoreAuthEvent: true },
      );
    } else {
      await api(`/sessions/${id}`, NoContentSchema, "DELETE");
    }
  } catch (err) {
    if (err instanceof APIError && err.status === 404) return;
    throw err;
  }
}

/** Deletes an archived session's record and its temporary folder. */
export async function removeRecord(id: string, baseUrl?: string | null) {
  try {
    if (baseUrl) {
      await hostApi(
        baseUrl,
        `/sessions/${id}?forget=1`,
        NoContentSchema,
        "DELETE",
        undefined,
        undefined,
        { ignoreAuthEvent: true },
      );
    } else {
      await api(`/sessions/${id}?forget=1`, NoContentSchema, "DELETE");
    }
  } catch (err) {
    if (err instanceof APIError && err.status === 404) return;
    throw err;
  }
}

function worktreeRoute(worktree: Worktree) {
  return `/repositories/${worktree.repositoryId}/worktrees/${worktree.id}`;
}

/**
 * Reads what releasing `worktree` would remove and keep: its blockers, the
 * archived records that stay, and the ignored files deleted with it.
 */
export function previewRelease(worktree: Worktree) {
  return api(
    worktreeRoute(worktree) + "/release-preview",
    ReleasePreviewSchema,
    "POST",
    {},
    undefined,
    EmptyRequestSchema,
  );
}

/** Releases the worktree a preview confirmed; its records stay archived. */
export function releaseWorktree(worktree: Worktree, confirmationId: string) {
  return api(
    worktreeRoute(worktree) + "/release",
    ReleaseResultSchema,
    "POST",
    { confirmationId },
    undefined,
    ReleaseWorktreeRequestSchema,
  );
}

/** Reads how the released worktree of record `id` would be rebuilt. */
export function previewRebuild(id: string) {
  return api(
    `/hybrid-sessions/${id}/rebuild-preview`,
    RebuildPreviewSchema,
    "POST",
    {},
    undefined,
    EmptyRequestSchema,
  );
}

/**
 * Rebuilds the released worktree of record `id` the way `preview` showed;
 * the server refuses when the repository has changed since.
 */
export function rebuildWorktree(id: string, preview: RebuildPreview) {
  return api(
    `/hybrid-sessions/${id}/rebuild`,
    WorktreeSchema,
    "POST",
    {
      releaseId: preview.releaseId,
      mode: preview.mode,
      commit: preview.commit,
    },
    undefined,
    RebuildRequestSchema,
  );
}
