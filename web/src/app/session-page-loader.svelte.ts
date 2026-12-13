import { untrack } from "svelte";
import { m } from "$lib/paraglide/messages.js";

/**
 * Lazily loads and caches a page module once needed, avoiding flashing a
 * pending branch on subsequent visits.
 */
export function createSessionPageLoader<T>(options: {
  load: () => Promise<T>;
  shouldLoad: () => boolean;
  pageLabel: () => string;
}) {
  let cached: T | undefined;
  let loaded = $state.raw<T | undefined>(undefined);
  let error = $state("");
  let loading = false;

  function fetchModule(): Promise<T> {
    const pending = options.load();
    void pending.then((mod) => {
      cached = mod;
    });
    return pending;
  }

  function ensure() {
    if (cached) {
      loaded = cached;
      return;
    }
    if (loading) return;
    loading = true;
    error = "";
    void fetchModule()
      .then((mod) => {
        loaded = mod;
      })
      .catch((loadError: unknown) => {
        error =
          loadError instanceof Error
            ? loadError.message
            : m.s1_page_load_failed({ label: options.pageLabel() });
      })
      .finally(() => {
        loading = false;
      });
  }

  $effect(() => {
    if (options.shouldLoad() && !loaded) {
      untrack(ensure);
    }
  });

  return {
    get module() {
      return loaded;
    },
    get error() {
      return error;
    },
    preload() {
      if (!cached) void fetchModule().catch(() => undefined);
    },
  };
}
