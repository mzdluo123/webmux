import type { PromptCache } from "../../contracts/schemas";

const WARNING_LEAD_MS = 5_000;

/**
 * On-demand 1-second reactive clock for prompt cache countdowns.
 * When `alwaysWhenActive` is false (overview lists), the 1s interval runs only
 * while at least one cache window is unexpired and approaching/inside its
 * warning threshold; otherwise it stays idle.
 */
export function usePromptCacheNow(
  caches: () => ReadonlyArray<PromptCache | undefined>,
  alwaysWhenActive = false,
): { readonly now: number } {
  let now = $state(Date.now());

  $effect(() => {
    const list = caches();
    const current = Date.now();
    now = current;

    let needsTick = false;
    let nextWakeMs: number | null = null;

    for (const cache of list) {
      if (!cache?.expiresAt) continue;
      const expiresMs = Date.parse(cache.expiresAt);
      if (!Number.isFinite(expiresMs) || expiresMs <= current) continue;
      if (alwaysWhenActive) {
        needsTick = true;
        break;
      }
      const warnMs = (cache.warnBeforeSeconds || 60) * 1000;
      const msUntilWarn = expiresMs - warnMs - WARNING_LEAD_MS - current;
      if (msUntilWarn <= 0) {
        needsTick = true;
        break;
      }
      if (nextWakeMs === null || msUntilWarn < nextWakeMs) {
        nextWakeMs = msUntilWarn;
      }
    }

    if (needsTick) {
      const interval = setInterval(() => {
        now = Date.now();
      }, 1000);
      return () => clearInterval(interval);
    }

    if (nextWakeMs !== null) {
      let interval: ReturnType<typeof setInterval> | null = null;
      const wake = setTimeout(() => {
        now = Date.now();
        interval = setInterval(() => {
          now = Date.now();
        }, 1000);
      }, nextWakeMs);
      return () => {
        clearTimeout(wake);
        if (interval !== null) clearInterval(interval);
      };
    }

    return undefined;
  });

  return {
    get now() {
      return now;
    },
  };
}
