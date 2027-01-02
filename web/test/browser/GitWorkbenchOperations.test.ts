import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import {
  type GitCommitOutcome,
  type GitWorkbenchViewState,
} from "../../src/contracts/git-workbench-schemas";
import { runConfirmCommitFlow } from "../../src/hooks/workspace/git-commit-execution";
import { createGitOperationsController } from "../../src/hooks/workspace/git-operations-controller.svelte";
import { buildGitWorkbenchFixture } from "../../stories/git-workbench-fixtures";
import Harness from "./GitWorkbenchHarness.svelte";

afterEach(async () => {
  vi.restoreAllMocks();
  localStorage.clear();
  try {
    await cleanup();
    await userEvent.cleanup();
  } finally {
    await page.viewport(1280, 900);
  }
});

test("renders compact operation trigger across desktop and phone viewports and expands operation history popover within viewport", async () => {
  await page.viewport(1280, 900);
  const initialState = buildGitWorkbenchFixture("commit-needs-review");
  await render(Harness, { initialState });

  const statusBar = page.getByTestId("git-operations-popover-trigger");
  await expect.element(statusBar).toBeVisible();
  const desktopHeight = statusBar.element().getBoundingClientRect().height;
  expect(desktopHeight).toBeGreaterThanOrEqual(32);
  expect(desktopHeight).toBeLessThanOrEqual(44);
  expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
    window.innerWidth,
  );

  // Check Phone viewport (390x844) does NOT inflate status bar beyond 44px or overflow horizontally
  await page.viewport(390, 844);
  const phoneHeight = statusBar.element().getBoundingClientRect().height;
  expect(phoneHeight).toBeGreaterThanOrEqual(32);
  expect(phoneHeight).toBeLessThanOrEqual(44);
  expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
    window.innerWidth,
  );

  // Open operation history popover on Phone viewport and inspect collision-padded bounds & redacted output
  const trigger = page.getByTestId("git-operations-popover-trigger");
  await trigger.click();

  const popover = page.getByTestId("git-operations-popover");
  await expect.element(popover).toBeVisible();
  const rect = popover.element().getBoundingClientRect();
  expect(rect.left).toBeGreaterThanOrEqual(0);
  expect(rect.right).toBeLessThanOrEqual(window.innerWidth);
  expect(rect.top).toBeGreaterThanOrEqual(0);
  expect(rect.bottom).toBeLessThanOrEqual(window.innerHeight);

  await expect.element(popover.getByText("op:8f31c0d9e4")).toBeVisible();
  await expect
    .element(popover.getByTestId("git-operation-output"))
    .toBeVisible();
});

test("keeps empty operations popover compact and caps tall operation lists at 26rem with internal scroll", async () => {
  await page.viewport(1280, 900);
  const emptyState = {
    ...buildGitWorkbenchFixture("commit-needs-review"),
    operations: [],
    activeOperation: null,
    statusBanner: "",
  };
  await render(Harness, { initialState: emptyState });

  const trigger = page.getByTestId("git-operations-popover-trigger");
  await trigger.click();
  const popover = page.getByTestId("git-operations-popover");
  await expect.element(popover).toBeVisible();
  const emptyHeight = popover.element().getBoundingClientRect().height;
  expect(emptyHeight).toBeLessThan(200);

  await cleanup();
  const baseOp = buildGitWorkbenchFixture("commit-needs-review").operations[0]!;
  const manyOps = Array.from({ length: 12 }, (_, idx) => ({
    ...baseOp,
    id: `op-many-${idx.toString().padStart(4, "0")}`,
    summary: `Operation ${idx + 1} summary`,
    sanitizedOutput: Array.from(
      { length: 12 },
      (__, line) => `line ${line + 1}`,
    ).join("\n"),
  }));
  await render(Harness, {
    initialState: {
      ...emptyState,
      operations: manyOps,
    },
  });
  await page.getByTestId("git-operations-popover-trigger").click();
  const tallPopover = page.getByTestId("git-operations-popover");
  await expect.element(tallPopover).toBeVisible();
  const tallHeight = tallPopover.element().getBoundingClientRect().height;
  expect(tallHeight).toBeGreaterThan(300);
  expect(tallHeight).toBeLessThanOrEqual(417);
  const viewports = Array.from(
    tallPopover
      .element()
      .querySelectorAll<HTMLElement>("[data-slot=scroll-area-viewport]"),
  );
  expect(viewports.some((el) => el.scrollHeight > el.clientHeight)).toBe(true);
});

test("blocks blind commit re-submission when last operation is uncertain until user refreshes and verifies", async () => {
  await page.viewport(1280, 900);
  const initialState = {
    ...buildGitWorkbenchFixture("operation-uncertain"),
    mode: "commit" as const,
  };
  await render(Harness, { initialState });

  const banner = page.getByTestId("git-commit-outcome-banner");
  await expect.element(banner).toBeVisible();
  expect(banner.element().textContent).toContain("[uncertain]");

  const previewBtn = page.getByRole("button", { name: "提交预览…" });
  const pushBtn = page.getByRole("button", { name: "提交并推送…" });
  await expect.element(previewBtn).toBeDisabled();
  await expect.element(pushBtn).toBeDisabled();

  await banner.getByRole("button", { name: "刷新历史与暂存区核实" }).click();
  await expect.element(previewBtn).toBeEnabled();
});

test("recovers in-flight commit on network failure via GET /git/operations without duplicate POST /git/commit", async () => {
  let commitPostCount = 0;
  let capturedClientReqId = "";

  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = typeof input === "string" ? input : input.toString();
    if (
      url.endsWith("/api/repositories/repo-story/worktrees/wt-main/git/commit")
    ) {
      commitPostCount += 1;
      const body = JSON.parse(String(init?.body ?? "{}")) as {
        clientRequestId?: string;
      };
      capturedClientReqId = body.clientRequestId ?? "";
      throw new TypeError("Failed to fetch");
    }
    if (url.includes("/api/repositories/repo-story/git/operations")) {
      return new Response(
        JSON.stringify({
          operations: [
            {
              id: "op-recovered-browser-1",
              repositoryId: "repo-story",
              worktreeId: "wt-main",
              clientRequestId: capturedClientReqId,
              kind: "commit",
              status: "succeeded",
              preview: {
                worktreePath: "/work/webmux",
                headState: "branch",
                branch: "main",
                headOid: "2222222222222222222222222222222222222222",
                expectedTreeOid: "7316cdbc05a7070b8a86588a9bbaaf90fddca4e4",
              },
              subject: "feat(git): stage S workbench foundations",
              actualOid: "9999999999999999999999999999999999999999",
              actualTreeOid: "7316cdbc05a7070b8a86588a9bbaaf90fddca4e4",
              parents: ["2222222222222222222222222222222222222222"],
              fetchResults: [],
              reviewReasons: [],
              summary:
                "已提交 9999999：feat(git): stage S workbench foundations",
              sanitizedOutput:
                "[main 9999999] feat(git): stage S workbench foundations",
              startedAt: "2026-04-14T10:00:00Z",
              finishedAt: "2026-04-14T10:00:01Z",
            },
          ],
        }),
        {
          status: 200,
          headers: { "Content-Type": "application/json" },
        },
      );
    }
    throw new Error(`Unexpected fetch URL: ${url}`);
  });

  let restoredOutcome: GitCommitOutcome | null = null;
  const opsCtrl = createGitOperationsController({
    getRepoId: () => "repo-story",
    getWorktreeId: () => "wt-main",
    onOutcomeRestored: (o) => {
      restoredOutcome = o;
    },
    onStatusBanner: () => {},
  });

  let view: GitWorkbenchViewState = buildGitWorkbenchFixture("commit-preview");

  await runConfirmCommitFlow({
    repoId: "repo-story",
    wtId: "wt-main",
    confirmationId: "confirm-browser-1",
    current: view,
    signal: new AbortController().signal,
    operations: opsCtrl,
    clearWebmuxStaged: () => {},
    refreshStaging: async () => {},
    patchView: (patch) => {
      view = { ...view, ...patch };
    },
  });

  expect(commitPostCount).toBe(1);
  expect(capturedClientReqId).toMatch(/^commit-/);
  expect(view.commitPreview).toBeNull();
  expect(view.commitMessage).toBe("");
  expect(view.lastCommitOutcome?.status).toBe("matched");
  expect(view.lastCommitOutcome?.operationId).toBe("op-recovered-browser-1");
  expect(restoredOutcome).toBeNull();
  opsCtrl.dispose();
});

test("operations.resetTarget clears fetching and drops cross-repository runFetch status updates", async () => {
  const fetchGate = Promise.withResolvers<Response>();
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = String(input);
    if (url.endsWith("/api/repositories/repo-a/fetch")) {
      return fetchGate.promise;
    }
    throw new Error(`Unexpected fetch URL: ${url}`);
  });

  let activeRepo = "repo-a";
  let activeWt: string | undefined = "wt-a";
  const banners: string[] = [];
  const updatedRepoIds: string[] = [];
  const reloadCalls: string[] = [];

  const opsCtrl = createGitOperationsController({
    getRepoId: () => activeRepo,
    getWorktreeId: () => activeWt,
    onOutcomeRestored: () => {},
    onStatusBanner: (b) => banners.push(b),
    onRepositoryUpdated: (r) => updatedRepoIds.push(r.id),
    onReloadTarget: async (r) => {
      reloadCalls.push(r?.id ?? "none");
    },
  });

  try {
    const fetchPromise = opsCtrl.runFetch();
    expect(opsCtrl.fetching).toBe(true);

    activeRepo = "repo-b";
    activeWt = "wt-b";
    opsCtrl.resetTarget();
    expect(opsCtrl.fetching).toBe(false);
    expect(opsCtrl.active).toBeNull();

    fetchGate.resolve(
      Response.json({
        results: [{ remote: "origin", status: "ok", message: "" }],
        repository: {
          id: "repo-a",
          name: "repo-a",
          commonDir: "/repos/a/.git",
          anchorPath: "/repos/a",
          availability: "available",
          error: "",
          checkedAt: "2026-11-19T00:00:00Z",
          lastFetchedAt: "2026-11-19T00:00:01Z",
          initInstruction: "",
          worktrees: [],
        },
      }),
    );

    await fetchPromise;
    expect(updatedRepoIds).toEqual(["repo-a"]);
    expect(banners).toEqual([]);
    expect(reloadCalls).toEqual([]);
  } finally {
    opsCtrl.dispose();
  }
});

test("follows an operation left running by a server restart until it settles", async () => {
  let status = "running";
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = String(input);
    if (url.includes("/api/repositories/repo-story/git/operations")) {
      return Response.json({
        operations: [
          {
            id: "op-survivor",
            repositoryId: "repo-story",
            worktreeId: "wt-main",
            clientRequestId: "commit-elsewhere",
            kind: "commit",
            status,
            preview: {
              worktreePath: "/work/webmux",
              headState: "branch",
              branch: "main",
              headOid: "2222222222222222222222222222222222222222",
            },
            parents: [],
            fetchResults: [],
            reviewReasons: [],
            summary: status === "running" ? "still running" : "committed",
            sanitizedOutput: "",
            startedAt: "2026-04-14T10:00:00Z",
            finishedAt: status === "running" ? null : "2026-04-14T10:00:09Z",
          },
        ],
      });
    }
    throw new Error(`Unexpected fetch URL: ${url}`);
  });
  const reload = vi.fn(async () => {});
  const opsCtrl = createGitOperationsController({
    getRepoId: () => "repo-story",
    getWorktreeId: () => "wt-main",
    onOutcomeRestored: () => {},
    onStatusBanner: () => {},
    onFollowedSettled: reload,
  });
  try {
    await opsCtrl.refreshOperations();
    expect(opsCtrl.active).toMatchObject({
      phase: "running",
      operationId: "op-survivor",
      summary: "still running",
    });
    expect(reload).not.toHaveBeenCalled();
    status = "succeeded";
    await expect.poll(() => opsCtrl.active, { timeout: 8000 }).toBeNull();
    expect(opsCtrl.operations[0]?.status).toBe("succeeded");
    expect(reload).toHaveBeenCalledOnce();
  } finally {
    opsCtrl.dispose();
  }
});
