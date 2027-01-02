import type {
  GitChangelist,
  GitChangelistInput,
} from "../../contracts/schemas";
import type {
  GitChangeGroup,
  GitWorkingChange,
} from "../../contracts/git-workbench-schemas";
import { groupWorkingChanges } from "./git-workbench-state";

/** One section of the working changes list. */
export interface GitChangeSection {
  key: GitChangeGroup | `list:${string}`;
  /** Set when grouped by changelist; null is the ungrouped rest. */
  listId?: string | null;
  name: string;
  items: GitWorkingChange[];
  /** Paths of the changelist that currently have no change. */
  idlePaths: string[];
}

/** Shelving and staging only take changes that are not staged yet. */
export function isWorktreeChange(change: GitWorkingChange): boolean {
  return change.group === "unstaged" || change.group === "untracked";
}

const statusKeys = ["conflicted", "staged", "unstaged", "untracked"] as const;

/** Lists the sections by Git state, or by changelist when lists are given. */
export function changeSections(
  changes: readonly GitWorkingChange[],
  lists?: readonly GitChangelist[],
): GitChangeSection[] {
  if (lists) return changelistSections(changes, lists);
  const groups = groupWorkingChanges(changes);
  return statusKeys.map((key) => ({
    key,
    name: "",
    items: groups[key],
    idlePaths: [],
  }));
}

/**
 * Conflicts come first whatever their list, because they block everything
 * else. A renamed file follows the list of its old path until its new path is
 * assigned itself. The last section holds the paths without a list.
 */
function changelistSections(
  changes: readonly GitWorkingChange[],
  lists: readonly GitChangelist[],
): GitChangeSection[] {
  const present = new Set(
    changes.flatMap((change) => [change.path, change.oldPath ?? change.path]),
  );
  const sections = lists.map<GitChangeSection>((list) => ({
    key: `list:${list.id}`,
    listId: list.id,
    name: list.name,
    items: [],
    idlePaths: list.paths.filter((path) => !present.has(path)),
  }));
  const byPath = new Map(
    lists.flatMap((list, index) =>
      list.paths.map((path) => [path, sections[index]!] as const),
    ),
  );
  const rest: GitChangeSection = {
    key: "list:",
    listId: null,
    name: "",
    items: [],
    idlePaths: [],
  };
  const conflicted: GitChangeSection = {
    key: "conflicted",
    name: "",
    items: [],
    idlePaths: [],
  };
  for (const change of changes) {
    const section =
      change.group === "conflicted"
        ? conflicted
        : (byPath.get(change.path) ?? byPath.get(change.oldPath ?? "") ?? rest);
    section.items.push(change);
  }
  return [
    ...(conflicted.items.length > 0 ? [conflicted] : []),
    ...sections,
    rest,
  ];
}

/** Moves paths into one list, or out of every list when target is null. */
export function assignPaths(
  lists: readonly GitChangelistInput[],
  paths: readonly string[],
  target: string | null,
): GitChangelistInput[] {
  const moved = new Set(paths);
  return lists.map((list) => ({
    ...list,
    paths: [
      ...list.paths.filter((path) => !moved.has(path)),
      ...(target !== null && list.id === target ? moved : []),
    ],
  }));
}

/** Creates a list holding paths, taking them out of the other lists. */
export function createList(
  lists: readonly GitChangelistInput[],
  name: string,
  paths: readonly string[],
): GitChangelistInput[] {
  return [...assignPaths(lists, paths, null), { name, paths: [...paths] }];
}

export function removePaths(
  lists: readonly GitChangelistInput[],
  listId: string,
  paths: readonly string[],
): GitChangelistInput[] {
  const removed = new Set(paths);
  return lists.map((list) =>
    list.id === listId
      ? { ...list, paths: list.paths.filter((path) => !removed.has(path)) }
      : list,
  );
}
