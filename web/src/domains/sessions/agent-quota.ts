import type {
  AgentQuotaEntry,
  AgentQuotaWindow,
} from "../../contracts/schemas";

/** Low remaining quota threshold (percent) that triggers warning emphasis. */
export const LOW_QUOTA_PERCENT = 20;

/** Formats token counts concisely (e.g. 950 -> "950", 182400 -> "182k", 1450000 -> "1.5M"). */
export function formatCompactTokens(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return "0";
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`;
  if (tokens >= 1_000) {
    return tokens >= 100_000
      ? `${Math.round(tokens / 1_000)}k`
      : `${(tokens / 1_000).toFixed(1)}k`;
  }
  return String(Math.round(tokens));
}

/** Total local tokens across input, output, cache read and cache write. */
export function quotaWindowTotalTokens(window: AgentQuotaWindow): number {
  return (
    (window.inputTokens ?? 0) +
    (window.outputTokens ?? 0) +
    (window.cacheReadTokens ?? 0) +
    (window.cacheWriteTokens ?? 0)
  );
}

/** Formats a window duration in minutes as a short label ("5h", "7d", "90m"). */
export function formatWindowLabel(minutes: number): string {
  if (minutes > 0 && minutes % 1440 === 0) return `${minutes / 1440}d`;
  if (minutes > 0 && minutes % 60 === 0) return `${minutes / 60}h`;
  return `${minutes}m`;
}

/**
 * Formats time remaining until `resetsAt` (e.g. "2h 14m", "3d 4h", "12m").
 * Returns `null` when `resetsAt` is missing or already elapsed.
 */
export function formatResetCountdown(
  resetsAt: string | undefined,
  nowMs: number,
): string | null {
  if (!resetsAt) return null;
  const target = Date.parse(resetsAt);
  if (!Number.isFinite(target) || target <= nowMs) return null;
  const totalMinutes = Math.max(1, Math.ceil((target - nowMs) / 60_000));
  if (totalMinutes < 60) return `${totalMinutes}m`;
  const totalHours = Math.floor(totalMinutes / 60);
  const mins = totalMinutes % 60;
  if (totalHours < 24)
    return mins > 0 ? `${totalHours}h ${mins}m` : `${totalHours}h`;
  const days = Math.floor(totalHours / 24);
  const hours = totalHours % 24;
  return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
}

/** Returns whether an exact quota window's reset time has already elapsed. */
export function isResetElapsed(
  resetsAt: string | undefined,
  nowMs: number,
): boolean {
  if (!resetsAt) return false;
  const target = Date.parse(resetsAt);
  return Number.isFinite(target) && target <= nowMs;
}

/** Picks the primary display window for an agent quota pill. */
export function primaryQuotaWindow(
  entry: AgentQuotaEntry,
): AgentQuotaWindow | undefined {
  return entry.windows[0];
}
