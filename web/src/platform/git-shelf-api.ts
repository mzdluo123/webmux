import type { z } from "zod";
import { api } from "./api";
import { repoGitBase, worktreeGitBase } from "./git-api";
import {
  GitChangelistsRequestSchema,
  GitChangelistsSchema,
  GitChangeSelectionSchema,
  GitPatchExportSchema,
  GitPatchPreviewRequestSchema,
  GitPatchPreviewSchema,
  GitPatchWriteRequestSchema,
  GitPatchWriteResultSchema,
  GitShelfApplyPreviewRequestSchema,
  GitShelfDeleteRequestSchema,
  GitShelfDeleteResultSchema,
  GitShelfDetailSchema,
  GitShelfListSchema,
  type GitChangelistsRequest,
} from "../contracts/schemas";

const shelfPath = (repositoryId: string, shelfId: string) =>
  `${repoGitBase(repositoryId)}/shelves/${encodeURIComponent(shelfId)}`;

export function gitShelves(repositoryId: string, signal?: AbortSignal) {
  return api(
    `${repoGitBase(repositoryId)}/shelves`,
    GitShelfListSchema,
    "GET",
    undefined,
    signal,
  );
}

export function gitShelf(
  repositoryId: string,
  shelfId: string,
  signal?: AbortSignal,
) {
  return api(
    shelfPath(repositoryId, shelfId),
    GitShelfDetailSchema,
    "GET",
    undefined,
    signal,
  );
}

export function gitShelfPatch(repositoryId: string, shelfId: string) {
  return api(`${shelfPath(repositoryId, shelfId)}/patch`, GitPatchExportSchema);
}

export function gitShelfDelete(
  repositoryId: string,
  shelfId: string,
  request: z.input<typeof GitShelfDeleteRequestSchema>,
) {
  return api(
    `${shelfPath(repositoryId, shelfId)}/delete`,
    GitShelfDeleteResultSchema,
    "POST",
    request,
    undefined,
    GitShelfDeleteRequestSchema,
  );
}

function worktreePost<Req extends z.ZodType, Res extends z.ZodType>(
  action: string,
  requestSchema: Req,
  responseSchema: Res,
) {
  return (
    repositoryId: string,
    worktreeId: string,
    request: z.input<Req>,
    signal?: AbortSignal,
  ) =>
    api(
      `${worktreeGitBase(repositoryId, worktreeId)}/${action}`,
      responseSchema,
      "POST",
      request,
      signal,
      requestSchema,
    );
}

export const gitPatchExport = worktreePost(
  "patch-export",
  GitChangeSelectionSchema,
  GitPatchExportSchema,
);
export const gitShelfPreview = worktreePost(
  "shelf-preview",
  GitChangeSelectionSchema,
  GitPatchPreviewSchema,
);
export const gitShelfApplyPreview = worktreePost(
  "shelf-apply-preview",
  GitShelfApplyPreviewRequestSchema,
  GitPatchPreviewSchema,
);
export const gitPatchPreview = worktreePost(
  "patch-preview",
  GitPatchPreviewRequestSchema,
  GitPatchPreviewSchema,
);
export const gitShelfCreate = worktreePost(
  "shelf",
  GitPatchWriteRequestSchema,
  GitPatchWriteResultSchema,
);
export const gitShelfApply = worktreePost(
  "shelf-apply",
  GitPatchWriteRequestSchema,
  GitPatchWriteResultSchema,
);
export const gitPatchApply = worktreePost(
  "patch-apply",
  GitPatchWriteRequestSchema,
  GitPatchWriteResultSchema,
);

export function gitChangelists(
  repositoryId: string,
  worktreeId: string,
  signal?: AbortSignal,
) {
  return api(
    `${worktreeGitBase(repositoryId, worktreeId)}/changelists`,
    GitChangelistsSchema,
    "GET",
    undefined,
    signal,
  );
}

export function gitChangelistsUpdate(
  repositoryId: string,
  worktreeId: string,
  request: GitChangelistsRequest,
) {
  return api(
    `${worktreeGitBase(repositoryId, worktreeId)}/changelists`,
    GitChangelistsSchema,
    "PUT",
    request,
    undefined,
    GitChangelistsRequestSchema,
  );
}
