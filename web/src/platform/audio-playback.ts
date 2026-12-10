import { scheduleBuiltInTone, type BuiltInSoundTone } from "./audio-tones";

type AudioContextCtor = new () => AudioContext;

const UNLOCK_EVENTS = ["pointerdown", "keydown", "touchend", "click"] as const;

function defaultAudioContextCtor(): AudioContextCtor | null {
  if (typeof window === "undefined") return null;
  const candidate =
    window.AudioContext ??
    (window as unknown as { webkitAudioContext?: AudioContextCtor })
      .webkitAudioContext;
  return typeof candidate === "function" ? candidate : null;
}

function clampVolumeGain(volume: number): number {
  if (!Number.isFinite(volume) || volume <= 0) return 0;
  return Math.min(100, volume) / 100;
}

function isContextRunning(context: AudioContext): boolean {
  return context.state === "running";
}

function isContextClosed(context: AudioContext): boolean {
  return context.state === "closed";
}

function hasUserActivation(): boolean {
  try {
    return (
      typeof navigator !== "undefined" &&
      Boolean(navigator.userActivation?.hasBeenActive)
    );
  } catch {
    return false;
  }
}

export interface AttentionAudioPlayer {
  ensureUnlockListeners(): void;
  detachUnlockListeners(): void;
  isUnlocked(): boolean;
  unlockFromGesture(): Promise<boolean>;
  playTone(
    tone: BuiltInSoundTone,
    volume: number,
    options?: { fromUserGesture?: boolean },
  ): Promise<boolean>;
  playBuffer(
    buffer: AudioBuffer,
    volume: number,
    options?: { fromUserGesture?: boolean },
  ): Promise<boolean>;
  decodeAudio(data: ArrayBuffer): Promise<AudioBuffer>;
  stopActive(): void;
  dispose(): void;
}

export function createAttentionAudioPlayer(
  createContext?: () => AudioContext | null,
): AttentionAudioPlayer {
  let ctx: AudioContext | null = null;
  let activeSources: AudioScheduledSourceNode[] = [];
  let activeGain: GainNode | null = null;
  let listenersAttached = false;
  let listenersWanted = false;
  let playbackGeneration = 0;

  function removeUnlockListeners(): void {
    if (!listenersAttached || typeof window === "undefined") return;
    for (const eventName of UNLOCK_EVENTS) {
      window.removeEventListener(eventName, handleUnlockGesture, true);
    }
    listenersAttached = false;
  }

  function attachUnlockListeners(): void {
    if (listenersAttached || typeof window === "undefined") return;
    if (ctx && isContextRunning(ctx)) return;
    for (const eventName of UNLOCK_EVENTS) {
      window.addEventListener(eventName, handleUnlockGesture, true);
    }
    listenersAttached = true;
  }

  function handleContextStateChange(context: AudioContext): void {
    if (ctx !== context) return;
    if (isContextClosed(context)) {
      ctx = null;
      if (listenersWanted) attachUnlockListeners();
      return;
    }
    if (isContextRunning(context)) {
      removeUnlockListeners();
    } else if (listenersWanted) {
      // Safari/iOS can move an unlocked AudioContext to "interrupted" or
      // "suspended" on lock screen/backgrounding; re-arm gesture unlock.
      attachUnlockListeners();
    }
  }

  function ensureContext(): AudioContext | null {
    if (ctx && !isContextClosed(ctx)) return ctx;
    ctx = null;
    try {
      const next = createContext
        ? createContext()
        : (() => {
            const Ctor = defaultAudioContextCtor();
            return Ctor ? new Ctor() : null;
          })();
      if (next && !isContextClosed(next)) {
        ctx = next;
        if (typeof next.addEventListener === "function") {
          next.addEventListener("statechange", () =>
            handleContextStateChange(next),
          );
        }
      }
    } catch {
      ctx = null;
    }
    return ctx;
  }

  function handleUnlockGesture(): void {
    const context = ensureContext();
    if (!context) {
      removeUnlockListeners();
      return;
    }
    if (isContextRunning(context)) {
      removeUnlockListeners();
      return;
    }
    void context.resume().then(
      () => {
        if (ctx === context && isContextRunning(context)) {
          removeUnlockListeners();
        }
      },
      () => undefined,
    );
  }

  function ensureUnlockListeners(): void {
    listenersWanted = true;
    if (!ctx && hasUserActivation()) {
      ensureContext();
    }
    attachUnlockListeners();
  }

  function detachUnlockListeners(): void {
    listenersWanted = false;
    removeUnlockListeners();
  }

  function isUnlocked(): boolean {
    if (!ctx && hasUserActivation()) {
      ensureContext();
    }
    return ctx !== null && isContextRunning(ctx);
  }

  function clearActiveNodes(): void {
    for (const source of activeSources) {
      source.onended = null;
      try {
        source.stop();
      } catch {
        /* already stopped */
      }
      try {
        source.disconnect();
      } catch {
        /* already disconnected */
      }
    }
    activeSources = [];
    if (activeGain) {
      try {
        activeGain.disconnect();
      } catch {
        /* already disconnected */
      }
      activeGain = null;
    }
  }

  function stopActive(): void {
    playbackGeneration++;
    clearActiveNodes();
  }

  async function preparePlaybackContext(
    fromUserGesture: boolean,
  ): Promise<AudioContext | null> {
    const context = ensureContext();
    if (!context) return null;
    if (isContextRunning(context)) return context;
    if (!fromUserGesture) return null;
    try {
      await context.resume();
    } catch {
      return null;
    }
    if (ctx !== context || !isContextRunning(context)) return null;
    removeUnlockListeners();
    return context;
  }

  async function unlockFromGesture(): Promise<boolean> {
    const context = await preparePlaybackContext(true);
    return context !== null;
  }

  async function runPlayback(
    volume: number,
    options: { fromUserGesture?: boolean },
    createSources: (
      context: AudioContext,
      master: GainNode,
    ) => AudioScheduledSourceNode[],
  ): Promise<boolean> {
    const gainValue = clampVolumeGain(volume);
    if (gainValue <= 0) return false;
    const generation = ++playbackGeneration;
    const context = await preparePlaybackContext(
      Boolean(options.fromUserGesture),
    );
    if (
      !context ||
      generation !== playbackGeneration ||
      ctx !== context ||
      !isContextRunning(context)
    ) {
      return false;
    }
    clearActiveNodes();
    const master = context.createGain();
    master.gain.setValueAtTime(gainValue, context.currentTime);
    master.connect(context.destination);
    const sources = createSources(context, master);
    activeGain = master;
    activeSources = sources;

    let remaining = sources.length;
    for (const source of sources) {
      source.onended = () => {
        source.onended = null;
        try {
          source.disconnect();
        } catch {
          /* ignore */
        }
        remaining--;
        if (remaining <= 0 && generation === playbackGeneration) {
          if (activeGain === master) {
            try {
              master.disconnect();
            } catch {
              /* ignore */
            }
            activeGain = null;
          }
          if (activeSources === sources) {
            activeSources = [];
          }
        }
      };
    }
    return true;
  }

  async function playTone(
    tone: BuiltInSoundTone,
    volume: number,
    options: { fromUserGesture?: boolean } = {},
  ): Promise<boolean> {
    return await runPlayback(volume, options, (context, master) =>
      scheduleBuiltInTone(context, master, tone),
    );
  }

  async function playBuffer(
    buffer: AudioBuffer,
    volume: number,
    options: { fromUserGesture?: boolean } = {},
  ): Promise<boolean> {
    return await runPlayback(volume, options, (context, master) => {
      const source = context.createBufferSource();
      source.buffer = buffer;
      source.connect(master);
      source.start();
      return [source];
    });
  }

  async function decodeAudio(data: ArrayBuffer): Promise<AudioBuffer> {
    const context = ensureContext();
    if (!context) {
      throw new Error("Web Audio API is unavailable in this browser");
    }
    // Slice before decoding so callers retain an undetached buffer on Safari,
    // and support both Promise-based and legacy callback-based WebKit APIs.
    const copy = data.slice(0);
    return await new Promise<AudioBuffer>((resolve, reject) => {
      let settled = false;
      const done = (buffer: AudioBuffer) => {
        if (settled) return;
        settled = true;
        resolve(buffer);
      };
      const fail = (error: unknown) => {
        if (settled) return;
        settled = true;
        reject(error instanceof Error ? error : new Error(String(error)));
      };
      try {
        const result: Promise<AudioBuffer> | undefined =
          context.decodeAudioData(copy, done, fail);
        void Promise.resolve(result).then((buffer) => {
          if (buffer) done(buffer);
        }, fail);
      } catch (error) {
        fail(error);
      }
    });
  }

  function dispose(): void {
    stopActive();
    detachUnlockListeners();
    if (ctx) {
      const closing = ctx;
      ctx = null;
      void closing.close().catch(() => undefined);
    }
  }

  return {
    ensureUnlockListeners,
    detachUnlockListeners,
    isUnlocked,
    unlockFromGesture,
    playTone,
    playBuffer,
    decodeAudio,
    stopActive,
    dispose,
  };
}
