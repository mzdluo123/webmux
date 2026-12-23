import { z } from "zod";

const datetime = z.iso.datetime({ offset: true });

const AgentQuotaModeSchema = z.enum(["exact_quota", "local_usage"]);
const AgentQuotaStatusSchema = z.enum(["available", "unavailable"]);

const AgentQuotaWindowSchema = z.object({
  id: z.string(),
  group: z.string().optional(),
  label: z.string().optional(),
  windowMinutes: z.number().int().nonnegative(),
  usedPercent: z.number().min(0).max(100).optional(),
  remainingPercent: z.number().min(0).max(100).optional(),
  resetsAt: datetime.optional(),
  inputTokens: z.number().int().nonnegative().optional(),
  outputTokens: z.number().int().nonnegative().optional(),
  cacheReadTokens: z.number().int().nonnegative().optional(),
  cacheWriteTokens: z.number().int().nonnegative().optional(),
  turns: z.number().int().nonnegative().optional(),
  sessions: z.number().int().nonnegative().optional(),
});
export type AgentQuotaWindow = z.infer<typeof AgentQuotaWindowSchema>;

const AgentQuotaEntrySchema = z.object({
  id: z.string(),
  title: z.string(),
  icon: z.string(),
  mode: AgentQuotaModeSchema,
  status: AgentQuotaStatusSchema,
  sampledAt: datetime.optional(),
  truncated: z.boolean().optional(),
  windows: z.array(AgentQuotaWindowSchema),
});

export type AgentQuotaEntry = z.infer<typeof AgentQuotaEntrySchema>;

export const AgentQuotaReportSchema = z.object({
  checkedAt: datetime,
  agents: z.array(AgentQuotaEntrySchema),
});
export type AgentQuotaReport = z.infer<typeof AgentQuotaReportSchema>;
