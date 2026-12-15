// Pacing for the streaming-reply typewriter: characters that arrive in a
// burst are queued behind the ones still appearing and fade in one after
// another, so a chunk reads like typing instead of a block popping in.

/** Fade length of one segment; matches `chat-text-reveal` in styles.css. */
export const REVEAL_FADE_MS = 320;
/** Typing speed while the stream keeps up: about 60 characters a second. */
const STEP_MS = 16;
/** Text starts fading in at most this long after it arrives. */
const MAX_LAG_MS = 500;

/** Characters [from, to) start fading in `step` ms apart from `start`. */
interface RevealRange {
  from: number;
  to: number;
  start: number;
  step: number;
}

/** Reveal schedule of one message; offsets count its prose characters. */
export interface RevealPlan {
  shown: number;
  ranges: RevealRange[];
}

function rangeEnd(range: RevealRange): number {
  return range.start + (range.to - range.from) * range.step;
}

/**
 * Schedules characters [plan.shown, total) after the ones still queued.
 * A fast stream speeds the typing up so no character waits more than
 * MAX_LAG_MS; finished ranges are dropped.
 */
export function extendReveal(
  plan: RevealPlan,
  total: number,
  now: number,
): void {
  plan.ranges = plan.ranges.filter(
    (range) => rangeEnd(range) + REVEAL_FADE_MS > now && range.from < total,
  );
  // Markdown can drop characters it renders (closing `**`): shrink with it.
  if (total <= plan.shown) {
    plan.shown = total;
    for (const range of plan.ranges) range.to = Math.min(range.to, total);
    return;
  }
  const last = plan.ranges.at(-1);
  const start = Math.max(now, last ? rangeEnd(last) : now);
  const count = total - plan.shown;
  const step = Math.min(STEP_MS, (now + MAX_LAG_MS - start) / count);
  plan.ranges.push({ from: plan.shown, to: total, start, step });
  plan.shown = total;
}

/**
 * Milliseconds until the character at `offset` starts fading in (negative
 * while it is mid-fade), or undefined once it is fully visible.
 */
export function revealDelay(
  plan: RevealPlan,
  offset: number,
  now: number,
): number | undefined {
  for (const range of plan.ranges) {
    if (offset < range.from || offset >= range.to) continue;
    const delay = range.start + (offset - range.from) * range.step - now;
    return delay > -REVEAL_FADE_MS ? delay : undefined;
  }
  return undefined;
}
