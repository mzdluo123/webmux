import { mkdir, mkdtemp, writeFile, rm } from "node:fs/promises";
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
