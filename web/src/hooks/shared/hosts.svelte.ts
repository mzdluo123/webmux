import { cachedAuthStatus } from "../../platform/auth-api";
import { publicPath } from "../../platform/web-base";
import { updateAddress } from "../../platform/navigation";
import {
  HostListResponseSchema,
  HostStreamEventSchema,
  type HostSummary,
} from "../../contracts/schemas";
import { navigateRaw, primaryApi } from "../../platform/api";
import { isSettingsPathname, parseHostPath } from "../../platform/host-path";
import { activeHostId, setActiveHostId } from "../../platform/storage";
import { setHostBaseUrl } from "../../platform/transport";
import { connect } from "../../platform/ws";
import type { SocketConnection } from "../../platform/ws-contracts";

let localId = $state("local");
let hosts = $state.raw<HostSummary[]>([]);
let currentId = $state<string | null>(activeHostId());
let stream: SocketConnection | undefined;
let started = false;
let wsSnapshotReceived = false;
let loadAbort: AbortController | undefined;

function applyHostUpdate(updated: HostSummary) {
  const index = hosts.findIndex((item) => item.id === updated.id);
  if (index === -1) {
    hosts = [...hosts, updated];
    return;
  }
  hosts = hosts.map((item, i) => (i === index ? updated : item));
}

function resolveTarget(hostId: string | null): {
  activeId: string | null;
  baseUrl: string | null;
} {
  if (!hostId || hostId === localId || hostId === "local") {
    return { activeId: null, baseUrl: null };
  }
  const known = hosts.find((item) => item.id === hostId);
  if (known?.local) {
    return { activeId: null, baseUrl: null };
  }
  return {
    activeId: hostId,
    baseUrl: known?.baseUrl || `/hosts/${hostId}`,
  };
}

/**
 * Synchronizes `activeHostId` and `ClientTransport` basePath from the browser
 * pathname (`/h/<hostId>/...` or root `/`). Collapses `/h/local/...` onto the
 * root path and redirects legacy `/h/<hostId>/settings*` onto global `/settings*`
 * while retaining source `host` and `session` return parameters.
 */
export function syncHostFromPath(pathname: string): string {
  const parsed = parseHostPath(pathname);
  if (parsed.hostId && isSettingsPathname(parsed.innerPath)) {
    const params = new URLSearchParams(location.search);
    if (
      parsed.hostId !== "local" &&
      parsed.hostId !== localId &&
      !params.has("host")
    ) {
      params.set("host", parsed.hostId);
    }
    const query = params.toString();
    const normalized =
      parsed.innerPath + (query ? `?${query}` : "") + location.hash;
    setHostBaseUrl(null);
    setActiveHostId(null);
    currentId = null;
    updateAddress(normalized);
    return parsed.innerPath;
  }
  if (parsed.hostId === "local" || parsed.hostId === localId) {
    setHostBaseUrl(null);
    setActiveHostId(null);
    currentId = null;
    const normalized = parsed.innerPath + location.search + location.hash;
    updateAddress(normalized);
    return parsed.innerPath;
  }
  const { activeId, baseUrl } = resolveTarget(parsed.hostId);
  setHostBaseUrl(baseUrl);
  setActiveHostId(activeId, { inheritAuth: activeId !== null });
  currentId = activeId;
  return pathname;
}

/** Switches the active aggregated host and navigates to a path on that host. */
export function selectHostPath(hostId: string | null, innerPath = "/"): void {
  const { activeId } = resolveTarget(hostId);
  const normalizedInner = innerPath.startsWith("/")
    ? innerPath
    : `/${innerPath}`;
  const targetPath = activeId
    ? normalizedInner === "/"
      ? `/h/${activeId}`
      : `/h/${activeId}${normalizedInner}`
    : normalizedInner;
  if (
    activeId === activeHostId() &&
    location.pathname + location.search + location.hash ===
      publicPath(targetPath)
  ) {
    return;
  }
  navigateRaw(targetPath);
}

/** Switches the active aggregated host and navigates to that host's workspace root. */
export function selectHost(hostId: string | null): void {
  selectHostPath(hostId, "/");
}

function loadHostCatalogSnapshot(overwriteWs: boolean): void {
  loadAbort?.abort();
  const controller = new AbortController();
  loadAbort = controller;
  void primaryApi(
    "/hosts",
    HostListResponseSchema,
    "GET",
    undefined,
    controller.signal,
  )
    .then((response) => {
      if (controller.signal.aborted) return;
      localId = response.localId;
      if (overwriteWs || !wsSnapshotReceived) hosts = response.hosts;
    })
    .catch(() => undefined);
}

/** Re-fetches the aggregated host catalog and reconnects its stream if needed. */
export function refreshHostCatalog(): void {
  if (!started) {
    startHostCatalog();
    return;
  }
  loadHostCatalogSnapshot(true);
  stream?.reconnect();
}

/** Starts loading `GET /api/hosts` and subscribing to live `GET /ws/hosts` updates. */
export function startHostCatalog(): void {
  if (started || cachedAuthStatus()?.multiUser) return;
  started = true;
  wsSnapshotReceived = false;
  loadHostCatalogSnapshot(false);

  stream?.close();
  stream = connect(
    "/ws/hosts",
    (data) => {
      if (typeof data !== "string") return;
      const event = HostStreamEventSchema.parse(JSON.parse(data));
      wsSnapshotReceived = true;
      if (event.type === "snapshot") {
        hosts = event.hosts;
      } else {
        applyHostUpdate(event.host);
      }
    },
    () => undefined,
    () => undefined,
    { primary: true },
  );
}

/** Stops the live `/ws/hosts` stream and clears catalog state on auth teardown. */
export function stopHostCatalog(): void {
  started = false;
  wsSnapshotReceived = false;
  loadAbort?.abort();
  loadAbort = undefined;
  stream?.close();
  stream = undefined;
  hosts = [];
}

export const hostCatalog = {
  get localId(): string {
    return localId;
  },
  get hosts(): readonly HostSummary[] {
    return hosts;
  },
  get multiHost(): boolean {
    return hosts.length > 1;
  },
  get activeId(): string {
    return currentId ?? localId;
  },
  get activeRemoteId(): string | null {
    return currentId;
  },
  get activeHost(): HostSummary | undefined {
    const id = currentId ?? localId;
    return hosts.find((item) => item.id === id);
  },
  get onlineHosts(): readonly HostSummary[] {
    return hosts.filter((item) => item.online);
  },
  get offlineHosts(): readonly HostSummary[] {
    return hosts.filter((item) => !item.online);
  },
  hostById(id: string): HostSummary | undefined {
    return hosts.find((item) => item.id === id);
  },
  get otherAttentionCount(): number {
    const id = currentId ?? localId;
    let total = 0;
    for (const host of hosts) {
      if (host.id !== id) total += host.attentionCount;
    }
    return total;
  },
};
