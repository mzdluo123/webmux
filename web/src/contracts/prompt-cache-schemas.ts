import { z } from "zod";

const datetime = z.iso.datetime({ offset: true });

export const PromptCacheSchema = z.object({
  ttlSeconds: z.number().int().positive(),
  expiresAt: datetime.optional(),
  warnBeforeSeconds: z.number().int().positive(),
  alertSubscribed: z.boolean(),
});
export type PromptCache = z.infer<typeof PromptCacheSchema>;

export const ChatCacheAlertRequestSchema = z
  .object({ clientRequestId: z.string(), subscribed: z.boolean() })
  .strict();
