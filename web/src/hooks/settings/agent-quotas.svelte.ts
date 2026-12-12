import { api } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { relayBlocked } from "../../platform/relay-auth.svelte";
import {
  AgentQuotaReportSchema,
  type AgentQuotaReport,
} from "../../contracts/schemas";

const REQUEST_TIMEOUT_MS = 10_000;

export interface AgentQuotas {
  readonly report: AgentQuotaReport | null;
  readonly loading: boolean;
  readonly refreshing: boolean;
  readonly error: string;
  load(refresh?: boolean): Promise<void>;
  dispose(): void;
}

/**
 * Host-scoped offline agent quota store (`GET /api/agent-quotas`), loaded on
 * demand when the user opens the secondary status popover and disposed on host
 * switches.
 */
export function createAgentQuotas(isConnected: () => boolean): AgentQuotas {
  let report = $state<AgentQuotaReport | null>(null);
  let loading = $state(false);
  let refreshing = $state(false);
  let error = $state("");
  let disposed = false;
  let generation = 0;
  let activeController: AbortController | null = null;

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
    dispose() {
      disposed = true;
      generation++;
      activeController?.abort();
      activeController = null;
    },
  };
}
