import { api } from "./api";
import { worktreeGitBase } from "./git-api";
import {
  GitDivergenceResultSchema,
  GitRebasePlanPreviewRequestSchema,
  GitRebasePlanPreviewSchema,
  GitRebasePlanRequestSchema,
  type GitRebasePlanPreviewRequest,
  type GitRebasePlanRequest,
} from "../contracts/schemas";

export const gitRebasePlanPreview = (
  repositoryId: string,
  worktreeId: string,
  request: GitRebasePlanPreviewRequest,
  signal?: AbortSignal,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/rebase-plan-preview`,
    GitRebasePlanPreviewSchema,
    "POST",
    request,
    signal,
    GitRebasePlanPreviewRequestSchema,
  );

export const gitExecuteRebasePlan = (
  repositoryId: string,
  worktreeId: string,
  request: GitRebasePlanRequest,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/rebase-plan`,
    GitDivergenceResultSchema,
    "POST",
    request,
    undefined,
    GitRebasePlanRequestSchema,
  );
