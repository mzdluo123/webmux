import {
  expect,
  expectSessionInputSide,
  expectTerminalLine,
  selectSessionInputSide,
  workspaceLayoutTest as test,
} from "./fixtures";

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
