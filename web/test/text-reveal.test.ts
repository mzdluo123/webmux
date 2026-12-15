import { describe, expect, test } from "vite-plus/test";
import {
  REVEAL_FADE_MS,
  extendReveal,
  revealDelay,
  type RevealPlan,
} from "../src/domains/chat/text-reveal";

function plan(): RevealPlan {
  return { shown: 0, ranges: [] };
}

describe("streaming text reveal pacing", () => {
  test("types a short chunk character by character from arrival", () => {
    const reveal = plan();
    extendReveal(reveal, 10, 1000);
    expect(revealDelay(reveal, 0, 1000)).toBe(0);
    expect(revealDelay(reveal, 9, 1000)).toBe(144);
  });

  test("queues a following chunk behind the one still typing", () => {
    const reveal = plan();
    extendReveal(reveal, 10, 1000);
    extendReveal(reveal, 20, 1050);
    // Chunk one ends typing at 1160; chunk two starts there.
    expect(revealDelay(reveal, 10, 1050)).toBe(110);
  });

  test("a large burst speeds up so no text waits longer than 500 ms", () => {
    const reveal = plan();
    extendReveal(reveal, 2000, 0);
    const lastDelay = revealDelay(reveal, 1999, 0)!;
    expect(lastDelay).toBeLessThan(500);
    extendReveal(reveal, 2100, 10);
    expect(revealDelay(reveal, 2099, 10)).toBeLessThanOrEqual(500);
  });

  test("text already faded in shows without a delay", () => {
    const reveal = plan();
    extendReveal(reveal, 5, 0);
    expect(revealDelay(reveal, 4, 64 + REVEAL_FADE_MS)).toBeUndefined();
    // A re-render mid-fade continues the animation with a negative delay.
    expect(revealDelay(reveal, 0, 100)).toBe(-100);
  });

  test("rendered text shrinking (closing markdown) does not replay", () => {
    const reveal = plan();
    extendReveal(reveal, 12, 0);
    extendReveal(reveal, 10, 20);
    expect(reveal.shown).toBe(10);
    extendReveal(reveal, 11, 30);
    expect(reveal.ranges.at(-1)).toMatchObject({ from: 10, to: 11 });
  });
});
