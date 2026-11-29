import { m } from "$lib/paraglide/messages.js";
import { SvelteSet } from "svelte/reactivity";
import { api } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { SessionInfoSchema, type SessionInfo } from "../../contracts/schemas";

let error = $state("");
// Sessions explicitly marked unread while staying on their active pane; auto-read
// respects them until the user leaves the pane or the session becomes read.
const manuallyUnread = new SvelteSet<string>();
// Sessions with an automatic mark-read request in flight.
const pendingAutoRead = new SvelteSet<string>();

function putUnread(id: string, unread: boolean): Promise<SessionInfo> {
  return api(
    `/sessions/${encodeURIComponent(id)}/unread`,
    SessionInfoSchema,
    "PUT",
    { unread },
  );
}

export const sessionUnread = {
  get error() {
    return error;
  },
  isVisuallyUnread(session: Pick<SessionInfo, "id" | "unread">): boolean {
    return Boolean(session.unread) && !pendingAutoRead.has(session.id);
  },
  isManuallyUnread(id: string): boolean {
    return manuallyUnread.has(id);
  },
  noteManualUnread(id: string) {
    manuallyUnread.add(id);
  },
  clearManualUnread(id: string) {
    manuallyUnread.delete(id);
  },
  clearAll() {
    error = "";
    manuallyUnread.clear();
    pendingAutoRead.clear();
  },
  async set(id: string, unread: boolean): Promise<SessionInfo | undefined> {
    error = "";
    if (unread) {
      pendingAutoRead.delete(id);
      manuallyUnread.add(id);
    } else {
      manuallyUnread.delete(id);
    }
    try {
      return await putUnread(id, unread);
    } catch (err: unknown) {
      if (unread) manuallyUnread.delete(id);
      error = m.session_unread_save_failed({ error: errorMessage(err) });
      return undefined;
    }
  },
  toggle(session: Pick<SessionInfo, "id" | "unread">) {
    return this.set(session.id, !session.unread);
  },
  markReadAuto(id: string) {
    if (pendingAutoRead.has(id) || manuallyUnread.has(id)) return;
    pendingAutoRead.add(id);
    void putUnread(id, false)
      .catch(() => undefined)
      .finally(() => {
        pendingAutoRead.delete(id);
      });
  },
};
