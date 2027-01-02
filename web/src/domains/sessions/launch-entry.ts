import type { LaunchEntry } from "./new-session-defaults";

/** The directory a contextual entry starts in, with its workspace if known. */
export function entryDir(
  entry: LaunchEntry | undefined,
  workspaceAvailable: boolean,
) {
  return entry?.kind === "directory"
    ? { ...entry, workspace: workspaceAvailable ? entry.workspace : null }
    : null;
}

/** The instruction a worktree entry suggests; "" for every other entry. */
export function entryPrompt(
  entry: LaunchEntry | undefined,
  workspaceAvailable: boolean,
) {
  return workspaceAvailable && entry?.kind === "worktree"
    ? (entry.prompt ?? "")
    : "";
}
