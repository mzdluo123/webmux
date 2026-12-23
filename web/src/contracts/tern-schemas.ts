import { z } from "zod";
import { StreamPositionSchema } from "./session-schemas";

const id = z.string().min(1);
const sequence = z.number().int().nonnegative();

// Operation arguments are kind-specific and interpreted by the document model.
// Keep those subtrees intact rather than deep-copying the replayed document.
export const TernFrameSchema = z.object({
  generation: StreamPositionSchema.shape.generation,
  revision: sequence,
  kind: z.enum(["snapshot", "delta"]),
  messages: z.array(
    z.discriminatedUnion("verb", [
      z.object({
        verb: z.literal("o"),
        body: z.looseObject({
          id,
          mode: z.enum(["inline", "screen", "flow"]).optional(),
          history: sequence.max(32).optional(),
          font: z.string().optional(),
          listen: z.boolean().optional(),
        }),
      }),
      z.object({
        verb: z.literal("clear"),
        body: z.object({}),
      }),
      z.object({
        verb: z.literal("s"),
        body: z.object({
          sf: id,
          name: z.string().regex(/^[a-zA-Z0-9_-]{1,64}$/),
          css: z.string().max(262144),
        }),
      }),
      z.object({
        verb: z.literal("b"),
        body: z.object({ id, data: z.string().nullable() }),
      }),
      z.object({
        verb: z.literal("f"),
        body: z.looseObject({
          sf: id,
          s: sequence,
          ops: z.array(z.custom<unknown[]>(Array.isArray)),
          acked: z.literal(true).optional(),
        }),
      }),
      z.object({
        verb: z.literal("x"),
        body: z.looseObject({ id, keep: z.boolean().optional() }),
      }),
    ]),
  ),
});

export type TernFrame = z.infer<typeof TernFrameSchema>;
