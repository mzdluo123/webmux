import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import PromptCacheControl from "../../src/components/chat/PromptCacheControl.svelte";
import SessionRow from "../../src/components/sessions/SessionRow.svelte";
import { enableHostFeatures, resetHostFeatures } from "./feature-fixture";
import { chat } from "./shell-fixture";

afterEach(async () => {
  vi.restoreAllMocks();
  resetHostFeatures();
  await cleanup();
  await userEvent.cleanup();
});

test("SessionRow shows warning countdown badge and menu subscription toggle", async () => {
  const now = Date.parse("2026-12-11T12:04:20Z");
  const s = chat({
    id: "abcd2345",
    title: "cache session",
    agent: {
      name: "claudecode",
      title: "Claude Code",
      icon: "claudecode",
      sessionId: "s1",
      promptCache: {
        ttlSeconds: 300,
        expiresAt: "2026-12-11T12:05:00Z",
        warnBeforeSeconds: 60,
        alertSubscribed: false,
      },
    },
  });

  render(SessionRow, {
    session: s,
    now,
    onclose: () => {},
  });

  await expect.element(page.getByText(/40s/)).toBeVisible();
  await userEvent.click(page.getByRole("button", { name: /cache session/i }));
  await expect
    .element(
      page.getByRole("menuitem", {
        name: /订阅缓存过期前提醒|Alert before cache expires/i,
      }),
    )
    .toBeVisible();
});

test("PromptCacheControl toggles subscription and guides push setup when unconfigured", async () => {
  enableHostFeatures(["notifications"]);
  vi.spyOn(globalThis, "fetch").mockResolvedValue(
    new Response(
      JSON.stringify({
        enabled: true,
        available: true,
        publicKey: "test-key",
        subscriptions: 0,
      }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    ),
  );
  const ontoggle = vi.fn().mockResolvedValue(undefined);
  const expiresAt = new Date(Date.now() + 42_000).toISOString();

  render(PromptCacheControl, {
    cache: {
      ttlSeconds: 300,
      expiresAt,
      warnBeforeSeconds: 60,
      alertSubscribed: false,
    },
    ontoggle,
  });

  const trigger = page.getByRole("button", { name: /缓存|Prompt cache/i });
  await expect.element(trigger).toBeVisible();
  await userEvent.click(trigger);

  const toggleBtn = page.getByRole("button", { name: /提醒|Alert/i });
  await expect.element(toggleBtn).toHaveAttribute("aria-pressed", "false");
  await userEvent.click(toggleBtn);
  expect(ontoggle).toHaveBeenCalledWith(true);

  const pushLink = page.getByRole("link", {
    name: /前往推送设置|Push settings/i,
  });
  await expect.element(pushLink).toHaveAttribute("href", "/settings#push");
});
