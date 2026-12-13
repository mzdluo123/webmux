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
  return `${parent.replace(/\/+$/, "")}/${name}`;
}

/** Returns the existing parent directory prefix for a target clone path. */
export function parentDirectoryOf(path: string): string {
  const trimmed = path.trim();
  if (!trimmed) return "";
  if (trimmed === "/" || trimmed === "~") return trimmed;
  const normalized = trimmed.replace(/\/+$/, "");
  if (!normalized) return "/";
  const index = normalized.lastIndexOf("/");
  if (index === 0) return "/";
  if (index > 0) return normalized.slice(0, index);
  return "";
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
  const trimmedParent = nextParent.trim();
  const parent =
    trimmedParent === "/" ? "/" : trimmedParent.replace(/\/+$/, "");
  if (!parent) return currentPath;
  if (manual) {
    const trimmedCurrent = currentPath.trim().replace(/\/+$/, "");
    const sep = trimmedCurrent.lastIndexOf("/");
    const leaf = sep >= 0 ? trimmedCurrent.slice(sep + 1) : trimmedCurrent;
    if (
      leaf &&
      /^[a-zA-Z0-9_.-]+$/.test(leaf) &&
      leaf !== "." &&
      leaf !== ".."
    ) {
      return `${parent === "/" ? "" : parent}/${leaf}`;
    }
  }
  return suggestProjectClonePath(parent, remote) || parent;
}
