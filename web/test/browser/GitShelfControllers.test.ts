import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import type {
  GitChangelists,
  GitChangelistsRequest,
  GitPatchPreview,
  GitPatchWriteResult,
  GitShelfEntry,
} from "../../src/contracts/schemas";

const mocks = vi.hoisted(() => ({
  gitChangelists: vi.fn(),
  gitChangelistsUpdate: vi.fn(),
  gitShelfPreview: vi.fn(),
  gitShelfCreate: vi.fn(),
  gitPatchPreview: vi.fn(),
}));

vi.mock("../../src/platform/git-shelf-api", async (importOriginal) => ({
  ...(await importOriginal<
    typeof import("../../src/platform/git-shelf-api")
  >()),
  ...mocks,
}));

import { createGitChangelistsController } from "../../src/hooks/workspace/git-changelists-controller.svelte";
import { createGitPatchDialogController } from "../../src/hooks/workspace/git-patch-dialog.svelte";
import { APIError } from "../../src/platform/api";

const preview: GitPatchPreview = {
  confirmationId: "confirm-1",
  expiresAt: "2026-05-01T10:00:00Z",
  repositoryId: "repo",
  worktreeId: "wt",
  worktreePath: "/work/repo",
  patchSha256: "sha",
  patchBytes: 10,
  files: [
    { path: "a.txt", status: "M", binary: false, additions: 1, deletions: 0 },
  ],
  stagedPaths: [],
  updateIndex: false,
  shelf: null,
  sessions: [],
  blockers: [],
  warnings: [],
};
const entry: GitShelfEntry = {
  id: "shelf-1",
  name: "半成品",
  state: "complete",
  worktreeId: "wt",
  worktreePath: "/work/repo",
  createdAt: "2026-05-01T10:00:00Z",
  patchSha256: "sha",
  patchBytes: 10,
  fileCount: 1,
  additions: 1,
  deletions: 0,
};

const stale = () => new APIError(409, "已变化", "stale");

beforeEach(() => {
  for (const mock of Object.values(mocks)) mock.mockReset();
});

describe("changelists controller", () => {
  const set = (
    revision: number,
    lists: GitChangelists["lists"],
  ): GitChangelists => ({
    repositoryId: "repo",
    worktreeId: "wt",
    revision,
    lists,
  });
  const open = async (first: GitChangelists) => {
    mocks.gitChangelists.mockResolvedValueOnce(first);
    const controller = createGitChangelistsController({
      getRepoId: () => "repo",
      getWorktreeId: () => "wt",
    });
    await controller.refresh();
    return controller;
  };

  it("replays an edit on the grouping another device saved meanwhile", async () => {
    const controller = await open(set(1, [{ id: "a", name: "A", paths: [] }]));
    mocks.gitChangelists.mockResolvedValueOnce(
      set(2, [{ id: "a", name: "A", paths: ["theirs.txt"] }]),
    );
    mocks.gitChangelistsUpdate
      .mockRejectedValueOnce(stale())
      .mockImplementationOnce(
        (_repo: string, _wt: string, request: GitChangelistsRequest) =>
          Promise.resolve(
            set(3, request.lists as unknown as GitChangelists["lists"]),
          ),
      );
    controller.tools.openMove(["mine.txt"]);
    await controller.moveTo("a");
    expect(controller.dialog).toBeNull();
    expect(controller.tools.lists[0]?.paths).toEqual([
      "theirs.txt",
      "mine.txt",
    ]);
    expect(mocks.gitChangelistsUpdate.mock.calls[1]?.[2]).toMatchObject({
      baseRevision: 2,
    });
    expect(controller.tools.error).toBe("");
  });

  it("keeps the name dialog open with its error and the old grouping when saving fails", async () => {
    const controller = await open(set(1, []));
    expect(controller.tools.grouped).toBe(false);
    controller.tools.openMove(["a.txt"]);
    controller.setDialogName("重复");
    mocks.gitChangelistsUpdate.mockRejectedValueOnce(
      new APIError(400, "变更集名称重复"),
    );
    await controller.confirmDialog();
    expect(controller.dialog?.name).toBe("重复");
    expect(controller.dialogError).toContain("变更集名称重复");
    expect(controller.tools.lists).toEqual([]);

    mocks.gitChangelistsUpdate.mockResolvedValueOnce(
      set(2, [{ id: "a", name: "重复", paths: ["a.txt"] }]),
    );
    await controller.confirmDialog();
    expect(controller.dialog).toBeNull();
    expect(controller.tools.grouped).toBe(true);
  });
});

describe("patch dialog controller", () => {
  const open = () => {
    const onRefreshChanges = vi.fn(async () => {});
    const onApplied = vi.fn(async () => {});
    const controller = createGitPatchDialogController({
      getRepoId: () => "repo",
      getWorktreeId: () => "wt",
      patchView: vi.fn(),
      onRefreshChanges,
      onApplied,
    });
    return { controller, onRefreshChanges, onApplied };
  };
  const selection = {
    identities: [
      { path: "a.txt", status: "M", area: "unstaged" as const, mode: "100644" },
    ],
  } as never;
  const result: GitPatchWriteResult = {
    operationId: "op",
    outcome: "completed",
    summary: "已搁置",
    shelf: entry,
    worktree: {} as GitPatchWriteResult["worktree"],
  };

  it("repeats a request whose answer was lost with the same ID and confirmation", async () => {
    const { controller, onApplied } = open();
    mocks.gitShelfPreview.mockResolvedValueOnce(preview);
    controller.openShelve(() => selection, "a.txt");
    await vi.waitFor(() => expect(controller.canConfirm).toBe(true));
    mocks.gitShelfCreate
      .mockRejectedValueOnce(new TypeError("Failed to fetch"))
      .mockResolvedValueOnce(result);
    await controller.confirm();
    expect(controller.state.error).not.toBe("");
    expect(controller.canConfirm).toBe(true);
    await controller.confirm();
    const [first, second] = mocks.gitShelfCreate.mock.calls;
    expect(second?.[2]).toEqual(first?.[2]);
    expect(controller.state.mode).toBeNull();
    expect(onApplied).toHaveBeenCalledOnce();
  });

  it("drops a rejected confirmation and re-reads the changes before the next preview", async () => {
    const { controller, onRefreshChanges } = open();
    mocks.gitShelfPreview.mockResolvedValue(preview);
    controller.openShelve(() => selection, "a.txt");
    await vi.waitFor(() => expect(controller.canConfirm).toBe(true));
    mocks.gitShelfCreate.mockRejectedValueOnce(stale());
    await controller.confirm();
    expect(controller.state.stale).toBe(true);
    expect(controller.state.preview).toBeNull();
    expect(controller.canConfirm).toBe(false);
    await controller.previewAgain();
    expect(onRefreshChanges).toHaveBeenCalledOnce();
    expect(controller.canConfirm).toBe(true);
  });

  it("requires a name, and blocks on issues the preview reports", async () => {
    const { controller } = open();
    mocks.gitShelfPreview.mockResolvedValueOnce(preview);
    controller.openShelve(() => selection, "a.txt");
    await vi.waitFor(() => expect(controller.canConfirm).toBe(true));
    controller.setName("  ");
    expect(controller.canConfirm).toBe(false);
    controller.setName("ok");
    mocks.gitShelfPreview.mockResolvedValueOnce({
      ...preview,
      blockers: [{ code: "shelf_full", message: "已满" }],
    });
    await controller.previewAgain();
    expect(controller.canConfirm).toBe(false);
  });

  it("discards the preview as soon as the pasted patch or the index choice changes", async () => {
    const { controller } = open();
    mocks.gitPatchPreview.mockResolvedValue(preview);
    controller.openImport();
    controller.setPatchText("diff --git a/a.txt b/a.txt");
    controller.importText();
    await vi.waitFor(() => expect(controller.canConfirm).toBe(true));
    controller.setUpdateIndex(true);
    expect(controller.canConfirm).toBe(false);
    await vi.waitFor(() => expect(controller.canConfirm).toBe(true));
    expect(mocks.gitPatchPreview.mock.calls.at(-1)?.[2]).toMatchObject({
      updateIndex: true,
    });
    controller.setPatchText("other");
    expect(controller.canConfirm).toBe(false);
    expect(controller.state.preview).toBeNull();
  });
});
