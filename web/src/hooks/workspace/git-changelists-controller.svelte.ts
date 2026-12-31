import type {
  GitChangelist,
  GitChangelistInput,
  GitChangelists,
} from "../../contracts/schemas";
import type { GitChangelistTools } from "../../domains/workspace/git-change-tools";
import {
  assignPaths,
  createList,
  removePaths,
} from "../../domains/workspace/git-changelists-model";
import { gitConflictReason } from "../../platform/git-api";
import {
  gitChangelists,
  gitChangelistsUpdate,
} from "../../platform/git-shelf-api";
import { LatestRequest } from "../shared/remote-request.svelte";
import { parseGitManageError } from "./git-remotes-controller.svelte";

export interface GitChangelistsControllerDeps {
  getRepoId: () => string;
  getWorktreeId: () => string | undefined;
}

type ChangelistDialog =
  | { kind: "create" | "move"; name: string; paths: readonly string[] }
  | { kind: "rename" | "delete"; name: string; list: GitChangelist };

export function createGitChangelistsController(
  deps: GitChangelistsControllerDeps,
) {
  let set = $state.raw<GitChangelists | null>(null);
  let choice = $state<boolean | null>(null);
  let saving = $state(false);
  let error = $state("");
  let dialog = $state<ChangelistDialog | null>(null);
  const loadReq = new LatestRequest();

  const isSameTarget = (repoId: string, wtId: string) =>
    !loadReq.disposed &&
    repoId === deps.getRepoId() &&
    wtId === deps.getWorktreeId();

  function resetTarget() {
    loadReq.cancel();
    set = null;
    choice = null;
    saving = false;
    error = "";
    dialog = null;
  }

  async function refresh() {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || !wtId || saving) return;
    const req = loadReq.begin();
    try {
      const next = await gitChangelists(repoId, wtId, req.signal);
      if (!req.current()) return;
      set = next;
      error = "";
    } catch (err) {
      if (req.reportable()) error = parseGitManageError(err);
    }
  }

  /**
   * Saves an edit of the grouping. When another device saved first, the edit
   * is applied once more to the reloaded grouping, which keeps both changes.
   */
  async function save(
    edit: (lists: readonly GitChangelistInput[]) => GitChangelistInput[],
  ): Promise<boolean> {
    const repoId = deps.getRepoId();
    const wtId = deps.getWorktreeId();
    if (!repoId || !wtId || saving) return false;
    loadReq.cancel();
    saving = true;
    error = "";
    try {
      const put = (base: GitChangelists) =>
        gitChangelistsUpdate(repoId, wtId, {
          baseRevision: base.revision,
          lists: edit(base.lists),
        });
      const base = set ?? (await gitChangelists(repoId, wtId));
      const next = await put(base).catch(async (err: unknown) => {
        if (gitConflictReason(err) !== "stale") throw err;
        return put(await gitChangelists(repoId, wtId));
      });
      if (!isSameTarget(repoId, wtId)) return false;
      set = next;
      return true;
    } catch (err) {
      if (isSameTarget(repoId, wtId)) error = parseGitManageError(err);
      return false;
    } finally {
      if (isSameTarget(repoId, wtId)) saving = false;
    }
  }

  const tools: GitChangelistTools = {
    get lists() {
      return set?.lists ?? [];
    },
    get grouped() {
      return choice ?? (set?.lists.length ?? 0) > 0;
    },
    get saving() {
      return saving;
    },
    get error() {
      return dialog ? "" : error;
    },
    setGrouped(grouped) {
      choice = grouped;
    },
    openMove(paths) {
      error = "";
      const kind = set?.lists.length ? "move" : "create";
      dialog = { kind, name: "", paths };
    },
    openCreate() {
      error = "";
      dialog = { kind: "create", name: "", paths: [] };
    },
    openRename(list) {
      error = "";
      dialog = { kind: "rename", name: list.name, list };
    },
    openDelete(list) {
      error = "";
      dialog = { kind: "delete", name: list.name, list };
    },
    removeIdle: (listId, paths) =>
      void save((lists) => removePaths(lists, listId, paths)),
  };

  async function confirmDialog() {
    const current = dialog;
    const name = current?.name.trim();
    if (!current || !name || current.kind === "move") return;
    const saved = await save((lists) => {
      if ("paths" in current) return createList(lists, name, current.paths);
      if (current.kind === "delete")
        return lists.filter((list) => list.id !== current.list.id);
      return lists.map((list) =>
        list.id === current.list.id ? { ...list, name } : list,
      );
    });
    if (!saved) return;
    dialog = null;
    if (current.kind === "create") choice = true;
  }

  async function moveTo(listId: string | null) {
    const current = dialog;
    if (current?.kind !== "move") return;
    if (await save((lists) => assignPaths(lists, current.paths, listId)))
      dialog = null;
  }

  return {
    tools,
    get dialog() {
      return dialog;
    },
    get saving() {
      return saving;
    },
    get dialogError() {
      return dialog ? error : "";
    },
    setDialogName(name: string) {
      if (dialog) dialog.name = name;
    },
    confirmDialog,
    moveTo,
    /** Turns the open move dialog into naming a new list for its paths. */
    nameNewList() {
      if (dialog?.kind === "move")
        dialog = { kind: "create", name: "", paths: dialog.paths };
    },
    closeDialog() {
      if (!saving) dialog = null;
    },
    refresh,
    resetTarget,
    dispose: () => loadReq.dispose(),
  };
}
