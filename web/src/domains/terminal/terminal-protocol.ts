// Pure helpers for the terminal WebSocket contract in docs/protocol/websocket.md.
import { m } from "$lib/paraglide/messages.js";
import { randomHex } from "../../platform/ids";
import { activeHostId, hostStorageKey } from "../../platform/storage";

const encoder = new TextEncoder();

export function newSubmissionId() {
  return "s-" + randomHex(16);
}

// Mirrors xterm's paste(): newlines become CR, and the text is wrapped in
// bracketed-paste markers while the application has enabled that mode.
export function preparePaste(text: string, bracketed: boolean) {
  const data = text.replace(/\r?\n/g, "\r");
  return bracketed ? `\x1b[200~${data}\x1b[201~` : data;
}

// A 0x03 payload: one JSON header line, then the body and submit key bytes.
// Terminal bytes stay raw, never JSON strings.
export function encodeSubmission(
  id: string,
  generation: string,
  body: string,
  submit: string,
) {
  const bodyBytes = encoder.encode(body);
  const header = encoder.encode(
    JSON.stringify({ id, generation, bodyBytes: bodyBytes.length }) + "\n",
  );
  const submitBytes = encoder.encode(submit);
  const payload = new Uint8Array(
    header.length + bodyBytes.length + submitBytes.length,
  );
  payload.set(header);
  payload.set(bodyBytes, header.length);
  payload.set(submitBytes, header.length + bodyBytes.length);
  return payload;
}

export function deviceLabel(userAgent: string, touchPoints = 0) {
  const device = /iPhone/.test(userAgent)
    ? "iPhone"
    : /iPad/.test(userAgent) || (/Macintosh/.test(userAgent) && touchPoints > 1)
      ? "iPad"
      : /Android/.test(userAgent)
        ? "Android"
        : /Macintosh|Mac OS X/.test(userAgent)
          ? "Mac"
          : /Windows/.test(userAgent)
            ? "Windows"
            : /Linux|X11/.test(userAgent)
              ? "Linux"
              : m.s4_device_browser();
  const browser = /EdgA?\//.test(userAgent)
    ? "Edge"
    : /Firefox\/|FxiOS\//.test(userAgent)
      ? "Firefox"
      : /Chrome\/|CriOS\//.test(userAgent)
        ? "Chrome"
        : /Safari\//.test(userAgent)
          ? "Safari"
          : "";
  return browser ? `${device} · ${browser}` : device;
}

const liveKey = "webmux.clientLive";
const validClientId = /^[A-Za-z0-9_-]{8,64}$/;

// Creates a per-page tab client identity tracker backed by `storage`. A single
// tab-scoped live marker detects tab duplication once per page load so cloned
// tabs generate fresh client IDs for every host they subsequently visit, while
// ordinary reloads keep each host's stored client ID independently.
export function createTabClientTracker(
  storage: Storage | null,
  generate: () => string,
) {
  const identities = new Map<string, string>();
  let duplicated: boolean | undefined;

  const ensureTabState = () => {
    if (duplicated !== undefined) return duplicated;
    if (!storage) {
      duplicated = false;
      return false;
    }
    try {
      duplicated = Boolean(storage.getItem(liveKey));
      storage.setItem(liveKey, "1");
    } catch {
      duplicated = false;
    }
    return duplicated;
  };

  return {
    get(hostId: string | null = null): string {
      const clientKey = hostStorageKey("clientId", hostId);
      const cached = identities.get(clientKey);
      if (cached) return cached;
      const isDuplicate = ensureTabState();
      let id: string | null = null;
      if (storage && !isDuplicate) {
        try {
          const saved = storage.getItem(clientKey);
          if (saved && validClientId.test(saved)) id = saved;
        } catch {
          /* storage became unavailable */
        }
      }
      if (!id) {
        id = generate();
        if (storage) {
          try {
            storage.setItem(clientKey, id);
          } catch {
            /* storage became unavailable */
          }
        }
      }
      identities.set(clientKey, id);
      return id;
    },
  };
}

// Reads this tab's host-scoped client ID from session storage. Duplicating a
// tab copies session storage, so the live marker, cleared only when a page goes
// away, tells a copy from a reload: a copy still sees its original's marker and
// takes a new ID. A tab restored after the system discarded it never cleared
// its marker either and also takes a new ID, which only costs it control.
export function resolveClientId(
  storage: Storage,
  generate: () => string,
  hostId: string | null = null,
) {
  return createTabClientTracker(storage, generate).get(hostId);
}

let defaultTracker: ReturnType<typeof createTabClientTracker> | undefined;
let lifecycleBound = false;

function bindClientLifecycle() {
  if (lifecycleBound) return;
  lifecycleBound = true;
  addEventListener("pagehide", () => {
    try {
      sessionStorage.removeItem(liveKey);
    } catch {
      /* storage became unavailable */
    }
  });
  // A page restored from the back-forward cache is live again.
  addEventListener("pageshow", (event) => {
    if (!event.persisted) return;
    try {
      sessionStorage.setItem(liveKey, "1");
    } catch {
      /* storage became unavailable */
    }
  });
}

// One identity per (tab, host): it survives reloads and reconnects of this tab
// for the active host without colliding across aggregated hosts, while another
// tab on the same device, including a duplicated one, is a separate client.
export function clientIdentity(hostId: string | null = activeHostId()) {
  if (!defaultTracker) {
    let storage: Storage | null = null;
    try {
      storage = sessionStorage;
      bindClientLifecycle();
    } catch {
      storage = null;
    }
    defaultTracker = createTabClientTracker(
      storage,
      () => "c-" + randomHex(12),
    );
  }
  return {
    id: defaultTracker.get(hostId),
    label: deviceLabel(navigator.userAgent, navigator.maxTouchPoints),
  };
}

export function encodeIdsQuery(ids: Iterable<string>) {
  return encoder.encode(JSON.stringify({ ids: [...ids] }));
}

export function encodeTerminalSize(cols: number, rows: number) {
  return encoder.encode(JSON.stringify({ cols, rows }));
}

export function formatTerminalSocketPath(
  id: string,
  client: { id: string; label: string },
  synced: boolean,
  generation: string | undefined,
  offset: number,
  compressed: boolean,
) {
  const params = new URLSearchParams({
    client: client.id,
    label: client.label,
    tsp: "1",
  });
  if (synced && generation) {
    params.set("generation", generation);
    params.set("offset", String(offset));
  }
  if (!compressed) params.set("zreplay", "1");
  return `/ws/s/${id}?${params}`;
}

export type AppendOverlapDecision =
  | { accept: true; skipBytes: number; hasTail: boolean }
  | { accept: false };

// Evaluates a 0x04 append position frame against the client's already-rendered
// stream offset, trimming any overlap delivered during a make-before-break
// transport handoff.
export function resolveAppendOverlap(
  synced: boolean,
  currentGeneration: string | undefined,
  currentOffset: number,
  position: { generation: string; start: number; end: number },
): AppendOverlapDecision {
  if (
    !synced ||
    position.generation !== currentGeneration ||
    position.start > currentOffset ||
    currentOffset > position.end
  ) {
    return { accept: false };
  }
  return {
    accept: true,
    skipBytes: currentOffset - position.start,
    hasTail: position.end > currentOffset,
  };
}

export function trimOverlapChunk<T extends ArrayBufferLike>(
  payload: Uint8Array<T>,
  skipBytes: number,
): { remainingSkip: number; slice: Uint8Array<T> | null } {
  if (skipBytes <= 0) return { remainingSkip: 0, slice: payload };
  if (payload.byteLength <= skipBytes) {
    return { remainingSkip: skipBytes - payload.byteLength, slice: null };
  }
  return { remainingSkip: 0, slice: payload.subarray(skipBytes) };
}

// Coalesces DEC 1003 hover coordinates to at most one report per animation
// frame, flushing in sequence before an explicit click or keystroke.
export function createHoverCoalescer(deliver: (report: string) => void) {
  let pending = "";
  let frame = 0;
  const drain = () => {
    frame = 0;
    const latest = pending;
    pending = "";
    if (latest) deliver(latest);
  };
  return {
    schedule(report: string) {
      pending = report;
      if (!frame) frame = requestAnimationFrame(drain);
    },
    flush() {
      if (!frame) return;
      cancelAnimationFrame(frame);
      drain();
    },
    cancel() {
      pending = "";
      if (frame) {
        cancelAnimationFrame(frame);
        frame = 0;
      }
    },
  };
}
