import { m } from "$lib/paraglide/messages.js";
import type { GitWorkbenchViewState } from "../../contracts/git-workbench-schemas";
import type {
  GitChangeSelection,
  GitPatchPreview,
  GitPatchWriteResult,
  GitShelfEntry,
} from "../../contracts/schemas";
import {
  generateGitClientRequestId,
  isRecoverableNetworkFailure,
} from "../../domains/workspace/git-operations-model";
import {
  bytesToBase64,
  MAX_PATCH_BYTES,
} from "../../domains/workspace/git-patch-model";
import { canConfirmPreviewModel } from "../../domains/workspace/git-v2-adapter";
import { gitConflictReason } from "../../platform/git-api";
import {
  gitPatchApply,
  gitPatchPreview,
  gitShelfApply,
  gitShelfApplyPreview,
  gitShelfCreate,
  gitShelfPreview,
} from "../../platform/git-shelf-api";
import { LatestRequest } from "../shared/remote-request.svelte";
import type { GitOperationsController } from "./git-operations-controller.svelte";
import { parseGitManageError } from "./git-remotes-controller.svelte";

export type GitPatchDialogMode = "shelve" | "unshelve" | "import";

export interface GitPatchDialogDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
  patchView: (patch: Partial<GitWorkbenchViewState>) => void;
  operations?: GitOperationsController;
  /** Re-reads the working changes so identities match the disk again. */
  onRefreshChanges: () => Promise<void>;
  /** stagedPaths lists the files an import also staged. */
  onApplied: (
    result: GitPatchWriteResult,
    stagedPaths: readonly string[],
  ) => Promise<void>;
}

const flows = {
  shelve: {
    kind: "shelf_create",
    phase: () => m.s7_shelf_create_running(),
    execute: gitShelfCreate,
  },
  unshelve: {
    kind: "shelf_apply",
    phase: () => m.s7_shelf_apply_running(),
    execute: gitShelfApply,
  },
  import: {
    kind: "patch_apply",
    phase: () => m.s7_patch_import_running(),
    execute: gitPatchApply,
  },
} as const;

function closedState() {
  return {
    mode: null as GitPatchDialogMode | null,
    name: "",
    keepEntry: false,
    updateIndex: false,
    entry: null as GitShelfEntry | null,
    fileName: "",
    patchText: "",
    preview: null as GitPatchPreview | null,
    loading: false,
    submitting: false,
    stale: false,
    acknowledgeSessions: false,
    error: "",
  };
}

type PreviewLoader = (
  repoId: string,
  wtId: string,
  signal: AbortSignal,
) => Promise<GitPatchPreview>;

/** One dialog for the three previewed patch writes of a worktree. */
export function createGitPatchDialogController(deps: GitPatchDialogDeps) {
  let dialog = $state(closedState());
  let load: PreviewLoader | undefined;
  let patch: Uint8Array | undefined;
  // Repeating a request whose answer was lost must reuse its ID, so the ID
  // belongs to the preview and not to the click.
  let requestId = "";
  const previewReq = new LatestRequest();

  const isSameTarget = (repoId: string, wtId: string | undefined) =>
    !previewReq.disposed &&
    repoId === deps.getRepoId() &&
    wtId === deps.getWorktreeId();

  function resetTarget() {
    previewReq.cancel();
    load = undefined;
    patch = undefined;
    dialog = closedState();
  }

  function open(mode: GitPatchDialogMode, loader?: PreviewLoader) {
    resetTarget();
    dialog.mode = mode;
    load = loader;
    if (loader) void refreshPreview();
  }

  function clearPreview() {
    previewReq.cancel();
    dialog.preview = null;
    dialog.acknowledgeSessions = false;
    dialog.loading = false;
    dialog.stale = false;
    dialog.error = "";
  }

  async function refreshPreview() {
    clearPreview();
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    const mode = dialog.mode;
    if (!load || !mode) return;
    if (!repoId || !wtId) {
      dialog.error = m.s7_shelf_need_worktree();
      return;
    }
    dialog.loading = true;
    const req = previewReq.begin();
    try {
      const preview = await load(repoId, wtId, req.signal);
      if (!req.current() || !isSameTarget(repoId, wtId)) return;
      dialog.preview = preview;
      requestId = generateGitClientRequestId(flows[mode].kind);
    } catch (err) {
      if (req.reportable() && isSameTarget(repoId, wtId)) {
        dialog.stale = gitConflictReason(err) === "stale";
        dialog.error = parseGitManageError(err);
      }
    } finally {
      if (req.current()) dialog.loading = false;
    }
  }

  async function previewAgain() {
    const mode = dialog.mode;
    clearPreview();
    dialog.loading = true;
    await deps.onRefreshChanges();
    if (dialog.mode === mode) await refreshPreview();
  }

  function setPatch(bytes: Uint8Array, fileName: string) {
    clearPreview();
    dialog.fileName = fileName;
    if (bytes.length > MAX_PATCH_BYTES) {
      patch = undefined;
      dialog.error = m.s7_patch_import_too_large();
      return;
    }
    patch = bytes;
    const patchBase64 = bytesToBase64(bytes);
    load = (repoId, wtId, signal) =>
      gitPatchPreview(
        repoId,
        wtId,
        { patchBase64, updateIndex: dialog.updateIndex },
        signal,
      );
    void refreshPreview();
  }

  const canConfirm = $derived(
    dialog.mode !== null &&
      !dialog.stale &&
      (dialog.mode !== "shelve" || dialog.name.trim() !== "") &&
      canConfirmPreviewModel(
        dialog.preview,
        dialog.loading,
        dialog.submitting,
        dialog.acknowledgeSessions,
      ),
  );

  async function confirm() {
    const { mode, preview } = dialog;
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!mode || !preview || !wtId || !canConfirm) return;
    const flow = flows[mode];
    dialog.submitting = true;
    dialog.error = "";
    deps.operations?.setPhase("running", flow.kind, flow.phase(), {
      clientRequestId: requestId,
    });
    try {
      const result = await flow.execute(repoId, wtId, {
        confirmationId: preview.confirmationId,
        patchSha256: preview.patchSha256,
        clientRequestId: requestId,
        acknowledgeSessions: dialog.acknowledgeSessions,
        ...(mode === "shelve" ? { name: dialog.name.trim() } : {}),
        ...(mode === "unshelve" ? { keepEntry: dialog.keepEntry } : {}),
      });
      if (!isSameTarget(repoId, wtId)) return;
      resetTarget();
      deps.patchView({ statusBanner: result.summary });
      await deps.onApplied(
        result,
        preview.updateIndex ? preview.files.map((file) => file.path) : [],
      );
      if (isSameTarget(repoId, wtId))
        await deps.operations?.refreshOperations(repoId, wtId);
    } catch (err) {
      if (!isSameTarget(repoId, wtId)) return;
      dialog.error = parseGitManageError(err);
      if (!isRecoverableNetworkFailure(err)) {
        dialog.preview = null;
        dialog.acknowledgeSessions = false;
        dialog.stale = gitConflictReason(err) === "stale";
      }
    } finally {
      if (isSameTarget(repoId, wtId)) {
        deps.operations?.clearActive();
        dialog.submitting = false;
      }
    }
  }

  return {
    get state() {
      return dialog;
    },
    get canConfirm() {
      return canConfirm;
    },
    /** resolve re-reads the identities, so a refresh sees current content. */
    openShelve(resolve: () => GitChangeSelection | null, name: string) {
      open("shelve", (repoId, wtId, signal) => {
        const selection = resolve();
        if (!selection) throw new Error(m.s7_shelf_nothing_left());
        return gitShelfPreview(repoId, wtId, selection, signal);
      });
      dialog.name = name;
    },
    openUnshelve(entry: GitShelfEntry) {
      open("unshelve", (repoId, wtId, signal) =>
        gitShelfApplyPreview(repoId, wtId, { shelfId: entry.id }, signal),
      );
      dialog.entry = entry;
    },
    openImport: () => open("import"),
    async importFile(file: File) {
      dialog.patchText = "";
      setPatch(new Uint8Array(await file.arrayBuffer()), file.name);
    },
    importText() {
      setPatch(new TextEncoder().encode(dialog.patchText), "");
    },
    setPatchText(text: string) {
      dialog.patchText = text;
      dialog.fileName = "";
      patch = undefined;
      load = undefined;
      clearPreview();
    },
    setUpdateIndex(updateIndex: boolean) {
      dialog.updateIndex = updateIndex;
      if (patch) void refreshPreview();
    },
    setName(name: string) {
      dialog.name = name;
    },
    setKeepEntry(keepEntry: boolean) {
      dialog.keepEntry = keepEntry;
    },
    setAcknowledgeSessions(acknowledged: boolean) {
      dialog.acknowledgeSessions = acknowledged;
    },
    previewAgain,
    confirm,
    close() {
      if (!dialog.submitting) resetTarget();
    },
    resetTarget,
    dispose() {
      previewReq.dispose();
    },
  };
}

export type GitPatchDialogController = ReturnType<
  typeof createGitPatchDialogController
>;
