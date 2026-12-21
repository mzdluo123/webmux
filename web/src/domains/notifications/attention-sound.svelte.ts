import type { SessionInfo } from "../../contracts/schemas";
import { activeHostId, store, stored } from "../../platform/storage";
import {
  deleteCustomAttentionSound,
  loadCustomAttentionSound,
  saveCustomAttentionSound,
  type StoredCustomSound,
} from "../../platform/attention-sound-store";
import {
  createAttentionAudioPlayer,
  type AttentionAudioPlayer,
} from "../../platform/audio-playback";
import {
  ATTENTION_SOUND_BATCH_MS,
  buildAttentionSoundEventKey,
  claimUnplayedSoundEvents,
  DEFAULT_ATTENTION_SOUND_TONE,
  MAX_PLAYED_SOUND_ENTRIES,
  parseAttentionSoundSettings,
  parsePlayedSoundTable,
  parseSoundChoice,
  pickBatchSound,
  prepareCustomSoundFile,
  resolveSoundForGroup,
  customSoundMeta,
  type CustomSoundUploadResult,
  type CustomSoundRemoveResult,
  type CustomSoundMeta,
  type AttentionSoundGroup,
  type AttentionSoundSettings,
  type PendingSoundEvent,
  type PlayableAttentionSoundChoice,
} from "./attention-sound";
import { createAttentionSoundSync } from "./attention-sound-sync";

type Attention = NonNullable<SessionInfo["attention"]>;

const SETTINGS_KEY = "attentionSound";
const PLAYED_KEY = "attentionSound.played";

interface AttentionSoundRuntimeDeps {
  player: AttentionAudioPlayer;
  loadCustom: () => Promise<StoredCustomSound | null>;
  saveCustom: (record: StoredCustomSound) => Promise<void>;
  deleteCustom: () => Promise<void>;
  batchMs: number;
  now: () => number;
}

function defaultDeps(): AttentionSoundRuntimeDeps {
  return {
    player: createAttentionAudioPlayer(),
    loadCustom: loadCustomAttentionSound,
    saveCustom: saveCustomAttentionSound,
    deleteCustom: deleteCustomAttentionSound,
    batchMs: ATTENTION_SOUND_BATCH_MS,
    now: () => Date.now(),
  };
}

let deps: AttentionSoundRuntimeDeps = defaultDeps();

function readSettings(): AttentionSoundSettings {
  return parseAttentionSoundSettings(stored(SETTINGS_KEY));
}

function usesCustom(current: AttentionSoundSettings): boolean {
  return current.urgent === "custom" || current.normal === "custom";
}

let settings = $state<AttentionSoundSettings>(readSettings());
let customMeta = $state<CustomSoundMeta | null>(null);
let customAvailable = $state(true);
let customLoaded = $state(false);

let cachedBuffer: { savedAt: number; buffer: AudioBuffer } | null = null;
let failedCustomSavedAt: number | null = null;
let pendingBatch: PendingSoundEvent[] = [];
let batchTimer: ReturnType<typeof setTimeout> | null = null;
let metadataRequestId = 0;
let playbackSeq = 0;

const sync = createAttentionSoundSync({
  settingsKey: SETTINGS_KEY,
  onSettingsStorageChange: () => {
    settings = readSettings();
    if (!usesCustom(settings)) {
      customAvailable = true;
    } else if (customLoaded && (!customMeta || failedCustomSavedAt !== null)) {
      customAvailable = false;
    }
  },
  onHostChange: () => {
    clearAttentionSoundState();
  },
  onCustomChanged: () => {
    cachedBuffer = null;
    failedCustomSavedAt = null;
    void loadCustomSoundMetadata();
  },
});

function clearBatch(): void {
  if (batchTimer !== null) {
    clearTimeout(batchTimer);
    batchTimer = null;
  }
  pendingBatch = [];
}

async function resolveCustomBuffer(
  expectedMetadataId: number,
): Promise<
  | { status: "ok"; buffer: AudioBuffer }
  | { status: "stale" }
  | { status: "missing"; savedAt: number | null }
> {
  if (cachedBuffer) {
    return { status: "ok", buffer: cachedBuffer.buffer };
  }
  const record = await deps.loadCustom().catch(() => null);
  if (expectedMetadataId !== metadataRequestId) return { status: "stale" };
  if (!record) return { status: "missing", savedAt: null };
  try {
    const data = await record.blob.arrayBuffer();
    if (expectedMetadataId !== metadataRequestId) return { status: "stale" };
    const decoded = await deps.player.decodeAudio(data);
    if (expectedMetadataId !== metadataRequestId) return { status: "stale" };
    cachedBuffer = { savedAt: record.savedAt, buffer: decoded };
    failedCustomSavedAt = null;
    customMeta = customSoundMeta(record);
    customLoaded = true;
    customAvailable = true;
    return { status: "ok", buffer: decoded };
  } catch {
    if (expectedMetadataId !== metadataRequestId) return { status: "stale" };
    return { status: "missing", savedAt: record.savedAt };
  }
}

async function playChoice(
  choice: PlayableAttentionSoundChoice,
  volume: number,
  fromUserGesture: boolean,
): Promise<boolean> {
  if (!Number.isFinite(volume) || volume <= 0) return false;
  const seq = ++playbackSeq;
  if (choice !== "custom") {
    return await deps.player.playTone(choice, volume, { fromUserGesture });
  }
  // Unlock inside the user gesture turn before any async IndexedDB/decode work
  // so Safari/iOS does not drop user activation across microtasks.
  if (fromUserGesture) {
    const unlocked = await deps.player.unlockFromGesture();
    if (!unlocked || seq !== playbackSeq) return false;
  }

  const capturedMetaId = metadataRequestId;
  const resolved = await resolveCustomBuffer(capturedMetaId);
  if (seq !== playbackSeq || resolved.status === "stale") return false;

  if (resolved.status === "ok") {
    try {
      return await deps.player.playBuffer(resolved.buffer, volume, {
        fromUserGesture,
      });
    } catch {
      // Transient playback error (e.g. context disposed mid-await) does not
      // mean the stored custom audio file is missing or corrupt.
      return false;
    }
  }

  if (capturedMetaId === metadataRequestId) {
    cachedBuffer = null;
    failedCustomSavedAt = resolved.savedAt;
    customMeta = null;
    customLoaded = true;
    customAvailable = false;
  }
  return await deps.player.playTone(DEFAULT_ATTENTION_SOUND_TONE, volume, {
    fromUserGesture,
  });
}

function flushBatch(): void {
  batchTimer = null;
  const batch = pendingBatch;
  pendingBatch = [];
  if (batch.length === 0) return;

  const host = activeHostId();
  const matching = batch.filter(
    (item) => item.hostId === host && !sync.isRemotelyClaimed(item.eventKey),
  );
  if (matching.length === 0) return;

  // Do not claim cross-tab dedup keys while this tab cannot play yet, so an
  // already-interacted sibling tab remains free to sound the alert.
  if (!deps.player.isUnlocked()) return;

  void sync.withPlaybackLock(host, async () => {
    // The lock can be queued behind another tab; re-check host and remote
    // claims after acquiring it rather than relying on the pre-lock snapshot.
    if (activeHostId() !== host) return;
    const lockedMatching = matching.filter(
      (item) => !sync.isRemotelyClaimed(item.eventKey),
    );
    if (lockedMatching.length === 0 || !deps.player.isUnlocked()) return;

    const current = readSettings();
    settings = current;
    if (
      !pickBatchSound(
        lockedMatching.map((item) => item.kind),
        current,
      )
    ) {
      return;
    }

    const existing = parsePlayedSoundTable(stored(PLAYED_KEY));
    const { claimed, nextTable } = claimUnplayedSoundEvents(
      existing,
      lockedMatching,
      deps.now(),
    );
    if (claimed.length === 0) return;

    const picked = pickBatchSound(
      claimed.map((item) => item.kind),
      current,
    );
    if (!picked) return;

    // Hold the cross-tab lock until playback is accepted. This keeps another
    // unlocked tab from racing ahead while this tab resolves custom audio.
    const didPlay = await playChoice(picked.choice, current.volume, false);
    if (!didPlay) return;

    store(PLAYED_KEY, JSON.stringify(nextTable));
    const broadcastKeys = claimed
      .map((item) => item.eventKey)
      .slice(-MAX_PLAYED_SOUND_ENTRIES);
    sync.broadcast({ type: "claim", hostId: host, keys: broadcastKeys });
  });
}

export const attentionSound = {
  get settings(): AttentionSoundSettings {
    return settings;
  },
  get customMeta(): CustomSoundMeta | null {
    return customMeta;
  },
  get customAvailable(): boolean {
    return customAvailable;
  },
  get customLoaded(): boolean {
    return customLoaded;
  },
};

/** Clears queued sound batches and refreshes settings without dropping the tab AudioContext. */
export function clearAttentionSoundState(): void {
  clearBatch();
  playbackSeq++;
  deps.player.stopActive();
  sync.clearRemoteClaims();
  settings = readSettings();
}

/**
 * Attaches unlock and cross-tab listeners for the notifications feature.
 * Cleanup detaches listeners and clears pending batches while keeping an
 * already-unlocked tab AudioContext alive across host switches and push
 * capability refreshes.
 */
export function startAttentionSound(): () => void {
  settings = readSettings();
  deps.player.ensureUnlockListeners();
  sync.attach();
  return () => {
    clearAttentionSoundState();
    sync.detach();
    deps.player.detachUnlockListeners();
  };
}

/** Queues a newly observed attention for batched, cross-tab deduplicated playback. */
export function notifyAttentionSound(
  sessionId: string,
  attention: Pick<Attention, "kind" | "since">,
  eventSuffix?: string,
  hostScope?: string | null,
): void {
  // An alert observed before this tab has unlocked must not remain queued for
  // the first later gesture. An already-unlocked sibling tab can still claim
  // and play the event.
  if (!deps.player.isUnlocked()) return;

  const playbackHostId = activeHostId();
  const scopeId = hostScope === undefined ? playbackHostId : hostScope;
  const scopedSuffix =
    hostScope === undefined
      ? eventSuffix
      : [eventSuffix, `scope:${scopeId ?? "default"}`]
          .filter((part): part is string => Boolean(part))
          .join("\u0000");
  pendingBatch.push({
    sessionId,
    hostId: playbackHostId,
    scopeId,
    eventKey: buildAttentionSoundEventKey(sessionId, attention, scopedSuffix),
    kind: attention.kind,
  });
  if (batchTimer === null) {
    batchTimer = setTimeout(flushBatch, deps.batchMs);
  }
}

/**
 * Drops queued, unplayed alert sounds for a session that resolved, exited, or
 * snoozed. Pass the notification host scope when session IDs can overlap.
 */
export function cancelAttentionSound(
  sessionId: string,
  hostScope: string | null = activeHostId(),
): void {
  if (pendingBatch.length === 0) return;
  pendingBatch = pendingBatch.filter(
    (item) =>
      item.sessionId !== sessionId ||
      (item.scopeId ?? item.hostId) !== hostScope,
  );
  if (pendingBatch.length === 0 && batchTimer !== null) {
    clearTimeout(batchTimer);
    batchTimer = null;
  }
}

/** Refreshes locally persisted custom audio metadata for the settings card. */
export async function loadCustomSoundMetadata(): Promise<CustomSoundMeta | null> {
  sync.attach();
  const requestId = ++metadataRequestId;
  const record = await deps.loadCustom().catch(() => null);
  if (requestId !== metadataRequestId) return customMeta;
  customLoaded = true;
  if (!record) {
    customMeta = null;
    cachedBuffer = null;
    failedCustomSavedAt = null;
    customAvailable = !usesCustom(settings);
    return null;
  }
  if (failedCustomSavedAt !== null && failedCustomSavedAt === record.savedAt) {
    customMeta = null;
    cachedBuffer = null;
    customAvailable = !usesCustom(settings);
    return null;
  }
  if (cachedBuffer && cachedBuffer.savedAt !== record.savedAt) {
    cachedBuffer = null;
  }
  const meta = customSoundMeta(record);
  customMeta = meta;
  customAvailable = true;
  return meta;
}

export function updateAttentionSoundSettings(
  patch: Partial<AttentionSoundSettings>,
  options: { persist?: boolean } = {},
): void {
  const nextUrgent =
    patch.urgent !== undefined
      ? (parseSoundChoice(patch.urgent) ?? settings.urgent)
      : settings.urgent;
  const nextNormal =
    patch.normal !== undefined
      ? (parseSoundChoice(patch.normal) ?? settings.normal)
      : settings.normal;
  const nextVolume =
    patch.volume !== undefined && Number.isFinite(patch.volume)
      ? Math.max(0, Math.min(100, Math.round(patch.volume)))
      : settings.volume;

  const next: AttentionSoundSettings = {
    urgent: nextUrgent,
    normal: nextNormal,
    volume: nextVolume,
  };
  settings = next;
  if (options.persist !== false) {
    store(SETTINGS_KEY, JSON.stringify(next));
  }
  if (next.volume <= 0 || (next.urgent === "mute" && next.normal === "mute")) {
    playbackSeq++;
    deps.player.stopActive();
  }
  if (!usesCustom(next)) {
    customAvailable = true;
  } else if (customLoaded && (!customMeta || failedCustomSavedAt !== null)) {
    customAvailable = false;
  }
}

/** Immediately previews the chosen sound for a group, bypassing batching and dedup. */
export async function previewAttentionSound(
  group: AttentionSoundGroup,
): Promise<boolean> {
  const choice = resolveSoundForGroup(settings, group);
  if (!choice) return false;
  return await playChoice(choice, settings.volume, true);
}

/** Validates, decodes, and saves a device-local custom audio file in IndexedDB. */
export async function uploadCustomAttentionSound(
  file: File,
): Promise<CustomSoundUploadResult> {
  const prepared = await prepareCustomSoundFile(
    file,
    (data) => deps.player.decodeAudio(data),
    deps.now,
  );
  if (!prepared.ok) return prepared;

  try {
    await deps.saveCustom(prepared.record);
  } catch (error) {
    return {
      ok: false,
      reason: "storage-failed",
      detail: error instanceof Error ? error.message : String(error),
    };
  }

  metadataRequestId++;
  cachedBuffer = { savedAt: prepared.record.savedAt, buffer: prepared.buffer };
  failedCustomSavedAt = null;
  const meta = customSoundMeta(prepared.record);
  customMeta = meta;
  customLoaded = true;
  customAvailable = true;
  sync.broadcast({ type: "custom-changed" });
  return { ok: true, meta };
}

/** Deletes the custom audio file and reverts any custom group back to default. */
export async function removeCustomAttentionSound(): Promise<CustomSoundRemoveResult> {
  metadataRequestId++;
  try {
    await deps.deleteCustom();
  } catch (error) {
    return {
      ok: false,
      detail: error instanceof Error ? error.message : String(error),
    };
  }
  metadataRequestId++;
  cachedBuffer = null;
  failedCustomSavedAt = null;
  customMeta = null;
  customLoaded = true;
  customAvailable = true;
  const patch: Partial<AttentionSoundSettings> = {};
  if (settings.urgent === "custom") patch.urgent = DEFAULT_ATTENTION_SOUND_TONE;
  if (settings.normal === "custom") patch.normal = DEFAULT_ATTENTION_SOUND_TONE;
  if (patch.urgent !== undefined || patch.normal !== undefined) {
    updateAttentionSoundSettings(patch);
  }
  sync.broadcast({ type: "custom-changed" });
  return { ok: true };
}

/** Resets runtime timers, listeners, caches, and optionally overrides test deps. */
export function resetAttentionSound(
  overrides?: Partial<AttentionSoundRuntimeDeps>,
): void {
  clearBatch();
  sync.detach();
  sync.clearRemoteClaims();
  deps.player.dispose();
  playbackSeq++;
  metadataRequestId++;
  cachedBuffer = null;
  failedCustomSavedAt = null;
  customMeta = null;
  customLoaded = false;
  customAvailable = true;
  deps = overrides ? { ...defaultDeps(), ...overrides } : defaultDeps();
  settings = readSettings();
}
