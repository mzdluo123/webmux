import { untrack } from "svelte";
import type { SessionInfo } from "../../contracts/schemas";
import { isManualUnreadOnlyChange } from "../../domains/sessions/session-unread";
import { sessionUnread } from "../../domains/sessions/session-unread.svelte";

/**
 * Automatically marks the currently active, visible session as read when the
 * user opens it, focuses its pane, returns to the tab, or receives an automatic
 * unread event while watching it. Preserves manual "Mark as unread" toggles
 * until the user leaves the pane or the session becomes read.
 */
export function useActiveSessionRead(
  activeId: () => string,
  sessions: () => readonly SessionInfo[],
) {
  let previousActiveId = "";
  let previousActiveSession: SessionInfo | undefined;

  function markVisibleIfNeeded(id: string, session: SessionInfo | undefined) {
    if (
      session?.unread &&
      document.visibilityState === "visible" &&
      !sessionUnread.isManuallyUnread(id)
    ) {
      sessionUnread.markReadAuto(id);
    }
  }

  $effect(() => {
    const id = activeId();
    const list = sessions();
    untrack(() => {
      const current = id
        ? list.find((session) => session.id === id)
        : undefined;
      if (id !== previousActiveId) {
        if (previousActiveId) sessionUnread.clearManualUnread(previousActiveId);
        previousActiveId = id;
        previousActiveSession = current;
        markVisibleIfNeeded(id, current);
        return;
      }
      if (!id || !current) {
        previousActiveSession = undefined;
        return;
      }
      const prev = previousActiveSession;
      previousActiveSession = current;
      if (!current.unread) {
        sessionUnread.clearManualUnread(id);
        return;
      }
      if (prev && isManualUnreadOnlyChange(prev, current)) {
        sessionUnread.noteManualUnread(id);
        return;
      }
      markVisibleIfNeeded(id, current);
    });
  });

  $effect(() => {
    const onVisibilityChange = () => {
      if (document.visibilityState !== "visible") return;
      const id = activeId();
      if (!id || sessionUnread.isManuallyUnread(id)) return;
      const current = sessions().find((session) => session.id === id);
      markVisibleIfNeeded(id, current);
    };
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      document.removeEventListener("visibilitychange", onVisibilityChange);
      if (previousActiveId) sessionUnread.clearManualUnread(previousActiveId);
    };
  });
}
