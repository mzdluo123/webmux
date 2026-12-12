import type {
  HostSummary,
  Repository,
  SessionInfo,
} from "../../contracts/schemas";
import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";

export interface UnifiedPlainSessionItem {
  readonly key: string;
  readonly hostId: string;
  readonly host: HostSummary;
  readonly session: SessionInfo;
  readonly icon: string;
}

export interface UnifiedPinnedItem extends UnifiedPlainSessionItem {
  readonly repositories: readonly Repository[];
}

function toPlainItem(
  source: HostSidebarSource,
  session: SessionInfo,
): UnifiedPlainSessionItem {
  return {
    key: `${source.host.id}:${session.id}`,
    hostId: source.host.id,
    host: source.host,
    session,
    icon:
      session.agent?.icon ??
      source.configIcons.get(session.configId ?? "") ??
      "",
  };
}

/** Collects pinned active sessions across all online hosts in catalog order. */
export function buildUnifiedPinnedItems(
  sources: readonly HostSidebarSource[],
): UnifiedPinnedItem[] {
  return sources.flatMap((source) => {
    const activeLive = source.sessions.filter((s) => s.state === "active");
    const byId = new Map(activeLive.map((s) => [s.id, s]));
    return source.sessionPins
      .map((id) => byId.get(id))
      .filter((s): s is SessionInfo => Boolean(s))
      .map((session) => ({
        ...toPlainItem(source, session),
        repositories: source.repositories,
      }));
  });
}

/** Collects unpinned active sessions across all online hosts for non-workspace mode. */
export function buildUnifiedPlainItems(
  sources: readonly HostSidebarSource[],
): UnifiedPlainSessionItem[] {
  return sources.flatMap((source) => {
    const hostPins = new Set(source.sessionPins);
    return source.sessions
      .filter((s) => s.state === "active" && !hostPins.has(s.id))
      .map((session) => toPlainItem(source, session));
  });
}

/** Resolves the proxy baseUrl for a non-active hostId (or null for the active host). */
export function resolvePeerBaseUrl(
  sources: readonly HostSidebarSource[],
  activeHostId: string,
  hostId?: string,
): string | null {
  if (!hostId || hostId === activeHostId) return null;
  return sources.find((s) => s.host.id === hostId)?.baseUrl ?? null;
}
