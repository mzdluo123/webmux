import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import GitRebasePlanDialog from "../../src/components/workspace/GitRebasePlanDialog.svelte";
import type {
  GitDivergenceResult,
  GitRebasePlanCommit,
  GitRebasePlanPreview,
} from "../../src/contracts/schemas";
import { createGitOperationsController } from "../../src/hooks/workspace/git-operations-controller.svelte";
import { createGitRebasePlanController } from "../../src/hooks/workspace/git-rebase-plan-controller.svelte";
import { worktree } from "./shell-fixture";

const hash = (letter: string) => letter.repeat(40);

function commit(
  letter: string,
  patch: Partial<GitRebasePlanCommit> = {},
): GitRebasePlanCommit {
  return {
    hash: hash(letter),
    subject: `subject ${letter}`,
    message: `subject ${letter}`,
    authorName: "Demo",
    authorEmail: "demo@example.invalid",
    authoredAt: "2026-11-19T00:00:00Z",
    pushed: false,
    empty: false,
    signed: false,
    messageLossy: false,
    ...patch,
  };
}

function planPreview(
  patch: Partial<GitRebasePlanPreview> = {},
): GitRebasePlanPreview {
  return {
    confirmationId: "first",
    expiresAt: null,
    repositoryId: "demo",
    worktreeId: "main",
    worktreePath: "/demo",
    currentBranch: "main",
    headOid: hash("c"),
    baseOid: hash("0"),
    baseSubject: "base",
    commits: [commit("a", { pushed: true }), commit("b"), commit("c")],
    push: { state: "pushed", branches: ["origin/main"], more: 0 },
    recoveryHint: "原 HEAD 会被记录",
    sessions: [],
    blockers: [],
    warnings: [],
    ...patch,
  };
}

function planResult(active: boolean): GitDivergenceResult {
  return {
    operationId: "op-1",
    kind: "interactive_rebase",
    outcome: active ? "conflicted" : "completed",
    summary: active ? "停在第 1/3 步" : "已整理分支 main",
    recoveryRef: "refs/webmux/recovery/op-1",
    inProgress: {
      active,
      worktreeId: "main",
      worktreePath: "/demo",
      detached: active,
      conflictedCount: 0,
      conflictedFiles: [],
      canContinue: false,
      canAbort: active,
      continueBlockers: [],
    },
    worktree: worktree({ id: "main", repositoryId: "demo" }),
    ...(active
      ? {}
      : {
          recoveryCommand: `git reset --keep ${hash("c")}`,
          recoveryExpiresAt: "2026-11-26T00:00:00Z",
        }),
  };
}

async function openPlan(
  handler: (path: string, body: Record<string, unknown>) => Response,
) {
  const sent: { path: string; body: Record<string, unknown> }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const path = String(input).split("/git/").at(-1) ?? "";
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    sent.push({ path, body });
    return path.startsWith("rebase-plan")
      ? handler(path, body)
      : Response.json({ operations: [] });
  });
  const onResult = vi.fn(async () => {});
  const plan = createGitRebasePlanController({
    getRepoId: () => "demo",
    getWorktreeId: () => "main",
    operations: createGitOperationsController({
      getRepoId: () => "demo",
      getWorktreeId: () => "main",
      onOutcomeRestored: () => {},
      onStatusBanner: () => {},
    }),
    onResult,
  });
  void plan.openPlan(hash("0"));
  await render(GitRebasePlanDialog, { plan });
  return {
    plan,
    onResult,
    executed: () =>
      sent.filter((call) => call.path === "rebase-plan").map((c) => c.body),
  };
}

const confirmButton = () => page.getByTestId("git-rebase-plan-confirm-btn");
const actionOf = (letter: string) =>
  page.getByRole("combobox", {
    name: `对提交 ${hash(letter).slice(0, 7)} 的操作`,
  });
const order = () =>
  [...document.querySelectorAll("[data-plan-commit]")].map(
    (row) => row.getAttribute("data-plan-commit")?.[0],
  );

afterEach(async () => {
  await cleanup();
  vi.restoreAllMocks();
});

test("moves with the keyboard, combines commits and asks once a pushed one is rewritten", async () => {
  const { executed, onResult } = await openPlan((path) =>
    Response.json(
      path === "rebase-plan-preview" ? planPreview() : planResult(false),
    ),
  );
  await expect.element(page.getByText("尚未改动任何提交。")).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();

  const up = page.getByRole("button", { name: "上移 ccccccc" });
  up.element().focus();
  await userEvent.keyboard("{Enter}");
  await expect.poll(order).toEqual(["a", "c", "b"]);
  await expect.element(confirmButton()).toBeEnabled();
  await userEvent.keyboard("{Enter}");
  await expect.poll(order).toEqual(["c", "a", "b"]);
  await expect
    .element(page.getByRole("button", { name: "下移 ccccccc" }))
    .toHaveFocus();
  await expect.element(confirmButton()).toBeDisabled();
  await page.getByTestId("git-rebase-plan-ack-pushed").click();
  await expect.element(confirmButton()).toBeEnabled();

  await actionOf("a").selectOptions("squash");
  const message = page.getByRole("textbox", { name: "提交 ccccccc 的新说明" });
  await expect.element(message).toHaveValue("subject c\n\nsubject a");
  await message.fill("both of them");
  await actionOf("b").selectOptions("drop");
  await expect
    .element(page.getByTestId("git-rebase-plan-summary"))
    .toHaveTextContent(
      "3 个提交将变为 1 个，其中移除 1 个，它们的改动会从文件中消失。",
    );
  await confirmButton().click();

  await expect
    .element(page.getByTestId("git-rebase-plan-recovery-cmd"))
    .toHaveTextContent(`git reset --keep ${hash("c")}`);
  expect(executed()).toEqual([
    expect.objectContaining({
      confirmationId: "first",
      acknowledgePushed: true,
      steps: [
        { oid: hash("c"), action: "pick", message: "both of them" },
        { oid: hash("a"), action: "squash" },
        { oid: hash("b"), action: "drop" },
      ],
    }),
  ]);
  expect(onResult).toHaveBeenCalledOnce();
});

test("says whether the branch falls behind or diverges, and asks again when that changes", async () => {
  await openPlan(() =>
    Response.json(
      planPreview({
        commits: ["a", "b", "c"].map((letter) =>
          commit(letter, { pushed: true }),
        ),
        upstream: { name: "origin/main", commits: 3 },
      }),
    ),
  );
  const dialog = page.getByTestId("git-rebase-plan-dialog");
  const acknowledge = page.getByTestId("git-rebase-plan-ack-pushed");
  await actionOf("c").selectOptions("drop");
  await expect
    .element(dialog)
    .toMatchTextContent(
      /只会落后于 origin\/main，普通拉取或快进会把这些提交带回来/,
    );
  await expect.element(dialog).not.toMatchTextContent(/分叉/);
  await acknowledge.click();
  await expect.element(confirmButton()).toBeEnabled();

  await actionOf("b").selectOptions("reword");
  await expect
    .element(dialog)
    .toMatchTextContent(/本地与 origin\/main 分叉，普通推送会被拒绝/);
  await expect.element(dialog).not.toMatchTextContent(/只会落后于/);
  await expect.element(confirmButton()).toBeDisabled();
  await acknowledge.click();
  await expect.element(confirmButton()).toBeEnabled();
});

test("explains a line that cannot run", async () => {
  await openPlan(() => Response.json(planPreview()));
  await actionOf("a").selectOptions("fixup");
  await expect
    .element(page.getByText("前面没有保留的提交，无法并入。"))
    .toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();
  await actionOf("a").selectOptions("reword");
  await page.getByRole("textbox", { name: "提交 aaaaaaa 的新说明" }).fill(" ");
  await expect.element(page.getByText("提交说明不能为空。")).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();
});

test("a refused plan keeps its edits for the next preview unless the commits changed", async () => {
  let previews = 0;
  const { executed } = await openPlan((path) => {
    if (path === "rebase-plan")
      return Response.json(
        { error: "活跃会话已变化，请重新预览", reason: "stale" },
        { status: 409 },
      );
    previews += 1;
    return Response.json(
      planPreview({
        confirmationId: `preview-${previews}`,
        ...(previews === 3
          ? { commits: [commit("a"), commit("b"), commit("d")] }
          : {}),
      }),
    );
  });
  await actionOf("c").selectOptions("reword");
  const message = page.getByRole("textbox", { name: "提交 ccccccc 的新说明" });
  await message.fill("typed by hand");
  await confirmButton().click();
  await expect
    .element(page.getByText("活跃会话已变化，请重新预览"))
    .toBeVisible();
  await expect.element(message).toHaveValue("typed by hand");
  await expect.element(confirmButton()).toBeDisabled();

  await page.getByRole("button", { name: "重新预览" }).click();
  await expect.element(confirmButton()).toBeEnabled();
  await expect.element(message).toHaveValue("typed by hand");
  await confirmButton().click();
  await page.getByRole("button", { name: "重新预览" }).click();
  await expect
    .element(page.getByText(/计划已按最新提交重新开始/))
    .toBeVisible();
  await expect.element(message).not.toBeInTheDocument();
  expect(executed().map((body) => body.confirmationId)).toEqual([
    "preview-1",
    "preview-2",
  ]);
});

test("a stopped plan leaves the dialog to the page", async () => {
  const { plan, onResult } = await openPlan((path) =>
    Response.json(
      path === "rebase-plan-preview" ? planPreview() : planResult(true),
    ),
  );
  await actionOf("c").selectOptions("drop");
  await confirmButton().click();
  await expect.poll(() => plan.open).toBe(false);
  expect(onResult).toHaveBeenCalledWith(
    "demo",
    "main",
    expect.objectContaining({ outcome: "conflicted" }),
  );
});
