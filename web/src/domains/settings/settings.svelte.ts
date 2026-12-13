import { SvelteMap, SvelteSet } from "svelte/reactivity";
import type { SettingsValues } from "../../contracts/schemas";
import { activeHostId, onActiveHostChange } from "../../platform/storage";
import { activeBasePath } from "../../platform/transport";
import {
  createHostSettingsClient,
  type HostSettingsClient,
} from "./host-settings-client.svelte";

export type UserPreferencesValues = Pick<
  SettingsValues,
  "quickCommands" | "codeReader" | "preview" | "ignoreHighPorts"
>;

export type HostWorkspaceValues = Pick<
  SettingsValues,
  "sessionPins" | "worktreePins" | "homeWorktrees"
>;

export interface HostSettingsHandle {
  readonly client: HostSettingsClient;
  release(): void;
}

interface PooledRemoteEntry {
  client: HostSettingsClient;
  baseUrl: string;
  refs: number;
}

const primaryClient = createHostSettingsClient(null, null);
const remotePool = new SvelteMap<string, PooledRemoteEntry>();
let currentHostId = $state<string | null>(activeHostId());
let activeRemoteHandle: HostSettingsHandle | null = null;
let primaryStarted = false;
let activeClientObserverUnsub: (() => void) | undefined;
const workspaceObservers = new SvelteSet<() => void>();

function normalizeHostId(hostId: string | null | undefined): string | null {
  if (!hostId || hostId === "local") return null;
  return hostId;
}

function getOrCreateRemoteEntry(
  hostId: string,
  baseUrl?: string | null,
): PooledRemoteEntry {
  const existing = remotePool.get(hostId);
  if (existing) return existing;
  const resolved = baseUrl || `/hosts/${hostId}`;
  const entry: PooledRemoteEntry = {
    client: createHostSettingsClient(hostId, resolved),
    baseUrl: resolved,
    refs: 0,
  };
  remotePool.set(hostId, entry);
  return entry;
}

function readActiveClient(): HostSettingsClient | null {
  if (currentHostId === null) return primaryClient;
  return remotePool.get(currentHostId)?.client ?? null;
}

function ensureClient(hostId?: string | null): HostSettingsClient {
  const target = hostId === undefined ? currentHostId : normalizeHostId(hostId);
  if (target === null) return primaryClient;
  return getOrCreateRemoteEntry(target).client;
}

function rebindWorkspaceObservers() {
  activeClientObserverUnsub?.();
  const client = ensureClient();
  activeClientObserverUnsub = client.observe(() => {
    for (const fn of workspaceObservers) fn();
  });
}

/**
 * Acquires a shared, reference-counted `HostSettingsClient` for `hostId`.
 * Primary (`null` or `"local"`) always returns the resident primary singleton.
 */
export function acquireHostSettings(
  hostId: string | null,
  baseUrl?: string | null,
): HostSettingsHandle {
  const normalized = normalizeHostId(hostId);
  if (normalized === null) {
    return {
      client: primaryClient,
      release() {
        /* primary client lifecycle is owned by primary auth */
      },
    };
  }
  const entry = getOrCreateRemoteEntry(normalized, baseUrl);
  entry.refs++;
  if (entry.refs === 1) entry.client.start();
  let released = false;
  return {
    client: entry.client,
    release() {
      if (released) return;
      released = true;
      entry.refs = Math.max(0, entry.refs - 1);
      if (entry.refs === 0) {
        entry.client.stop();
        if (
          currentHostId !== normalized &&
          remotePool.get(normalized) === entry
        ) {
          remotePool.delete(normalized);
        }
      }
    },
  };
}

function syncActiveRemoteBinding() {
  const target = currentHostId;
  if (!primaryStarted || target === null) {
    activeRemoteHandle?.release();
    activeRemoteHandle = null;
    return;
  }
  if (activeRemoteHandle?.client.hostId === target) return;
  const previous = activeRemoteHandle;
  activeRemoteHandle = acquireHostSettings(
    target,
    activeBasePath() || `/hosts/${target}`,
  );
  previous?.release();
}

onActiveHostChange((nextHostId) => {
  currentHostId = normalizeHostId(nextHostId);
  syncActiveRemoteBinding();
  if (currentHostId !== null) {
    const entry = getOrCreateRemoteEntry(
      currentHostId,
      activeBasePath() || undefined,
    );
    if (entry.refs === 0) entry.client.refreshFromCache();
  }
  rebindWorkspaceObservers();
});

/** Starts the resident primary settings client and active host workspace client. */
export function startSettings() {
  primaryStarted = true;
  primaryClient.start();
  syncActiveRemoteBinding();
  rebindWorkspaceObservers();
}

/** Ensures primary and active host clients are connected without restarting primary. */
export function syncActiveHostSettings() {
  if (!primaryStarted) {
    startSettings();
    return;
  }
  syncActiveRemoteBinding();
  rebindWorkspaceObservers();
}

/** Stops primary and every pooled remote settings client (e.g. on auth reset). */
export function stopSettings() {
  primaryStarted = false;
  primaryClient.stop();
  activeRemoteHandle?.release();
  activeRemoteHandle = null;
  for (const entry of remotePool.values()) {
    entry.refs = 0;
    entry.client.stop();
  }
  remotePool.clear();
  activeClientObserverUnsub?.();
  activeClientObserverUnsub = undefined;
}

/** Cross-host user preferences — always sourced from the primary entry instance. */
export const userPreferences = {
  get values(): UserPreferencesValues {
    const v = primaryClient.values;
    return {
      quickCommands: v.quickCommands,
      codeReader: v.codeReader,
      preview: v.preview,
      ignoreHighPorts: v.ignoreHighPorts,
    };
  },
  get revision() {
    return primaryClient.revision;
  },
  get ready() {
    return primaryClient.ready;
  },
  get saving() {
    return primaryClient.saving;
  },
  get error() {
    return primaryClient.error;
  },
  get connected() {
    return primaryClient.connected;
  },
};

export function saveUserPreferences(
  changes: Partial<UserPreferencesValues>,
): Promise<void> {
  return primaryClient.save(changes);
}

export function changeUserPreferences(changes: Partial<UserPreferencesValues>) {
  primaryClient.change(changes);
}

export function reloadUserPreferences(): Promise<void> {
  return primaryClient.reload();
}

export function observeUserPreferences(fn: () => void): () => void {
  return primaryClient.observe(fn);
}

const emptyWorkspaceValues: HostWorkspaceValues = {
  sessionPins: [],
  worktreePins: {},
  homeWorktrees: {},
};

/** Per-host workspace runtime state — shares the primary client when on primary. */
export const hostWorkspaceState = {
  get values(): HostWorkspaceValues {
    const client = readActiveClient();
    if (!client) return emptyWorkspaceValues;
    const v = client.values;
    return {
      sessionPins: v.sessionPins,
      worktreePins: v.worktreePins,
      homeWorktrees: v.homeWorktrees,
    };
  },
  get revision() {
    return readActiveClient()?.revision ?? 0;
  },
  get ready() {
    return readActiveClient()?.ready ?? false;
  },
  get saving() {
    return readActiveClient()?.saving ?? false;
  },
  get error() {
    return readActiveClient()?.error ?? "";
  },
  get connected() {
    return readActiveClient()?.connected ?? false;
  },
};

export function saveHostWorkspaceState(
  changes: Partial<HostWorkspaceValues>,
  hostId?: string | null,
): Promise<void> {
  return ensureClient(hostId).save(changes);
}

export function changeHostWorkspaceState(
  changes: Partial<HostWorkspaceValues>,
  hostId?: string | null,
): void {
  ensureClient(hostId).change(changes);
}

export function reloadHostWorkspaceState(
  hostId?: string | null,
): Promise<void> {
  return ensureClient(hostId).reload();
}

export function observeHostWorkspaceState(fn: () => void): () => void {
  workspaceObservers.add(fn);
  if (!activeClientObserverUnsub) rebindWorkspaceObservers();
  fn();
  return () => {
    workspaceObservers.delete(fn);
  };
}
