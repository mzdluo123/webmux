import { z } from "zod";
import type { SessionInfo } from "../../contracts/schemas";
import type { StoredCustomSound } from "../../platform/attention-sound-store";
import {
  BUILTIN_SOUND_TONES,
  type BuiltInSoundTone,
} from "../../platform/audio-tones";
import { hasUrgentAttention } from "../sessions/session-status";

type Attention = NonNullable<SessionInfo["attention"]>;
export type AttentionKind = Attention["kind"];

export interface CustomSoundMeta {
  readonly name: string;
  readonly type: string;
  readonly size: number;
  readonly savedAt: number;
}

export type CustomSoundUploadResult =
  | { readonly ok: true; readonly meta: CustomSoundMeta }
  | {
      readonly ok: false;
      readonly reason:
        | "empty"
        | "too-large"
        | "decode-failed"
        | "too-long"
        | "storage-failed";
      readonly detail?: string;
    };

export type CustomSoundRemoveResult =
  | { readonly ok: true }
  | { readonly ok: false; readonly detail: string };

export function customSoundMeta(record: StoredCustomSound): CustomSoundMeta {
  return {
    name: record.name,
    type: record.type,
    size: record.size,
    savedAt: record.savedAt,
  };
}

export type AttentionSoundGroup = "urgent" | "normal";

export const DEFAULT_ATTENTION_SOUND_TONE: BuiltInSoundTone = "chime";
const DEFAULT_ATTENTION_SOUND_VOLUME = 70;
export const MAX_CUSTOM_SOUND_BYTES = 1024 * 1024;
export const MAX_CUSTOM_SOUND_DURATION_SECONDS = 10;
export const ATTENTION_SOUND_BATCH_MS = 1000;
export const MAX_PLAYED_SOUND_ENTRIES = 32;

const SoundChoiceSchema = z.enum(["mute", ...BUILTIN_SOUND_TONES, "custom"]);
const VolumeSchema = z.number().int().min(0).max(100);

export type AttentionSoundChoice = z.infer<typeof SoundChoiceSchema>;
export type PlayableAttentionSoundChoice = Exclude<
  AttentionSoundChoice,
  "mute"
>;

export function parseSoundChoice(value: unknown): AttentionSoundChoice | null {
  const parsed = SoundChoiceSchema.safeParse(value);
  return parsed.success ? parsed.data : null;
}

const AttentionSoundSettingsSchema = z.object({
  urgent: SoundChoiceSchema,
  normal: SoundChoiceSchema,
  volume: VolumeSchema,
});

export type AttentionSoundSettings = z.infer<
  typeof AttentionSoundSettingsSchema
>;

export const DEFAULT_ATTENTION_SOUND_SETTINGS: AttentionSoundSettings = {
  urgent: DEFAULT_ATTENTION_SOUND_TONE,
  normal: "mute",
  volume: DEFAULT_ATTENTION_SOUND_VOLUME,
};

/**
 * Parses persisted attention-sound settings.
 * Corrupt JSON falls back completely; an unknown tone or out-of-range value on
 * a single field falls back only for that field so valid sibling choices survive.
 */
export function parseAttentionSoundSettings(
  raw: string,
): AttentionSoundSettings {
  if (!raw) return { ...DEFAULT_ATTENTION_SOUND_SETTINGS };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ...DEFAULT_ATTENTION_SOUND_SETTINGS };
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return { ...DEFAULT_ATTENTION_SOUND_SETTINGS };
  }
  const candidate = parsed as Record<string, unknown>;
  const urgent = SoundChoiceSchema.safeParse(candidate.urgent);
  const normal = SoundChoiceSchema.safeParse(candidate.normal);
  const volume = VolumeSchema.safeParse(candidate.volume);
  return {
    urgent: urgent.success
      ? urgent.data
      : DEFAULT_ATTENTION_SOUND_SETTINGS.urgent,
    normal: normal.success
      ? normal.data
      : DEFAULT_ATTENTION_SOUND_SETTINGS.normal,
    volume: volume.success
      ? volume.data
      : DEFAULT_ATTENTION_SOUND_SETTINGS.volume,
  };
}

/** Maps an attention kind to its sound group, reusing the urgent classification. */
export function attentionSoundGroup(kind: AttentionKind): AttentionSoundGroup {
  return hasUrgentAttention({
    attention: { kind, source: "agent", since: "" },
  })
    ? "urgent"
    : "normal";
}

export function resolveSoundForGroup(
  settings: AttentionSoundSettings,
  group: AttentionSoundGroup,
): PlayableAttentionSoundChoice | null {
  if (!Number.isFinite(settings.volume) || settings.volume <= 0) return null;
  const choice = settings[group];
  return choice === "mute" ? null : choice;
}

/**
 * Picks at most one sound to play for a batch of newly observed attentions,
 * prioritizing urgent over normal and skipping muted groups.
 */
export function pickBatchSound(
  kinds: readonly AttentionKind[],
  settings: AttentionSoundSettings,
): {
  readonly group: AttentionSoundGroup;
  readonly choice: PlayableAttentionSoundChoice;
} | null {
  if (!Number.isFinite(settings.volume) || settings.volume <= 0) return null;
  if (kinds.length === 0) return null;
  let hasUrgent = false;
  let hasNormal = false;
  for (const kind of kinds) {
    if (attentionSoundGroup(kind) === "urgent") hasUrgent = true;
    else hasNormal = true;
  }
  if (hasUrgent) {
    const choice = resolveSoundForGroup(settings, "urgent");
    if (choice) return { group: "urgent", choice };
  }
  if (hasNormal) {
    const choice = resolveSoundForGroup(settings, "normal");
    if (choice) return { group: "normal", choice };
  }
  return null;
}

const PlayedSoundEntrySchema = z.object({
  key: z.string().min(1),
  at: z.number().finite(),
});

export type PlayedSoundEntry = z.infer<typeof PlayedSoundEntrySchema>;

const PlayedSoundTableSchema = z.array(PlayedSoundEntrySchema);

export function parsePlayedSoundTable(raw: string): PlayedSoundEntry[] {
  if (!raw) return [];
  try {
    const parsed = PlayedSoundTableSchema.safeParse(JSON.parse(raw));
    if (!parsed.success) return [];
    return parsed.data.slice(-MAX_PLAYED_SOUND_ENTRIES);
  } catch {
    return [];
  }
}

export interface PendingSoundEvent {
  readonly sessionId: string;
  /** Storage/playback host namespace used for cross-tab claims. */
  readonly hostId: string | null;
  /** Optional notification host scope used to cancel the right session. */
  readonly scopeId?: string | null;
  readonly eventKey: string;
  readonly kind: AttentionKind;
}

export function buildAttentionSoundEventKey(
  sessionId: string,
  attention: Pick<Attention, "kind" | "since">,
  suffix?: string,
): string {
  const base = `${sessionId}\u0000${attention.kind}\u0000${attention.since}`;
  return suffix ? `${base}\u0000${suffix}` : base;
}

/**
 * Filters out attention keys already claimed by another tab, appends newly
 * claimed keys, and trims the table to the latest `MAX_PLAYED_SOUND_ENTRIES`.
 */
export function claimUnplayedSoundEvents(
  existing: readonly PlayedSoundEntry[],
  incoming: readonly Pick<PendingSoundEvent, "eventKey" | "kind">[],
  now: number,
): {
  readonly claimed: Pick<PendingSoundEvent, "eventKey" | "kind">[];
  readonly nextTable: PlayedSoundEntry[];
} {
  const seen = new Set(existing.map((entry) => entry.key));
  const claimed: Pick<PendingSoundEvent, "eventKey" | "kind">[] = [];
  const additions: PlayedSoundEntry[] = [];
  for (const item of incoming) {
    if (seen.has(item.eventKey)) continue;
    seen.add(item.eventKey);
    claimed.push(item);
    additions.push({ key: item.eventKey, at: now });
  }
  const merged = [...existing, ...additions];
  const nextTable =
    merged.length > MAX_PLAYED_SOUND_ENTRIES
      ? merged.slice(-MAX_PLAYED_SOUND_ENTRIES)
      : merged;
  return { claimed, nextTable };
}

export function validateCustomSoundSize(
  size: number,
): "empty" | "too-large" | null {
  if (!Number.isFinite(size) || size <= 0) return "empty";
  if (size > MAX_CUSTOM_SOUND_BYTES) return "too-large";
  return null;
}

export function validateCustomSoundDuration(
  durationSeconds: number,
): "invalid" | "too-long" | null {
  if (!Number.isFinite(durationSeconds) || durationSeconds <= 0) {
    return "invalid";
  }
  if (durationSeconds > MAX_CUSTOM_SOUND_DURATION_SECONDS) {
    return "too-long";
  }
  return null;
}

export const BroadcastSoundMessageSchema = z.discriminatedUnion("type", [
  z.object({
    type: z.literal("claim"),
    hostId: z.string().nullable(),
    keys: z.array(z.string().min(1)).max(MAX_PLAYED_SOUND_ENTRIES),
  }),
  z.object({
    type: z.literal("custom-changed"),
  }),
]);

export type PreparedCustomSound =
  | {
      readonly ok: true;
      readonly record: StoredCustomSound;
      readonly buffer: AudioBuffer;
    }
  | {
      readonly ok: false;
      readonly reason: "empty" | "too-large" | "decode-failed" | "too-long";
    };

/** Validates file size, reads bytes, decodes audio, and verifies duration <= 10s. */
export async function prepareCustomSoundFile(
  file: File,
  decodeAudio: (data: ArrayBuffer) => Promise<AudioBuffer>,
  now: () => number,
): Promise<PreparedCustomSound> {
  const sizeError = validateCustomSoundSize(file.size);
  if (sizeError) return { ok: false, reason: sizeError };

  let data: ArrayBuffer;
  try {
    data = await file.arrayBuffer();
  } catch {
    return { ok: false, reason: "decode-failed" };
  }
  const byteSizeError = validateCustomSoundSize(data.byteLength);
  if (byteSizeError) return { ok: false, reason: byteSizeError };

  let buffer: AudioBuffer;
  try {
    buffer = await decodeAudio(data);
  } catch {
    return { ok: false, reason: "decode-failed" };
  }

  const durationError = validateCustomSoundDuration(buffer.duration);
  if (durationError === "invalid")
    return { ok: false, reason: "decode-failed" };
  if (durationError === "too-long") return { ok: false, reason: "too-long" };

  return {
    ok: true,
    buffer,
    record: {
      blob: new Blob([data], { type: file.type }),
      name: file.name,
      type: file.type,
      size: data.byteLength,
      savedAt: now(),
    },
  };
}
