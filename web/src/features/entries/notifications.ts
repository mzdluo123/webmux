import { sync } from "../../platform/push";
import { primaryFeatureAvailable } from "../../platform/feature-host.svelte";
import { startAttentionSound } from "../../domains/notifications/attention-sound.svelte";
import { showPushKeyNotice } from "../../domains/notifications/push-key-notice.svelte";
import {
  observeAttentionSnapshot,
  observeAttentionRemoved,
  observeAttentionSession,
  resetAttentionToasts,
} from "../../domains/notifications/attention-toast.svelte";
import type { SessionEvent } from "../../hooks/sessions/session-feed";
export { default as Toasts } from "../../components/notifications/AttentionToasts.svelte";
export { default as Inbox } from "../../components/notifications/AttentionInbox.svelte";

export function observe(event: SessionEvent) {
  if (event.type === "snapshot") observeAttentionSnapshot(event.sessions);
  else if (event.type === "removed") observeAttentionRemoved(event.id);
  else if (event.type !== "forwards") observeAttentionSession(event.session);
}
export function start(context: { forwardAuth: boolean; codePopout: boolean }) {
  const controller = new AbortController();
  const stopSound =
    !context.forwardAuth && !context.codePopout
      ? startAttentionSound()
      : undefined;
  if (
    !context.forwardAuth &&
    !context.codePopout &&
    primaryFeatureAvailable("notifications.push")
  )
    void sync(controller.signal)
      .then((result) => {
        if (result === "key-changed") showPushKeyNotice();
      })
      .catch(() => undefined);
  return () => {
    controller.abort();
    stopSound?.();
  };
}

export function teardown() {
  resetAttentionToasts();
}
