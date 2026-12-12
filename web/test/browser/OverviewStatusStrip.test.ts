import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import OverviewStatusStripHarness from "./OverviewStatusStripHarness.svelte";

afterEach(async () => {
  vi.restoreAllMocks();
  await cleanup();
  await userEvent.cleanup();
});

test("renders host summary alongside exact quota and local usage pills with refresh", async () => {
  const onrefresh = vi.fn();
  const futureReset = new Date(Date.now() + 2 * 60 * 60 * 1000).toISOString();
  const nowIso = new Date().toISOString();

  render(OverviewStatusStripHarness, {
    health: {
      ok: true,
      sessions: 3,
      load: { one: 1.2, five: 0.9, fifteen: 0.7, cpus: 8 },
      memory: { total: 16 * 1024 ** 3, available: 8 * 1024 ** 3 },
      swap: null,
    },
    report: {
      checkedAt: nowIso,
      agents: [
        {
          id: "exact-agent",
          title: "Exact Agent",
          icon: "codex",
          mode: "exact_quota",
          status: "available",
          sampledAt: nowIso,
          windows: [
            {
              id: "5h",
              windowMinutes: 300,
              usedPercent: 38,
              remainingPercent: 62,
              resetsAt: futureReset,
            },
          ],
        },
        {
          id: "local-agent",
          title: "Local Agent",
          icon: "claudecode",
          mode: "local_usage",
          status: "available",
          sampledAt: nowIso,
          windows: [
            {
              id: "5h",
              windowMinutes: 300,
              inputTokens: 12000,
              outputTokens: 3000,
              cacheReadTokens: 165000,
              cacheWriteTokens: 2000,
              turns: 10,
              sessions: 2,
            },
          ],
        },
      ],
    },
    onrefresh,
  });

  await expect.element(page.getByText(/62%/)).toBeVisible();
  await expect
    .element(page.getByRole("button", { name: /Local Agent.*182k/i }))
    .toBeVisible();
  await expect.element(page.getByText("5h 182k")).toBeVisible();

  await userEvent.click(page.getByRole("button", { name: /Exact Agent/i }));
  await expect
    .element(page.getByRole("dialog", { name: /Exact Agent/i }))
    .toBeVisible();
  await userEvent.click(
    page.getByRole("button", { name: /立即刷新|Refresh now/i }),
  );
  expect(onrefresh).toHaveBeenCalledWith(true);
});

test("degrades gracefully with retry button when quota fetch fails", async () => {
  const onrefresh = vi.fn();
  render(OverviewStatusStripHarness, {
    health: {
      ok: true,
      sessions: 1,
      load: { one: 0.5, five: 0.4, fifteen: 0.3, cpus: 4 },
      memory: { total: 8 * 1024 ** 3, available: 4 * 1024 ** 3 },
      swap: null,
    },
    quotaError: "timeout",
    onrefresh,
  });

  const retry = page.getByRole("button", { name: /重试|Retry/i });
  await expect.element(retry).toBeVisible();
  await userEvent.click(retry);
  expect(onrefresh).toHaveBeenCalledWith(true);
});
