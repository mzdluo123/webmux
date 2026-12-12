import { untrack } from "svelte";
import { api } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { relayBlocked } from "../../platform/relay-auth.svelte";
import {
  AgentQuotaReportSchema,
  type AgentQuotaReport,
} from "../../contracts/schemas";

const OVERVIEW_POLL_MS = 60_000;
const REQUEST_TIMEOUT_MS = 10_000;

export interface AgentQuotas {
  readonly report: AgentQuotaReport | null;
  readonly loading: boolean;
  readonly refreshing: boolean;
  readonly error: string;
  load(refresh?: boolean): Promise<void>;
  /** Keeps quotas fresh while an overview page is mounted and visible. */
  mountOverview(): () => void;
  dispose(): void;
}

/**
 * Host-scoped offline agent quota store (`GET /api/agent-quotas`), gated by the
 * `launch` feature entry and automatically disposed on host switches.
 */
export function createAgentQuotas(isConnected: () => boolean): AgentQuotas {
  let report = $state<AgentQuotaReport | null>(null);
  let loading = $state(false);
  let refreshing = $state(false);
  let error = $state("");
  let disposed = false;
  let generation = 0;
  let activeController: AbortController | null = null;
  let overviewMounts = 0;
  let timer: ReturnType<typeof setInterval> | null = null;

  async function load(refresh = false) {
    if (disposed || !isConnected() || relayBlocked()) return;
    if (!refresh && (loading || refreshing)) return;
    const gen = ++generation;
    activeController?.abort();
    const controller = new AbortController();
    activeController = controller;
    const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
    if (report === null) {
      loading = true;
    } else {
      refreshing = true;
    }
    try {
      const path = refresh ? "/agent-quotas?refresh=1" : "/agent-quotas";
      const next = await api(
        path,
        AgentQuotaReportSchema,
        "GET",
        undefined,
        controller.signal,
      );
      if (disposed || gen !== generation) return;
      report = next;
      error = "";
    } catch (err: unknown) {
      if (disposed || gen !== generation) return;
      error = errorMessage(err);
    } finally {
      clearTimeout(timeout);
      if (activeController === controller) activeController = null;
      if (gen === generation) {
        loading = false;
        refreshing = false;
      }
    }
  }

  const onVisibility = () => {
    if (!document.hidden && overviewMounts > 0) void load(false);
  };

  function startPolling() {
    if (typeof document === "undefined" || timer !== null) return;
    document.addEventListener("visibilitychange", onVisibility);
    timer = setInterval(() => {
      if (!document.hidden && overviewMounts > 0) void load(false);
    }, OVERVIEW_POLL_MS);
  }

  function stopPolling() {
    if (timer !== null) {
      clearInterval(timer);
      timer = null;
    }
    if (typeof document !== "undefined") {
      document.removeEventListener("visibilitychange", onVisibility);
    }
  }

  return {
    get report() {
      return report;
    },
    get loading() {
      return loading;
    },
    get refreshing() {
      return refreshing;
    },
    get error() {
      return error;
    },
    load,
    mountOverview() {
      overviewMounts++;
      startPolling();
      untrack(() => {
        void load(false);
      });
      return () => {
        overviewMounts = Math.max(0, overviewMounts - 1);
        if (overviewMounts === 0) stopPolling();
      };
    },
    dispose() {
      disposed = true;
      overviewMounts = 0;
      generation++;
      activeController?.abort();
      activeController = null;
      stopPolling();
    },
  };
}
