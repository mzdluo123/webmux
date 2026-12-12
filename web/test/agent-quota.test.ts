import { describe, expect, it } from "vitest";
import { AgentQuotaReportSchema } from "../src/contracts/schemas";
import {
  formatCompactTokens,
  formatResetCountdown,
  formatWindowLabel,
  isResetElapsed,
  quotaWindowTotalTokens,
} from "../src/domains/sessions/agent-quota";

describe("agent quota schemas and helpers", () => {
  it("validates exact_quota and local_usage report entries", () => {
    const parsed = AgentQuotaReportSchema.parse({
      checkedAt: "2026-12-11T12:00:00Z",
      agents: [
        {
          id: "agent-a",
          title: "Agent A",
          icon: "terminal",
          mode: "exact_quota",
          status: "available",
          sampledAt: "2026-12-11T11:58:00Z",
          windows: [
            {
              id: "5h",
              windowMinutes: 300,
              usedPercent: 38,
              remainingPercent: 62,
              resetsAt: "2026-12-11T14:14:00Z",
            },
          ],
        },
        {
          id: "agent-b",
          title: "Agent B",
          icon: "terminal",
          mode: "local_usage",
          status: "available",
          windows: [
            {
              id: "5h",
              windowMinutes: 300,
              inputTokens: 12000,
              outputTokens: 3500,
              cacheReadTokens: 165000,
              cacheWriteTokens: 1900,
              turns: 14,
              sessions: 2,
            },
          ],
        },
      ],
    });
    expect(parsed.agents).toHaveLength(2);
    const localWindow = parsed.agents[1]?.windows[0];
    expect(localWindow).toBeDefined();
    expect(quotaWindowTotalTokens(localWindow!)).toBe(182400);
  });

  it("formats compact tokens, window labels, and reset countdowns", () => {
    expect(formatCompactTokens(0)).toBe("0");
    expect(formatCompactTokens(850)).toBe("850");
    expect(formatCompactTokens(14500)).toBe("14.5k");
    expect(formatCompactTokens(182400)).toBe("182k");
    expect(formatCompactTokens(2_400_000)).toBe("2.4M");

    expect(formatWindowLabel(300)).toBe("5h");
    expect(formatWindowLabel(10080)).toBe("7d");
    expect(formatWindowLabel(90)).toBe("90m");

    const now = Date.parse("2026-12-11T12:00:00Z");
    expect(formatResetCountdown("2026-12-11T14:14:00Z", now)).toBe("2h 14m");
    expect(formatResetCountdown("2026-12-13T16:00:00Z", now)).toBe("2d 4h");
    expect(formatResetCountdown("2026-12-11T11:55:00Z", now)).toBeNull();
    expect(isResetElapsed("2026-12-11T11:55:00Z", now)).toBe(true);
  });
});
