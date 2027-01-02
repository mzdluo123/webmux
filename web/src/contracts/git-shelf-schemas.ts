import { z } from "zod";
import { IssueSchema } from "./branch-schemas";
import {
  GitLineSelectionSchema,
  GitStageFileIdentitySchema,
  GitWorktreeConfirmationEnvelopeSchema,
} from "./git-api-schemas";
import { SessionInfoSchema } from "./session-schemas";
import { WorktreeSchema } from "./workspace-schemas";

// ---- Patch export and import, shelf and changelists (#552) ----

export const GitChangeSelectionSchema = z
  .object({
    identities: z.array(GitStageFileIdentitySchema).min(1),
    hunkIds: z.array(z.string().min(1)).optional(),
    lineSelections: z.array(GitLineSelectionSchema).optional(),
  })
  .strict();
export type GitChangeSelection = z.infer<typeof GitChangeSelectionSchema>;

const GitPatchFileSchema = z.object({
  path: z.string(),
  status: z.string(),
  oldMode: z.string().optional(),
  newMode: z.string().optional(),
  binary: z.boolean(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
});
export type GitPatchFile = z.infer<typeof GitPatchFileSchema>;

export const GitPatchExportSchema = z.object({
  fileName: z.string(),
  sha256: z.string(),
  sizeBytes: z.number().int().nonnegative(),
  patchBase64: z.string(),
  files: z.array(GitPatchFileSchema),
  warnings: z.array(IssueSchema),
});
export type GitPatchExport = z.infer<typeof GitPatchExportSchema>;

const GitShelfEntrySchema = z.object({
  id: z.string(),
  name: z.string(),
  state: z.enum(["pending", "complete"]),
  worktreeId: z.string(),
  worktreePath: z.string(),
  branch: z.string().optional(),
  headOid: z.string().optional(),
  createdAt: z.string(),
  patchSha256: z.string(),
  patchBytes: z.number().int().nonnegative(),
  fileCount: z.number().int().nonnegative(),
  additions: z.number().int().nonnegative(),
  deletions: z.number().int().nonnegative(),
});
export type GitShelfEntry = z.infer<typeof GitShelfEntrySchema>;

export const GitShelfListSchema = z.object({
  entries: z.array(GitShelfEntrySchema),
  totalCount: z.number().int().nonnegative(),
  maxCount: z.number().int().positive(),
});
export type GitShelfList = z.infer<typeof GitShelfListSchema>;

export const GitShelfDetailSchema = z.object({
  entry: GitShelfEntrySchema,
  files: z.array(GitPatchFileSchema),
  patchText: z.string(),
  patchTooLarge: z.boolean(),
});
export type GitShelfDetail = z.infer<typeof GitShelfDetailSchema>;

export const GitShelfDeleteRequestSchema = z
  .object({
    patchSha256: z.string().min(1),
    clientRequestId: z.string().min(1).max(128).optional(),
  })
  .strict();

export const GitShelfDeleteResultSchema = z.object({
  operationId: z.string(),
  shelfId: z.string(),
  summary: z.string(),
});

export const GitShelfApplyPreviewRequestSchema = z
  .object({ shelfId: z.string().min(1) })
  .strict();

export const GitPatchPreviewRequestSchema = z
  .object({
    patchBase64: z.string().min(1),
    updateIndex: z.boolean().optional(),
  })
  .strict();

export const GitPatchPreviewSchema =
  GitWorktreeConfirmationEnvelopeSchema.extend({
    patchSha256: z.string(),
    patchBytes: z.number().int().nonnegative(),
    files: z.array(GitPatchFileSchema),
    stagedPaths: z.array(z.string()),
    updateIndex: z.boolean(),
    shelf: GitShelfEntrySchema.nullable(),
    sessions: z.array(SessionInfoSchema),
    blockers: z.array(IssueSchema),
    warnings: z.array(IssueSchema),
  });
export type GitPatchPreview = z.infer<typeof GitPatchPreviewSchema>;

export const GitPatchWriteRequestSchema = z
  .object({
    confirmationId: z.string().min(1),
    patchSha256: z.string().min(1),
    clientRequestId: z.string().min(1).max(128).optional(),
    acknowledgeSessions: z.boolean().optional(),
    name: z.string().min(1).optional(),
    keepEntry: z.boolean().optional(),
  })
  .strict();

export const GitPatchWriteResultSchema = z.object({
  operationId: z.string(),
  outcome: z.enum(["completed", "needs_review"]),
  summary: z.string(),
  shelf: GitShelfEntrySchema.nullable(),
  worktree: WorktreeSchema,
});
export type GitPatchWriteResult = z.infer<typeof GitPatchWriteResultSchema>;

const GitChangelistSchema = z.object({
  id: z.string(),
  name: z.string(),
  paths: z.array(z.string()),
});
export type GitChangelist = z.infer<typeof GitChangelistSchema>;

export const GitChangelistsSchema = z.object({
  repositoryId: z.string(),
  worktreeId: z.string(),
  revision: z.number().int().nonnegative(),
  lists: z.array(GitChangelistSchema),
});
export type GitChangelists = z.infer<typeof GitChangelistsSchema>;

export const GitChangelistsRequestSchema = z
  .object({
    baseRevision: z.number().int().nonnegative(),
    lists: z.array(
      z
        .object({
          id: z.string().optional(),
          name: z.string().min(1),
          paths: z.array(z.string().min(1)),
        })
        .strict(),
    ),
  })
  .strict();
export type GitChangelistsRequest = z.infer<typeof GitChangelistsRequestSchema>;
export type GitChangelistInput = GitChangelistsRequest["lists"][number];
