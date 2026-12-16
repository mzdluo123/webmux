import { onDestroy, untrack } from "svelte";
import { errorMessage } from "../../platform/error";
import { lookupSessionRecord } from "../../domains/sessions/recoverable";
import type { ArchivedSession, SessionInfo } from "../../contracts/schemas";
import type { Connection } from "../../platform/ws-contracts";

interface HybridRecordLookupOptions {
  id: string;
  initialRecord?: ArchivedSession;
  available: () => boolean;
  ended: () => boolean;
  endKey: () => string | undefined;
  terminalConnection: () => Connection;
  isResuming: () => boolean;
  subscribeRemoved?: (listener: (id: string) => void) => () => void;
}

/** Tracks an ended hybrid session's canonical archive/live state without racing active resumes. */
export function createHybridRecordLookup(options: HybridRecordLookupOptions) {
  const {
    id,
    initialRecord,
    available,
    ended,
    endKey,
    terminalConnection,
    isResuming,
    subscribeRemoved,
  } = options;

  let record = $state.raw<ArchivedSession | undefined>(initialRecord);
  let liveSession = $state.raw<SessionInfo>();
  let lookup = $state<"none" | "found" | "present" | "absent" | "failed">(
    initialRecord ? "found" : "none",
  );
  let lookupError = $state("");
  let disposed = false;
  let recordEpoch = 0;
  let recordController: AbortController | undefined;

  function refresh() {
    if (!available() || isResuming()) return;
    recordController?.abort();
    const controller = new AbortController();
    recordController = controller;
    const epoch = ++recordEpoch;
    lookup = "none";
    lookupError = "";
    lookupSessionRecord(id, controller.signal).then(
      (result) => {
        if (
          disposed ||
          controller.signal.aborted ||
          epoch !== recordEpoch ||
          isResuming()
        )
          return;
        if (result.kind === "record") {
          record = result.record;
          liveSession = undefined;
          lookup = "found";
          lookupError = "";
          return;
        }
        if (result.kind === "missing") {
          record = undefined;
          liveSession = undefined;
          lookup = "absent";
          lookupError = "";
          return;
        }
        record = undefined;
        liveSession = result.session;
        lookup = "present";
        lookupError = "";
      },
      (err) => {
        if (
          !disposed &&
          !controller.signal.aborted &&
          epoch === recordEpoch &&
          !isResuming()
        ) {
          // Keep an already-valid recovery record intact on transient failures (e.g. 503).
          liveSession = undefined;
          lookup = record ? "found" : "failed";
          lookupError = record ? "" : errorMessage(err);
        }
      },
    );
  }

  const unsubscribeRemoved = subscribeRemoved?.((removed) => {
    if (removed === id) refresh();
  });
  onDestroy(() => {
    disposed = true;
    unsubscribeRemoved?.();
    ++recordEpoch;
    recordController?.abort();
  });
  $effect(() => {
    if (!available() || !endKey()) return;
    untrack(refresh);
    return () => {
      ++recordEpoch;
      recordController?.abort();
    };
  });

  return {
    get record() {
      return record;
    },
    get liveSession() {
      return lookup === "present" ? liveSession : undefined;
    },
    get missing() {
      return available()
        ? lookup === "absent"
        : terminalConnection() === "missing";
    },
    get checking() {
      return (
        available() &&
        ended() &&
        !record &&
        (lookup === "none" || lookup === "present")
      );
    },
    get error() {
      return lookup === "failed" ? lookupError : "";
    },
    retry: refresh,
  };
}
