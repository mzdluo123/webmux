import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import AgentQuotaDetailsHarness from "./AgentQuotaDetailsHarness.svelte";

afterEach(async () => {
  vi.restoreAllMocks();
  await cleanup();
  await userEvent.cleanup();
});

test("renders exact quota and local usage details inside secondary menu with manual refresh", async () => {
  const onrefresh = vi.fn();
  const futureReset = new Date(Date.now() + 2 * 60 * 60 * 1000).toISOString();
  const nowIso = new Date().toISOString();

  render(AgentQuotaDetailsHarness, {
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

  await expect.element(page.getByText(/Exact Agent/)).toBeVisible();
  await expect.element(page.getByText(/62%/)).toBeVisible();
  await expect.element(page.getByText(/Local Agent/)).toBeVisible();
  await expect.element(page.getByText(/182k/)).toBeVisible();

  await userEvent.click(
    page.getByRole("button", { name: /立即刷新|Refresh now/i }),
  );
  expect(onrefresh).toHaveBeenCalledWith(true);
});

test("degrades gracefully with retry button when quota fetch fails", async () => {
  const onrefresh = vi.fn();
  render(AgentQuotaDetailsHarness, {
    error: "timeout",
    onrefresh,
  });

  const retry = page.getByRole("button", { name: /重试|Retry/i });
  await expect.element(retry).toBeVisible();
  await userEvent.click(retry);
  expect(onrefresh).toHaveBeenCalledWith(true);
});
