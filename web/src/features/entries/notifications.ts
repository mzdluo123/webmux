import { sync } from "../../platform/push";
import { primaryFeatureAvailable } from "../../platform/feature-host.svelte";
import { startAttentionSound } from "../../domains/notifications/attention-sound.svelte";
import {
  observeAttentionSnapshot,
  observeAttentionRemoved,
  observeAttentionSession,
  resetAttentionToasts,
  suspendAttentionHost,
} from "../../domains/notifications/attention-toast.svelte";
import type { SessionEvent } from "../../hooks/sessions/session-feed";
export { default as Toasts } from "../../components/notifications/AttentionToasts.svelte";
export { default as Inbox } from "../../components/notifications/AttentionInbox.svelte";

export function observe(event: SessionEvent, hostId = "local") {
  if (event.type === "snapshot")
    observeAttentionSnapshot(event.sessions, hostId);
  else if (event.type === "removed") observeAttentionRemoved(event.id, hostId);
  else if (event.type !== "forwards")
    observeAttentionSession(event.session, hostId);
}
export function suspend(hostId: string) {
  suspendAttentionHost(hostId);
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
    void sync(controller.signal).catch(() => undefined);
  return () => {
    controller.abort();
    stopSound?.();
  };
}

export function teardown() {
  resetAttentionToasts();
}
