import { describe, expect, it } from "vitest";
import {
  ChatCacheAlertRequestSchema,
  PromptCacheSchema,
} from "../src/contracts/schemas";
import {
  formatPromptCacheDuration,
  isPromptCacheWarning,
  promptCacheRemainingSeconds,
} from "../src/domains/sessions/prompt-cache";

describe("prompt cache schemas and helpers", () => {
  it("validates PromptCache and strict ChatCacheAlertRequest payloads", () => {
    const parsed = PromptCacheSchema.parse({
      ttlSeconds: 300,
      expiresAt: "2026-12-11T12:05:00Z",
      warnBeforeSeconds: 60,
      alertSubscribed: true,
    });
    expect(parsed.ttlSeconds).toBe(300);
    expect(parsed.alertSubscribed).toBe(true);

    expect(
      PromptCacheSchema.parse({
        ttlSeconds: 300,
        warnBeforeSeconds: 60,
        alertSubscribed: false,
      }).expiresAt,
    ).toBeUndefined();

    expect(() =>
      ChatCacheAlertRequestSchema.parse({
        clientRequestId: "req-12345678",
        subscribed: true,
        extra: 1,
      }),
    ).toThrow();
  });

  it("computes remaining seconds and warning threshold accurately", () => {
    const now = Date.parse("2026-12-11T12:04:15Z");
    const warningCache = {
      ttlSeconds: 300,
      expiresAt: "2026-12-11T12:05:00Z",
      warnBeforeSeconds: 60,
      alertSubscribed: false,
    };
    expect(promptCacheRemainingSeconds(warningCache, now)).toBe(45);
    expect(isPromptCacheWarning(warningCache, now)).toBe(true);

    const safeNow = Date.parse("2026-12-11T12:02:00Z");
    expect(promptCacheRemainingSeconds(warningCache, safeNow)).toBe(180);
    expect(isPromptCacheWarning(warningCache, safeNow)).toBe(false);

    const expiredNow = Date.parse("2026-12-11T12:05:05Z");
    expect(promptCacheRemainingSeconds(warningCache, expiredNow)).toBe(0);
    expect(isPromptCacheWarning(warningCache, expiredNow)).toBe(false);

    expect(formatPromptCacheDuration(45)).toBe("45s");
    expect(formatPromptCacheDuration(180)).toBe("3m");
    expect(formatPromptCacheDuration(245)).toBe("4m 5s");
  });
});
