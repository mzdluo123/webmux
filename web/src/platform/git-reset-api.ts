import { api } from "./api";
import { worktreeGitBase } from "./git-api";
import {
  GitResetPreviewRequestSchema,
  GitResetPreviewSchema,
  GitResetRequestSchema,
  GitResetResultSchema,
  GitUndoCommitPreviewRequestSchema,
  GitUndoCommitRequestSchema,
  type GitResetPreviewRequest,
  type GitResetRequest,
  type GitUndoCommitRequest,
} from "../contracts/schemas";

export const gitUndoCommitPreview = (
  repositoryId: string,
  worktreeId: string,
  signal?: AbortSignal,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/undo-commit-preview`,
    GitResetPreviewSchema,
    "POST",
    {},
    signal,
    GitUndoCommitPreviewRequestSchema,
  );

export const gitUndoCommit = (
  repositoryId: string,
  worktreeId: string,
  request: GitUndoCommitRequest,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/undo-commit`,
    GitResetResultSchema,
    "POST",
    request,
    undefined,
    GitUndoCommitRequestSchema,
  );

export const gitResetPreview = (
  repositoryId: string,
  worktreeId: string,
  request: GitResetPreviewRequest,
  signal?: AbortSignal,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/reset-preview`,
    GitResetPreviewSchema,
    "POST",
    request,
    signal,
    GitResetPreviewRequestSchema,
  );

export const gitReset = (
  repositoryId: string,
  worktreeId: string,
  request: GitResetRequest,
) =>
  api(
    `${worktreeGitBase(repositoryId, worktreeId)}/reset`,
    GitResetResultSchema,
    "POST",
    request,
    undefined,
    GitResetRequestSchema,
  );
