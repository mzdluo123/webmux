import { execFileSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import type { APIRequestContext, Page } from "@playwright/test";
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

/** Branch "topic" is checked out and rewritten after it was pushed. */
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
  const commit = async (
    message: string,
    content: string,
    ...args: string[]
  ) => {
    await writeFile(join(root, "greeting.ts"), content);
    git(root, "add", ".");
    git(root, "commit", ...args, "-m", message);
    return git(root, "rev-parse", "HEAD");
  };
  await commit("chore: base", "base\n");
  git(root, "push", "-u", "origin", "main");
  git(root, "remote", "set-head", "origin", "main");
  git(root, "checkout", "-b", "topic");
  const old = await commit("feat: published", "one\n");
  git(root, "push", "-u", "origin", "topic");
  const tip = await commit("feat: rewritten", "two\n", "--amend");

  const res = await request.post("/api/repositories", { data: { path: root } });
  expect(res.status(), await res.text()).toBe(201);
  const repo = (await res.json()) as {
    id: string;
    worktrees: { id: string }[];
  };
  return {
    root,
    remote,
    old,
    tip,
    url: `/git/${repo.id}/worktrees/${repo.worktrees[0]!.id}?view=branches`,
  };
}

async function branchAction(page: Page, branch: string, action: string) {
  await page
    .getByRole("button", { name: `分支操作 ${branch}`, exact: true })
    .click();
  await page.getByRole("menuitem", { name: action }).click();
}

const remoteTip = (remote: string, branch: string) =>
  git(remote, "for-each-ref", "--format=%(objectname)", `refs/heads/${branch}`);

test("replaces a diverged remote branch only at the reviewed commit (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, remote, old, tip, url } = await seedRepo(
    request,
    workDir,
    "lease",
  );
  await page.goto(url);
  await branchAction(page, "topic", "改写远端分支…");
  const dialog = page.getByRole("dialog", { name: "改写远端分支" });
  const confirm = dialog.getByTestId("git-remote-update-confirm-btn");
  await expect(dialog.getByTestId("git-force-push-replaced")).toContainText(
    "feat: published",
  );
  await expect(dialog.getByTestId("git-force-push-pushing")).toContainText(
    "feat: rewritten",
  );
  await expect(confirm).toBeDisabled();
  await expectNoHorizontalOverflow(page);

  // Another device pushes while the review is open. It needs its own clone:
  // newer Git moves origin/topic here even for a push to the remote's path.
  const device = join(workDir, "other-device");
  git(workDir, "clone", "--branch", "topic", remote, device);
  git(device, "config", "user.name", "Bob Builder");
  git(device, "config", "user.email", "bob@example.invalid");
  git(device, "commit", "--allow-empty", "-m", "feat: from another device");
  git(device, "push");
  const theirs = git(device, "rev-parse", "HEAD");
  await dialog.getByTestId("git-remote-update-ack").click();
  await confirm.click();
  await expect(dialog.getByTestId("git-remote-update-outcome")).toContainText(
    "远端未改动",
  );
  expect(remoteTip(remote, "topic")).toBe(theirs);

  await dialog.getByTestId("git-remote-update-fetch-btn").click();
  await expect(dialog.getByTestId("git-force-push-replaced")).toContainText(
    "feat: from another device",
  );
  await dialog.getByTestId("git-remote-update-ack").click();
  await confirm.click();
  const recovery = dialog.getByTestId("git-remote-update-recovery-cmd");
  const command = (await recovery.textContent()) ?? "";
  await expect(dialog.getByText(/^已将远端分支/)).toBeInViewport();
  expect(remoteTip(remote, "topic")).toBe(tip);
  await expectNoHorizontalOverflow(page);
  const row = page.getByRole("button", { name: "分支操作 topic", exact: true });
  await dialog.getByRole("button", { name: "关闭" }).last().click();
  await row.click();
  await expect(
    page.getByRole("menuitem", { name: "重命名本地分支…" }),
  ).toBeVisible();
  await expect(
    page.getByRole("menuitem", { name: "改写远端分支…" }),
  ).toHaveCount(0);
  execFileSync("sh", ["-c", command], { cwd: root });
  expect(remoteTip(remote, "topic")).toBe(theirs);
});

test("the ordinary push stays non-forcing and leads to the review (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { remote, old, url } = await seedRepo(request, workDir, "lease-push");
  await page.goto(url.replace("view=branches", "view=log"));
  if ((page.viewportSize()?.width ?? 1440) < 768) {
    await page.getByRole("button", { name: "更多 Git 操作" }).click();
    await page.getByRole("menuitem", { name: "推送…", exact: true }).click();
  } else {
    await page.getByRole("button", { name: "推送…", exact: true }).click();
  }
  const push = page.getByRole("dialog", { name: "推送确认" });
  await expect(push.getByRole("button", { name: "确认推送" })).toBeDisabled();
  await push.getByRole("button", { name: "高级" }).click();
  await push.getByTestId("git-push-force-entry").click();
  await expect(push).toHaveCount(0);
  await expect(
    page.getByRole("dialog", { name: "改写远端分支" }),
  ).toContainText("feat: published");
  expect(remoteTip(remote, "topic")).toBe(old);
});

test("deletes a remote branch from its own menu and protects the default one (#552)", async ({
  page,
  request,
  workDir,
}) => {
  const { root, remote, old, tip, url } = await seedRepo(
    request,
    workDir,
    "lease-delete",
  );
  await page.goto(url);
  await branchAction(page, "origin/main", "删除远端分支…");
  const dialog = page.getByRole("dialog", { name: "删除远端分支" });
  await expect(dialog).toContainText("默认分支");
  const confirm = dialog.getByTestId("git-remote-update-confirm-btn");
  await expect(confirm).toBeDisabled();
  await dialog.getByRole("button", { name: "取消" }).click();

  await branchAction(page, "origin/topic", "删除远端分支…");
  await expect(dialog.getByTestId("git-remote-delete-unmerged")).toContainText(
    "feat: published",
  );
  await expect(dialog).toContainText(root);
  await dialog.getByTestId("git-remote-update-ack").click();
  await expect(confirm).toBeDisabled();
  await dialog.getByTestId("git-remote-update-ack-loss").click();
  await expectNoHorizontalOverflow(page);
  await confirm.click();
  const recovery = dialog.getByTestId("git-remote-update-recovery-cmd");
  await expect(recovery).toBeVisible();
  expect(remoteTip(remote, "topic")).toBe("");
  expect(git(root, "rev-parse", "topic")).toBe(tip);
  await expect(
    page.getByRole("button", {
      name: "分支操作 origin/topic",
      exact: true,
      includeHidden: true,
    }),
  ).toHaveCount(0);
  execFileSync("sh", ["-c", (await recovery.textContent()) ?? ""], {
    cwd: root,
  });
  expect(remoteTip(remote, "topic")).toBe(old);
});
