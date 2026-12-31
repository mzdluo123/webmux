import { execFileSync } from "node:child_process";
import { access, mkdir, readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { APIRequestContext, Page } from "@playwright/test";
import { expect, test } from "./fixtures";

const identity = {
  GIT_AUTHOR_NAME: "Alice Author",
  GIT_AUTHOR_EMAIL: "alice@example.invalid",
  GIT_COMMITTER_NAME: "Alice Author",
  GIT_COMMITTER_EMAIL: "alice@example.invalid",
};

function git(root: string, ...args: string[]): string {
  return execFileSync("git", ["-C", root, ...args], {
    env: { ...process.env, ...identity },
  })
    .toString()
    .trim();
}

function runRecovery(root: string, command: string) {
  execFileSync("sh", ["-c", command], {
    cwd: root,
    env: { ...process.env, ...identity },
  });
}

async function expectNoHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
  ).toBe(false);
}

async function seedRepo(
  request: APIRequestContext,
  workDir: string,
  slug: string,
) {
  const remote = join(workDir, `${slug}-origin.git`);
  const root = join(workDir, slug);
  await mkdir(remote, { recursive: true });
  git(remote, "init", "--bare", "-b", "main");
  await mkdir(root, { recursive: true });
  git(root, "init", "-b", "main");
  git(root, "remote", "add", "origin", remote);
  await writeFile(join(root, "app.ts"), "export const version = 1;\n");
  git(root, "add", ".");
  git(root, "commit", "-m", "feat: first version");
  git(root, "push", "-u", "origin", "main");
  const first = git(root, "rev-parse", "HEAD");
  await writeFile(join(root, "app.ts"), "export const version = 2;\n");
  await writeFile(join(root, "added.ts"), "export const added = true;\n");
  git(root, "add", ".");
  git(root, "commit", "-m", "feat: second version", "-m", "Explains why.");
  const second = git(root, "rev-parse", "HEAD");

  const res = await request.post("/api/repositories", { data: { path: root } });
  expect(res.status(), await res.text()).toBe(201);
  const repo = (await res.json()) as {
    id: string;
    worktrees: { id: string }[];
  };
  return {
    root,
    first,
    second,
    url: `/git/${repo.id}/worktrees/${repo.worktrees[0]!.id}?view=log`,
  };
}

async function openCommit(page: Page, subject: string) {
  await page.locator("[data-commit-row]", { hasText: subject }).click();
}

test("undoes the last commit into the index and its message into the draft, and the shown command brings it back (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, first, second, url } = await seedRepo(request, workDir, "undo");
  await writeFile(join(root, "added.ts"), "export const added = 'edited';\n");
  await page.goto(url);
  await openCommit(page, "feat: first version");
  await expect(page.getByTestId("git-log-detail-reset-btn")).toBeVisible();
  await expect(page.getByTestId("git-log-detail-undo-btn")).toHaveCount(0);
  await page.goto(url);
  await openCommit(page, "feat: second version");
  await page.getByTestId("git-log-detail-undo-btn").click();

  const dialog = page.getByRole("dialog", { name: "撤销上一次提交" });
  await expect(dialog.getByText("所有文件保持不变")).toBeVisible();
  await expect(dialog.getByText(second.slice(0, 8)).first()).toBeVisible();
  await expectNoHorizontalOverflow(page);
  await dialog.getByRole("button", { name: "撤销提交" }).click();
  await expect(dialog.getByText("原提交说明已写回提交草稿。")).toBeInViewport();

  expect(git(root, "rev-parse", "HEAD")).toBe(first);
  expect(git(root, "diff", "--cached", "--name-only")).toBe("added.ts\napp.ts");
  expect(git(root, "show", ":added.ts")).toBe("export const added = true;");
  expect(await readFile(join(root, "added.ts"), "utf8")).toBe(
    "export const added = 'edited';\n",
  );
  const command = await dialog
    .getByTestId("git-reset-recovery-cmd")
    .textContent();
  await expectNoHorizontalOverflow(page);

  await dialog.getByTestId("git-undo-open-commit-btn").click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "提交说明标题" })).toHaveValue(
    "feat: second version",
  );

  await page.getByTestId("git-operations-popover-trigger").click();
  const record = page.getByTestId("git-operation-detail");
  await expect(record).toContainText("refs/webmux/recovery/");
  await expect(record.getByTestId("git-operation-recovery-cmd")).toHaveText(
    command ?? "",
  );
  runRecovery(root, command ?? "");
  expect(git(root, "rev-parse", "HEAD")).toBe(second);
  expect(git(root, "status", "--porcelain")).toBe("M added.ts");
});

test("hard reset refuses a changed branch, then removes exactly the listed changes and can restore them (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, first, url } = await seedRepo(request, workDir, "hard-reset");
  await writeFile(join(root, "app.ts"), "export const version = 'mine';\n");
  await writeFile(join(root, "notes.md"), "untracked\n");
  await page.goto(url);
  await openCommit(page, "feat: first version");
  await page.getByTestId("git-log-detail-reset-btn").click();

  const dialog = page.getByRole("dialog", { name: "重置当前分支" });
  const confirm = dialog.getByTestId("git-reset-confirm-btn");
  await dialog.getByRole("radio", { name: "硬重置 (Hard)" }).click();
  await expect(dialog.getByTestId("git-reset-discarded-list")).toHaveText(
    "app.ts",
  );
  await expect(confirm).toBeDisabled();
  await dialog.getByTestId("git-reset-ack-hard").click();
  await expectNoHorizontalOverflow(page);

  git(root, "commit", "--allow-empty", "-m", "external commit");
  const external = git(root, "rev-parse", "HEAD");
  await confirm.click();
  await expect(dialog.getByRole("alert")).toContainText("请重新预览");
  expect(git(root, "rev-parse", "HEAD")).toBe(external);
  expect(await readFile(join(root, "app.ts"), "utf8")).toBe(
    "export const version = 'mine';\n",
  );

  await dialog.getByTestId("git-reset-refresh-btn").click();
  await expect(dialog.getByText("external commit").first()).toBeVisible();
  await expect(confirm).toBeDisabled();
  await dialog.getByTestId("git-reset-ack-hard").click();
  await confirm.click();
  const recovery = dialog.getByTestId("git-reset-recovery-cmd");
  await expect(recovery).toBeVisible();

  expect(git(root, "rev-parse", "HEAD")).toBe(first);
  expect(git(root, "status", "--porcelain")).toBe("?? notes.md");
  await expect(access(join(root, "added.ts"))).rejects.toThrow();
  runRecovery(root, (await recovery.textContent()) ?? "");
  expect(git(root, "rev-parse", "HEAD")).toBe(external);
  expect(await readFile(join(root, "app.ts"), "utf8")).toBe(
    "export const version = 'mine';\n",
  );
});

for (const { mode, name, status } of [
  { mode: "soft", name: "软重置 (Soft)", status: "AM added.ts\nM  app.ts" },
  { mode: "mixed", name: "混合重置 (Mixed)", status: "M app.ts\n?? added.ts" },
])
  test(`${mode} reset keeps every file, says the pushed branch only falls behind, and can be recovered (#552)`, async ({
    page,
    request,
    workDir,
  }) => {
    const { root, first, second, url } = await seedRepo(
      request,
      workDir,
      `${mode}-reset`,
    );
    git(root, "push", "origin", "main");
    await writeFile(join(root, "added.ts"), "export const added = 'mine';\n");
    await page.goto(url);
    await openCommit(page, "feat: first version");
    await page.getByTestId("git-log-detail-reset-btn").click();

    const dialog = page.getByRole("dialog", { name: "重置当前分支" });
    const confirm = dialog.getByTestId("git-reset-confirm-btn");
    await dialog.getByRole("radio", { name }).click();
    await expect(dialog.getByText(/只会落后于 origin\/main/)).toBeVisible();
    await expect(
      dialog.getByText("feat: second version").first(),
    ).toBeVisible();
    await expect(confirm).toBeDisabled();
    await dialog.getByTestId("git-reset-ack-pushed").click();
    await expectNoHorizontalOverflow(page);
    await confirm.click();
    const recovery = dialog.getByTestId("git-reset-recovery-cmd");
    await expect(recovery).toBeVisible();
    const command = (await recovery.textContent()) ?? "";

    expect(git(root, "rev-parse", "HEAD")).toBe(first);
    expect(git(root, "rev-parse", "origin/main")).toBe(second);
    expect(git(root, "status", "--porcelain")).toBe(status);
    const files = async () =>
      [
        await readFile(join(root, "app.ts"), "utf8"),
        await readFile(join(root, "added.ts"), "utf8"),
      ].join("");
    const kept = "export const version = 2;\nexport const added = 'mine';\n";
    expect(await files()).toBe(kept);

    runRecovery(root, command);
    expect(git(root, "rev-parse", "HEAD")).toBe(second);
    expect(git(root, "status", "--porcelain")).toBe("M added.ts");
    expect(await files()).toBe(kept);
  });
