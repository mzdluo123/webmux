import { m } from "$lib/paraglide/messages.js";
import type { GitWorkbenchViewState } from "../../contracts/git-workbench-schemas";
import type {
  GitChangeSelection,
  GitPatchExport,
  GitShelfDetail,
  GitShelfEntry,
  GitShelfList,
  GitStageFileIdentity,
} from "../../contracts/schemas";
import type { GitPatchTools } from "../../domains/workspace/git-change-tools";
import { base64ToBytes } from "../../domains/workspace/git-patch-model";
import { saveBlob } from "../../platform/download";
import {
  gitPatchExport,
  gitShelf,
  gitShelfDelete,
  gitShelfPatch,
  gitShelves,
} from "../../platform/git-shelf-api";
import { LatestRequest } from "../shared/remote-request.svelte";
import type { GitOperationsController } from "./git-operations-controller.svelte";
import { createGitPatchDialogController } from "./git-patch-dialog.svelte";
import {
  executeTrackedGitMutation,
  parseGitManageError,
} from "./git-remotes-controller.svelte";

export interface GitShelfControllerDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  patchView: (patch: Partial<GitWorkbenchViewState>) => void;
  getEntryIdentity: (changeId: string) => GitStageFileIdentity | undefined;
  operations?: GitOperationsController;
  onRefreshChanges: () => Promise<void>;
  onPathsStaged: (paths: readonly string[]) => void;
}

export function createGitShelfController(deps: GitShelfControllerDeps) {
  let list = $state.raw<GitShelfList | null>(null);
  // Details are only read once the shelf was opened.
  let opened = false;
  let loadingList = $state(false);
  let listError = $state("");
  let selectedId = $state<string | null>(null);
  let detail = $state.raw<GitShelfDetail | null>(null);
  let loadingDetail = $state(false);
  let exporting = $state(false);
  let deleteTarget = $state.raw<GitShelfEntry | null>(null);
  let deleting = $state(false);
  let deleteError = $state("");
  const listReq = new LatestRequest();
  const detailReq = new LatestRequest();

  const dialog = createGitPatchDialogController({
    getRepoId: deps.getRepoId,
    getWorktreeId: deps.getWorktreeId,
    patchView: deps.patchView,
    operations: deps.operations,
    onRefreshChanges: deps.onRefreshChanges,
    onApplied: async (result, stagedPaths) => {
      deps.onPathsStaged(stagedPaths);
      await Promise.all([
        refresh(result.shelf?.id ?? selectedId),
        deps.onRefreshChanges(),
      ]);
    },
  });

  function resetTarget() {
    listReq.cancel();
    detailReq.cancel();
    dialog.resetTarget();
    list = null;
    loadingList = false;
    listError = "";
    opened = false;
    selectedId = null;
    detail = null;
    loadingDetail = false;
    exporting = false;
    deleteTarget = null;
    deleting = false;
    deleteError = "";
  }

  async function select(id: string | null) {
    const repoId = deps.getRepoId();
    detailReq.cancel();
    selectedId = id;
    if (!id || !repoId) {
      detail = null;
      loadingDetail = false;
      return;
    }
    if (detail?.entry.id !== id) detail = null;
    loadingDetail = true;
    const req = detailReq.begin();
    try {
      const next = await gitShelf(repoId, id, req.signal);
      if (req.current()) detail = next;
    } catch (err) {
      if (req.reportable())
        deps.patchView({ statusBanner: parseGitManageError(err) });
    } finally {
      if (req.current()) loadingDetail = false;
    }
  }

  async function refresh(preferredId: string | null = selectedId) {
    const repoId = deps.getRepoId();
    if (!repoId) return;
    loadingList = true;
    const req = listReq.begin();
    try {
      const next = await gitShelves(repoId, req.signal);
      if (!req.current()) return;
      list = next;
      listError = "";
      if (!opened) return;
      const kept = next.entries.find((entry) => entry.id === preferredId);
      await select((kept ?? next.entries[0])?.id ?? null);
    } catch (err) {
      if (req.reportable()) listError = parseGitManageError(err);
    } finally {
      if (req.current()) loadingList = false;
    }
  }

  function ensureSelection() {
    opened = true;
    if (selectedId === null) void select(list?.entries[0]?.id ?? null);
  }

  function selectionOf(
    changeIds: readonly string[],
    part: Omit<GitChangeSelection, "identities"> = {},
  ): GitChangeSelection | null {
    const identities = changeIds.flatMap(
      (id) => deps.getEntryIdentity(id) ?? [],
    );
    return identities.length > 0 ? { identities, ...part } : null;
  }

  async function download(load: () => Promise<GitPatchExport>) {
    if (exporting) return;
    const repoId = deps.getRepoId();
    exporting = true;
    try {
      const patch = await load();
      if (repoId !== deps.getRepoId()) return;
      saveBlob(
        document,
        new Blob([base64ToBytes(patch.patchBase64)], { type: "text/x-patch" }),
        patch.fileName,
      );
      deps.patchView({
        statusBanner: [
          m.s7_patch_exported_banner({
            count: patch.files.length,
            name: patch.fileName,
          }),
          ...patch.warnings.map((warning) => warning.message),
        ].join(" "),
      });
    } catch (err) {
      if (repoId === deps.getRepoId())
        deps.patchView({ statusBanner: parseGitManageError(err) });
    } finally {
      exporting = false;
    }
  }

  function shelve(resolve: () => GitChangeSelection | null) {
    const identities = resolve()?.identities ?? [];
    const name = identities[0]?.path.split("/").at(-1) ?? "";
    dialog.openShelve(
      resolve,
      identities.length > 1
        ? m.s7_shelf_default_name({ name, count: identities.length })
        : name,
    );
  }

  const tools: GitPatchTools = {
    shelveFiles: (changeIds) => shelve(() => selectionOf(changeIds)),
    shelveHunk: (changeId, hunkId) =>
      shelve(() => selectionOf([changeId], { hunkIds: [hunkId] })),
    shelveLines: (changeId, selections) =>
      shelve(() =>
        selectionOf([changeId], {
          lineSelections: selections.map((selection) => ({
            hunkId: selection.hunkId,
            lineIndices: [...selection.lineIndices],
          })),
        }),
      ),
    exportFiles(changeIds) {
      const selection = selectionOf(changeIds);
      const wtId = deps.getWorktreeId();
      if (selection && wtId)
        void download(() => gitPatchExport(deps.getRepoId(), wtId, selection));
    },
  };

  async function confirmDelete() {
    const target = deleteTarget;
    if (!target || deleting) return;
    await executeTrackedGitMutation({
      getRepoId: deps.getRepoId,
      getWorktreeId: deps.getWorktreeId,
      isAlive: () => !listReq.disposed,
      operations: deps.operations,
      opKind: "shelf_delete",
      progressText: m.s7_shelf_delete_running(),
      setSubmitting: (busy) => (deleting = busy),
      setDialogError: (message) => (deleteError = message),
      exec: (repoId, clientRequestId) =>
        gitShelfDelete(repoId, target.id, {
          patchSha256: target.patchSha256,
          clientRequestId,
        }),
      afterSuccess: async (result) => {
        deleteTarget = null;
        deps.patchView({ statusBanner: result.summary });
        await refresh();
      },
    });
  }

  return {
    get entries() {
      return list?.entries ?? [];
    },
    get full() {
      return list !== null && list.totalCount >= list.maxCount;
    },
    get loadingList() {
      return loadingList;
    },
    get listError() {
      return listError;
    },
    get selectedId() {
      return selectedId;
    },
    get detail() {
      return detail;
    },
    get loadingDetail() {
      return loadingDetail;
    },
    get exporting() {
      return exporting;
    },
    get deleteTarget() {
      return deleteTarget;
    },
    get deleting() {
      return deleting;
    },
    get deleteError() {
      return deleteError;
    },
    dialog,
    tools,
    refresh,
    select,
    ensureSelection,
    exportEntry: (entry: GitShelfEntry) =>
      void download(() => gitShelfPatch(deps.getRepoId(), entry.id)),
    openDelete(entry: GitShelfEntry) {
      deleteError = "";
      deleteTarget = entry;
    },
    closeDelete() {
      if (!deleting) deleteTarget = null;
    },
    confirmDelete,
    resetTarget,
    dispose() {
      listReq.dispose();
      detailReq.dispose();
      dialog.dispose();
    },
  };
}
