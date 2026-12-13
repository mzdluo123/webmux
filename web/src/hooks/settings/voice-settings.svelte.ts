import { onMount } from "svelte";
import { m } from "$lib/paraglide/messages.js";
import { primaryApi } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { requestPrimaryFeatureHostRefresh } from "../../platform/feature-host.svelte";
import {
  VoiceSettingsSchema,
  VoiceSettingsUpdateSchema,
  type VoiceSettings,
  type VoiceSettingsUpdate,
} from "../../contracts/schemas";

/** Reactive view of the voice recognizer settings; mutate via the hook. */
export interface VoiceSettingsState {
  view: VoiceSettings | undefined;
  busy: boolean;
  error: string;
  notice: string;
}

export function useVoiceSettings() {
  const state = $state<VoiceSettingsState>({
    view: undefined,
    busy: false,
    error: "",
    notice: "",
  });
  let mounted = true;

  // One request at a time; a late reply after unmount is dropped.
  async function run(method: string, body?: unknown) {
    state.busy = true;
    state.notice = "";
    try {
      const next = await primaryApi(
        "/voice/settings",
        VoiceSettingsSchema,
        method,
        body,
      );
      if (!mounted) return false;
      state.view = next;
      state.error = "";
      return true;
    } catch (cause) {
      if (mounted) state.error = errorMessage(cause);
      return false;
    } finally {
      if (mounted) state.busy = false;
    }
  }

  async function mutate(method: "PUT" | "DELETE", body?: unknown) {
    if (state.busy) return;
    if (await run(method, body)) {
      await requestPrimaryFeatureHostRefresh();
      if (!mounted) return;
      state.notice =
        method === "PUT"
          ? m.s2_voice_notice_saved()
          : m.s2_voice_notice_reset();
    }
  }

  onMount(() => {
    void run("GET");
    return () => {
      mounted = false;
    };
  });

  return {
    state,
    save: (draft: VoiceSettingsUpdate) =>
      mutate("PUT", VoiceSettingsUpdateSchema.parse(draft)),
    reset: () => mutate("DELETE"),
  };
}
