import { z } from "zod";
import {
  ConfigSchema,
  LaunchConfigsSchema,
  LaunchPresetsSchema,
  NoContentSchema,
  type AgentToolsReport,
  type HostSummary,
  type LaunchConfig,
  type LaunchConfigSummary,
  type LaunchPreset,
} from "../../contracts/schemas";
import { partitionLaunchAndAgentRows } from "../../domains/settings/agent-tools";
import {
  LAUNCH_CONFIGS_LIMIT,
  isLaunchConfigHiddenByAgentInstall,
  type StartupShell,
} from "../../domains/settings/launch-configs";
import { APIError, api } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { hostApi } from "../../platform/primary-api";
import {
  createAgentToolsInspector,
  type AgentToolsViewState,
} from "./agent-tools-inspector.svelte";

export type LaunchConfigsFixture = {
  configs?: LaunchConfigSummary[];
  presets?: LaunchPreset[];
  launchState?: "loading" | "ready" | "unavailable";
  launchError?: string;
  report?: AgentToolsReport;
  agentState?: AgentToolsViewState;
  agentError?: string;
  defaultShell?: "" | StartupShell;
};

export type HostLaunchTarget = {
  host?: HostSummary;
  baseUrl?: string | null;
  defaultShell?: "" | StartupShell;
  fixture?: LaunchConfigsFixture;
};

export function hostSupportsLaunch(host: HostSummary | undefined): boolean {
  if (!host?.capabilities || host.capabilities.length === 0) return true;
  return host.capabilities.includes("launch");
}

export function hostRequestBaseUrl(
  host: HostSummary | undefined,
): string | null | undefined {
  if (!host) return undefined;
  return host.local ? null : host.baseUrl || `/hosts/${host.id}`;
}

export function createHostLaunchController(
  getTarget: () => HostLaunchTarget,
  onConfigsChanged?: () => void,
) {
  const initialTarget = getTarget();
  const baseUrl = initialTarget.baseUrl;
  const ignoreAuthEvent = Boolean(
    initialTarget.host && !initialTarget.host.local,
  );

  function request<T extends z.ZodType>(
    path: string,
    schema: T,
    method: "GET" | "POST" | "DELETE" = "GET",
    body?: unknown,
  ) {
    if (baseUrl !== undefined) {
      return hostApi(baseUrl, path, schema, method, body, undefined, {
        ignoreAuthEvent,
      });
    }
    return api(path, schema, method, body);
  }

  const agentInspector = createAgentToolsInspector(
    () => {
      const fixture = getTarget().fixture;
      return fixture
        ? {
            report: fixture.report,
            state: fixture.agentState,
            error: fixture.agentError,
          }
        : undefined;
    },
    onConfigsChanged,
    baseUrl !== undefined ? { baseUrl, ignoreAuthEvent } : undefined,
  );

  // Launch configs live on the server; a load failure (for example 503 when
  // the state file is corrupt or locked) only disables this host section.
  let launchConfigs = $state<LaunchConfigSummary[]>([]);
  let launchPresets = $state<LaunchPreset[]>([]);
  let launchState = $state<"loading" | "ready" | "unavailable">("loading");
  let launchError = $state("");
  let launchOverridden = $state(false);
  let presetBusy = $state(false);
  let presetError = $state("");
  let fetchedDefaultShell = $state<"" | StartupShell | undefined>(undefined);
  let uninstalledOpen = $state(false);

  const activeLaunch = $derived.by(() => {
    const fixture = getTarget().fixture;
    if (launchOverridden || !fixture) {
      return {
        configs: launchConfigs,
        presets: launchPresets,
        state: launchState,
        error: launchError,
      };
    }
    return {
      configs: fixture.configs ?? [],
      presets: fixture.presets ?? [],
      state: fixture.launchState ?? "ready",
      error: fixture.launchError ?? "",
    };
  });

  const configs = $derived(activeLaunch.configs);
  const presets = $derived(activeLaunch.presets);
  const state = $derived(activeLaunch.state);
  const error = $derived(activeLaunch.error);
  const launchFull = $derived(configs.length >= LAUNCH_CONFIGS_LIMIT);
  const initialLoading = $derived(
    state === "loading" || agentInspector.state === "loading",
  );
  const partitioned = $derived(
    partitionLaunchAndAgentRows(configs, agentInspector.report?.tools),
  );
  const defaultShell = $derived<"" | StartupShell>(
    fetchedDefaultShell ??
      getTarget().fixture?.defaultShell ??
      getTarget().defaultShell ??
      "",
  );

  async function loadConfigShell() {
    const target = getTarget();
    if (!target.host || target.fixture || target.defaultShell !== undefined) {
      return;
    }
    try {
      const config = await request("/config", ConfigSchema, "GET");
      fetchedDefaultShell =
        config.defaultShell === "zsh"
          ? "zsh"
          : config.defaultShell === "bash"
            ? "bash"
            : "";
    } catch {
      fetchedDefaultShell = "";
    }
  }

  async function loadConfigs() {
    launchOverridden = true;
    try {
      launchConfigs = await request(
        "/launch-configs",
        LaunchConfigsSchema,
        "GET",
      );
      launchError = "";
      launchState = "ready";
      onConfigsChanged?.();
    } catch (err) {
      if (
        getTarget().fixture &&
        err instanceof APIError &&
        err.status === 404
      ) {
        launchConfigs = [];
        launchError = "";
        launchState = "ready";
        return;
      }
      launchError = errorMessage(err);
      launchState = "unavailable";
    }
  }

  async function loadPresets() {
    launchOverridden = true;
    try {
      launchPresets = await request(
        "/launch-configs/presets",
        LaunchPresetsSchema,
        "GET",
      );
      presetError = "";
    } catch (err) {
      launchPresets = [];
      presetError = errorMessage(err);
    }
  }

  async function loadAll(refreshTools = false) {
    const target = getTarget();
    if (target.fixture) return;
    if (
      target.host &&
      (!target.host.online || !hostSupportsLaunch(target.host))
    ) {
      return;
    }
    await Promise.all([
      loadConfigShell(),
      loadConfigs(),
      loadPresets(),
      agentInspector.load(refreshTools),
    ]);
  }

  async function restorePresets(name?: string) {
    if (presetBusy) return;
    presetBusy = true;
    presetError = "";
    const previousIds = configs.map((item) => item.id);
    try {
      launchOverridden = true;
      launchConfigs = await request(
        "/launch-configs/presets",
        LaunchConfigsSchema,
        "POST",
        name ? { name } : {},
      );
      onConfigsChanged?.();
      const added = launchConfigs.filter(
        (item) => !previousIds.includes(item.id),
      );
      if (
        added.some((item) =>
          isLaunchConfigHiddenByAgentInstall(
            item,
            agentInspector.report?.tools,
          ),
        )
      ) {
        uninstalledOpen = true;
      }
    } catch (err) {
      presetError = errorMessage(err);
    } finally {
      presetBusy = false;
    }
  }

  async function handleConfigSaved(saved: LaunchConfig) {
    await loadConfigs();
    if (
      isLaunchConfigHiddenByAgentInstall(saved, agentInspector.report?.tools)
    ) {
      uninstalledOpen = true;
    }
  }

  async function deleteConfig(id: string) {
    await request(`/launch-configs/${id}`, NoContentSchema, "DELETE");
    await loadConfigs();
  }

  return {
    agentInspector,
    get configs() {
      return configs;
    },
    get presets() {
      return presets;
    },
    get state() {
      return state;
    },
    get error() {
      return error;
    },
    get presetBusy() {
      return presetBusy;
    },
    get presetError() {
      return presetError;
    },
    get launchFull() {
      return launchFull;
    },
    get initialLoading() {
      return initialLoading;
    },
    get activeRows() {
      return partitioned.active;
    },
    get uninstalledRows() {
      return partitioned.uninstalled;
    },
    get defaultShell() {
      return defaultShell;
    },
    get uninstalledOpen() {
      return uninstalledOpen;
    },
    set uninstalledOpen(value: boolean) {
      uninstalledOpen = value;
    },
    loadAll,
    loadConfigs,
    loadPresets,
    restorePresets,
    handleConfigSaved,
    deleteConfig,
  };
}
