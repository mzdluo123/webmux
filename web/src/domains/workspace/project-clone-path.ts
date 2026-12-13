import {
  joinDirectoryPath,
  lastPathSeparator,
  parentDirectoryPath,
  trimDirectoryPath,
} from "./directory-path";

/** A filename suggestion only; the server validates transport and target. */
export function suggestProjectClonePath(
  parent: string,
  remote: string,
): string {
  const address = remote.trim().replace(/\/+$/, "");
  if (!parent || /[?#\r\n]/.test(address)) return "";
  const name = address
    .slice(Math.max(address.lastIndexOf("/"), address.lastIndexOf(":")) + 1)
    .replace(/\.git$/i, "");
  if (!/^[a-zA-Z0-9_.-]+$/.test(name) || name === "." || name === "..")
    return "";
  return joinDirectoryPath(parent, name);
}

/** Returns the existing parent directory prefix for a target clone path. */
export function parentDirectoryOf(path: string): string {
  return parentDirectoryPath(path);
}

/**
 * Updates a clone destination after choosing a new parent directory.
 * Manual target names stay intact; automatic paths follow the remote URL.
 */
export function rebaseClonePath(
  currentPath: string,
  nextParent: string,
  remote: string,
  manual: boolean,
): string {
  const parent = trimDirectoryPath(nextParent);
  if (!parent) return currentPath;
  if (manual) {
    const trimmedCurrent = trimDirectoryPath(currentPath);
    const sep = lastPathSeparator(trimmedCurrent);
    const leaf = sep >= 0 ? trimmedCurrent.slice(sep + 1) : trimmedCurrent;
    if (
      leaf &&
      /^[a-zA-Z0-9_.-]+$/.test(leaf) &&
      leaf !== "." &&
      leaf !== ".."
    ) {
      return joinDirectoryPath(parent, leaf);
    }
  }
  return suggestProjectClonePath(parent, remote) || parent;
}
