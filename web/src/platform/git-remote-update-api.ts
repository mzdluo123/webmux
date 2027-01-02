import { api } from "./api";
import {
  GitForcePushPreviewRequestSchema,
  GitForcePushPreviewSchema,
  GitForcePushRequestSchema,
  GitRemoteBranchDeletePreviewRequestSchema,
  GitRemoteBranchDeletePreviewSchema,
  GitRemoteBranchDeleteRequestSchema,
  GitRemoteUpdateResultSchema,
  type GitForcePushRequest,
  type GitRemoteBranchDeleteRequest,
} from "../contracts/schemas";

const base = (repositoryId: string) => `/repositories/${repositoryId}/git`;

export const gitForcePushPreview = (
  repositoryId: string,
  branch: string,
  signal?: AbortSignal,
) =>
  api(
    `${base(repositoryId)}/force-push-preview`,
    GitForcePushPreviewSchema,
    "POST",
    { branch },
    signal,
    GitForcePushPreviewRequestSchema,
  );

export const gitForcePush = (
  repositoryId: string,
  request: GitForcePushRequest,
) =>
  api(
    `${base(repositoryId)}/force-push`,
    GitRemoteUpdateResultSchema,
    "POST",
    request,
    undefined,
    GitForcePushRequestSchema,
  );

export const gitRemoteBranchDeletePreview = (
  repositoryId: string,
  trackingRef: string,
  signal?: AbortSignal,
) =>
  api(
    `${base(repositoryId)}/remote-branch-delete-preview`,
    GitRemoteBranchDeletePreviewSchema,
    "POST",
    { trackingRef },
    signal,
    GitRemoteBranchDeletePreviewRequestSchema,
  );

export const gitRemoteBranchDelete = (
  repositoryId: string,
  request: GitRemoteBranchDeleteRequest,
) =>
  api(
    `${base(repositoryId)}/remote-branch-delete`,
    GitRemoteUpdateResultSchema,
    "POST",
    request,
    undefined,
    GitRemoteBranchDeleteRequestSchema,
  );
