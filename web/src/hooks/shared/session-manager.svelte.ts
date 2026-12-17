import { untrack } from "svelte";
import { MediaQuery } from "svelte/reactivity";
import type { SessionInfo } from "../../contracts/schemas";
import {
  activateCachedSession,
  emptySessionCache,
  evictCachedSession,
  extractSessionActivity,
  observeCachedSessionActivity,
  reconcileMountedSessionIds,
  resolveSessionCacheConfig,
  shrinkSessionCacheToActive,
  sweepSessionCache,
  takeDueBackgroundRefresh,
  type SessionCacheConfig,
  sessionPages,
  type SessionCacheState,
} from "../../domains/sessions/session-cache";
import { recordSessionSwitch } from "../../platform/perf";
import { hasTouchInput } from "../../platform/touch-input";

const SWEEP_INTERVAL_MS = 15_000;
const REFRESH_POLL_MS = 1_500;
const REFRESH_WINDOW_MS = 4_000;
const HIDDEN_SHRINK_MS = 5 * 60 * 1000;

export interface SessionManager {
  readonly pages: ReturnType<typeof sessionPages>;
  readonly activeId: string;
  readonly revision: number;
  readonly scope: number;
  version(id: string): number;
  readonly failed: boolean;
  activate(host: string, id: string): void;
  recover(id: string): void;
  retry(): void;
  evict(id: string): void;
  clear(): void;
  syncSessions(sessions: readonly SessionInfo[]): void;
  dispose(): void;
}

function deviceMemoryGb(): number | undefined {
  const nav = navigator as Navigator & { deviceMemory?: number };
  return typeof nav.deviceMemory === "number" ? nav.deviceMemory : undefined;
}

/**
 * Manages the LRU pool of mounted session pages, Warm/Cool tiering,
 * hidden-tab memory trimming, and bounded serial background refresh.
 */
export function createSessionManager(options?: {
  config?: () => SessionCacheConfig;
  now?: () => number;
  refreshWindowMs?: number;
  hiddenShrinkMs?: number;
}): SessionManager {
  const compact = new MediaQuery("(max-width: 639px)");
  const now = options?.now ?? (() => Date.now());
  const refreshWindowMs = options?.refreshWindowMs ?? REFRESH_WINDOW_MS;
  const hiddenShrinkMs = options?.hiddenShrinkMs ?? HIDDEN_SHRINK_MS;
  const getConfig =
    options?.config ??
    (() =>
      resolveSessionCacheConfig({
        compact: compact.current,
        touch: hasTouchInput(),
        deviceMemoryGb: deviceMemoryGb(),
      }));

  let state = $state.raw<SessionCacheState>(emptySessionCache());
  let mountedIds: string[] = [];
  let scope = $state(0);
  let host = "";
  let revision = $state(0);
  let rebuilt = "";
  let versions = $state<Record<string, number>>({});
  let failed = $state(false);
  let refreshingId = "";
  let pages = $state.raw<ReturnType<typeof sessionPages>>([]);

  function publishPages() {
    // A list update can change activity timestamps without changing a page.
    // Keep its object stable so the viewport observer retains its IME baseline.
    const next = sessionPages(host, state, mountedIds, refreshingId).map(
      (page) => {
        const old = pages.find((item) => item.key === page.key);
        return old?.tier === page.tier && old.active === page.active
          ? old
          : page;
      },
    );
    if (
      next.length !== pages.length ||
      next.some((page, i) => page !== pages[i])
    )
      pages = next;
  }

  let runningIds: ReadonlySet<string> | undefined;
  let refreshTimer: ReturnType<typeof setTimeout> | undefined;
  let hiddenTimer: ReturnType<typeof setTimeout> | undefined;
  let disposed = false;

  function commitState(next: SessionCacheState) {
    for (const id of mountedIds)
      if (!next.entries.some((entry) => entry.id === id)) delete versions[id];
    state = next;
    mountedIds = reconcileMountedSessionIds(mountedIds, next.entries);
    publishPages();
  }

  function stopRefreshWindow() {
    clearTimeout(refreshTimer);
    refreshTimer = undefined;
    refreshingId = "";
  }

  function runSweep() {
    if (disposed || !state.entries.length) return;
    const { state: next } = sweepSessionCache(
      state,
      getConfig(),
      now(),
      runningIds,
    );
    commitState(next);
    if (
      refreshingId &&
      !next.entries.some((entry) => entry.id === refreshingId)
    ) {
      stopRefreshWindow();
    }
  }

  function pollBackgroundRefresh() {
    if (
      disposed ||
      refreshingId ||
      (typeof document !== "undefined" && document.hidden)
    ) {
      return;
    }
    const { state: next, sessionId } = takeDueBackgroundRefresh(state, now());
    if (!sessionId) return;
    refreshingId = sessionId;
    commitState(next);
    refreshTimer = setTimeout(() => {
      refreshTimer = undefined;
      refreshingId = "";
      publishPages();
    }, refreshWindowMs);
  }

  const sweepTimer = setInterval(runSweep, SWEEP_INTERVAL_MS);
  const pollTimer = setInterval(pollBackgroundRefresh, REFRESH_POLL_MS);

  const onVisibilityChange = () => {
    clearTimeout(hiddenTimer);
    hiddenTimer = undefined;
    if (document.hidden) {
      stopRefreshWindow();
      publishPages();
      hiddenTimer = setTimeout(() => {
        hiddenTimer = undefined;
        if (disposed || !document.hidden) return;
        commitState(shrinkSessionCacheToActive(state).state);
      }, hiddenShrinkMs);
    } else {
      runSweep();
    }
  };
  if (typeof document !== "undefined") {
    document.addEventListener("visibilitychange", onVisibilityChange);
  }

  return {
    get pages() {
      return pages;
    },
    get activeId() {
      return state.activeId;
    },
    get scope() {
      return scope;
    },
    get revision() {
      return revision;
    },
    get failed() {
      return failed;
    },
    version(id) {
      return versions[id] ?? 0;
    },
    recover(id) {
      if (disposed || id !== state.activeId || failed) return;
      if (rebuilt === id) {
        failed = true;
        return;
      }
      rebuilt = id;
      versions[id] = revision + 1;
      revision++;
    },
    retry() {
      versions[state.activeId] = revision + 1;
      failed = false;
      revision++;
    },
    activate(nextHost, id) {
      if (disposed) return;
      untrack(() => {
        if (host !== nextHost) {
          this.clear();
          host = nextHost;
        }
        if (state.activeId === id) return;
        revision++;
        rebuilt = "";
        failed = false;
        const started = performance.now();
        const { state: next, outcome } = activateCachedSession(
          state,
          id,
          getConfig(),
          now(),
          runningIds,
        );
        if (refreshingId && refreshingId === id) stopRefreshWindow();
        commitState(next);
        if (id && outcome !== "hit-active") {
          recordSessionSwitch(
            outcome,
            performance.now() - started,
            next.entries.length,
          );
        }
      });
    },
    evict(id: string) {
      if (disposed || !id) return;
      untrack(() => {
        if (refreshingId === id) stopRefreshWindow();
        commitState(
          evictCachedSession(state, id, getConfig(), now(), runningIds),
        );
      });
    },
    clear() {
      untrack(() => {
        stopRefreshWindow();
        versions = {};
        scope++;
        runningIds = undefined;
        rebuilt = "";
        failed = false;
        revision++;
        commitState(emptySessionCache());
      });
    },
    syncSessions(sessions: readonly SessionInfo[]) {
      if (disposed) return;
      untrack(() => {
        if (!state.entries.length) return;
        const extracted = extractSessionActivity(sessions);
        runningIds = extracted.runningIds;
        const updated = observeCachedSessionActivity(
          state,
          extracted.signatures,
          getConfig(),
          now(),
        );
        const swept = sweepSessionCache(
          updated,
          getConfig(),
          now(),
          runningIds,
        );
        commitState(swept.state);
      });
    },
    dispose() {
      disposed = true;
      clearInterval(sweepTimer);
      clearInterval(pollTimer);
      clearTimeout(hiddenTimer);
      stopRefreshWindow();
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibilityChange);
      }
      commitState(emptySessionCache());
    },
  };
}
