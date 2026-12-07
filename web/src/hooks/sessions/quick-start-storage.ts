import { z } from "zod";
import {
  activeHostId,
  isStoredMissing,
  store,
  stored,
} from "../../platform/storage";
import type { ConfigValue } from "../../platform/chat-api";
import {
  ChatAttachmentSchema,
  ChatPermissionModeSchema,
  type ChatAttachment,
  type ChatPermissionMode,
} from "../../contracts/schemas";

// Quick start's memory on this device: the target and agent of the last
// successful start, and the unsent composer state. Both are validated on read
// and degrade to nothing when unreadable.

export const QUICK_START_DIRECT = "__direct__";

const TargetModeSchema = z.enum(["new", "existing", "direct"]);
export type QuickStartTargetMode = z.infer<typeof TargetModeSchema>;

const WorktreeChoiceSchema = z.object({
  repositoryId: z.string().min(1).max(256),
  worktreeId: z.string().min(1).max(256),
});

const ChoiceSchema = z.object({
  repositoryId: z.string().max(256).optional(),
  cwd: z.string().max(4096).optional(),
  configId: z.string().regex(/^[a-z2-7]{8}$/),
  targetMode: TargetModeSchema.optional(),
  worktreeChoice: WorktreeChoiceSchema.optional(),
});
export type QuickStartChoice = z.infer<typeof ChoiceSchema>;

const ConfigValueSchema: z.ZodType<ConfigValue> = z.union([
  z.object({ value: z.string().max(1024) }),
  z.object({ enabled: z.boolean() }),
]);

const BaseChoiceSchema = z.object({
  repositoryId: z.string().min(1).max(256),
  name: z.string().min(1).max(256),
});

const DraftSchema = z.object({
  text: z.string().max(100_000).default(""),
  attachments: z.array(ChatAttachmentSchema).max(8).optional(),
  repositoryId: z.string().min(1).max(256).optional(),
  cwd: z.string().max(4096).optional(),
  configId: z
    .string()
    .regex(/^[a-z2-7]{8}$/)
    .optional(),
  targetMode: TargetModeSchema.optional(),
  baseChoice: BaseChoiceSchema.optional(),
  worktreeChoice: WorktreeChoiceSchema.optional(),
  permissionMode: ChatPermissionModeSchema.optional(),
  edits: z
    .record(z.string(), z.record(z.string(), ConfigValueSchema))
    .optional(),
  instructionChoice: z
    .object({
      repositoryId: z.string().min(1).max(256),
      use: z.boolean(),
    })
    .optional(),
});
export type QuickStartDraft = {
  text: string;
  attachments?: ChatAttachment[];
  repositoryId?: string;
  cwd?: string;
  configId?: string;
  targetMode?: QuickStartTargetMode;
  baseChoice?: { repositoryId: string; name: string };
  worktreeChoice?: { repositoryId: string; worktreeId: string };
  permissionMode?: ChatPermissionMode;
  edits?: Record<string, Record<string, ConfigValue>>;
  instructionChoice?: { repositoryId: string; use: boolean };
};

const memoryDrafts = new Map<string, QuickStartDraft>();
const memoryKey = () => activeHostId() ?? "";

function readJson<T extends z.ZodType>(key: string, schema: T) {
  try {
    return schema.safeParse(JSON.parse(stored(key, "null"))).data;
  } catch {
    return undefined;
  }
}

function emptyDraft(draft: QuickStartDraft) {
  return (
    !draft.text &&
    !draft.attachments?.length &&
    !draft.repositoryId &&
    !draft.cwd &&
    !draft.configId &&
    !draft.targetMode &&
    !draft.baseChoice &&
    !draft.worktreeChoice &&
    (!draft.permissionMode || draft.permissionMode === "auto") &&
    (!draft.edits || Object.keys(draft.edits).length === 0) &&
    !draft.instructionChoice
  );
}

export const quickStartMemory = {
  choice: (): QuickStartChoice | undefined =>
    readJson("quickStart", ChoiceSchema),
  rememberChoice(choice: QuickStartChoice) {
    store("quickStart", JSON.stringify(choice));
  },
  loadDraft(): QuickStartDraft {
    const scope = memoryKey();
    const raw = stored("quick-start-draft", "");
    if (!raw) {
      // If storage was cleared externally (e.g. between tests), drop the
      // fallback only when localStorage is reachable and empty.
      if (isStoredMissing("quick-start-draft")) memoryDrafts.delete(scope);
      return memoryDrafts.get(scope) ?? { text: "" };
    }
    try {
      const parsed = DraftSchema.safeParse(JSON.parse(raw));
      return parsed.success ? parsed.data : { text: "" };
    } catch {
      return { text: "" };
    }
  },
  draft: (): string => quickStartMemory.loadDraft().text,
  saveDraftState(draft: QuickStartDraft) {
    if (emptyDraft(draft)) {
      quickStartMemory.clearDraft();
      return;
    }
    memoryDrafts.set(memoryKey(), draft);
    store("quick-start-draft", JSON.stringify(draft));
  },
  saveDraft(text: string) {
    quickStartMemory.saveDraftState({
      ...quickStartMemory.loadDraft(),
      text,
    });
  },
  clearDraft() {
    memoryDrafts.delete(memoryKey());
    store("quick-start-draft", null);
  },
};

export function saveQuickStartDraftFromPage(params: {
  text: string;
  attachments: ChatAttachment[];
  repositoryChoice?: string;
  cwd?: string;
  agentChoice?: string;
  targetModeChoice?: QuickStartTargetMode;
  baseChoice?: { repositoryId: string; name: string };
  worktreeChoice?: { repositoryId: string; worktreeId: string };
  permissionMode: ChatPermissionMode;
  edits: Record<string, Record<string, ConfigValue>>;
  instructionChoice?: { repositoryId: string; use: boolean };
  remembered?: QuickStartChoice;
}) {
  const {
    text,
    attachments,
    repositoryChoice,
    cwd,
    agentChoice,
    targetModeChoice,
    baseChoice,
    worktreeChoice,
    permissionMode,
    edits,
    instructionChoice,
    remembered,
  } = params;
  const edited = Object.keys(edits).length ? edits : undefined;
  const rememberedMode = remembered?.targetMode ?? "new";
  const trimmedCwd = cwd?.trim();
  quickStartMemory.saveDraftState({
    text,
    ...(attachments.length ? { attachments } : {}),
    ...(repositoryChoice && repositoryChoice !== remembered?.repositoryId
      ? { repositoryId: repositoryChoice }
      : {}),
    ...(targetModeChoice === "direct" &&
    trimmedCwd &&
    trimmedCwd !== remembered?.cwd
      ? { cwd: trimmedCwd }
      : {}),
    ...(agentChoice && agentChoice !== remembered?.configId
      ? { configId: agentChoice }
      : {}),
    ...(targetModeChoice && targetModeChoice !== rememberedMode
      ? { targetMode: targetModeChoice }
      : {}),
    ...(baseChoice ? { baseChoice } : {}),
    ...(worktreeChoice &&
    (worktreeChoice.repositoryId !== remembered?.worktreeChoice?.repositoryId ||
      worktreeChoice.worktreeId !== remembered?.worktreeChoice?.worktreeId)
      ? { worktreeChoice }
      : {}),
    ...(permissionMode !== "auto" ? { permissionMode } : {}),
    ...(edited ? { edits: edited } : {}),
    ...(instructionChoice ? { instructionChoice } : {}),
  });
}
