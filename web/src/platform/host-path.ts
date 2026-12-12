import { activeHostId } from "./storage";

const hostPrefixPattern = /^\/h\/([A-Za-z0-9_-]{1,64})(?:\/(.*))?$/;
const remoteForwardNextPattern = /^\/hosts\/([A-Za-z0-9_-]{1,64})\/forward\//;

const globalRoutes = new Set([
  "/setup",
  "/onboarding",
  "/pair",
  "/forward-auth",
  "/settings/relay",
]);

export interface ParsedHostPath {
  hostId: string | null;
  innerPath: string;
}

/** Splits `/h/<hostId>/...` into its host namespace and inner application path. */
export function parseHostPath(pathname: string): ParsedHostPath {
  const match = hostPrefixPattern.exec(pathname);
  if (!match?.[1]) return { hostId: null, innerPath: pathname };
  const tail = match[2] ?? "";
  return {
    hostId: match[1],
    innerPath: tail ? `/${tail}` : "/",
  };
}

/** Returns the application pathname stripped of any `/h/<hostId>` prefix. */
export function stripHostPrefix(pathname: string): string {
  return parseHostPath(pathname).innerPath;
}

/**
 * Formats an inner app path (with optional query/hash) for `hostId`.
 * In single-host or local-host mode (`hostId === null`), returns `path` as-is.
 */
export function hostRoutePath(
  path: string,
  hostId: string | null = activeHostId(),
): string {
  if (!hostId || hostId === "local") return path;
  if (!path.startsWith("/") || path.startsWith("//")) return path;
  const splitIndex = path.search(/[?#]/);
  const pathname = splitIndex === -1 ? path : path.slice(0, splitIndex);
  const suffix = splitIndex === -1 ? "" : path.slice(splitIndex);
  if (
    pathname.startsWith("/h/") ||
    pathname.startsWith("/hosts/") ||
    pathname.startsWith("/forward/") ||
    globalRoutes.has(pathname)
  ) {
    return path;
  }
  const prefixed =
    pathname === "/" ? `/h/${hostId}` : `/h/${hostId}${pathname}`;
  return prefixed + suffix;
}

/** Returns the `/forward/_auth` form POST action for a validated `next` path. */
export function forwardAuthAction(next: string): string {
  const remote = remoteForwardNextPattern.exec(next);
  if (remote?.[1]) return `/hosts/${remote[1]}/forward/_auth`;
  return "/forward/_auth";
}
