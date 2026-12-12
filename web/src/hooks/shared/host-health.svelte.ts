import { api } from "../../platform/api";
import { relayBlocked } from "../../platform/relay-auth.svelte";
import { HealthSchema, type Health } from "../../contracts/schemas";

const PROBE_TIMEOUT_MS = 10_000;
const POLL_INTERVAL_MS = 15_000;

export interface HostP2PState {
  readonly mode: string;
  readonly p2pRttMs: number | null;
  readonly candidateType: string;
  readonly ipFamily: string;
  readonly streams: ReadonlyArray<{ readonly path: string }>;
}

const DEFAULT_P2P: HostP2PState = {
  mode: "ws",
  p2pRttMs: null,
  candidateType: "",
  ipFamily: "",
  streams: [],
};

export interface HostHealth {
  readonly health: Health | null;
  readonly latency: number | null;
  readonly measuring: boolean;
  readonly p2p: HostP2PState;
  measure(): Promise<void>;
  dispose(): void;
}

/**
 * Single `/api/health` poller scoped to one AppShell instance (and therefore
 * automatically reset on host switches via `{#key activeHostKey}`).
 */
export function createHostHealth(
  isConnected: () => boolean,
  getP2P: () => HostP2PState | undefined = () => undefined,
): HostHealth {
  let health = $state<Health | null>(null);
  let latency = $state<number | null>(null);
  let measuring = $state(false);
  let disposed = false;
  let generation = 0;
  let activeController: AbortController | null = null;

  async function measure() {
    if (disposed || measuring || !isConnected() || relayBlocked()) return;
    measuring = true;
    const gen = ++generation;
    const controller = new AbortController();
    activeController = controller;
    const timeout = setTimeout(() => controller.abort(), PROBE_TIMEOUT_MS);
    const started = performance.now();
    try {
      const next = await api(
        "/health",
        HealthSchema,
        "GET",
        undefined,
        controller.signal,
      );
      if (disposed || gen !== generation) return;
      latency = Math.max(0, Math.round(performance.now() - started));
      health = next;
    } catch {
      if (disposed || gen !== generation) return;
      latency = null;
      health = null;
    } finally {
      clearTimeout(timeout);
      if (activeController === controller) activeController = null;
      if (gen === generation) measuring = false;
    }
  }

  let timer: ReturnType<typeof setInterval> | null = null;
  const onVisibility = () => {
    if (!document.hidden) void measure();
  };

  if (typeof document !== "undefined") {
    if (!document.hidden && isConnected()) void measure();
    timer = setInterval(() => {
      if (!document.hidden && isConnected()) void measure();
    }, POLL_INTERVAL_MS);
    document.addEventListener("visibilitychange", onVisibility);
  }

  return {
    get health() {
      return health;
    },
    get latency() {
      return latency;
    },
    get measuring() {
      return measuring;
    },
    get p2p() {
      return getP2P() ?? DEFAULT_P2P;
    },
    measure,
    dispose() {
      disposed = true;
      generation++;
      activeController?.abort();
      activeController = null;
      if (timer !== null) {
        clearInterval(timer);
        timer = null;
      }
      if (typeof document !== "undefined") {
        document.removeEventListener("visibilitychange", onVisibility);
      }
    },
  };
}
