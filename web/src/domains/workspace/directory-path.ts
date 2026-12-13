const WINDOWS_DRIVE_PREFIX = /^[A-Za-z]:/;
const WINDOWS_DRIVE_ROOT = /^[A-Za-z]:[\\/]*$/;
const WINDOWS_UNC_ROOT = /^\\\\[^\\/]+[\\/]+[^\\/]+[\\/]*$/;

/** Returns the index of the last POSIX or Windows path separator, or -1. */
export function lastPathSeparator(path: string): number {
  return Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
}

/** Chooses the separator style matching an existing POSIX or Windows path. */
function pathSeparatorOf(path: string): "/" | "\\" {
  if (path.includes("\\")) return "\\";
  if (path.includes("/")) return "/";
  return WINDOWS_DRIVE_PREFIX.test(path) ? "\\" : "/";
}

/** Reports whether a directory path is already at a filesystem root. */
export function isRootDirectory(path: string): boolean {
  const trimmed = path.trim();
  if (!trimmed) return false;
  return (
    /^\/+$/.test(trimmed) ||
    WINDOWS_DRIVE_ROOT.test(trimmed) ||
    WINDOWS_UNC_ROOT.test(trimmed)
  );
}

/**
 * Strips trailing separators without collapsing filesystem roots such as `/`,
 * `C:\`, `C:/`, or `\\server\share`.
 */
export function trimDirectoryPath(path: string): string {
  const trimmed = path.trim();
  if (!trimmed) return "";
  if (/^\/+$/.test(trimmed)) return "/";
  if (WINDOWS_DRIVE_ROOT.test(trimmed)) {
    const sep = trimmed.length > 2 && trimmed[2] === "/" ? "/" : "\\";
    return `${trimmed.slice(0, 2)}${sep}`;
  }
  if (WINDOWS_UNC_ROOT.test(trimmed)) {
    return trimmed.replace(/[\\/]+$/, "");
  }
  return trimmed.replace(/[\\/]+$/, "");
}

/** Ensures a directory browse prefix ends with a matching path separator. */
export function ensureDirectoryPrefix(path: string): string {
  const trimmed = path.trim();
  if (!trimmed || trimmed === "~") return "~/";
  const base = trimDirectoryPath(trimmed);
  if (base === "/" || WINDOWS_DRIVE_ROOT.test(base)) return base;
  return `${base}${pathSeparatorOf(base)}`;
}

/** Extracts the directory prefix currently being browsed from a picker query. */
export function currentDirectoryOf(query: string): string {
  if (query === "~") return "~/";
  const index = lastPathSeparator(query);
  if (index >= 0) return query.slice(0, index + 1);
  if (/^[A-Za-z]:$/.test(query)) return `${query}\\`;
  return "./";
}

/** Extracts the final path segment for display and hidden-file filtering. */
export function directoryLeafName(path: string): string {
  const trimmed = trimDirectoryPath(path);
  if (!trimmed || trimmed === "/" || WINDOWS_DRIVE_ROOT.test(trimmed)) {
    return trimmed || "/";
  }
  const index = lastPathSeparator(trimmed);
  return index >= 0 ? trimmed.slice(index + 1) : trimmed;
}

/** Joins a parent directory and a single child segment using matching separators. */
export function joinDirectoryPath(parent: string, name: string): string {
  const base = trimDirectoryPath(parent);
  if (!base) return name;
  if (base === "/" || WINDOWS_DRIVE_ROOT.test(base)) return `${base}${name}`;
  return `${base}${pathSeparatorOf(base)}${name}`;
}

/** Returns the existing parent directory for a POSIX or Windows path. */
export function parentDirectoryPath(path: string): string {
  const trimmed = path.trim();
  if (!trimmed) return "";
  if (trimmed === "~") return "~";
  if (isRootDirectory(trimmed)) return trimDirectoryPath(trimmed);
  const normalized = trimDirectoryPath(trimmed);
  if (!normalized || normalized === "~") return normalized;
  const index = lastPathSeparator(normalized);
  if (index === 0) return "/";
  if (index > 0) {
    const head = normalized.slice(0, index);
    if (/^[A-Za-z]:$/.test(head)) return normalized.slice(0, index + 1);
    return head;
  }
  return "";
}
