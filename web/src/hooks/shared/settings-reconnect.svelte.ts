import {
  startSettings,
  userPreferences,
} from "../../domains/settings/settings.svelte";
import { requestPrimaryFeatureHostRefresh } from "../../platform/feature-host.svelte";

/** Settings can reconnect while no shell session feed is mounted. */
export function useHostSettingsRecovery(
  ready: () => boolean,
  bootstrap: () => void,
) {
  let hadConnection = false;
  let wasConnected = false;
  $effect(() => {
    const connected = userPreferences.connected;
    if (ready() && connected && !wasConnected && hadConnection)
      void requestPrimaryFeatureHostRefresh();
    if (connected) hadConnection = true;
    wasConnected = connected;
  });
  return () => {
    if (!ready()) bootstrap();
    else startSettings();
  };
}
