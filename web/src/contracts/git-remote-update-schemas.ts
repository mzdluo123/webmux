import { z } from "zod";
import { CommitListSchema, IssueSchema } from "./branch-schemas";
import { SessionInfoSchema } from "./session-schemas";
import { RepositorySchema } from "./workspace-schemas";

// ---- Git workbench updates that discard commits at a remote ----
// Replacing a diverged upstream with --force-with-lease and deleting a remote
// branch. Previews read what the last fetch showed; the remote only accepts
// the update while it still is at `expectedOid`.

const RemotePreviewFields = {
  confirmationId: z.string(),
  expiresAt: z.iso.datetime({ offset: true }).nullable(),
  remote: z.string(),
  pushUrl: z.string(),
  target: z.string(),
  expectedOid: z.string(),
  protection: z.enum(["", "default", "name"]),
  lastFetchedAt: z.iso.datetime({ offset: true }).nullable(),
  sessions: z.array(SessionInfoSchema),
  blockers: z.array(IssueSchema),
  warnings: z.array(IssueSchema),
};

export const GitForcePushPreviewRequestSchema = z
  .object({ branch: z.string().min(1) })
  .strict();

// `replaced` is null when the remote commit is missing locally: which commits
// it holds is unknown, not none.
export const GitForcePushPreviewSchema = z.object({
  ...RemotePreviewFields,
  branch: z.string(),
  commit: z.string(),
  replaced: CommitListSchema.nullable(),
  pushing: CommitListSchema,
  tags: z.array(z.string()),
  tagsMore: z.number().int().nonnegative(),
});
export type GitForcePushPreview = z.infer<typeof GitForcePushPreviewSchema>;

const ConfirmedUpdateFields = {
  confirmationId: z.string().min(1),
  clientRequestId: z.string().min(1).max(128).optional(),
  worktreeId: z.string().min(1).optional(),
  acknowledgeSessions: z.boolean().optional(),
};

export const GitForcePushRequestSchema = z
  .object({
    ...ConfirmedUpdateFields,
    acknowledgeReplaced: z.boolean().optional(),
    acknowledgeUnknown: z.boolean().optional(),
    branchName: z.string().optional(),
  })
  .strict();
export type GitForcePushRequest = z.infer<typeof GitForcePushRequestSchema>;

export const GitRemoteBranchDeletePreviewRequestSchema = z
  .object({ trackingRef: z.string().startsWith("refs/remotes/") })
  .strict();

// `unmerged` is null when the remote commit is missing locally.
export const GitRemoteBranchDeletePreviewSchema = z.object({
  ...RemotePreviewFields,
  trackingRef: z.string(),
  unmerged: CommitListSchema.nullable(),
  trackers: z.array(
    z.object({ branch: z.string(), worktreePaths: z.array(z.string()) }),
  ),
});
export type GitRemoteBranchDeletePreview = z.infer<
  typeof GitRemoteBranchDeletePreviewSchema
>;

export const GitRemoteBranchDeleteRequestSchema = z
  .object({
    ...ConfirmedUpdateFields,
    acknowledgeDelete: z.boolean().optional(),
    acknowledgeUnmerged: z.boolean().optional(),
  })
  .strict();
export type GitRemoteBranchDeleteRequest = z.infer<
  typeof GitRemoteBranchDeleteRequestSchema
>;

// Also a refused update answers 200. `remoteOid` is where the branch was last
// seen, "" when it is gone or could not be read.
export const GitRemoteUpdateResultSchema = z.object({
  operationId: z.string(),
  kind: z.enum(["force_push", "remote_branch_delete"]),
  outcome: z.enum([
    "completed",
    "remote_moved",
    "rejected",
    "failed",
    "uncertain",
  ]),
  summary: z.string(),
  remote: z.string(),
  target: z.string(),
  previousOid: z.string(),
  remoteOid: z.string(),
  remoteOidKnown: z.boolean(),
  recoveryRef: z.string(),
  recoveryCommand: z.string(),
  recoveryExpiresAt: z.iso.datetime({ offset: true }).nullable(),
  repository: RepositorySchema,
});
export type GitRemoteUpdateResult = z.infer<typeof GitRemoteUpdateResultSchema>;
