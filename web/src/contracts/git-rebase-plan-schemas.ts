import { z } from "zod";
import { IssueSchema } from "./branch-schemas";
import { GitWorktreeConfirmationEnvelopeSchema } from "./git-api-schemas";
import { SessionInfoSchema } from "./session-schemas";
import { PushCheckSchema } from "./workspace-schemas";

// ---- Git workbench interactive rebase ----
// Executing a plan answers with a GitDivergenceResult.

const GitRebasePlanActionSchema = z.enum([
  "pick",
  "reword",
  "squash",
  "fixup",
  "drop",
]);
export type GitRebasePlanAction = z.infer<typeof GitRebasePlanActionSchema>;

export const GitRebasePlanPreviewRequestSchema = z
  .object({ baseOid: z.string().min(1) })
  .strict();
export type GitRebasePlanPreviewRequest = z.infer<
  typeof GitRebasePlanPreviewRequestSchema
>;

const GitRebasePlanCommitSchema = z.object({
  hash: z.string(),
  subject: z.string(),
  message: z.string(),
  authorName: z.string(),
  authorEmail: z.string(),
  authoredAt: z.string(),
  pushed: z.boolean(),
  empty: z.boolean(),
  signed: z.boolean(),
  messageLossy: z.boolean(),
});
export type GitRebasePlanCommit = z.infer<typeof GitRebasePlanCommitSchema>;

export const GitRebasePlanPreviewSchema =
  GitWorktreeConfirmationEnvelopeSchema.extend({
    currentBranch: z.string(),
    headOid: z.string(),
    baseOid: z.string(),
    baseSubject: z.string(),
    commits: z.array(GitRebasePlanCommitSchema),
    /** Holds the oldest `commits` commits of the range; absent for none. */
    upstream: z
      .object({ name: z.string(), commits: z.number().int().positive() })
      .optional(),
    push: PushCheckSchema,
    recoveryHint: z.string(),
    sessions: z.array(SessionInfoSchema),
    blockers: z.array(IssueSchema),
    warnings: z.array(IssueSchema),
  });
export type GitRebasePlanPreview = z.infer<typeof GitRebasePlanPreviewSchema>;

const GitRebasePlanStepSchema = z
  .object({
    oid: z.string().min(1),
    action: GitRebasePlanActionSchema,
    message: z.string().min(1).optional(),
  })
  .strict();
export type GitRebasePlanStep = z.infer<typeof GitRebasePlanStepSchema>;

export const GitRebasePlanRequestSchema = z
  .object({
    confirmationId: z.string().min(1),
    clientRequestId: z.string().min(1).max(128).optional(),
    steps: z.array(GitRebasePlanStepSchema).min(1),
    acknowledgeSessions: z.boolean().optional(),
    acknowledgePushed: z.boolean().optional(),
  })
  .strict();
export type GitRebasePlanRequest = z.infer<typeof GitRebasePlanRequestSchema>;
