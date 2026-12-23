import { SvelteMap } from "svelte/reactivity";
import { store, stored } from "../../platform/api";
import {
  cancelAttentionSound,
  clearAttentionSoundState,
  notifyAttentionSound,
} from "./attention-sound.svelte";
import {
  attentionKey,
  buildAttentionToast,
  cleanAttentionTitle,
  defaultToastDurationMs,
  maxVisibleToasts,
  type AttentionToast,
} from "./attention-toast";
import type { SessionInfo } from "../../contracts/schemas";

function readEnabled(): boolean {
  return stored("toastNotifications", "1") !== "0";
}

type HostScope = {
  baseline: boolean;
  ready: boolean;
  seen: Record<string, string>;
  sessions: Record<string, SessionInfo>;
};

type DeferredAttention = {
  key: string;
  timer: ReturnType<typeof setTimeout> | undefined;
};

type InteractionHold = {
  manual: boolean;
  pointer: boolean;
  focus: boolean;
};

const defaultHostId = "local";
let enabled = $state(readEnabled());
let items = $state.raw<AttentionToast[]>([]);
let durationMs = defaultToastDurationMs;
const scopes = new SvelteMap<string, HostScope>();
let deferred = $state.raw<Record<string, DeferredAttention>>({});
let timers: Record<string, ReturnType<typeof setTimeout>> = {};
let holds: Record<string, InteractionHold> = {};
let preferenceSyncStarted = false;

function scopeFor(hostId: string): HostScope {
  let scope = scopes.get(hostId);
  if (!scope) {
    scope = { baseline: false, ready: false, seen: {}, sessions: {} };
    scopes.set(hostId, scope);
  }
  return scope;
}

function attentionRef(hostId: string, sessionId: string): string {
  return `${hostId}\u0000${sessionId}`;
}

function clearTimer(hostId: string, sessionId: string) {
  const ref = attentionRef(hostId, sessionId);
  const timer = timers[ref];
  if (timer !== undefined) {
    clearTimeout(timer);
    delete timers[ref];
  }
}

function held(hostId: string, sessionId: string): boolean {
  const hold = holds[attentionRef(hostId, sessionId)];
  return !!hold && (hold.manual || hold.pointer || hold.focus);
}

function scheduleDismiss(toast: AttentionToast) {
  clearTimer(toast.hostId, toast.sessionId);
  if (durationMs <= 0 || held(toast.hostId, toast.sessionId)) return;
  const ref = attentionRef(toast.hostId, toast.sessionId);
  timers[ref] = setTimeout(() => {
    delete timers[ref];
    dismissAttentionToast(toast.sessionId, toast.hostId);
  }, durationMs);
}

function removeAttentionSession(sessionId: string, hostId: string): void {
  const item = items.find(
    (toast) => toast.hostId === hostId && toast.sessionIds.includes(sessionId),
  );
  if (!item) return;
  if (item.sessionIds.length === 1) {
    removeToast(sessionId, hostId);
    return;
  }
  const sessionIds = item.sessionIds.filter((id) => id !== sessionId);
  const latest = scopeFor(hostId).sessions[sessionIds.at(-1)!]!;
  const next = {
    ...buildAttentionToast(latest, latest.attention!, hostId),
    sessionIds,
    count: sessionIds.length,
  };
  transferGroupHold(item, next);
  items = items.map((toast) => (toast === item ? next : toast));
  scheduleDismiss(next);
}

function removeToast(sessionId: string, hostId = defaultHostId): void {
  const item = items.find(
    (toast) =>
      toast.hostId === hostId &&
      (toast.sessionId === sessionId || toast.sessionIds.includes(sessionId)),
  );
  if (!item) return;
  clearTimer(item.hostId, item.sessionId);
  delete holds[attentionRef(item.hostId, item.sessionId)];
  items = items.filter((toast) => toast !== item);
}

function transferGroupHold(previous: AttentionToast, next: AttentionToast) {
  clearTimer(previous.hostId, previous.sessionId);
  if (previous.sessionId === next.sessionId) return;
  const ref = attentionRef(previous.hostId, previous.sessionId);
  const hold = holds[ref];
  if (hold) {
    delete holds[ref];
    holds[attentionRef(next.hostId, next.sessionId)] = hold;
  }
}

function upsertToast(toast: AttentionToast) {
  const existingDone =
    !toast.urgent &&
    toast.kind === "done" &&
    items.find((item) => item.hostId === toast.hostId && item.kind === "done");
  if (existingDone) transferGroupHold(existingDone, toast);
  const nextToast = existingDone
    ? {
        ...toast,
        sessionIds: [...existingDone.sessionIds, ...toast.sessionIds],
        count: existingDone.count + toast.count,
      }
    : toast;
  const rest = items.filter((item) => item !== existingDone && item !== toast);
  const next = [nextToast, ...rest].sort(
    (a, b) => Number(b.urgent) - Number(a.urgent),
  );
  for (const dropped of next.slice(maxVisibleToasts)) {
    clearTimer(dropped.hostId, dropped.sessionId);
    delete holds[attentionRef(dropped.hostId, dropped.sessionId)];
  }
  items = next.slice(0, maxVisibleToasts);
  if (items.includes(nextToast)) scheduleDismiss(nextToast);
}

function clearDeferred(sessionId: string, hostId = defaultHostId) {
  const ref = attentionRef(hostId, sessionId);
  const item = deferred[ref];
  if (!item) return;
  clearTimeout(item.timer);
  const next = { ...deferred };
  delete next[ref];
  deferred = next;
}

function expireDeferred(hostId: string, sessionId: string) {
  const pending = deferred[attentionRef(hostId, sessionId)];
  if (!pending) return;
  pending.timer = undefined;
  const scope = scopeFor(hostId);
  // A reconnect snapshot resumes expired reminders; offline hosts need no polling.
  if (!scope.ready) return;
  const current = scope.sessions[sessionId];
  if (
    current?.attention &&
    current.status !== "exited" &&
    attentionKey(current.attention) === pending.key
  ) {
    wakeAttention(current, true, hostId);
  } else clearDeferred(sessionId, hostId);
}

export function attentionDeferred(
  session: SessionInfo,
  hostId = defaultHostId,
) {
  return (
    !!session.attention &&
    deferred[attentionRef(hostId, session.id)]?.key ===
      attentionKey(session.attention)
  );
}

export function wakeAttention(
  session: SessionInfo,
  fromTimer = false,
  hostId = defaultHostId,
) {
  if (!attentionDeferred(session, hostId)) return;
  clearDeferred(session.id, hostId);
  if (session.status === "exited") return;
  if (fromTimer && session.attention) {
    notifyAttentionSound(
      session.id,
      session.attention,
      `wake:${Date.now()}`,
      hostId,
    );
  }
  if (enabled && session.attention)
    upsertToast(buildAttentionToast(session, session.attention, hostId));
}

export function deferAttention(
  session: SessionInfo,
  delayMs = 15 * 60_000,
  hostId = defaultHostId,
) {
  if (!session.attention || session.status === "exited") return;
  scopeFor(hostId).sessions[session.id] = session;
  cancelAttentionSound(session.id, hostId);
  clearDeferred(session.id, hostId);
  removeAttentionSession(session.id, hostId);
  const ref = attentionRef(hostId, session.id);
  deferred = {
    ...deferred,
    [ref]: {
      key: attentionKey(session.attention),
      timer: setTimeout(() => expireDeferred(hostId, session.id), delayMs),
    },
  };
}

function observeSession(session: SessionInfo, hostId: string) {
  const scope = scopeFor(hostId);
  scope.sessions[session.id] = session;
  const attention = session.status === "exited" ? null : session.attention;
  if (!attention) {
    cancelAttentionSound(session.id, hostId);
    clearDeferred(session.id, hostId);
    delete scope.seen[session.id];
    removeAttentionSession(session.id, hostId);
    return;
  }
  const key = attentionKey(attention);
  const pending = deferred[attentionRef(hostId, session.id)];
  if (pending?.key === key) {
    if (scope.ready && pending.timer === undefined)
      expireDeferred(hostId, session.id);
  } else clearDeferred(session.id, hostId);
  if (scope.seen[session.id] === key) {
    // Keep the visible title fresh if the session was renamed while its toast is up.
    const cleaned = cleanAttentionTitle(session.title);
    const item = items.find(
      (toast) => toast.hostId === hostId && toast.sessionId === session.id,
    );
    if (item && item.title !== cleaned) {
      items = items.map((toast) =>
        toast === item ? { ...toast, title: cleaned } : toast,
      );
    }
    return;
  }
  const ref = attentionRef(hostId, session.id);
  const hold = holds[ref];
  const keepsFocus =
    hold &&
    attention.kind !== "done" &&
    items.some(
      (item) =>
        item.hostId === hostId &&
        item.sessionId === session.id &&
        item.kind !== "done",
    );
  removeAttentionSession(session.id, hostId);
  if (keepsFocus) holds[ref] = hold;
  scope.seen[session.id] = key;
  if (!attentionDeferred(session, hostId))
    notifyAttentionSound(session.id, attention, undefined, hostId);
  if (!enabled || attentionDeferred(session, hostId)) return;
  upsertToast(buildAttentionToast(session, attention, hostId));
}

export const attentionToasts = {
  get enabled(): boolean {
    return enabled;
  },
  get list(): readonly AttentionToast[] {
    return items;
  },
};

function applyEnabled(next: boolean): void {
  enabled = next;
  if (!next) {
    for (const timer of Object.values(timers)) clearTimeout(timer);
    timers = {};
    holds = {};
    items = [];
  }
}

function startPreferenceSync(): void {
  if (
    preferenceSyncStarted ||
    typeof window === "undefined" ||
    typeof window.addEventListener !== "function"
  )
    return;
  preferenceSyncStarted = true;
  window.addEventListener("storage", (event) => {
    if (event.key === "webmux.toastNotifications") {
      applyEnabled(readEnabled());
    }
  });
}

export function setToastNotificationsEnabled(next: boolean): void {
  startPreferenceSync();
  applyEnabled(next);
  store("toastNotifications", next ? "1" : "0");
}

/**
 * Seeds each host's baseline when none has been recorded yet; on reconnect
 * snapshots, diffs against the remembered baseline so alerts raised while
 * disconnected still surface once.
 */
export function observeAttentionSnapshot(
  sessions: readonly SessionInfo[],
  hostId = defaultHostId,
): void {
  startPreferenceSync();
  enabled = readEnabled();
  const scope = scopeFor(hostId);
  const activeIds: Record<string, true> = {};
  scope.ready = true;
  if (!scope.baseline) {
    scope.baseline = true;
    scope.seen = {};
    scope.sessions = {};
    for (const session of sessions) {
      activeIds[session.id] = true;
      scope.sessions[session.id] = session;
      if (session.status !== "exited" && session.attention) {
        scope.seen[session.id] = attentionKey(session.attention);
      }
    }
    return;
  }
  for (const session of sessions) {
    activeIds[session.id] = true;
    observeSession(session, hostId);
  }
  for (const id of Object.keys(scope.sessions)) {
    if (!activeIds[id]) observeAttentionRemoved(id, hostId);
  }
}

export function observeAttentionSession(
  session: SessionInfo,
  hostId = defaultHostId,
): void {
  startPreferenceSync();
  enabled = readEnabled();
  const scope = scopeFor(hostId);
  scope.baseline = true;
  observeSession(session, hostId);
}

export function suspendAttentionHost(hostId = defaultHostId): void {
  scopeFor(hostId).ready = false;
}

export function observeAttentionRemoved(
  sessionId: string,
  hostId = defaultHostId,
): void {
  const scope = scopeFor(hostId);
  cancelAttentionSound(sessionId, hostId);
  clearDeferred(sessionId, hostId);
  delete scope.seen[sessionId];
  delete scope.sessions[sessionId];
  removeAttentionSession(sessionId, hostId);
}

export function dismissAttentionToast(
  sessionId: string,
  hostId = defaultHostId,
): void {
  removeToast(sessionId, hostId);
}

export function pauseAttentionToast(
  sessionId: string,
  hostId = defaultHostId,
): void {
  setAttentionToastInteraction(sessionId, "manual", true, hostId);
}

export function resumeAttentionToast(
  sessionId: string,
  hostId = defaultHostId,
): void {
  setAttentionToastInteraction(sessionId, "manual", false, hostId);
}

export function setAttentionToastInteraction(
  sessionId: string,
  interaction: "pointer" | "focus" | "manual",
  active: boolean,
  hostId = defaultHostId,
): void {
  const item = items.find(
    (toast) => toast.hostId === hostId && toast.sessionIds.includes(sessionId),
  );
  if (!item) return;
  const ref = attentionRef(hostId, item.sessionId);
  const hold = holds[ref] ?? { manual: false, pointer: false, focus: false };
  hold[interaction] = active;
  holds[ref] = hold;
  if (active) clearTimer(hostId, item.sessionId);
  else if (!held(hostId, item.sessionId)) {
    delete holds[ref];
    scheduleDismiss(item);
  }
}

export function resetAttentionToasts(
  nextDurationMs = defaultToastDurationMs,
): void {
  for (const timer of Object.values(timers)) clearTimeout(timer);
  timers = {};
  for (const item of Object.values(deferred)) clearTimeout(item.timer);
  deferred = {};
  scopes.clear();
  holds = {};
  items = [];
  durationMs = nextDurationMs;
  enabled = readEnabled();
  clearAttentionSoundState();
}
