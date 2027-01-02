import { z } from "zod";
import { CommitListSchema, IssueSchema } from "./branch-schemas";
import { GitWorktreeConfirmationEnvelopeSchema } from "./git-api-schemas";
import { SessionInfoSchema } from "./session-schemas";
import {
  CommitSchema,
  PushCheckSchema,
  WorktreeSchema,
} from "./workspace-schemas";

// ---- Git workbench history rewriting: undo last commit & controlled reset ----

const GitResetModeSchema = z.enum(["soft", "mixed", "hard"]);
export type GitResetMode = z.infer<typeof GitResetModeSchema>;

const GitResetKindSchema = z.enum(["undo_commit", "reset"]);
export type GitResetKind = z.infer<typeof GitResetKindSchema>;

const GitUndoDraftActionSchema = z.enum(["keep", "replace", "merge"]);
export type GitUndoDraftAction = z.infer<typeof GitUndoDraftActionSchema>;

const count = z.number().int().nonnegative();

export const GitUndoCommitPreviewRequestSchema = z.object({}).strict();

export const GitResetPreviewRequestSchema = z
  .object({ targetOid: z.string().min(1), mode: GitResetModeSchema })
  .strict();
export type GitResetPreviewRequest = z.infer<
  typeof GitResetPreviewRequestSchema
>;

export const GitResetPreviewSchema =
  GitWorktreeConfirmationEnvelopeSchema.extend({
    kind: GitResetKindSchema,
    mode: GitResetModeSchema,
    currentBranch: z.string(),
    headOid: z.string(),
    headSubject: z.string(),
    targetOid: z.string(),
    targetSubject: z.string(),
    leaving: z.object({
      total: count,
      pushed: count,
      items: z.array(CommitSchema.extend({ pushed: z.boolean() })),
    }),
    joining: CommitListSchema,
    push: PushCheckSchema,
    otherBranches: z.array(z.string()),
    otherBranchesMore: count,
    stagedCount: count,
    unstagedCount: count,
    untrackedCount: count,
    discardedPaths: z.array(z.string()),
    discardedTotal: count,
    snapshotPlanned: z.boolean(),
    recoveryHint: z.string(),
    draft: z
      .object({
        state: z.enum(["empty", "same", "conflict", "unavailable"]),
        message: z.string(),
        currentSubject: z.string(),
        currentBody: z.string(),
      })
      .nullable(),
    sessions: z.array(SessionInfoSchema),
    blockers: z.array(IssueSchema),
    warnings: z.array(IssueSchema),
  });
export type GitResetPreview = z.infer<typeof GitResetPreviewSchema>;

const ConfirmedResetFields = {
  confirmationId: z.string().min(1),
  clientRequestId: z.string().min(1).max(128).optional(),
  acknowledgeSessions: z.boolean().optional(),
  acknowledgePushed: z.boolean().optional(),
};

export const GitUndoCommitRequestSchema = z
  .object({
    ...ConfirmedResetFields,
    draftAction: GitUndoDraftActionSchema.optional(),
  })
  .strict();
export type GitUndoCommitRequest = z.infer<typeof GitUndoCommitRequestSchema>;

export const GitResetRequestSchema = z
  .object({
    ...ConfirmedResetFields,
    acknowledgeHard: z.boolean().optional(),
  })
  .strict();
export type GitResetRequest = z.infer<typeof GitResetRequestSchema>;

export const GitResetResultSchema = z.object({
  operationId: z.string(),
  kind: GitResetKindSchema,
  mode: GitResetModeSchema,
  outcome: z.enum(["completed", "needs_review"]),
  summary: z.string(),
  branch: z.string(),
  previousHeadOid: z.string(),
  headOid: z.string(),
  recoveryRef: z.string(),
  snapshotOid: z.string().optional(),
  snapshotRef: z.string().optional(),
  recoveryCommand: z.string(),
  recoveryExpiresAt: z.iso.datetime({ offset: true }),
  draftOutcome: z
    .enum(["restored", "replaced", "merged", "kept", "failed", "unknown"])
    .optional(),
  commitMessage: z.string().optional(),
  reviewReasons: z.array(z.string()),
  worktree: WorktreeSchema,
});
export type GitResetResult = z.infer<typeof GitResetResultSchema>;
