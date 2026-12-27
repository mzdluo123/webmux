import { mkdir, mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import { basename, join } from "node:path";
import { createShell, expect, test } from "./fixtures";
import { codeReader, openCodeMenu, showFileTree } from "./code-dock";

test("recover an external file through the temporary directory", async ({
  page,
  workDir,
  server,
}) => {
  const output = await mkdtemp(join(server.env.TMPDIR, "agent-output-"));
  try {
    await writeFile(
      join(output, "result.txt"),
      "Agent result outside workspace",
    );
    await createShell(page, "Directory review", workDir);
    await page
      .getByRole("button", { name: "文件树 · Directory review" })
      .click();
    const tree = page.getByRole("region", { name: "文件树", exact: true });
    const workspace = tree.getByRole("tab", { name: "工作区", exact: true });
    const host = tree.getByRole("tab", { name: "主机目录", exact: true });
    await workspace.focus();
    await workspace.press("ArrowLeft");
    await expect(host).toBeFocused();
    await expect(workspace).toHaveAttribute("aria-selected", "true");
    await host.press("Enter");
    await expect(
      tree.getByRole("tabpanel", { name: "主机目录", exact: true }),
    ).toBeVisible();
    await tree.getByRole("button", { name: "主目录", exact: true }).click();
    const address = tree.getByRole("textbox", { name: "绝对目录路径" });
    await expect(address).toHaveValue(/\/home$/);
    await tree.getByRole("button", { name: "临时目录", exact: true }).click();
    await tree
      .getByRole("button", { name: basename(output), exact: true })
      .click();
    await expect(address).toHaveValue(output);
    await address.fill(join(output, "missing"));
    await address.press("Enter");
    await expect(tree.getByRole("alert")).toBeVisible();
    await tree.getByRole("button", { name: "result.txt", exact: true }).click();
    await expect(
      page.locator('[data-dock-panel^="reader:"]:visible'),
    ).toContainText("Agent result outside workspace");
  } finally {
    await rm(output, { recursive: true, force: true });
  }
});

test("host menus use the external origin and expose only read actions", async ({
  page,
  workDir,
  server,
}, info) => {
  const output = await mkdtemp(join(server.env.TMPDIR, "menu-"));
  try {
    const name = "result 1.txt";
    const folder = join(output, "reports");
    await mkdir(folder);
    const path = join(folder, name);
    await writeFile(path, "External result");
    await writeFile(join(workDir, name), "Workspace result");
    await createShell(page, "Host actions", workDir);
    const tree = await showFileTree(page);
    await tree.getByRole("tab", { name: "主机目录" }).click();
    const address = tree.getByRole("textbox", { name: "绝对目录路径" });
    await address.fill(output);
    await address.press("Enter");
    const row = tree.getByRole("button", { name, exact: true });
    const mobile = !!info.project.use.isMobile;
    const menuFor = (entry: string) =>
      page.getByRole(mobile ? "dialog" : "menu", {
        name: mobile ? entry : `文件操作 ${entry}`,
        exact: true,
      });
    const directory = menuFor("reports");
    await tree.getByRole("button", { name: "文件操作 reports" }).click();
    await expect(directory.getByText("复制路径")).toBeVisible();
    await expect(directory.getByText(/下载|上传|新建|删除/)).toHaveCount(0);
    await directory.getByText("打开", { exact: true }).click();
    await expect(address).toHaveValue(folder);
    await expect(directory).toBeHidden();
    const menu = menuFor(name);
    const action = (label: string) =>
      menu.getByRole(mobile ? "button" : "menuitem", {
        name: label,
        exact: true,
      });
    const show = async () => {
      await expect(menu).toBeHidden();
      if (mobile)
        await tree.getByRole("button", { name: `文件操作 ${name}` }).tap();
      else await row.click({ button: "right" });
    };
    await page
      .context()
      .grantPermissions(["clipboard-read", "clipboard-write"]);
    await show();
    await expect(action("打开")).toBeVisible();
    await expect(menu.getByText(/重命名|删除|剪切|粘贴|上传/)).toHaveCount(0);
    await action("复制路径").click();
    await expect
      .poll(() => page.evaluate(() => navigator.clipboard.readText()))
      .toBe(path);
    await show();
    const incoming = page.waitForEvent("download");
    await action("下载").click();
    const download = await incoming;
    expect(download.suggestedFilename()).toBe(name);
    expect(await readFile(await download.path(), "utf8")).toBe(
      "External result",
    );
    await show();
    await action(mobile ? "打开" : "在右侧打开").click();
    await expect(codeReader(page)).toContainText("External result");
  } finally {
    await rm(output, { recursive: true, force: true });
  }
});

test("a workspace directory link leaves the host directory", async ({
  page,
  workDir,
  server,
}) => {
  await mkdir(join(workDir, "docs"));
  await writeFile(join(workDir, "docs/guide.txt"), "Workspace guide");
  const external = await mkdtemp(join(server.env.TMPDIR, "directory-link-"));
  try {
    await writeFile(
      join(external, "link.md"),
      `[工作区指南](<${join(workDir, "docs")}>)`,
    );
    await createShell(page, "Directory link", workDir);
    const tree = await showFileTree(page);
    await tree.getByRole("tab", { name: "主机目录", exact: true }).click();
    const address = tree.getByRole("textbox", { name: "绝对目录路径" });
    await address.fill(external);
    await address.press("Enter");
    await tree.getByRole("button", { name: "link.md", exact: true }).click();
    await openCodeMenu(codeReader(page));
    await page
      .getByRole("menuitem", { name: "预览 Markdown", exact: true })
      .click();
    await codeReader(page)
      .getByRole("region", { name: "Markdown 预览" })
      .getByText("工作区指南", { exact: true })
      .click();

    await expect(
      tree.getByRole("tab", { name: "工作区", exact: true }),
    ).toHaveAttribute("aria-selected", "true");
    await expect(
      tree.getByRole("button", { name: "guide.txt", exact: true }),
    ).toBeVisible();
  } finally {
    await rm(external, { recursive: true, force: true });
  }
});

test("pagination reloads the first page after a host directory changes", async ({
  page,
  workDir,
  server,
}) => {
  const external = await mkdtemp(join(server.env.TMPDIR, "directory-page-"));
  try {
    await Promise.all(
      Array.from({ length: 201 }, (_, i) =>
        writeFile(join(external, `file-${String(i).padStart(3, "0")}.txt`), ""),
      ),
    );
    await createShell(page, "Directory pagination", workDir);
    const tree = await showFileTree(page);
    await tree.getByRole("tab", { name: "主机目录", exact: true }).click();
    const address = tree.getByRole("textbox", { name: "绝对目录路径" });
    await address.fill(external);
    await address.press("Enter");
    const next = tree.getByRole("button", { name: "下一页", exact: true });
    await expect(next).toBeVisible();
    await writeFile(join(external, "000-new.txt"), "");

    await next.click();
    await expect(
      tree.getByRole("button", { name: "000-new.txt", exact: true }),
    ).toBeVisible();
    await next.click();
    await expect(
      tree.getByRole("button", { name: "file-200.txt", exact: true }),
    ).toBeVisible();
    await expect(next).toHaveCount(0);
  } finally {
    await rm(external, { recursive: true, force: true });
  }
});
