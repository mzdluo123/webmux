import { SvelteMap } from "svelte/reactivity";

// Each host/login owns a fresh inbox. Detached upload callbacks keep their
// original inbox, so late failures cannot appear on another host.
export function createUploadFailures() {
  const items = new SvelteMap<string, readonly string[]>();
  return {
    items,
    report(sessionId: string, message: string) {
      const previous = items.get(sessionId) ?? [];
      items.set(sessionId, [...previous, message]);
    },
  };
}
