import { SvelteMap, SvelteSet } from "svelte/reactivity";
import type { SessionInfo } from "../../contracts/schemas";
import { applySessionEvent } from "../../domains/sessions/session-events";
import type { Archived } from "../sessions/archived.svelte";
import { connectSessions, type SessionEvent } from "../sessions/session-feed";
import type { SessionList } from "../sessions/session-list.svelte";

interface TerminalPageFeedOptions {
  ids: () => string[];
  source?: SessionList;
  archived?: Archived;
  forward: () =>
    | { observeSessionEvent: (event: SessionEvent) => void }
    | undefined;
  error: (message: string) => void;
}

/** Core membership and removal observation also runs without any features. */
export function useTerminalPageFeed(options: TerminalPageFeedOptions) {
  let standaloneSessions = $state.raw<SessionInfo[]>([]);
  let standaloneReady = $state(false);
  const removedListeners = new SvelteSet<(id: string) => void>();
  const reopened = new SvelteMap<string, SessionInfo>();
  const standaloneFeed = $derived(!options.source && options.ids().length > 0);
  const sessions = $derived(options.source?.sessions ?? standaloneSessions);
  const byId = $derived(
    new SvelteMap(sessions.map((session) => [session.id, session])),
  );
  const archivedById = $derived(
    new SvelteMap(
      (options.archived?.records ?? []).map((record) => [record.id, record]),
    ),
  );
  // The shell owns its feed. A standalone page keeps one for every owner,
  // including recovery before chat attaches, so final removal has no gap.
  $effect(() => {
    if (!standaloneFeed) return;
    const socket = connectSessions(
      (event) => {
        if (event.type === "snapshot") standaloneReady = true;
        if (event.type === "removed")
          for (const listener of removedListeners) listener(event.id);
        standaloneSessions = applySessionEvent(standaloneSessions, event);
      },
      () => {},
      options.error,
      (event) => options.forward()?.observeSessionEvent(event),
    );
    return () => socket.close();
  });
  $effect(() => {
    for (const id of reopened.keys()) {
      if (byId.has(id)) reopened.delete(id);
    }
  });
  $effect(() => subscribeRemoved((id) => reopened.delete(id)));

  function subscribeRemoved(listener: (id: string) => void) {
    if (options.source) return options.source.subscribeRemoved(listener);
    removedListeners.add(listener);
    return () => {
      removedListeners.delete(listener);
    };
  }

  return {
    get sessions() {
      return sessions;
    },
    get ready() {
      return options.source?.ready ?? standaloneReady;
    },
    get byId() {
      return byId;
    },
    metaFor(sessionId: string) {
      return byId.get(sessionId) ?? archivedById.get(sessionId);
    },
    seedFor(sessionId: string) {
      const session = byId.get(sessionId) ?? reopened.get(sessionId);
      return {
        session,
        record: session ? undefined : archivedById.get(sessionId),
      };
    },
    rememberReopened(session: SessionInfo) {
      reopened.set(session.id, session);
    },
    forgetReopened(sessionId: string) {
      reopened.delete(sessionId);
    },
    subscribeRemoved,
  };
}
