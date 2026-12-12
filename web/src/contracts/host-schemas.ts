import { z } from "zod";

const HostIdSchema = z.string().regex(/^[A-Za-z0-9_-]{1,64}$/);

const HostSummarySchema = z.object({
  id: HostIdSchema,
  name: z.string(),
  platform: z.string(),
  distro: z.string().optional(),
  baseUrl: z.string(),
  local: z.boolean(),
  online: z.boolean(),
  sessionCount: z.number().int().nonnegative(),
  attentionCount: z.number().int().nonnegative(),
  capabilities: z.array(z.string()).optional(),
  error: z.string().optional(),
});
export type HostSummary = z.infer<typeof HostSummarySchema>;

export const HostListResponseSchema = z.object({
  localId: HostIdSchema,
  hosts: z.array(HostSummarySchema),
});

export const HostStreamEventSchema = z.discriminatedUnion("type", [
  z.object({
    type: z.literal("snapshot"),
    hosts: z.array(HostSummarySchema),
  }),
  z.object({
    type: z.literal("updated"),
    host: HostSummarySchema,
  }),
]);
