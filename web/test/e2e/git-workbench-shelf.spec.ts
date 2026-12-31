import { execFileSync } from "node:child_process";
import { access, mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./fixtures";

function git(root: string, ...args: string[]): string {
  return execFileSync("git", ["-C", root, ...args]).toString();
}

function service(host: string, mode: string): string {
  return [
    `export const host = '${host}';`,
    ...Array.from({ length: 14 }, (_, line) => `export const keep${line} = 0;`),
    `export const mode = '${mode}';`,
    "",
  ].join("\n");
}

async function openCommit(
  page: Page,
  request: APIRequestContext,
  workDir: string,
  slug: string,
) {
  const root = join(workDir, slug);
  await mkdir(root, { recursive: true });
  git(root, "init", "-b", "main");
  git(root, "config", "user.name", "Alice Author");
  git(root, "config", "user.email", "alice@example.invalid");
  await writeFile(join(root, "service.ts"), service("localhost", "dev"));
  await writeFile(join(root, "README.md"), "readme\n");
  git(root, "add", ".");
  git(root, "commit", "-m", "feat: seed");
  await writeFile(join(root, "service.ts"), service("0.0.0.0", "prod"));
  await writeFile(join(root, "note.txt"), "untracked note\n");

  const response = await request.post("/api/repositories", {
    data: { path: root },
  });
  expect(response.status(), await response.text()).toBe(201);
  const repo = await response.json();
  await page.goto(
    `/git/${repo.id}/worktrees/${repo.worktrees[0].id}?view=commit`,
  );
  await expect(page.getByTestId("git-workbench-topbar")).toBeVisible();
  return root;
}

async function noHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
}

async function pick(page: Page, ...paths: string[]) {
  for (const path of paths)
    await page
      .getByRole("checkbox", { name: `选择未暂存条目 ${path}` })
      .click();
}

async function openShelfEntry(page: Page, name: string) {
  await page.getByTestId("git-mode-tab-shelf").click();
  await page.locator(`[data-shelf-row="${name}"]`).click();
}

async function confirmPatch(page: Page) {
  const confirm = page.getByTestId("git-patch-dialog-confirm");
  await expect(confirm).toBeEnabled();
  await noHorizontalOverflow(page);
  await confirm.click();
  await expect(confirm).toHaveCount(0);
}

test("shelves tracked and untracked files outside git stash, takes them back and deletes the entry (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const root = await openCommit(page, request, workDir, "shelf-files");
  await pick(page, "service.ts", "note.txt");
  await noHorizontalOverflow(page);
  await page.getByTestId("git-batch-shelve-btn").click();
  await page.getByLabel("条目名称").fill("端口调整");
  await confirmPatch(page);
  expect(git(root, "status", "--porcelain")).toBe("");
  expect(git(root, "stash", "list")).toBe("");

  await openShelfEntry(page, "端口调整");
  await page.locator('[data-shelf-file="service.ts"]').click();
  await expect(page.getByTestId("git-shelf-pane")).toContainText("0.0.0.0");
  await noHorizontalOverflow(page);
  const back = page
    .getByTestId("git-shelf-pane")
    .getByRole("button", { name: "返回", exact: true });
  if (await back.isVisible()) await back.click();

  await page.getByRole("button", { name: "取回…" }).click();
  await page.getByRole("checkbox", { name: /取回后仍保留条目/ }).click();
  await confirmPatch(page);
  expect(await readFile(join(root, "service.ts"), "utf8")).toBe(
    service("0.0.0.0", "prod"),
  );
  expect(git(root, "status", "--porcelain")).toBe(
    " M service.ts\n?? note.txt\n",
  );

  // Files that come back must not still be selected for the next batch action.
  await page.getByTestId("git-mode-tab-commit").click();
  await expect(
    page.getByRole("checkbox", { name: "选择未暂存条目 service.ts" }),
  ).not.toBeChecked();
  await page.getByTestId("git-mode-tab-shelf").click();
  await page.getByRole("button", { name: "删除条目…" }).click();
  await page.getByTestId("git-shelf-delete-confirm").click();
  await expect(page.getByText("搁置架是空的")).toBeVisible();
  expect(git(root, "status", "--porcelain")).toBe(
    " M service.ts\n?? note.txt\n",
  );
});

test("shelves one hunk and keeps the entry when taking it back would conflict (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const root = await openCommit(page, request, workDir, "shelf-hunk");
  await page
    .locator('[data-change-section="unstaged"] [data-working-change-row]')
    .click();
  await page.getByTestId("git-hunk-shelve-btn").first().click();
  await page.getByLabel("条目名称").fill("仅主机");
  await confirmPatch(page);
  expect(await readFile(join(root, "service.ts"), "utf8")).toBe(
    service("localhost", "prod"),
  );

  const conflicting = service("example.test", "prod");
  await writeFile(join(root, "service.ts"), conflicting);
  await openShelfEntry(page, "仅主机");
  await page.getByRole("button", { name: "取回…" }).click();
  const dialog = page.getByTestId("git-patch-dialog-unshelve");
  await expect(dialog).toContainText("service.ts");
  await expect(dialog.getByRole("alert").first()).toBeVisible();
  await expect(page.getByTestId("git-patch-dialog-confirm")).toBeDisabled();
  await dialog.getByRole("button", { name: "取消" }).click();
  expect(await readFile(join(root, "service.ts"), "utf8")).toBe(conflicting);
  await expect(page.locator('[data-shelf-row="仅主机"]')).toHaveCount(1);
});

test("exports a patch git accepts and imports it into the worktree and index (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const root = await openCommit(page, request, workDir, "patch-files");
  await pick(page, "service.ts", "note.txt");
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "所选文件的更多操作" }).click();
  await page.getByRole("menuitem", { name: "导出补丁" }).click();
  const download = await downloading;
  expect(download.suggestedFilename()).toMatch(/\.patch$/);
  const patch = join(workDir, "exported.patch");
  await download.saveAs(patch);

  git(root, "checkout", "--", "service.ts");
  git(root, "clean", "-f", "note.txt");
  git(root, "apply", "--check", patch);

  await page.getByTestId("git-mode-tab-shelf").click();
  await page.getByRole("button", { name: "导入补丁…" }).click();
  const dialog = page.getByTestId("git-patch-dialog-import");
  await dialog
    .getByLabel("或粘贴补丁内容")
    .fill(
      "diff --git a/../out.txt b/../out.txt\nnew file mode 100644\n--- /dev/null\n+++ b/../out.txt\n@@ -0,0 +1 @@\n+x\n",
    );
  await dialog.getByRole("button", { name: "检查补丁" }).click();
  await expect(dialog.getByRole("alert").first()).toBeVisible();
  await expect(page.getByTestId("git-patch-dialog-confirm")).toBeDisabled();

  await dialog.locator('input[type="file"]').setInputFiles(patch);
  await expect(dialog.getByText("note.txt")).toBeVisible();
  await dialog.getByRole("checkbox", { name: /同时暂存这些修改/ }).click();
  await confirmPatch(page);
  expect(git(root, "status", "--porcelain")).toBe(
    "A  note.txt\nM  service.ts\n",
  );
  await expect(access(join(workDir, "out.txt"))).rejects.toThrow();
  // Staged here, so the list must not blame a terminal for it.
  await page.getByTestId("git-mode-tab-commit").click();
  const staged = page.locator('[data-change-section="staged"]');
  await expect(staged).toContainText("service.ts");
  await expect(staged).not.toContainText("CLI 预暂存");
});

test("groups changes by changelist without narrowing what a commit contains (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const root = await openCommit(page, request, workDir, "changelists");
  await page.getByRole("button", { name: "文件操作 service.ts" }).click();
  await page.getByRole("menuitem", { name: "移到变更集…" }).click();
  await page.getByLabel("变更集名称").fill("网络");
  await page.getByTestId("git-changelist-confirm").click();

  const list = page.getByRole("listbox", { name: "工作树变更条目" });
  const section = page.locator('[data-change-section^="list:"]');
  await expect(section).toHaveCount(2);
  await expect(section.first()).toContainText("网络");
  await expect(section.first()).toContainText("service.ts");
  await expect(section.last()).toContainText("note.txt");
  await noHorizontalOverflow(page);

  await page.getByRole("button", { name: "暂存文件 service.ts" }).click();
  await page.getByRole("button", { name: "暂存文件 note.txt" }).click();
  await expect(page.getByTestId("git-changelist-notice")).toContainText(
    "已暂存的 2 项修改分布在 2 个分组中",
  );
  await page.getByRole("textbox", { name: "提交说明标题" }).fill("feat: 全部");
  await page.getByRole("button", { name: "提交预览…" }).click();
  await page.getByRole("button", { name: "确认本地提交" }).click();
  await expect
    .poll(() => git(root, "show", "--name-only", "--format=%s"))
    .toBe("feat: 全部\n\nnote.txt\nservice.ts\n");

  // The grouping outlives the page and the commit; a new change of the same
  // path lands in the same list, and can be moved out of it.
  await writeFile(join(root, "service.ts"), service("0.0.0.0", "staging"));
  await page.reload();
  await expect(section.first()).toContainText("service.ts");
  await page.getByRole("button", { name: "文件操作 service.ts" }).click();
  await page.getByRole("menuitem", { name: "移到变更集…" }).click();
  await page
    .getByTestId("git-changelist-move-dialog")
    .getByRole("button", { name: "未分组" })
    .click();
  await expect(section.last()).toContainText("service.ts");

  await page.getByRole("button", { name: "变更集操作：网络" }).click();
  await page.getByRole("menuitem", { name: "删除变更集…" }).click();
  await page.getByTestId("git-changelist-confirm").click();
  await expect(list.getByText("网络")).toHaveCount(0);
  expect(git(root, "status", "--porcelain")).toBe(" M service.ts\n");
});
