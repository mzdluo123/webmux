import { afterEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import GitResetDialog from "../../src/components/workspace/GitResetDialog.svelte";
import type {
  GitResetPreview,
  GitResetResult,
} from "../../src/contracts/schemas";
import { createGitOperationsController } from "../../src/hooks/workspace/git-operations-controller.svelte";
import { createGitResetController } from "../../src/hooks/workspace/git-reset-controller.svelte";
import { worktree } from "./shell-fixture";

const head = "a".repeat(40);
const target = "b".repeat(40);
const recoveryCommand = `git reset --keep ${head}`;

function resetPreview(patch: Partial<GitResetPreview> = {}): GitResetPreview {
  return {
    confirmationId: "first",
    expiresAt: null,
    repositoryId: "demo",
    worktreeId: "main",
    worktreePath: "/demo",
    kind: "reset",
    mode: "mixed",
    currentBranch: "main",
    headOid: head,
    headSubject: "second",
    targetOid: target,
    targetSubject: "first",
    leaving: {
      total: 1,
      pushed: 0,
      items: [
        {
          hash: head,
          subject: "second",
          author: "Demo",
          committedAt: "2026-11-19T00:00:00Z",
          pushed: false,
        },
      ],
    },
    joining: { total: 0, items: [] },
    push: { state: "unpushed", branches: [], more: 0 },
    otherBranches: [],
    otherBranchesMore: 0,
    stagedCount: 1,
    unstagedCount: 1,
    untrackedCount: 0,
    discardedPaths: [],
    discardedTotal: 0,
    snapshotPlanned: true,
    recoveryHint: "原 HEAD 会被记录",
    draft: null,
    sessions: [],
    blockers: [],
    warnings: [],
    ...patch,
  };
}

function resetResult(patch: Partial<GitResetResult> = {}): GitResetResult {
  return {
    operationId: "op-1",
    kind: "reset",
    mode: "hard",
    outcome: "completed",
    summary: "已重置",
    branch: "main",
    previousHeadOid: head,
    headOid: target,
    recoveryRef: "refs/webmux/recovery/op-1",
    recoveryCommand,
    recoveryExpiresAt: "2026-11-26T00:00:00Z",
    reviewReasons: [],
    worktree: worktree({ id: "main", repositoryId: "demo" }),
    ...patch,
  };
}

type Handler = (path: string, body: Record<string, unknown>) => Response;

function openDialog(
  handler: Handler,
  flushCommitDraft = async () => true,
  onAfterReset = async () => {},
) {
  const calls: { path: string; body: Record<string, unknown> }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const path = String(input).split("/git/").at(-1) ?? "";
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    calls.push({ path, body });
    return handler(path, body);
  });
  const operations = createGitOperationsController({
    getRepoId: () => "demo",
    getWorktreeId: () => "main",
    onOutcomeRestored: () => {},
    onStatusBanner: () => {},
  });
  const reset = createGitResetController({
    getRepoId: () => "demo",
    getWorktreeId: () => "main",
    operations,
    flushCommitDraft,
    onStatusBanner: () => {},
    onAfterReset,
  });
  return {
    reset,
    sent: (path: string) => calls.filter((call) => call.path === path),
    show: () => render(GitResetDialog, { reset, onOpenCommit: () => {} }),
  };
}

const confirmButton = () => page.getByTestId("git-reset-confirm-btn");

afterEach(async () => {
  await cleanup();
  vi.restoreAllMocks();
});

test("a hard reset needs its own acknowledgement, which a mode change withdraws", async () => {
  const { reset, sent, show } = openDialog((path, body) => {
    if (path === "reset-preview") {
      const hard = body.mode === "hard";
      return Response.json(
        resetPreview({
          mode: hard ? "hard" : "mixed",
          confirmationId: `for-${String(body.mode)}`,
          discardedPaths: hard ? ["src/precious.ts"] : [],
          discardedTotal: hard ? 1 : 0,
        }),
      );
    }
    if (path === "reset") return Response.json(resetResult());
    return Response.json({ operations: [] });
  });
  void reset.openReset(target);
  await show();
  await expect.element(confirmButton()).toBeEnabled();

  await page.getByRole("radio", { name: "硬重置 (Hard)" }).click();
  await expect.element(page.getByText("src/precious.ts")).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();
  await page.getByTestId("git-reset-ack-hard").click();
  await expect.element(confirmButton()).toBeEnabled();

  await page.getByRole("radio", { name: "混合重置 (Mixed)" }).click();
  await page.getByRole("radio", { name: "硬重置 (Hard)" }).click();
  await expect.element(page.getByText("src/precious.ts")).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();
  await page.getByTestId("git-reset-ack-hard").click();
  await confirmButton().click();

  await expect
    .element(page.getByTestId("git-reset-recovery-cmd"))
    .toHaveTextContent(recoveryCommand);
  await expect
    .element(page.getByText("refs/webmux/recovery/op-1"))
    .toBeVisible();
  expect(sent("reset").map((call) => call.body)).toEqual([
    expect.objectContaining({
      confirmationId: "for-hard",
      acknowledgeHard: true,
    }),
  ]);
});

test("undoing a pushed commit over another draft waits for both decisions", async () => {
  const message = "feat: second\n\nbody";
  const { reset, sent, show } = openDialog((path) => {
    if (path === "undo-commit-preview")
      return Response.json(
        resetPreview({
          kind: "undo_commit",
          mode: "soft",
          leaving: { ...resetPreview().leaving, pushed: 1 },
          push: { state: "pushed", branches: ["origin/main"], more: 0 },
          draft: {
            state: "conflict",
            message,
            currentSubject: "my own draft",
            currentBody: "",
          },
        }),
      );
    if (path === "undo-commit")
      return Response.json(
        resetResult({
          kind: "undo_commit",
          mode: "soft",
          draftOutcome: "kept",
          commitMessage: message,
        }),
      );
    return Response.json({ operations: [] });
  });
  void reset.openUndo();
  await show();
  await expect
    .element(page.getByText("my own draft", { exact: true }))
    .toBeVisible();
  await page.getByTestId("git-reset-ack-pushed").click();
  await expect.element(confirmButton()).toBeDisabled();
  await page.getByRole("radio", { name: "保留现有草稿" }).click();
  await confirmButton().click();

  await expect
    .element(page.getByTestId("git-undo-original-message"))
    .toHaveTextContent("feat: second body");
  expect(sent("undo-commit").map((call) => call.body)).toEqual([
    expect.objectContaining({ draftAction: "keep", acknowledgePushed: true }),
  ]);
});

test("an unsaved draft stops the undo before the server compares messages", async () => {
  const { reset, sent, show } = openDialog(
    () => Response.json(resetPreview()),
    async () => false,
  );
  void reset.openUndo();
  await show();
  await expect.element(page.getByText(/提交草稿尚未保存/)).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();
  expect(sent("undo-commit-preview")).toEqual([]);
});

test("a lost response is settled by the recorded operation, not by a second reset", async () => {
  let attempts = 0;
  let recorded: Record<string, unknown> | undefined;
  const { reset, sent, show } = openDialog((path, body) => {
    if (path === "reset-preview") return Response.json(resetPreview());
    if (path === "reset") {
      attempts += 1;
      if (attempts > 1) return Response.json(resetResult({ mode: "mixed" }));
      recorded = {
        id: "op-1",
        repositoryId: "demo",
        worktreeId: "main",
        clientRequestId: body.clientRequestId,
        kind: "reset",
        status: "succeeded",
        startedAt: "2026-11-19T00:00:00Z",
        finishedAt: "2026-11-19T00:00:01Z",
        summary: "已重置",
        fetchResults: [],
        preview: {},
        parents: [],
        reviewReasons: [],
      };
      throw new TypeError("network lost");
    }
    return Response.json({ operations: recorded ? [recorded] : [] });
  });
  void reset.openReset(target);
  await show();
  await confirmButton().click();

  await expect
    .element(page.getByTestId("git-reset-recovery-cmd"))
    .toBeVisible();
  const requests = sent("reset").map((call) => call.body);
  expect(requests).toHaveLength(2);
  expect(requests[1]).toEqual(requests[0]);
});

test("a rejected reset explains itself and only continues from a new preview", async () => {
  let previews = 0;
  const { reset, sent, show } = openDialog((path) => {
    if (path === "reset-preview") {
      previews += 1;
      return Response.json(
        resetPreview({ confirmationId: `preview-${previews}` }),
      );
    }
    if (path === "reset")
      return Response.json(
        { error: "分支已被其他进程移动", reason: "stale" },
        { status: 409 },
      );
    return Response.json({ operations: [] });
  });
  void reset.openReset(target);
  await show();
  await confirmButton().click();
  await expect.element(page.getByText("分支已被其他进程移动")).toBeVisible();
  await expect.element(confirmButton()).toBeDisabled();

  await page.getByTestId("git-reset-refresh-btn").click();
  await expect.element(confirmButton()).toBeEnabled();
  expect(sent("reset")).toHaveLength(1);
  expect(reset.preview?.confirmationId).toBe("preview-2");
});

test("the result closes while the page behind it still refreshes", async () => {
  const { reset, show } = openDialog(
    (path) =>
      Response.json(
        path === "reset-preview"
          ? resetPreview()
          : path === "reset"
            ? resetResult({ mode: "mixed" })
            : { operations: [] },
      ),
    undefined,
    () => new Promise(() => {}),
  );
  void reset.openReset(target);
  await show();
  await confirmButton().click();
  await page.getByText("关闭", { exact: true }).last().click();
  await expect.poll(() => reset.kind).toBeNull();
});
