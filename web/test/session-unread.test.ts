import { describe, expect, test } from "vite-plus/test";
import { isManualUnreadOnlyChange } from "../src/domains/sessions/session-unread";

const base = {
  unread: false,
  status: "idle" as const,
  exitCode: null,
  attention: null,
  lastActiveAt: "2026-11-29T10:00:00Z",
};

describe("isManualUnreadOnlyChange", () => {
  test("detects a pure false -> true unread toggle", () => {
    expect(isManualUnreadOnlyChange(base, { ...base, unread: true })).toBe(
      true,
    );
  });

  test("returns false when attention, status, exitCode, or lastActiveAt also changed", () => {
    expect(
      isManualUnreadOnlyChange(base, {
        ...base,
        unread: true,
        status: "waiting",
        attention: {
          kind: "done",
          source: "agent",
          since: "2026-11-29T10:00:05Z",
        },
      }),
    ).toBe(false);
    expect(
      isManualUnreadOnlyChange(base, {
        ...base,
        unread: true,
        status: "exited",
        exitCode: 0,
      }),
    ).toBe(false);
    expect(
      isManualUnreadOnlyChange(base, {
        ...base,
        unread: true,
        lastActiveAt: "2026-11-29T10:00:05Z",
      }),
    ).toBe(false);
  });

  test("returns false when unread stayed unchanged or cleared", () => {
    expect(isManualUnreadOnlyChange(base, base)).toBe(false);
    expect(
      isManualUnreadOnlyChange(
        { ...base, unread: true },
        { ...base, unread: true },
      ),
    ).toBe(false);
    expect(isManualUnreadOnlyChange({ ...base, unread: true }, base)).toBe(
      false,
    );
  });
});
