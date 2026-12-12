import { mkdir, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { expect, openSessionQueue, test } from "./fixtures";

test("overview status strip shows host resources, offline agent quotas, and fits narrow viewports", async ({
  page,
  request,
  server,
}) => {
  const home = server.env.HOME!;
  const codexDir = join(home, ".codex", "sessions", "2026", "12");
  const claudeDir = join(home, ".claude", "projects", "e2e-demo");
  await mkdir(codexDir, { recursive: true });
  await mkdir(claudeDir, { recursive: true });

  const now = new Date();
  const resetsAtSec = Math.floor((now.getTime() + 2 * 60 * 60 * 1000) / 1000);
  const codexFile = join(codexDir, "rollout-e2e.jsonl");
  const claudeFile = join(claudeDir, "session-e2e.jsonl");

  await writeFile(
    codexFile,
    `${JSON.stringify({
      timestamp: now.toISOString(),
      type: "event_msg",
      payload: {
        type: "token_count",
        rate_limits: {
          primary: {
            used_percent: 38,
            window_minutes: 300,
            resets_at: resetsAtSec,
          },
          secondary: {
            used_percent: 15,
            window_minutes: 10080,
            resets_at: resetsAtSec + 3 * 24 * 3600,
          },
        },
      },
    })}\n`,
  );

  const claudeLine1 = JSON.stringify({
    type: "assistant",
    isSidechain: false,
    uuid: "u-e2e-1",
    sessionId: "s-e2e-1",
    timestamp: now.toISOString(),
    message: {
      id: "msg-e2e-1",
      role: "assistant",
      usage: {
        input_tokens: 12000,
        output_tokens: 3000,
        cache_read_input_tokens: 165000,
        cache_creation_input_tokens: 2000,
      },
    },
  });
  // Duplicate block line with same message.id must be deduplicated server-side.
  const claudeLine2 = JSON.stringify({
    type: "assistant",
    isSidechain: false,
    uuid: "u-e2e-2",
    sessionId: "s-e2e-1",
    timestamp: now.toISOString(),
    message: {
      id: "msg-e2e-1",
      role: "assistant",
      usage: {
        input_tokens: 12000,
        output_tokens: 3000,
        cache_read_input_tokens: 165000,
        cache_creation_input_tokens: 2000,
      },
    },
  });
  await writeFile(claudeFile, `${claudeLine1}\n${claudeLine2}\n`);

  try {
    // Verify API refresh bypasses cache and returns deduplicated data.
    const apiResp = await request.get("/api/agent-quotas?refresh=1");
    expect(apiResp.ok()).toBe(true);
    const body = await apiResp.json();
    const codexEntry = body.agents.find(
      (a: { id: string }) => a.id === "codex",
    );
    const claudeEntry = body.agents.find(
      (a: { id: string }) => a.id === "claudecode",
    );
    expect(codexEntry?.mode).toBe("exact_quota");
    expect(codexEntry?.windows[0]?.remainingPercent).toBe(62);
    expect(claudeEntry?.mode).toBe("local_usage");
    expect(claudeEntry?.windows[0]?.turns).toBe(1);

    await page.goto("/");
    const strip = page.locator("[data-overview-status-strip]").first();
    await expect(strip).toBeVisible();
    await expect(strip.getByText(/62%/)).toBeVisible();
    await expect(strip.getByText("5h 182k")).toBeVisible();

    // Open Codex quota popover and trigger manual refresh.
    const refreshPromise = page.waitForRequest(
      (req) =>
        req.method() === "GET" &&
        new URL(req.url()).pathname === "/api/agent-quotas" &&
        new URL(req.url()).searchParams.get("refresh") === "1",
    );
    await strip.getByRole("button", { name: /Codex CLI/i }).click();
    await expect(
      page.getByRole("dialog", { name: /Codex CLI/i }),
    ).toBeVisible();
    await page.getByRole("button", { name: /立即刷新|Refresh now/i }).click();
    await refreshPromise;
    await page.keyboard.press("Escape");

    // Check queue overview and responsive viewports without horizontal overflow.
    await openSessionQueue(page);
    await expect(strip).toBeVisible();

    for (const viewport of [
      { width: 1280, height: 720 },
      { width: 768, height: 1024 },
      { width: 320, height: 568 },
    ]) {
      await page.setViewportSize(viewport);
      const fits = await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth,
      );
      expect(fits, `overflow at ${viewport.width}x${viewport.height}`).toBe(
        true,
      );
    }
  } finally {
    await rm(codexFile, { force: true });
    await rm(claudeFile, { force: true });
  }
});

test("claude hybrid session shows prompt cache countdown and persists alert subscription across chat and overview", async ({
  page,
  request,
  workDir,
}, { project }) => {
  const cfgResp = await request.post("/api/launch-configs", {
    data: {
      name: "E2E Claude Cache",
      cmd: ["claude"],
      env: {},
      chat: true,
    },
  });
  expect(cfgResp.status(), await cfgResp.text()).toBe(201);
  const { id: configId } = await cfgResp.json();

  const createResp = await request.post("/api/sessions", {
    data: {
      cwd: workDir,
      configId,
      view: "chat",
      name: "Cache E2E",
    },
  });
  expect(createResp.status(), await createResp.text()).toBe(201);
  const { session } = await createResp.json();
  const sessionId: string = session.id;

  try {
    await page.goto(`/s/${sessionId}`);
    const textbox = page.getByRole("textbox", { name: "消息", exact: true });
    await expect(textbox).toBeEditable();
    await textbox.fill("hello cache");
    await page.getByRole("button", { name: /^(发送|加入排队)$/ }).click();
    await expect(
      page.getByRole("list", { name: "对话", exact: true }),
    ).toContainText("echo: hello cache");

    // Composer displays Prompt Cache countdown and toggles subscription in popover.
    const cacheTrigger = page.getByRole("button", {
      name: /Prompt Cache|缓存/i,
    });
    await expect(cacheTrigger).toBeVisible();
    if (!project.use.isMobile) {
      await expect(cacheTrigger).toContainText(/\d+m|\d+s/);
    }

    await cacheTrigger.click();
    const dialog = page.getByRole("dialog", {
      name: /Prompt Cache|Prompt 缓存窗口/i,
    });
    await expect(dialog).toBeVisible();
    await expect(dialog).toContainText(/\d+m|\d+s/);
    const toggleBtn = dialog.locator("button[aria-pressed]");
    await expect(toggleBtn).toHaveAttribute("aria-pressed", "false");

    const toggleReq = page.waitForRequest(
      (req) =>
        req.method() === "PUT" &&
        new URL(req.url()).pathname ===
          `/api/sessions/${sessionId}/chat/cache-alert`,
    );
    await toggleBtn.click();
    const req = await toggleReq;
    expect(req.postDataJSON()).toMatchObject({ subscribed: true });
    await expect(toggleBtn).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("Escape");

    // Verify 320px phone viewport has no horizontal overflow on chat view.
    if (!project.use.isMobile) {
      await page.setViewportSize({ width: 320, height: 568 });
    }
    await expect
      .poll(() =>
        page.evaluate(
          () => document.documentElement.scrollWidth <= window.innerWidth,
        ),
      )
      .toBe(true);

    // Return to overview and confirm subscribed indicator appears on the session item.
    if (!project.use.isMobile) {
      await page.setViewportSize({ width: 1280, height: 720 });
    }
    await page.goto("/");
    await openSessionQueue(page);
    await expect(page.getByRole("link", { name: "Cache E2E" })).toContainText(
      /已订缓存提醒|Cache alert/i,
    );
  } finally {
    await request.delete(`/api/sessions/${sessionId}`).catch(() => {});
    await request.delete(`/api/launch-configs/${configId}`).catch(() => {});
  }
});
