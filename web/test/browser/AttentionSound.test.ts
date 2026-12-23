import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { advanceSoundBatch } from "./advance-sound-batch";
import {
  createAttentionAudioPlayer,
  type AttentionAudioPlayer,
} from "../../src/platform/audio-playback";
import {
  BUILTIN_SOUND_TONES,
  builtInToneDurationSeconds,
  scheduleBuiltInTone,
  type BuiltInSoundTone,
} from "../../src/platform/audio-tones";
import {
  deleteCustomAttentionSound,
  loadCustomAttentionSound,
  saveCustomAttentionSound,
  type StoredCustomSound,
} from "../../src/platform/attention-sound-store";
import {
  attentionSound,
  cancelAttentionSound,
  loadCustomSoundMetadata,
  notifyAttentionSound,
  previewAttentionSound,
  removeCustomAttentionSound,
  resetAttentionSound,
  startAttentionSound,
  updateAttentionSoundSettings,
  uploadCustomAttentionSound,
} from "../../src/domains/notifications/attention-sound.svelte";
import { setActiveHostId } from "../../src/platform/storage";

interface PlayCall {
  kind: "tone" | "buffer";
  tone?: BuiltInSoundTone;
  volume: number;
  fromUserGesture: boolean;
}

function createFakePlayer(
  options: {
    unlocked?: boolean;
    duration?: number;
    failDecode?: boolean;
  } = {},
) {
  let unlocked = options.unlocked ?? true;
  const calls: PlayCall[] = [];
  const stopActive = vi.fn();
  const detachUnlockListeners = vi.fn();
  const dispose = vi.fn();
  const player: AttentionAudioPlayer = {
    ensureUnlockListeners: vi.fn(),
    detachUnlockListeners,
    isUnlocked: () => unlocked,
    unlockFromGesture: vi.fn(async () => {
      unlocked = true;
      return true;
    }),
    playTone: vi.fn(async (tone, volume, opts) => {
      if (volume <= 0) return false;
      if (!unlocked && !opts?.fromUserGesture) return false;
      calls.push({
        kind: "tone",
        tone,
        volume,
        fromUserGesture: Boolean(opts?.fromUserGesture),
      });
      return true;
    }),
    playBuffer: vi.fn(async (_buffer, volume, opts) => {
      if (volume <= 0) return false;
      if (!unlocked && !opts?.fromUserGesture) return false;
      calls.push({
        kind: "buffer",
        volume,
        fromUserGesture: Boolean(opts?.fromUserGesture),
      });
      return true;
    }),
    decodeAudio: vi.fn(async () => {
      if (options.failDecode) throw new Error("decode failed");
      return { duration: options.duration ?? 1.5 } as AudioBuffer;
    }),
    stopActive,
    dispose,
  };
  return {
    player,
    calls,
    stopActive,
    detachUnlockListeners,
    dispose,
    setUnlocked(next: boolean) {
      unlocked = next;
    },
  };
}

function createMemoryStore(
  initial: StoredCustomSound | null = null,
  options: { failDelete?: boolean } = {},
) {
  let saved = initial;
  return {
    get current() {
      return saved;
    },
    setCurrent(next: StoredCustomSound | null) {
      saved = next;
    },
    loadCustom: vi.fn(async () => saved),
    saveCustom: vi.fn(async (record: StoredCustomSound) => {
      saved = record;
    }),
    deleteCustom: vi.fn(async () => {
      if (options.failDelete) throw new Error("quota locked");
      saved = null;
    }),
  };
}

function createMockAudioContext(initialState: AudioContextState = "suspended") {
  let state: AudioContextState = initialState;
  const listeners = new Set<() => void>();
  const createdSources: {
    stop: ReturnType<typeof vi.fn>;
    disconnect: ReturnType<typeof vi.fn>;
    onended: (() => void) | null;
  }[] = [];
  const createdGains: {
    disconnect: ReturnType<typeof vi.fn>;
    gain: {
      setValueAtTime: ReturnType<typeof vi.fn>;
      linearRampToValueAtTime: ReturnType<typeof vi.fn>;
      exponentialRampToValueAtTime: ReturnType<typeof vi.fn>;
    };
  }[] = [];

  const mock = {
    get state() {
      return state;
    },
    currentTime: 0,
    destination: {} as AudioDestinationNode,
    addEventListener: vi.fn((type: string, fn: () => void) => {
      if (type === "statechange") listeners.add(fn);
    }),
    resume: vi.fn(async () => {
      state = "running";
      for (const fn of listeners) fn();
    }),
    close: vi.fn(async () => {
      state = "closed";
      for (const fn of listeners) fn();
    }),
    createGain: vi.fn(() => {
      const gainNode = {
        connect: vi.fn(),
        disconnect: vi.fn(),
        gain: {
          setValueAtTime: vi.fn(),
          linearRampToValueAtTime: vi.fn(),
          exponentialRampToValueAtTime: vi.fn(),
        },
      };
      createdGains.push(gainNode);
      return gainNode as unknown as GainNode;
    }),
    createOscillator: vi.fn(() => {
      const osc = {
        type: "sine" as OscillatorType,
        frequency: { setValueAtTime: vi.fn() },
        connect: vi.fn(),
        disconnect: vi.fn(),
        start: vi.fn(),
        stop: vi.fn(),
        onended: null as (() => void) | null,
      };
      createdSources.push(osc);
      return osc as unknown as OscillatorNode;
    }),
    createBufferSource: vi.fn(() => {
      const src = {
        buffer: null as AudioBuffer | null,
        connect: vi.fn(),
        disconnect: vi.fn(),
        start: vi.fn(),
        stop: vi.fn(),
        onended: null as (() => void) | null,
      };
      createdSources.push(src);
      return src as unknown as AudioBufferSourceNode;
    }),
    decodeAudioData: vi.fn(async () => ({ duration: 1.2 }) as AudioBuffer),
  };

  return {
    ctx: mock as unknown as AudioContext,
    mock,
    createdSources,
    createdGains,
    setState(next: AudioContextState) {
      state = next;
      for (const fn of listeners) fn();
    },
  };
}

beforeEach(async () => {
  setActiveHostId(null);
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
  localStorage.removeItem("webmux.host.remote-a.attentionSound.played");
  await deleteCustomAttentionSound().catch(() => undefined);
  resetAttentionSound();
});

afterEach(async () => {
  vi.useRealTimers();
  setActiveHostId(null);
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
  localStorage.removeItem("webmux.host.remote-a.attentionSound.played");
  await deleteCustomAttentionSound().catch(() => undefined);
  resetAttentionSound();
  vi.restoreAllMocks();
});

test("built-in tones synthesize cleanly on a real AudioContext without network requests", async () => {
  const fetchSpy = vi.spyOn(globalThis, "fetch");
  const ctx = new AudioContext();
  try {
    const master = ctx.createGain();
    master.gain.setValueAtTime(0, ctx.currentTime);
    master.connect(ctx.destination);
    for (const tone of BUILTIN_SOUND_TONES) {
      expect(builtInToneDurationSeconds(tone)).toBeLessThanOrEqual(2);
      const sources = scheduleBuiltInTone(ctx, master, tone);
      expect(sources.length).toBeGreaterThan(0);
      for (const source of sources) {
        try {
          source.stop();
        } catch {
          /* ignore */
        }
      }
    }
    expect(fetchSpy).not.toHaveBeenCalled();
  } finally {
    await ctx.close();
  }
});

test("createAttentionAudioPlayer handles unlock, Safari interruption re-arm, rapid preview stop, onended cleanup, and closed recreation", async () => {
  let contextsCreated = 0;
  let current = createMockAudioContext("suspended");
  const player = createAttentionAudioPlayer(() => {
    contextsCreated++;
    if (contextsCreated > 1) current = createMockAudioContext("running");
    return current.ctx;
  });

  // Auto-playback skips while suspended and volume 0 skips without creating sources.
  expect(await player.playTone("chime", 70, { fromUserGesture: false })).toBe(
    false,
  );
  expect(await player.playTone("chime", 0, { fromUserGesture: true })).toBe(
    false,
  );
  expect(
    await player.playTone("chime", Number.NaN, { fromUserGesture: true }),
  ).toBe(false);

  // Gesture listener unlocks suspended context.
  player.ensureUnlockListeners();
  window.dispatchEvent(new Event("pointerdown"));
  await Promise.resolve();
  expect(player.isUnlocked()).toBe(true);

  // Rapid previews stop previous sources before scheduling the new tone.
  expect(await player.playTone("ding", 80, { fromUserGesture: true })).toBe(
    true,
  );
  const firstSources = [...current.createdSources];
  const firstMaster = current.createdGains[0];
  expect(firstMaster?.gain.setValueAtTime).toHaveBeenCalledWith(0.8, 0);

  const gainsBeforeSecond = current.createdGains.length;
  expect(await player.playTone("soft", 50, { fromUserGesture: true })).toBe(
    true,
  );
  for (const src of firstSources) {
    expect(src.stop).toHaveBeenCalled();
    expect(src.disconnect).toHaveBeenCalled();
  }

  // onended cleans up finished sources and disconnects master gain.
  const latestSources = current.createdSources.slice(firstSources.length);
  const latestMaster = current.createdGains[gainsBeforeSecond];
  for (const src of latestSources) src.onended?.();
  expect(latestMaster?.disconnect).toHaveBeenCalled();

  // Safari/iOS interruption re-arms unlock listeners so next tap resumes.
  current.setState("interrupted" as AudioContextState);
  expect(player.isUnlocked()).toBe(false);
  window.dispatchEvent(new Event("touchend"));
  await Promise.resolve();
  expect(player.isUnlocked()).toBe(true);

  // Externally closed context is recreated cleanly on next playback.
  current.setState("closed");
  expect(await player.playTone("ding", 60, { fromUserGesture: true })).toBe(
    true,
  );
  expect(contextsCreated).toBe(2);

  player.dispose();
  expect(player.isUnlocked()).toBe(false);
});

test("IndexedDB store saves, reloads, and deletes custom audio Blobs", async () => {
  expect(await loadCustomAttentionSound()).toBeNull();
  const payload = new Uint8Array([0x52, 0x49, 0x46, 0x46, 1, 2, 3, 4]);
  const record: StoredCustomSound = {
    blob: new Blob([payload], { type: "audio/wav" }),
    name: "alert.wav",
    type: "audio/wav",
    size: payload.byteLength,
    savedAt: 1700000000000,
  };
  await saveCustomAttentionSound(record);

  const loaded = await loadCustomAttentionSound();
  expect(loaded).not.toBeNull();
  expect(loaded?.name).toBe("alert.wav");
  expect(loaded?.size).toBe(payload.byteLength);
  expect(new Uint8Array(await loaded!.blob.arrayBuffer())).toEqual(payload);

  await deleteCustomAttentionSound();
  expect(await loadCustomAttentionSound()).toBeNull();
});

test("skips playback before user interaction without claiming cross-tab key, and plays after unlock", async () => {
  vi.useFakeTimers();
  const fake = createFakePlayer({ unlocked: false });
  const store = createMemoryStore();
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
    batchMs: 1000,
  });

  notifyAttentionSound("sess1", {
    kind: "permission",
    since: "2026-12-10T10:00:00Z",
  });
  // Unlocking during the coalescing window must not replay the pre-gesture
  // alert; it was rejected when first observed.
  fake.setUnlocked(true);
  await advanceSoundBatch();
  expect(fake.calls).toEqual([]);
  expect(localStorage.getItem("webmux.attentionSound.played")).toBeNull();

  // An attention observed after interaction unlocks AudioContext and plays once.
  notifyAttentionSound("sess1", {
    kind: "question",
    since: "2026-12-10T10:01:00Z",
  });
  await advanceSoundBatch();
  expect(fake.calls).toEqual([
    { kind: "tone", tone: "chime", volume: 70, fromUserGesture: false },
  ]);
});

test("cancels only the matching host-scoped sound when session IDs overlap", async () => {
  vi.useFakeTimers();
  const fake = createFakePlayer({ unlocked: true });
  const store = createMemoryStore();
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
    batchMs: 1000,
  });

  const attention = {
    kind: "permission" as const,
    since: "2026-12-10T10:02:00Z",
  };
  notifyAttentionSound("shared-session", attention, undefined, "host-a");
  notifyAttentionSound("shared-session", attention, undefined, "host-b");
  cancelAttentionSound("shared-session", "host-a");

  await advanceSoundBatch();
  expect(fake.calls).toEqual([
    { kind: "tone", tone: "chime", volume: 70, fromUserGesture: false },
  ]);
});

test("coalesces 1s batch, cancels resolved sessions, prefers urgent, and deduplicates across tabs per host", async () => {
  vi.useFakeTimers();
  const fake = createFakePlayer({ unlocked: true });
  const store = createMemoryStore();
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
    batchMs: 1000,
  });
  const stop = startAttentionSound();
  updateAttentionSoundSettings({ urgent: "pulse", normal: "soft", volume: 85 });

  // Cancelling within the 1s batch prevents stale sound.
  notifyAttentionSound("sess-cancel", {
    kind: "permission",
    since: "2026-12-10T10:01:30Z",
  });
  cancelAttentionSound("sess-cancel");
  await advanceSoundBatch();
  expect(fake.calls).toEqual([]);

  notifyAttentionSound("sess1", {
    kind: "done",
    since: "2026-12-10T10:02:00Z",
  });
  notifyAttentionSound("sess2", {
    kind: "error",
    since: "2026-12-10T10:02:00Z",
  });
  await advanceSoundBatch();
  expect(fake.calls).toEqual([
    { kind: "tone", tone: "pulse", volume: 85, fromUserGesture: false },
  ]);

  // Same event arriving in another tab sharing localStorage is deduplicated.
  notifyAttentionSound("sess2", {
    kind: "error",
    since: "2026-12-10T10:02:00Z",
  });
  await advanceSoundBatch();
  expect(fake.calls).toHaveLength(1);

  // Switching to an aggregated remote host shares device preferences but isolates played keys.
  setActiveHostId("remote-a");
  notifyAttentionSound("sess2", {
    kind: "error",
    since: "2026-12-10T10:02:00Z",
  });
  await advanceSoundBatch();
  expect(fake.calls).toHaveLength(2);
  expect(
    localStorage.getItem("webmux.host.remote-a.attentionSound.played"),
  ).not.toBeNull();

  // Stopping notifications detaches listeners without closing the tab's unlocked AudioContext.
  stop();
  expect(fake.detachUnlockListeners).toHaveBeenCalled();
  expect(fake.dispose).not.toHaveBeenCalled();
});

test("BroadcastChannel claims suppress sibling playback and custom-changed invalidates cached audio", async () => {
  const fake = createFakePlayer({ unlocked: true });
  const initialRecord: StoredCustomSound = {
    blob: new Blob([new Uint8Array([1, 2, 3, 4])], { type: "audio/wav" }),
    name: "v1.wav",
    type: "audio/wav",
    size: 4,
    savedAt: 1000,
  };
  const store = createMemoryStore(initialRecord);
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
    batchMs: 30,
  });
  const stop = startAttentionSound();
  updateAttentionSoundSettings({ urgent: "custom", volume: 75 });
  await loadCustomSoundMetadata();
  expect(attentionSound.customMeta?.name).toBe("v1.wav");

  const peer = new BroadcastChannel("webmux.attentionSound.v1");
  try {
    // Peer claims an event on the same host before our batch flushes.
    const claimedKey = "sess-peer\u0000permission\u00002026-12-10T10:10:00Z";
    peer.postMessage({ type: "claim", hostId: null, keys: [claimedKey] });
    await new Promise((resolve) => setTimeout(resolve, 20));

    notifyAttentionSound("sess-peer", {
      kind: "permission",
      since: "2026-12-10T10:10:00Z",
    });
    await new Promise((resolve) => setTimeout(resolve, 60));
    expect(fake.calls).toEqual([]);

    // Peer replaces custom audio and notifies sibling tabs.
    store.setCurrent({
      blob: new Blob([new Uint8Array([5, 6, 7, 8])], { type: "audio/wav" }),
      name: "v2.wav",
      type: "audio/wav",
      size: 4,
      savedAt: 2000,
    });
    peer.postMessage({ type: "custom-changed" });
    await vi.waitFor(() => {
      expect(attentionSound.customMeta?.name).toBe("v2.wav");
    });

    // Storage event (including localStorage.clear with key: null) syncs settings.
    localStorage.setItem(
      "webmux.attentionSound",
      JSON.stringify({ urgent: "ding", normal: "soft", volume: 40 }),
    );
    window.dispatchEvent(
      new StorageEvent("storage", { key: "webmux.attentionSound" }),
    );
    expect(attentionSound.settings).toEqual({
      urgent: "ding",
      normal: "soft",
      volume: 40,
    });
    localStorage.removeItem("webmux.attentionSound");
    window.dispatchEvent(new StorageEvent("storage", { key: null }));
    expect(attentionSound.settings).toEqual({
      urgent: "chime",
      normal: "mute",
      volume: 70,
    });
  } finally {
    peer.close();
    stop();
  }
});

test("falls back to default tone and keeps customAvailable=false across Settings remount when stored audio is missing or corrupt", async () => {
  vi.useFakeTimers();
  const fake = createFakePlayer({ unlocked: true, failDecode: true });
  const corruptRecord: StoredCustomSound = {
    blob: new Blob([new Uint8Array([9, 8, 7])], { type: "audio/mpeg" }),
    name: "corrupt.mp3",
    type: "audio/mpeg",
    size: 3,
    savedAt: 5555,
  };
  const store = createMemoryStore(corruptRecord);
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
    batchMs: 1000,
  });
  updateAttentionSoundSettings({ urgent: "custom", volume: 65 });

  notifyAttentionSound("sess1", {
    kind: "question",
    since: "2026-12-10T10:05:00Z",
  });
  await advanceSoundBatch();
  vi.useRealTimers();
  await vi.waitFor(() => {
    expect(fake.calls).toEqual([
      { kind: "tone", tone: "chime", volume: 65, fromUserGesture: false },
    ]);
  });
  expect(attentionSound.customAvailable).toBe(false);

  // Re-opening Settings still sees the same corrupt savedAt and keeps warning active.
  await loadCustomSoundMetadata();
  expect(attentionSound.customAvailable).toBe(false);
  expect(attentionSound.customMeta).toBeNull();
});

test("uploads, previews, validates updates, and reports delete errors honestly", async () => {
  const fake = createFakePlayer({ unlocked: true, duration: 2.0 });
  const store = createMemoryStore(null, { failDelete: true });
  resetAttentionSound({
    player: fake.player,
    loadCustom: store.loadCustom,
    saveCustom: store.saveCustom,
    deleteCustom: store.deleteCustom,
  });

  const valid = new File([new Uint8Array([1, 2, 3, 4])], "bell.mp3", {
    type: "audio/mpeg",
  });
  const ok = await uploadCustomAttentionSound(valid);
  expect(ok.ok).toBe(true);
  expect(attentionSound.customMeta?.name).toBe("bell.mp3");
  expect(attentionSound.customAvailable).toBe(true);

  updateAttentionSoundSettings({ urgent: "custom", volume: 55 });
  expect(await previewAttentionSound("urgent")).toBe(true);
  expect(fake.calls).toEqual([
    { kind: "buffer", volume: 55, fromUserGesture: true },
  ]);

  // Setting volume to 0 stops active playback; NaN volume is ignored.
  updateAttentionSoundSettings({ volume: Number.NaN });
  expect(attentionSound.settings.volume).toBe(55);
  updateAttentionSoundSettings({ volume: 0 });
  expect(fake.stopActive).toHaveBeenCalled();

  // Delete failure reports error without wiping customMeta or reverting settings.
  const failedRemove = await removeCustomAttentionSound();
  expect(failedRemove).toEqual({ ok: false, detail: "quota locked" });
  expect(attentionSound.customMeta?.name).toBe("bell.mp3");
  expect(attentionSound.settings.urgent).toBe("custom");
});
