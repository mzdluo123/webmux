import {
  activeHostId,
  onActiveHostChange,
  resolveStorageKey,
} from "../../platform/storage";
import { BroadcastSoundMessageSchema } from "./attention-sound";

const BROADCAST_CHANNEL = "webmux.attentionSound.v1";
const MAX_REMOTE_CLAIMED = 64;

type OutboundSyncMessage =
  | {
      readonly type: "claim";
      readonly hostId: string | null;
      readonly keys: string[];
    }
  | { readonly type: "custom-changed" };

export interface AttentionSoundSyncCallbacks {
  readonly settingsKey: string;
  readonly onSettingsStorageChange: () => void;
  readonly onHostChange: () => void;
  readonly onCustomChanged: () => void;
}

export interface AttentionSoundCrossTabSync {
  attach(): void;
  detach(): void;
  isRemotelyClaimed(eventKey: string): boolean;
  clearRemoteClaims(): void;
  broadcast(message: OutboundSyncMessage): void;
}

/**
 * Coordinates cross-tab alert sound deduplication (`BroadcastChannel` +
 * host-scoped claim filtering), settings `storage` events, custom audio
 * invalidation, and active host namespace switches.
 */
export function createAttentionSoundSync(
  callbacks: AttentionSoundSyncCallbacks,
): AttentionSoundCrossTabSync {
  const claimed = new Set<string>();
  let channel: BroadcastChannel | null = null;
  let storageAttached = false;
  let unsubscribeHost: (() => void) | null = null;

  function rememberKeys(keys: readonly string[]): void {
    for (const key of keys) {
      claimed.add(key);
    }
    while (claimed.size > MAX_REMOTE_CLAIMED) {
      const oldest = claimed.values().next().value;
      if (oldest === undefined) break;
      claimed.delete(oldest);
    }
  }

  function handleStorage(event: StorageEvent): void {
    if (
      event.key !== null &&
      event.key !== resolveStorageKey(callbacks.settingsKey)
    ) {
      return;
    }
    callbacks.onSettingsStorageChange();
  }

  function attach(): void {
    if (typeof window !== "undefined" && !storageAttached) {
      window.addEventListener("storage", handleStorage);
      storageAttached = true;
    }
    if (!unsubscribeHost) {
      unsubscribeHost = onActiveHostChange(() => {
        callbacks.onHostChange();
      });
    }
    if (!channel && typeof BroadcastChannel !== "undefined") {
      try {
        const next = new BroadcastChannel(BROADCAST_CHANNEL);
        next.onmessage = (event) => {
          const parsed = BroadcastSoundMessageSchema.safeParse(event.data);
          if (!parsed.success) return;
          if (parsed.data.type === "claim") {
            if (parsed.data.hostId !== activeHostId()) return;
            rememberKeys(parsed.data.keys);
          } else if (parsed.data.type === "custom-changed") {
            callbacks.onCustomChanged();
          }
        };
        channel = next;
      } catch {
        channel = null;
      }
    }
  }

  function detach(): void {
    if (typeof window !== "undefined" && storageAttached) {
      window.removeEventListener("storage", handleStorage);
      storageAttached = false;
    }
    if (unsubscribeHost) {
      unsubscribeHost();
      unsubscribeHost = null;
    }
    if (channel) {
      try {
        channel.close();
      } catch {
        /* ignore close failures */
      }
      channel = null;
    }
  }

  function isRemotelyClaimed(eventKey: string): boolean {
    return claimed.has(eventKey);
  }

  function clearRemoteClaims(): void {
    claimed.clear();
  }

  function broadcast(message: OutboundSyncMessage): void {
    if (!channel) return;
    try {
      channel.postMessage(message);
    } catch {
      /* BroadcastChannel posting is best-effort */
    }
  }

  return {
    attach,
    detach,
    isRemotelyClaimed,
    clearRemoteClaims,
    broadcast,
  };
}
