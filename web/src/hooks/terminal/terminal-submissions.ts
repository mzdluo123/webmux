import { SvelteMap } from "svelte/reactivity";
import type { Terminal } from "@xterm/xterm";
import type { SubmissionProgress } from "../../contracts/schemas";
import {
  encodeIdsQuery,
  encodeSubmission,
  preparePaste,
} from "../../domains/terminal/terminal-protocol";
import type { SocketConnection } from "../../platform/ws-contracts";

type Report = (state: SubmissionProgress) => void;

// Keep pending receipts across socket replacement. Reconnect queries their
// status; only a new user submission writes the body to the program.
export function createTerminalSubmissions(
  target: () =>
    | { term: Terminal; ws: SocketConnection; run: string }
    | undefined,
  connected: () => SocketConnection | undefined,
  flush: () => void,
) {
  const pending = new SvelteMap<string, Report>();
  return {
    update(id: string, state: SubmissionProgress) {
      pending.get(id)?.(state);
      if (state !== "received") pending.delete(id);
    },
    reconnect(ws: SocketConnection) {
      if (pending.size) ws.send(4, encodeIdsQuery(pending.keys()));
    },
    disconnected() {
      for (const report of pending.values()) report("unknown");
    },
    submit(
      this: void,
      id: string,
      text: string,
      enter: boolean,
      report: Report,
    ) {
      const current = target();
      if (!current) return false;
      flush();
      const body = preparePaste(text, current.term.modes.bracketedPasteMode);
      pending.set(id, report);
      if (
        !current.ws.send(
          3,
          encodeSubmission(id, current.run, body, enter ? "\r" : ""),
        )
      ) {
        pending.delete(id);
        return false;
      }
      report("sending");
      current.term.scrollToBottom();
      return true;
    },
    track(this: void, id: string, report: Report) {
      pending.set(id, report);
      connected()?.send(4, encodeIdsQuery([id]));
    },
    untrack(this: void, id: string) {
      pending.delete(id);
    },
  };
}
