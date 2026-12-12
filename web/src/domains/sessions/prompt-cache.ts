import type { PromptCache } from "../../contracts/schemas";

/** Remaining seconds until prompt cache expiry, or null when no anchor is active. */
export function promptCacheRemainingSeconds(
  cache: PromptCache | undefined,
  nowMs: number,
): number | null {
  if (!cache?.expiresAt) return null;
  const expiresMs = Date.parse(cache.expiresAt);
  if (!Number.isFinite(expiresMs)) return null;
  const diff = expiresMs - nowMs;
  if (diff <= 0) return 0;
  return Math.ceil(diff / 1000);
}

/** True when the cache countdown is active and inside its warning threshold. */
export function isPromptCacheWarning(
  cache: PromptCache | undefined,
  nowMs: number,
): boolean {
  const remaining = promptCacheRemainingSeconds(cache, nowMs);
  return (
    remaining !== null &&
    remaining > 0 &&
    remaining <= (cache?.warnBeforeSeconds ?? 60)
  );
}

/** Formats a positive remaining duration concisely (e.g. "45s" or "4m 12s"). */
export function formatPromptCacheDuration(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds));
  if (safe < 60) return `${safe}s`;
  const mins = Math.floor(safe / 60);
  const secs = safe % 60;
  return secs > 0 ? `${mins}m ${secs}s` : `${mins}m`;
}
