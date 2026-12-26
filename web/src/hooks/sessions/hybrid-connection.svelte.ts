import { onDestroy, untrack } from "svelte";
import { SessionInfoSchema, type SessionInfo } from "../../contracts/schemas";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";
import { shouldReattachTerminal } from "../../domains/sessions/session-runtime";
import { api } from "../../platform/api";
import type { ChatSocket } from "../chat/chat-socket.svelte";
import type { HybridTerminal } from "./hybrid-types";

/** Attached PTY state is authoritative. While detached, use the authenticated
 * session endpoint on stream changes, not a guessed destination from 4409.
 * Even a PTY-only hybrid needs the chat channel for switch notifications. */
export function useHybridConnection(options: {
  id: string;
  terminal: HybridTerminal;
  chat: ChatSocket;
  initialSession?: SessionInfo;
  available: () => boolean;
  cacheTier: () => SessionCacheTier;
}) {
  const { id, terminal, chat, initialSession, available, cacheTier } = options;
  let current = $state.raw(initialSession);
  let fromServer = $state(false);
  const streaming = $derived(
    !!initialSession?.views.includes("chat") ||
      !!terminal.info?.views.includes("chat") ||
      terminal.connection === "moved",
  );
  $effect(() => {
    if (!streaming || !available()) return;
    untrack(() => chat.open());
    return () => chat.dispose();
  });
  $effect(() => {
    const tier = cacheTier();
    untrack(() => (tier === "cool" ? chat.suspend() : chat.resume()));
  });
  $effect(() => {
    const next = terminal.info;
    if (!next) return;
    current = next;
    fromServer = false;
  });

  // Only one read at a time. Coalesce updates while a read is in flight;
  // a stale result must not reopen a PTY after a subsequent move.
  const lifetime = new AbortController();
  onDestroy(() => lifetime.abort());
  let reading = false;
  let readAgain = false;
  function read() {
    if (reading) {
      readAgain = true;
      return;
    }
    const previous = terminal.info;
    reading = true;
    api(`/sessions/${id}`, SessionInfoSchema, "GET", undefined, lifetime.signal)
      .then((value) => {
        if (
          lifetime.signal.aborted ||
          !available() ||
          terminal.connection === "connected" ||
          previous !== terminal.info
        )
          return;
        current = value;
        fromServer = true;
        if (!readAgain && shouldReattachTerminal(value, terminal.connection))
          terminal.reconnect();
      })
      .catch(() => {
        // Keep the last known state. The next stream change requests a read.
      })
      .finally(() => {
        reading = false;
        if (readAgain && !lifetime.signal.aborted) {
          readAgain = false;
          if (available() && terminal.connection !== "connected") read();
        }
      });
  }
  // A title event needs a fresh session so server naming precedence wins.
  const readKey = $derived.by(() => {
    if (!streaming || !available() || terminal.connection === "connected")
      return undefined;
    return [
      chat.state,
      chat.model.title,
      terminal.info,
      terminal.connection,
      chat.connection,
    ] as const;
  });
  $effect(() => {
    if (readKey) untrack(read);
  });
  return {
    get current() {
      return current;
    },
    get fromServer() {
      return fromServer;
    },
    get streaming() {
      return streaming;
    },
  };
}
