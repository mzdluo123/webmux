import { m } from "$lib/paraglide/messages.js";
import { SvelteMap, SvelteSet } from "svelte/reactivity";
import { stored, store } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { SessionPinsSchema, type SessionInfo } from "../../contracts/schemas";
import {
  hostWorkspaceState,
  observeHostWorkspaceState,
  reloadHostWorkspaceState,
  saveHostWorkspaceState,
} from "../settings/settings.svelte";

const key = "sessionPins";
const limit = 50;

let error = $state("");

function savePins(pins: string[]) {
  error = "";
  void saveHostWorkspaceState({ sessionPins: pins }).catch((err: unknown) => {
    error = m.s3_pins_save_failed({ error: errorMessage(err) });
  });
}

export const sessionPins = {
  get error() {
    return error;
  },
  get ready() {
    return hostWorkspaceState.ready;
  },
  get full() {
    return (hostWorkspaceState.values.sessionPins?.length ?? 0) >= limit;
  },
  has(id: string) {
    return hostWorkspaceState.values.sessionPins?.includes(id) ?? false;
  },
  connect() {
    let migrating = false;
    return observeHostWorkspaceState(() => {
      if (!hostWorkspaceState.ready || migrating) return;
      const raw = stored(key);
      if (!raw) return;
      let legacy: string[];
      try {
        legacy = SessionPinsSchema.parse(JSON.parse(raw));
      } catch {
        store(key, null);
        return;
      }
      const pins = hostWorkspaceState.values.sessionPins ?? [];
      const next = [...new SvelteSet([...pins, ...legacy])].slice(0, limit);
      if (next.length === pins.length) {
        store(key, null);
        return;
      }
      migrating = true;
      void saveHostWorkspaceState({ sessionPins: next })
        .then(() => store(key, null))
        .catch(() => undefined)
        .finally(() => (migrating = false));
    });
  },
  toggle(id: string) {
    const pins = hostWorkspaceState.values.sessionPins ?? [];
    if (pins.includes(id)) {
      savePins(pins.filter((pin) => pin !== id));
    } else if (pins.length < limit) {
      savePins([id, ...pins]);
    }
  },
  canMove(id: string, offset: -1 | 1, live: readonly SessionInfo[]) {
    const ordered = this.ordered(live);
    const index = ordered.findIndex((session) => session.id === id);
    return index >= 0 && !!ordered[index + offset];
  },
  move(id: string, offset: -1 | 1, live: readonly SessionInfo[]) {
    const ordered = this.ordered(live);
    const index = ordered.findIndex((session) => session.id === id);
    const other = ordered[index + offset];
    if (index < 0 || !other) return;
    const pins = hostWorkspaceState.values.sessionPins ?? [];
    savePins(
      pins.map((pin) => (pin === id ? other.id : pin === other.id ? id : pin)),
    );
  },
  refreshMissing(sessions: readonly SessionInfo[]) {
    const pins = hostWorkspaceState.values.sessionPins ?? [];
    if (this.ordered(sessions).length < pins.length)
      void reloadHostWorkspaceState();
  },
  refreshEnded(id: string) {
    if (this.has(id)) void reloadHostWorkspaceState();
  },
  ordered(sessions: readonly SessionInfo[]) {
    const live = new SvelteMap(
      sessions
        .filter(
          (session) =>
            session.state === "active" && session.status !== "exited",
        )
        .map((session) => [session.id, session]),
    );
    return (hostWorkspaceState.values.sessionPins ?? []).flatMap(
      (id) => live.get(id) ?? [],
    );
  },
};
