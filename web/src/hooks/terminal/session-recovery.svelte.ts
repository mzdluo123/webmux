import { untrack } from "svelte";
import type { ArchivedSession, SessionInfo } from "../../contracts/schemas";
import { resumesOnOpen } from "../../domains/sessions/archived";
import type { Connection } from "../../platform/ws-contracts";

interface SessionRecoveryOptions {
  id: () => string;
  pageActive: () => boolean;
  closing: () => boolean;
  hasChat: () => boolean;
  terminalConnection: () => Connection;
  chatConnection: () => Connection | undefined;
  recoverable: () => ArchivedSession | undefined;
  liveSession: () => SessionInfo | undefined;
  feedSession: () => SessionInfo | undefined;
  reopen: (session: SessionInfo) => void;
}

/** Coordinates auto-resume, busy guarding, and automatic reopen when an ended session becomes active again. */
export function useSessionRecovery(options: SessionRecoveryOptions) {
  let attemptedResume = $state<string | undefined>(undefined);
  let busy = $state(false);

  const autoResuming = $derived.by(() => {
    const record = options.recoverable();
    return (
      !!record &&
      !options.closing() &&
      options.pageActive() &&
      resumesOnOpen(record) &&
      attemptedResume !== options.id()
    );
  });
  const resuming = $derived(busy || autoResuming);
  const streamEnded = $derived.by(() => {
    const terminal = options.terminalConnection();
    if (terminal === "missing") return true;
    if (!options.hasChat() || terminal !== "moved") return false;
    const chat = options.chatConnection();
    return chat === "missing" || chat === "exited";
  });
  const activeReplacement = $derived.by(() => {
    const feed = options.feedSession();
    return feed?.state === "active" ? feed : options.liveSession();
  });

  $effect(() => {
    if (!options.recoverable() || options.closing()) busy = false;
  });
  $effect(() => {
    if (
      !options.pageActive() ||
      resuming ||
      options.closing() ||
      !activeReplacement ||
      (!streamEnded && !options.recoverable())
    )
      return;
    const live = activeReplacement;
    untrack(() => options.reopen(live));
  });

  return {
    get busy() {
      return busy;
    },
    get autoResuming() {
      return autoResuming;
    },
    get resuming() {
      return resuming;
    },
    setBusy(next: boolean) {
      busy = next;
    },
    claimAutoResume() {
      const current = options.id();
      if (attemptedResume === current) return false;
      attemptedResume = current;
      return true;
    },
  };
}
