import {
  expect,
  expectConnected,
  expectTerminalLine,
  openSessionSwitcher,
  test,
} from "./fixtures";

test.describe("session switch LRU cache", () => {
  test.skip(({ isMobile }) => isMobile, "desktop session switch cache");

  test("reuses mounted session pages across switches and absorbs background output", async ({
    page,
    request,
    workDir,
  }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    const create = async (name: string, cmd: string[]) => {
      const res = await request.post("/api/sessions", {
        data: { cmd, name, cwd: workDir },
      });
      expect(res.status(), await res.text()).toBe(201);
      return (await res.json()).session.id as string;
    };

    const idA = await create("CacheA", [
      "/bin/sh",
      "-c",
      "printf 'ALPHA_INITIAL\\n'; sleep 2; printf 'ALPHA_BACKGROUND\\n'; sleep 600",
    ]);
    const idB = await create("CacheB", [
      "/bin/sh",
      "-c",
      "printf 'BETA_READY\\n'; sleep 600",
    ]);

    let wsCountA = 0;
    page.on("websocket", (ws) => {
      if (ws.url().includes(`/ws/s/${idA}`)) wsCountA += 1;
    });

    await page.goto(`/s/${idA}`);
    await expectConnected(page);
    await expect(
      page.locator(".terminal-page:not([data-cache-hidden='true'])"),
    ).toContainText("ALPHA_INITIAL");
    expect(wsCountA).toBe(1);

    const current = page.locator('.terminal-page[role="main"]');
    const first = await current.elementHandle();
    const scroll = await current.evaluate((node) => node.scrollTop);
    // Switch to session B via the session switcher.
    await openSessionSwitcher(page);
    await page.getByRole("option", { name: /CacheB/ }).click();
    await expect(page).toHaveURL(new RegExp(`/s/${idB}$`));
    await expect(
      page.locator(".terminal-page:not([data-cache-hidden='true'])"),
    ).toContainText("BETA_READY");

    // Session A remains mounted in the background cache and is hidden/inert.
    await expect(
      page.locator(".terminal-page[data-cache-hidden='true']"),
    ).toHaveCount(1);

    // Wait for session A to emit background output while B is active.
    await page.waitForTimeout(2500);
    await expect(page).toHaveTitle(/CacheB/);

    // Switch back to A: reuses existing WS connection and already has output.
    await openSessionSwitcher(page);
    await page.getByRole("option", { name: /CacheA/ }).click();
    await expect(page).toHaveURL(new RegExp(`/s/${idA}$`));
    await expect(
      page.locator(".terminal-page:not([data-cache-hidden='true'])"),
    ).toContainText("ALPHA_BACKGROUND");
    expect(wsCountA).toBe(1);
    await expect(page).toHaveTitle(/CacheA/);
    await page.goBack();
    await expectTerminalLine(current, "BETA_READY");
    await page.goForward();
    await expectTerminalLine(current, "ALPHA_BACKGROUND");
    await page.evaluate(() => {
      const home = document.createElement("a");
      home.href = "/";
      document.body.append(home);
      home.click();
      home.remove();
    });
    await expect(page).toHaveURL(/\/$/);
    await expect(current).toHaveCount(0);
    await page.goBack();
    await expectTerminalLine(current, "ALPHA_BACKGROUND");
    expect(
      await current.evaluate((node, original) => node === original, first),
    ).toBe(true);
    expect(await current.evaluate((node) => node.scrollTop)).toBe(scroll);
    expect(wsCountA).toBe(1);
  });
});

test("restores the route session when all cached pages are hidden", async ({
  page,
  request,
  workDir,
}) => {
  const create = async (name: string) => {
    const response = await request.post("/api/sessions", {
      data: {
        name,
        cwd: workDir,
        cmd: ["/bin/sh", "-c", "echo " + name + "; sleep 600"],
      },
    });
    expect(response.status()).toBe(201);
    return (await response.json()).session.id as string;
  };
  const a = await create("Alpha");
  const b = await create("Beta");
  const active = page.locator('.terminal-page[role="main"]');
  await page.goto("/s/" + a);
  await expectTerminalLine(active, "Alpha");
  await page.evaluate((id) => {
    const link = document.createElement("a");
    link.href = "/s/" + id;
    document.body.append(link);
    link.click();
    link.remove();
  }, b);
  await expectTerminalLine(active, "Beta");
  const background = await page
    .locator(".terminal-page[data-cache-hidden]")
    .elementHandle();
  // Recreate the observed cache state without removing the session from the server.
  await active.evaluate((node) => {
    node.setAttribute("data-cache-hidden", "true");
    node.removeAttribute("role");
    node.setAttribute("aria-hidden", "true");
    node.setAttribute("inert", "");
  });
  await expect(active.locator(".session-toolbar")).toBeVisible();
  await expectTerminalLine(active, "Beta");
  expect(await background?.evaluate((node) => node.isConnected)).toBe(true);
  await page.evaluate((id) => {
    history.replaceState(null, "", "/s/" + id);
    window.dispatchEvent(
      new PageTransitionEvent("pageshow", { persisted: true }),
    );
  }, a);
  await expectTerminalLine(active, "Alpha");
  await expect(page.locator(".terminal-page")).toHaveCount(2);
});

test("bounds automatic recovery and offers manual retry", async ({
  page,
  request,
  workDir,
}) => {
  const res = await request.post("/api/sessions", {
    data: { cmd: ["/bin/sh", "-c", "echo recovered; sleep 600"], cwd: workDir },
  });
  const id = (await res.json()).session.id;
  await page.goto("/s/" + id);
  const active = page.locator('.terminal-page[role="main"]');
  for (let i = 0; i < 2; i++) {
    await expectTerminalLine(active, "recovered");
    await active.evaluate((node) => {
      node.setAttribute("data-cache-hidden", "true");
      node.removeAttribute("role");
      node.setAttribute("inert", "");
    });
  }
  const retry = page.getByRole("button", { name: "重试", exact: true });
  await expect(retry).toBeVisible();
  await retry.click();
  await expectTerminalLine(active, "recovered");
});

test("a failed session chunk stays retryable after another failure", async ({
  page,
  request,
  workDir,
}) => {
  const res = await request.post("/api/sessions", {
    data: { cmd: ["/bin/sh", "-c", "echo original; sleep 600"], cwd: workDir },
  });
  const id = (await res.json()).session.id;
  const chunk = "**/_app/immutable/chunks/Terminal-*.js";
  await page.route(chunk, (route) => route.abort());
  await page.goto("/s/" + id);
  const retry = page.getByRole("button", { name: "重试", exact: true });
  await expect(retry).toBeVisible();
  await Promise.all([page.waitForEvent("load"), retry.click()]);
  await expect(retry).toBeVisible();
  await page.unroute(chunk);
  await retry.click();
  await expectTerminalLine(
    page.locator('.terminal-page[role="main"]'),
    "original",
  );
});
