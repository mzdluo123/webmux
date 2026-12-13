import { tick } from "svelte";
import { m } from "$lib/paraglide/messages.js";
import { CapabilitiesSchema } from "../contracts/feature-schemas";
import {
  hostWorkspaceState,
  observeHostWorkspaceState,
  observeUserPreferences,
  userPreferences,
} from "../domains/settings/settings.svelte";
import { clearHomeCache } from "../domains/workspace/home-cache";
import { clearSessionListSnapshot } from "../hooks/sessions/session-list.svelte";
import { api, primaryApi } from "../platform/api";
import { errorMessage } from "../platform/error";
import { activeHostId } from "../platform/storage";
import {
  onFeatureHostRefresh,
  onPrimaryFeatureHostRefresh,
  featureSelectionChanged,
  requestFeatureHostRefresh,
  requestPrimaryFeatureHostRefresh,
  setCachedHostCapabilities,
  setFeatureCapabilities,
  setPrimaryFeatureCapabilities,
} from "../platform/feature-host.svelte";
import {
  disposeFeatureContributions,
  loadFeatureContributions,
  refreshFeatureRuntimes,
} from "./registry.svelte";

interface HostRefreshOptions {
  ready(): boolean;
  epoch(): number;
  context(): { forwardAuth: boolean; codePopout: boolean };
  onRebuilding(value: boolean): void;
  onError(message: string): void;
}

/** Own the coalesced discovery request and its settings subscription. */
export function watchFeatureHostRefresh(options: HostRefreshOptions): {
  cancel(): void;
  dispose(): void;
} {
  let primarySettingsRevision = userPreferences.revision;
  let hostSettingsRevision = hostWorkspaceState.revision;
  let refreshAbort: AbortController | undefined;
  let refreshing: Promise<void> | undefined;
  let refreshAgain = false;
  const refreshCapabilities = (): Promise<void> => {
    if (!options.ready()) return Promise.resolve();
    if (refreshing) {
      refreshAgain = true;
      return refreshing;
    }
    const epoch = options.epoch();
    const request = new AbortController();
    refreshAbort = request;
    const stale = () => epoch !== options.epoch() || request.signal.aborted;
    refreshing = (async () => {
      do {
        refreshAgain = false;
        try {
          const snapshot = await api(
            "/capabilities",
            CapabilitiesSchema,
            "GET",
            undefined,
            request.signal,
          );
          if (stale()) return;
          setCachedHostCapabilities(activeHostId(), snapshot);
          if (activeHostId() === null) {
            setPrimaryFeatureCapabilities(snapshot);
          }
          if (featureSelectionChanged(snapshot)) {
            // Unmount consumers before disposing their captured controllers.
            // App-owned drafts survive this server cutover.
            options.onRebuilding(true);
            await tick();
            if (stale()) return;
            disposeFeatureContributions();
            clearHomeCache();
            clearSessionListSnapshot();
            setFeatureCapabilities(snapshot);
            await loadFeatureContributions(options.context());
            if (stale()) return;
            options.onRebuilding(false);
          } else {
            // Business settings must not remount an existing terminal.
            setFeatureCapabilities(snapshot);
            refreshFeatureRuntimes(options.context());
          }
          options.onError("");
        } catch (failure) {
          if (stale()) return;
          options.onRebuilding(false);
          options.onError(
            m.s1_capability_refresh_failed({ error: errorMessage(failure) }),
          );
        }
      } while (refreshAgain);
    })().finally(() => {
      refreshing = undefined;
    });
    return refreshing;
  };
  let primaryAbort: AbortController | undefined;
  const refreshPrimaryCapabilities = async (): Promise<void> => {
    if (!options.ready()) return;
    if (activeHostId() === null) {
      await refreshCapabilities();
      return;
    }
    primaryAbort?.abort();
    const request = new AbortController();
    primaryAbort = request;
    const epoch = options.epoch();
    try {
      const snapshot = await primaryApi(
        "/capabilities",
        CapabilitiesSchema,
        "GET",
        undefined,
        request.signal,
      );
      if (epoch !== options.epoch() || request.signal.aborted) return;
      setPrimaryFeatureCapabilities(snapshot);
      refreshFeatureRuntimes(options.context());
    } catch {
      // Background primary capability refresh failures keep last known state.
    }
  };
  const disconnectRefresh = onFeatureHostRefresh(refreshCapabilities);
  const disconnectPrimaryRefresh = onPrimaryFeatureHostRefresh(
    refreshPrimaryCapabilities,
  );
  const disconnectPrimarySettings = observeUserPreferences(() => {
    if (
      !options.ready() ||
      userPreferences.revision === primarySettingsRevision
    )
      return;
    primarySettingsRevision = userPreferences.revision;
    void requestPrimaryFeatureHostRefresh();
  });
  const disconnectHostSettings = observeHostWorkspaceState(() => {
    if (
      !options.ready() ||
      activeHostId() === null ||
      hostWorkspaceState.revision === hostSettingsRevision
    )
      return;
    hostSettingsRevision = hostWorkspaceState.revision;
    void requestFeatureHostRefresh();
  });
  return {
    cancel: () => {
      refreshAbort?.abort();
      primaryAbort?.abort();
    },
    dispose() {
      disconnectHostSettings();
      disconnectPrimarySettings();
      disconnectPrimaryRefresh();
      disconnectRefresh();
      refreshAbort?.abort();
      primaryAbort?.abort();
    },
  };
}
