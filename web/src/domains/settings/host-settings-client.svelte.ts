import { SvelteSet } from "svelte/reactivity";
import { m } from "$lib/paraglide/messages.js";
import { APIError, hostApi, primaryApi } from "../../platform/api";
import { hostStorageKey, storeRoot, storedRoot } from "../../platform/storage";
import { hostBrowserTransport } from "../../platform/transport";
import { connect } from "../../platform/ws";
import type { SocketConnection } from "../../platform/ws-contracts";
import {
  SettingsEventSchema,
  SettingsSnapshotSchema,
  SettingsValuesSchema,
  type SettingsSnapshot,
  type SettingsValues,
} from "../../contracts/schemas";
import {
  emptySettings,
  settingsIntent,
  type SettingsIntent,
} from "./settings-intent";

export interface HostSettingsClient {
  readonly hostId: string | null;
  readonly values: SettingsValues;
  readonly revision: number;
  readonly ready: boolean;
  readonly saving: boolean;
  readonly error: string;
  readonly connected: boolean;
  start(): void;
  stop(): void;
  reload(): Promise<void>;
  save(changes: Partial<SettingsValues>): Promise<void>;
  change(changes: Partial<SettingsValues>): void;
  observe(fn: () => void): () => void;
  refreshFromCache(): void;
}

function defaultSnapshot(): SettingsSnapshot {
  return {
    revision: 0,
    updatedAt: "",
    values: structuredClone(emptySettings),
  };
}

function writeCachedSnapshot(
  hostId: string | null,
  snapshot: SettingsSnapshot | null,
): void {
  const value = snapshot ? JSON.stringify(snapshot) : null;
  if (hostId === null) {
    storeRoot("settingsCache", value);
    return;
  }
  const key = hostStorageKey("settingsCache", hostId);
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* private-mode storage is optional */
  }
}

function readCachedSnapshot(hostId: string | null): SettingsSnapshot {
  let raw = "";
  try {
    raw =
      hostId === null
        ? storedRoot("settingsCache")
        : (localStorage.getItem(hostStorageKey("settingsCache", hostId)) ?? "");
  } catch {
    return defaultSnapshot();
  }
  if (!raw) return defaultSnapshot();
  try {
    return SettingsSnapshotSchema.parse(JSON.parse(raw));
  } catch {
    writeCachedSnapshot(hostId, null);
    return defaultSnapshot();
  }
}

/** Creates an isolated, revision-serialized settings client for one host. */
export function createHostSettingsClient(
  hostId: string | null,
  baseUrl: string | null,
): HostSettingsClient {
  const isPrimary = hostId === null;
  const resolvedBaseUrl = isPrimary ? null : baseUrl || `/hosts/${hostId}`;
  let confirmed = readCachedSnapshot(hostId);
  const state = $state({
    values: confirmed.values,
    revision: confirmed.revision,
    ready: false,
    saving: false,
    error: "",
    connected: false,
  });
  let socket: SocketConnection | undefined;
  let generation = 0;
  let serial: Promise<unknown> = Promise.resolve();
  let pending: SettingsIntent[] = [];
  const observers = new SvelteSet<() => void>();

  function render() {
    let values = confirmed.values;
    for (const operation of pending)
      values = { ...values, ...operation(values) };
    state.values = values;
    state.revision = confirmed.revision;
    state.saving = pending.length > 0;
    for (const fn of observers) fn();
  }

  function adopt(snapshot: SettingsSnapshot, replace = false) {
    if (!replace && snapshot.revision < confirmed.revision) return;
    confirmed = snapshot;
    state.ready = true;
    writeCachedSnapshot(hostId, snapshot);
    render();
  }

  function fetchSnapshot(): Promise<SettingsSnapshot> {
    if (isPrimary) return primaryApi("/settings", SettingsSnapshotSchema);
    return hostApi(
      resolvedBaseUrl,
      "/settings",
      SettingsSnapshotSchema,
      "GET",
      undefined,
      undefined,
      { ignoreAuthEvent: true },
    );
  }

  function patchSnapshot(body: {
    baseRevision: number;
    changes: Partial<SettingsValues>;
  }): Promise<SettingsSnapshot> {
    if (isPrimary)
      return primaryApi("/settings", SettingsSnapshotSchema, "PATCH", body);
    return hostApi(
      resolvedBaseUrl,
      "/settings",
      SettingsSnapshotSchema,
      "PATCH",
      body,
      undefined,
      { ignoreAuthEvent: true },
    );
  }

  async function reload() {
    const epoch = generation;
    try {
      const snapshot = await fetchSnapshot();
      if (epoch !== generation) return;
      adopt(snapshot, !state.ready);
      state.error = "";
    } catch (err) {
      if (epoch !== generation) return;
      state.error = (err as Error).message;
      state.ready = false;
    }
  }

  function stop() {
    generation++;
    socket?.close();
    socket = undefined;
    pending = [];
    serial = Promise.resolve();
    state.ready = false;
    state.connected = false;
    render();
  }

  function start() {
    stop();
    const epoch = generation;
    void reload();
    socket = connect(
      "/ws/settings",
      (raw) => {
        if (epoch !== generation || typeof raw !== "string") return;
        const event = SettingsEventSchema.parse(JSON.parse(raw));
        if (event.type === "settings") {
          adopt(event.settings, true);
          state.error = "";
        } else if (event.revision === confirmed.revision + 1) {
          adopt({
            revision: event.revision,
            updatedAt: event.updatedAt,
            values: SettingsValuesSchema.parse({
              ...confirmed.values,
              ...event.changes,
            }),
          });
        } else if (event.revision > confirmed.revision + 1) {
          void reload();
        }
      },
      (wsState) => {
        if (epoch !== generation) return;
        state.connected = wsState === "connected";
        if (wsState === "reconnecting") void reload();
      },
      (message) => {
        if (epoch !== generation) return;
        state.error = message;
      },
      isPrimary
        ? { primary: true }
        : {
            transport: hostBrowserTransport(resolvedBaseUrl),
            ignoreAuthEvent: true,
          },
    );
  }

  function save(changes: Partial<SettingsValues>): Promise<void> {
    if (!state.ready)
      return Promise.reject(
        new Error(state.error || m.s2_settings_err_not_connected()),
      );
    const epoch = generation;
    const operation = settingsIntent($state.snapshot(state.values), changes);
    pending.push(operation);
    render();
    const task = serial.then(async () => {
      if (epoch !== generation)
        throw new Error(m.s2_settings_err_conn_changed());
      try {
        for (let attempt = 0; attempt < 2; attempt++) {
          try {
            const snapshot = await patchSnapshot({
              baseRevision: confirmed.revision,
              changes: operation(confirmed.values),
            });
            if (epoch !== generation)
              throw new Error(m.s2_settings_err_conn_changed());
            adopt(snapshot);
            state.error = "";
            return;
          } catch (err) {
            if (!(err instanceof APIError) || err.status !== 409 || attempt)
              throw err;
            const latest = await fetchSnapshot();
            if (epoch !== generation)
              throw new Error(m.s2_settings_err_conn_changed());
            adopt(latest, true);
          }
        }
      } catch (err) {
        if (epoch === generation) {
          state.error = (err as Error).message;
          if (err instanceof APIError && err.status === 503)
            state.ready = false;
        }
        throw err;
      } finally {
        if (epoch === generation) {
          pending = pending.filter((x) => x !== operation);
          render();
        }
      }
    });
    serial = task.catch(() => undefined);
    return task;
  }

  function change(changes: Partial<SettingsValues>) {
    void save(changes).catch((err: Error) => {
      state.error = err.message;
    });
  }

  return {
    hostId,
    get values() {
      return state.values;
    },
    get revision() {
      return state.revision;
    },
    get ready() {
      return state.ready;
    },
    get saving() {
      return state.saving;
    },
    get error() {
      return state.error;
    },
    get connected() {
      return state.connected;
    },
    start,
    stop,
    reload,
    save,
    change,
    observe(fn) {
      observers.add(fn);
      fn();
      return () => {
        observers.delete(fn);
      };
    },
    refreshFromCache() {
      if (socket || state.ready) return;
      confirmed = readCachedSnapshot(hostId);
      state.error = "";
      render();
    },
  };
}
