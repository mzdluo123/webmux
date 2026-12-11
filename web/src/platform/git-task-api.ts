import { api } from "./api";
import { withGitQuery, worktreeGitBase } from "./git-api";
import {
  GitDiffSchema,
  GitPutTaskBaselineRequestSchema,
  GitTaskBaselineResponseSchema,
  GitTaskChangesSchema,
  NoContentSchema,
  type GitPutTaskBaselineRequest,
} from "../contracts/schemas";

export interface GitTaskChangesParams {
  q?: string;
  nodeId?: string;
  cursor?: string;
}

export interface GitTaskDiffParams {
  path?: string;
  changeId?: string;
}

export function gitTaskBaseline(
  repositoryId: string,
  worktreeId: string,
  signal?: AbortSignal,
) {
  return api(
    `${worktreeGitBase(repositoryId, worktreeId)}/task-baseline`,
    GitTaskBaselineResponseSchema,
    "GET",
    undefined,
    signal,
  );
}

export function gitPutTaskBaseline(
  repositoryId: string,
  worktreeId: string,
  request: GitPutTaskBaselineRequest = {},
  signal?: AbortSignal,
) {
  return api(
    `${worktreeGitBase(repositoryId, worktreeId)}/task-baseline`,
    GitTaskBaselineResponseSchema,
    "PUT",
    request,
    signal,
    GitPutTaskBaselineRequestSchema,
  );
}

export function gitDeleteTaskBaseline(
  repositoryId: string,
  worktreeId: string,
  signal?: AbortSignal,
) {
  return api(
    `${worktreeGitBase(repositoryId, worktreeId)}/task-baseline`,
    NoContentSchema,
    "DELETE",
    undefined,
    signal,
  );
}

export function gitTaskChanges(
  repositoryId: string,
  worktreeId: string,
  params: GitTaskChangesParams = {},
  signal?: AbortSignal,
) {
  return api(
    withGitQuery(`${worktreeGitBase(repositoryId, worktreeId)}/task-changes`, {
      q: params.q,
      nodeId: params.nodeId,
      cursor: params.cursor,
    }),
    GitTaskChangesSchema,
    "GET",
    undefined,
    signal,
  );
}

export function gitTaskDiff(
  repositoryId: string,
  worktreeId: string,
  params: GitTaskDiffParams,
  signal?: AbortSignal,
) {
  return api(
    withGitQuery(`${worktreeGitBase(repositoryId, worktreeId)}/task-diff`, {
      path: params.path,
      changeId: params.changeId,
    }),
    GitDiffSchema,
    "GET",
    undefined,
    signal,
  );
}
