import { mkdir, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import {
  expect,
  openSessionQueue,
  revealSidebar,
  selectSessionInputSide,
  test,
} from "./fixtures";

test("secondary host status menu shows offline agent quotas on demand with refresh and fits narrow viewports", async ({
  page,
  request,
  server,
}, { project }) => {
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
    // Usage is hidden from the primary overview surface to avoid clutter.
    await expect(page.locator("[data-agent-quota-details]")).toHaveCount(0);

    // Open the secondary host status popover from the sidebar footer.
    if (project.use.isMobile) {
      await revealSidebar(page);
    }
    const hostBtn = page.getByRole("button", { name: /查看主机状态/ });
    await expect(hostBtn).toBeVisible();
    await hostBtn.click();

    const dialog = page.getByRole("dialog", { name: /主机状态详情/ });
    await expect(dialog).toBeVisible();
    const codexCard = dialog.locator('[data-agent-quota-card="codex"]');
    const claudeCard = dialog.locator('[data-agent-quota-card="claudecode"]');
    await expect(codexCard).toContainText(/Codex CLI/);
    await expect(codexCard).toContainText(/剩余 62%/);
    await expect(claudeCard).toContainText(/Claude Code/);
    await expect(claudeCard).toContainText(/182k tokens/);

    // Trigger manual refresh inside the secondary popover.
    const refreshPromise = page.waitForRequest(
      (req) =>
        req.method() === "GET" &&
        new URL(req.url()).pathname === "/api/agent-quotas" &&
        new URL(req.url()).searchParams.get("refresh") === "1",
    );
    await dialog.getByRole("button", { name: /立即刷新|Refresh now/i }).click();
    await refreshPromise;
    await page.keyboard.press("Escape");

    // Check responsive viewports without horizontal overflow.
    if (!project.use.isMobile) {
      for (const viewport of [
        { width: 1280, height: 900 },
        { width: 768, height: 800 },
        { width: 320, height: 568 },
      ]) {
        await page.setViewportSize(viewport);
        await expect
          .poll(() =>
            page.evaluate(
              () => document.documentElement.scrollWidth <= window.innerWidth,
            ),
          )
          .toBe(true);
      }
    }
  } finally {
    await rm(codexFile, { force: true });
    await rm(claudeFile, { force: true });
  }
});

test("claude hybrid session supports prompt cache alert toggle in chat, terminal secondary menu, and overview", async ({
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
      name: /^Prompt 缓存窗口|Prompt Cache/i,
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

    // Switch to Terminal mode and verify Prompt Cache alert toggle is exposed in the terminal secondary menu.
    await selectSessionInputSide(page, "terminal");
    await expect(page.locator(".xterm")).toBeVisible();
    await page.getByRole("button", { name: /终端菜单/ }).click();
    await expect(
      page.getByRole("menuitem", { name: /取消缓存过期前提醒/ }),
    ).toBeVisible();
    await page.keyboard.press("Escape");

    // Verify 320px phone viewport has no horizontal overflow.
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
    const idleToggle = page.getByRole("button", { name: /^空闲/ });
    if (await idleToggle.isVisible()) {
      await idleToggle.click();
    }
    await expect(page.getByRole("link", { name: "Cache E2E" })).toContainText(
      /已订缓存提醒|Cache alert/i,
    );
  } finally {
    await request.delete(`/api/sessions/${sessionId}`).catch(() => {});
    await request.delete(`/api/launch-configs/${configId}`).catch(() => {});
  }
});
