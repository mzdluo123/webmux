import { randomUUID } from "node:crypto";
import {
  workspaceLayoutTest as test,
  expect,
  expectConnected,
  expectTerminalLine,
  openSessionLink,
  runCommand,
  backToList,
} from "./fixtures";
import { startE2EServer } from "./server.mjs";

test("session links open the terminal in this tab without reloading", async ({
  page,
  request,
  workDir,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const name = `Same tab ${randomUUID().slice(0, 8)}`;
  const created = await request.post("/api/sessions", {
    data: {
      cwd: workDir,
      cmd: ["/bin/bash", "--noprofile", "--norc", "-i"],
      name,
    },
  });
  expect(created.status()).toBe(201);
  const { id } = (await created.json()).session;

  await page.goto("/");
  const timeOrigin = await page.evaluate(() => performance.timeOrigin);
  const pages = page.context().pages().length;
  await openSessionLink(page, name);

  expect(new URL(page.url()).pathname).toBe(`/s/${id}`);
  expect(page.context().pages()).toHaveLength(pages);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
  await expectConnected(page);
  await expect(page.locator(".restore-overlay")).toBeHidden();
  await expectTerminalLine(page, "webmux-e2e$");
  await runCommand(page, "printf '\\n%s%s\\n' 'same-tab-' 'live-output'");
  await expectTerminalLine(page, "same-tab-live-output");
  await backToList(page);
  await expect(page).toHaveURL(/\/$/);
  const row = page.locator(`[data-session-id="${id}"]`);
  await expect(row.getByLabel("终端输出预览")).toContainText(
    "same-tab-live-output",
  );
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
  expect(errors).toEqual([]);
});

test("settings links navigate within the app without reloading the document", async ({
  page,
}) => {
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));

  await page.goto("/settings");
  const timeOrigin = await page.evaluate(() => performance.timeOrigin);

  await page.getByRole("link", { name: "返回工作区" }).click();
  await expect(page).toHaveURL(/\/$/);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);

  await page.goBack();
  await expect(page).toHaveURL(/\/settings$/);
  await page.locator("a.brand").click();
  await expect(page).toHaveURL(/\/$/);
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
  expect(errors).toEqual([]);
});

test("Home Screen session links keep authenticated navigation inside the app", async ({
  page,
}) => {
  const token = `session-links-${randomUUID()}`;
  const server = await startE2EServer({ token });
  try {
    const created = await page.request.post(`${server.baseURL}/api/sessions`, {
      headers: { Authorization: `Bearer ${token}` },
      data: {
        cwd: server.workDir,
        cmd: ["/bin/bash", "--noprofile", "--norc", "-i"],
        name: "Home Screen shell",
      },
    });
    expect(created.status()).toBe(201);
    const { id } = (await created.json()).session;
    // Emulate only the display-mode capability; routing, storage, authentication
    // and the PTY connection remain real.
    await page.addInitScript(() => {
      const matchMedia = window.matchMedia.bind(window);
      window.matchMedia = (query) => {
        const result = matchMedia(query);
        if (query === "(display-mode: standalone)")
          Object.defineProperty(result, "matches", { value: true });
        return result;
      };
    });
    await page.goto(`${server.baseURL}/#token=${token}`);
    const link = page.getByRole("link", {
      name: "Home Screen shell",
      exact: true,
    });
    await expect(link).toBeVisible();
    const timeOrigin = await page.evaluate(() => performance.timeOrigin);
    const pages = page.context().pages().length;
    await link.click();
    await expect(page).toHaveURL(`${server.baseURL}/s/${id}`);
    await expectConnected(page);
    await expect(page.locator(".restore-overlay")).toBeHidden();
    await expectTerminalLine(page, "webmux-e2e$");
    await runCommand(
      page,
      "printf '\\n%s%s\\n' 'home-screen-' 'authenticated'",
    );
    await expectTerminalLine(page, "home-screen-authenticated");
    expect(page.context().pages()).toHaveLength(pages);
    expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
    expect(
      await page.evaluate(() => localStorage.getItem("webmux.token")),
    ).toBe(token);
    await backToList(page);
    await expect(page).toHaveURL(`${server.baseURL}/`);
    await expect(link).toBeVisible();
    expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);
  } finally {
    await page.goto("about:blank");
    await server.close();
  }
});

test("Kit commits a link once and leaves browser-only links alone", async ({
  page,
}) => {
  await page.goto("/settings");
  await expect(page.getByRole("link", { name: "返回工作区" })).toBeVisible();
  const initial = await page.evaluate(() => {
    const events = { pops: 0, commits: 0 };
    Object.assign(window, { navigationCounts: events });
    window.addEventListener("popstate", () => events.pops++);
    window.addEventListener("webmux:navigated", () => events.commits++);
    const results: boolean[] = [];
    function check(
      href: string,
      options: MouseEventInit = {},
      attribute?: string,
    ) {
      const a = document.createElement("a");
      a.href = href;
      if (attribute) a.setAttribute(attribute, "_blank");
      document.querySelector("#app")!.append(a);
      window.addEventListener(
        "click",
        (e) => {
          results.push(e.defaultPrevented);
          e.preventDefault();
        },
        { once: true },
      );
      a.dispatchEvent(
        new MouseEvent("click", {
          bubbles: true,
          cancelable: true,
          ...options,
        }),
      );
      a.remove();
    }
    check("/", { ctrlKey: true });
    check("/", { metaKey: true });
    check("/", {}, "download");
    check("/", {}, "target");
    check("https://example.invalid/");
    return { results, length: history.length };
  });
  expect(initial.results).toEqual([false, false, false, false, false]);
  await page.getByRole("link", { name: "返回工作区" }).click();
  await expect(page).toHaveURL(/\/$/);
  const counts = () =>
    page.evaluate(() => ({
      ...(
        window as Window & {
          navigationCounts?: { pops: number; commits: number };
        }
      ).navigationCounts,
      length: history.length,
    }));
  await expect
    .poll(counts)
    .toEqual({ pops: 0, commits: 1, length: initial.length + 1 });
  await page.goBack();
  await expect
    .poll(counts)
    .toEqual({ pops: 1, commits: 2, length: initial.length + 1 });
});

test("legacy remote settings retain source and fragment in one entry", async ({
  page,
}) => {
  await page.goto("/");
  await page.goto("/h/wsl/settings?session=abcd2345#quick-commands");
  await expect(page).toHaveURL(
    /\/settings\?session=abcd2345&host=wsl#quick-commands$/,
  );
  await page.goBack();
  await expect(page).toHaveURL(/\/$/);
});
