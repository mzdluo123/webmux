import {
  expect,
  expectSessionInputSide,
  expectTerminalLine,
  openSessionSwitcher,
  selectSessionInputSide,
  workspaceLayoutTest as test,
} from "./fixtures";

test("switching between enhanced chats keeps each live transcript and input separate", async ({
  page,
  request,
  workDir,
}) => {
  const config = await request.post("/api/launch-configs", {
    data: {
      name: "Cached Tern",
      cmd: ["omp"],
      env: { FAKEAGENT_TSP: "1" },
      chat: true,
      ternChat: true,
    },
  });
  expect(config.status(), await config.text()).toBe(201);
  const { id: configId } = await config.json();
  async function create(name: string) {
    const res = await request.post("/api/sessions", {
      data: { configId, cwd: workDir, name },
    });
    expect(res.status(), await res.text()).toBe(201);
    return (await res.json()).session.id;
  }
  const a = await create("Tern Alpha");
  const b = await create("Tern Beta");
  const active = page.locator('.terminal-page[role="main"]');
  const run = active.getByRole("button", { name: "Run sample" });
  const answer = active.getByText("echo: webmux-tern", { exact: true });
  await page.goto(`/s/${a}`);
  await run.click();
  await expect(answer).toBeVisible();
  const original = await answer.elementHandle();
  const picker = await openSessionSwitcher(page);
  await picker.getByRole("option", { name: /Tern Beta/ }).click();
  await expect(page).toHaveURL(new RegExp(`/s/${b}$`));
  await expect(run).toBeEnabled();
  await expect(answer).not.toBeAttached();
  await page.goBack();
  await expect(answer).toBeVisible();
  const reused = await answer.evaluate((node, old) => node === old, original);
  expect(reused).toBe(true);
  await page.goForward();
  await expect(run).toBeEnabled();
  await run.click();
  await expect(answer).toBeVisible();
});

test("a quick command takes over an observed enhanced chat and waits for Enter", async ({
  page,
  request,
  workDir,
}, testInfo) => {
  test.skip(testInfo.project.use.isMobile, "Types on a physical keyboard");
  await page.goto("/");
  const initial = await (await request.get("/api/settings")).json();
  const saved = await request.patch("/api/settings", {
    data: {
      baseRevision: initial.revision,
      changes: {
        quickCommands: [
          { id: "a", name: "Greet", command: "from-quick", enter: true },
        ],
      },
    },
  });
  expect(saved.ok(), await saved.text()).toBe(true);
  const config = await request.post("/api/launch-configs", {
    data: {
      name: "Observed Tern",
      cmd: ["omp"],
      env: { FAKEAGENT_TSP: "1" },
      chat: true,
      ternChat: true,
    },
  });
  expect(config.status(), await config.text()).toBe(201);
  const created = await request.post("/api/sessions", {
    data: { configId: (await config.json()).id, cwd: workDir },
  });
  expect(created.status(), await created.text()).toBe(201);
  const { session } = await created.json();
  await page.goto(`/s/${session.id}`);
  await expect(page.getByRole("button", { name: "Run sample" })).toBeEnabled();

  const other = await page.context().newPage();
  await other.goto(`/s/${session.id}`);
  const run = other.getByRole("button", { name: "Run sample" });
  const claim = other.getByRole("button", { name: "接管控制", exact: true });
  await expect(claim).toBeVisible();
  await expect(run).toBeDisabled();
  await other.getByRole("button", { name: "快捷指令", exact: true }).click();
  await other.getByRole("menuitem", { name: /from-quick/ }).click();
  await expect(claim).toBeHidden();
  await expect(run).toBeEnabled();
  await expect(other.locator(".xterm-helper-textarea")).toBeFocused();
  const answer = other.getByText("echo: from-quick", { exact: true });
  await expect(answer).toBeHidden();
  await other.keyboard.press("Enter");
  await expect(answer).toBeVisible();
  await other.close();
});

test("enhanced chat reattaches and resumes the same conversation in both modes", async ({
  page,
  request,
  workDir,
  server,
}) => {
  await page.goto("/settings#launch-configs");
  await page
    .locator("#launch-configs")
    .getByRole("button", { name: "新建启动配置", exact: true })
    .first()
    .click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("名称", { exact: true }).fill("Tern interactive");
  await dialog.getByLabel("启动命令", { exact: true }).fill("omp");
  await dialog.getByLabel(/^混合模式/).check();
  await dialog.getByLabel(/增强聊天/).check();
  await dialog
    .getByRole("button", { name: "添加环境变量", exact: true })
    .click();
  await dialog.getByLabel("变量名 1", { exact: true }).fill("FAKEAGENT_TSP");
  await dialog.getByLabel("变量值 1", { exact: true }).fill("1");
  const saved = page.waitForResponse(
    (response) =>
      response.url().endsWith("/api/launch-configs") &&
      response.request().method() === "POST",
  );
  await dialog.getByRole("button", { name: "保存", exact: true }).click();
  const config = await (await saved).json();
  expect(config.ternChat).toBe(true);
  const created = await request.post("/api/sessions", {
    data: { configId: config.id, cwd: workDir },
  });
  expect(created.status(), await created.text()).toBe(201);
  const { session } = await created.json();
  expect(session.view).toBe("chat");
  await page.goto(`/s/${session.id}`);
  const run = page.getByRole("button", { name: "Run sample", exact: true });
  await run.click();
  const answer = page.getByText("echo: webmux-tern", { exact: true });
  await expect(answer).toBeVisible();
  await page.reload();
  await expect(answer).toBeVisible();
  const info = async () =>
    (await request.get(`/api/sessions/${session.id}`)).json();
  const first = await info();
  expect(first.agent.sessionId).toBeTruthy();
  await selectSessionInputSide(page, "terminal");
  await expectTerminalLine(page, "< echo: webmux-tern");
  await expectSessionInputSide(page, "terminal");
  const terminal = await info();
  expect(terminal.generation).not.toEqual(first.generation);
  expect(terminal.agent.sessionId).toEqual(first.agent.sessionId);
  await selectSessionInputSide(page, "chat");
  await expect(answer).toBeVisible();
  await expectSessionInputSide(page, "chat");
  const restored = await info();
  expect(restored.generation).not.toEqual(terminal.generation);
  expect(restored.agent.sessionId).toEqual(first.agent.sessionId);

  await page.goto("/");
  await server.restart();
  await page.goto(`/s/${session.id}`);
  await expect(answer).toBeVisible();
  const resumed = await info();
  expect(resumed.view).toBe("chat");
  expect(resumed.generation).not.toEqual(restored.generation);
  expect(resumed.agent.sessionId).toEqual(first.agent.sessionId);
});
