import { SvelteSet } from "svelte/reactivity";
import { m } from "$lib/paraglide/messages.js";
import { setSessionCacheAlert } from "../../platform/chat-api";
import { errorMessage } from "../../platform/error";

export {
  formatPromptCacheDuration,
  isPromptCacheWarning,
  promptCacheRemainingSeconds,
} from "./prompt-cache";

let error = $state("");
const saving = new SvelteSet<string>();

export const promptCacheAlerts = {
  get error() {
    return error;
  },
  isSaving(sessionId: string): boolean {
    return saving.has(sessionId);
  },
  clearError() {
    error = "";
  },
  async set(sessionId: string, subscribed: boolean): Promise<boolean> {
    if (saving.has(sessionId)) return false;
    error = "";
    saving.add(sessionId);
    try {
      await setSessionCacheAlert(sessionId, subscribed);
      return true;
    } catch (err: unknown) {
      error = m.prompt_cache_save_failed({ error: errorMessage(err) });
      return false;
    } finally {
      saving.delete(sessionId);
    }
  },
  toggle(sessionId: string, current: boolean): Promise<boolean> {
    return this.set(sessionId, !current);
  },
};
