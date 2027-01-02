import { execFileSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { APIRequestContext, Locator, Page } from "@playwright/test";
import { expect, test } from "./fixtures";

function git(root: string, ...args: string[]): string {
  return execFileSync("git", ["-C", root, ...args])
    .toString()
    .trim();
}

async function expectNoHorizontalOverflow(page: Page) {
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
  ).toBe(false);
}

/** Four commits on top of "chore: base", the first two pushed. */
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
  git(root, "config", "user.name", "Alice Author");
  git(root, "config", "user.email", "alice@example.invalid");
  git(root, "remote", "add", "origin", remote);
  const oids: string[] = [];
  const commit = async (message: string, file: string, content: string) => {
    await writeFile(join(root, file), content);
    git(root, "add", ".");
    git(root, "commit", "-m", message);
    oids.push(git(root, "rev-parse", "HEAD"));
  };
  await commit("chore: base", "readme.md", "# Demo\n");
  await commit("feat: add greeting", "greeting.ts", "export const hi = 1;\n");
  git(root, "push", "-u", "origin", "main");
  await commit("fix: greeting", "greeting.ts", "export const hi = 2;\n");
  await commit("wip scratch", "scratch.txt", "scratch\n");
  await commit("docs: usage", "usage.md", "Usage\n");

  const res = await request.post("/api/repositories", { data: { path: root } });
  expect(res.status(), await res.text()).toBe(201);
  const repo = (await res.json()) as {
    id: string;
    worktrees: { id: string }[];
  };
  return {
    root,
    oids,
    url: `/git/${repo.id}/worktrees/${repo.worktrees[0]!.id}?view=log`,
  };
}

async function openPlan(page: Page, subject: string): Promise<Locator> {
  await page.locator("[data-commit-row]", { hasText: subject }).click();
  await page.getByTestId("git-log-detail-plan-btn").click();
  return page.getByRole("dialog", { name: "整理提交（交互式变基）" });
}

const row = (dialog: Locator, oid: string | undefined) =>
  dialog.locator(`[data-plan-commit="${oid}"]`);

test("rearranges the commits after a base in one run and can bring them back (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, oids, url } = await seedRepo(request, workDir, "plan");
  const [, feature, fix, scratch, docs] = oids;
  await page.goto(url);
  const dialog = await openPlan(page, "chore: base");
  const confirm = dialog.getByTestId("git-rebase-plan-confirm-btn");
  await expect(dialog.getByText("尚未改动任何提交。")).toBeVisible();

  await row(dialog, docs).getByRole("button", { name: "上移" }).click();
  await row(dialog, scratch).getByRole("combobox").selectOption("drop");
  await row(dialog, docs).getByRole("combobox").selectOption("reword");
  await row(dialog, docs)
    .getByRole("textbox")
    .fill("docs: explain usage\n\n# keeps $(this) line");
  await expect(confirm).toBeEnabled();
  await row(dialog, fix).getByRole("combobox").selectOption("squash");
  await row(dialog, feature).getByRole("textbox").fill("feat: greeting");
  await expect(confirm).toBeDisabled();
  await dialog.getByTestId("git-rebase-plan-ack-pushed").click();
  await expectNoHorizontalOverflow(page);
  await confirm.click();

  const recovery = dialog.getByTestId("git-rebase-plan-recovery-cmd");
  await expect(recovery).toBeVisible();
  expect(git(root, "log", "--reverse", "--format=%s", `${oids[0]}..`)).toBe(
    "feat: greeting\ndocs: explain usage",
  );
  expect(git(root, "log", "-1", "--format=%b")).toBe("# keeps $(this) line");
  expect(git(root, "show", "HEAD:greeting.ts")).toBe("export const hi = 2;");
  expect(git(root, "status", "--porcelain")).toBe("");
  expect(git(root, "rev-parse", "origin/main")).toBe(feature);
  await expectNoHorizontalOverflow(page);

  execFileSync("sh", ["-c", (await recovery.textContent()) ?? ""], {
    cwd: root,
  });
  expect(git(root, "rev-parse", "HEAD")).toBe(docs);
  await dialog.getByRole("button", { name: "关闭" }).last().click();
  await expect(dialog).toHaveCount(0);
});

test("a fixup joins the previous commit, drops its own message and can be undone (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, oids, url } = await seedRepo(request, workDir, "plan-fixup");
  const [base, , fix, , docs] = oids;
  await page.goto(url);
  const dialog = await openPlan(page, "chore: base");
  await row(dialog, fix).getByRole("combobox").selectOption("fixup");
  await expect(row(dialog, fix).getByRole("textbox")).toHaveCount(0);
  await dialog.getByTestId("git-rebase-plan-ack-pushed").click();
  await expectNoHorizontalOverflow(page);
  await dialog.getByTestId("git-rebase-plan-confirm-btn").click();

  const recovery = dialog.getByTestId("git-rebase-plan-recovery-cmd");
  await expect(recovery).toBeVisible();
  await expect(dialog.getByText(/^已整理|已将/).first()).toBeInViewport();
  const command = (await recovery.textContent()) ?? "";
  expect(git(root, "log", "--reverse", "--format=%B%x00", `${base}..`)).toBe(
    ["feat: add greeting", "wip scratch", "docs: usage"]
      .map((message) => `${message}\n\0`)
      .join("\n"),
  );
  expect(git(root, "show", "HEAD~2:greeting.ts")).toBe("export const hi = 2;");
  expect(git(root, "rev-parse", "HEAD^{tree}")).toBe(
    git(root, "rev-parse", `${docs}^{tree}`),
  );
  expect(git(root, "status", "--porcelain")).toBe("");

  execFileSync("sh", ["-c", command], { cwd: root });
  expect(git(root, "rev-parse", "HEAD")).toBe(docs);
});

test("dropping the newest pushed commit says the branch only falls behind, and a pull brings it back (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, oids, url } = await seedRepo(request, workDir, "plan-behind");
  const [, , , scratch, docs] = oids;
  git(root, "push", "origin", "main");
  await page.goto(url);
  const dialog = await openPlan(page, "chore: base");
  await row(dialog, docs).getByRole("combobox").selectOption("drop");
  await expect(
    dialog.getByText(
      /只会落后于 origin\/main，普通拉取或快进会把这些提交带回来/,
    ),
  ).toBeVisible();
  await expect(dialog.getByText(/分叉/)).toHaveCount(0);
  await expectNoHorizontalOverflow(page);
  await dialog.getByTestId("git-rebase-plan-ack-pushed").click();
  await dialog.getByTestId("git-rebase-plan-confirm-btn").click();
  await expect(
    dialog.getByTestId("git-rebase-plan-recovery-cmd"),
  ).toBeVisible();
  expect(git(root, "rev-parse", "HEAD")).toBe(scratch);
  git(root, "pull", "--ff-only");
  expect(git(root, "rev-parse", "HEAD")).toBe(docs);
});

test("a conflicting plan survives a reload, continues with its messages, and aborts to the exact commit (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, oids, url } = await seedRepo(request, workDir, "plan-stop");
  const [, feature, fix, , docs] = oids;
  await page.goto(url);
  const start = async () => {
    const dialog = await openPlan(page, "chore: base");
    await row(dialog, fix).getByRole("button", { name: "上移" }).click();
    await row(dialog, feature).getByRole("combobox").selectOption("squash");
    await row(dialog, fix).getByRole("textbox").fill("feat: greeting at once");
    await dialog.getByTestId("git-rebase-plan-ack-pushed").click();
    await dialog.getByTestId("git-rebase-plan-confirm-btn").click();
    await expect(dialog).toHaveCount(0);
    await expect(page.getByTestId("git-conflict-view")).toBeVisible();
  };
  const banner = page.getByTestId("git-in-progress-banner");

  await start();
  await expect(banner).toContainText("1/4");
  await page.getByTestId("git-abort-operation-btn").click();
  const abort = page.getByRole("dialog").last();
  await abort.getByTestId("git-abort-confirm-btn").click();
  await expect(banner).toHaveCount(0);
  expect(git(root, "rev-parse", "HEAD")).toBe(docs);
  expect(git(root, "symbolic-ref", "--short", "HEAD")).toBe("main");

  await page.goto(url);
  await start();
  await page.reload();
  await expect(banner).toContainText("1/4");
  await expect(page.getByTestId("git-continue-operation-btn")).toBeDisabled();
  for (const step of ["1/4", "2/4"]) {
    await expect(banner).toContainText(step);
    await writeFile(join(root, "greeting.ts"), "export const hi = 2;\n");
    git(root, "add", "greeting.ts");
    await page.reload();
    await expect(banner).toContainText("等待继续");
    await expectNoHorizontalOverflow(page);
    await page.getByTestId("git-continue-operation-btn").click();
  }
  await expect(banner).toHaveCount(0);
  expect(git(root, "log", "--reverse", "--format=%s", `${oids[0]}..`)).toBe(
    "feat: greeting at once\nwip scratch\ndocs: usage",
  );
  expect(git(root, "show", "HEAD:greeting.ts")).toBe("export const hi = 2;");
  expect(git(root, "status", "--porcelain")).toBe("");
});
