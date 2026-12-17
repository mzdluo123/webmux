import { activeHostId } from "./storage";

const hostPrefixPattern = /^\/h\/([A-Za-z0-9_-]{1,64})(?:\/(.*))?$/;
const remoteForwardNextPattern = /^\/hosts\/([A-Za-z0-9_-]{1,64})\/forward\//;
const sessionIdPattern = /^[a-z2-7]{8}$/;
const hostIdPattern = /^[A-Za-z0-9_-]{1,64}$/;

const settingsRoutes = new Set([
  "/settings",
  "/settings/tunnel",
  "/settings/tailscale",
  "/settings/relay",
]);

const globalRoutes = new Set([
  "/setup",
  "/onboarding",
  "/pair",
  "/forward-auth",
  ...settingsRoutes,
]);

export interface ParsedHostPath {
  hostId: string | null;
  innerPath: string;
}

/** Reports whether an inner pathname belongs to the global primary-owned settings surface. */
export function isSettingsPathname(pathname: string): boolean {
  return settingsRoutes.has(pathname);
}

/** Builds a global `/settings` href preserving source host/session return parameters. */
export function buildSettingsHref(
  options: {
    hostId?: string | null;
    sessionId?: string;
    hash?: string;
  } = {},
): string {
  const params = new URLSearchParams();
  const host = options.hostId === undefined ? activeHostId() : options.hostId;
  if (host && host !== "local" && hostIdPattern.test(host)) {
    params.set("host", host);
  }
  if (options.sessionId && sessionIdPattern.test(options.sessionId)) {
    params.set("session", options.sessionId);
  }
  const query = params.toString();
  const cleanHash = options.hash ? options.hash.replace(/^#/, "") : "";
  return `/settings${query ? `?${query}` : ""}${cleanHash ? `#${cleanHash}` : ""}`;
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

/** Resolve legacy deep links without adding an extra browser history entry. */
export function legacyHome(path: string) {
  const { hostId, innerPath } = parseHostPath(path);
  return innerPath === "/new" ? hostRoutePath("/", hostId) : null;
}
