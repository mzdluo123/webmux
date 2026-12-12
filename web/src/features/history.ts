import { m } from "$lib/paraglide/messages.js";
import { featureEnabled } from "../platform/feature-host.svelte";
import type { SessionView } from "../contracts/schemas";

async function loadChatHistory() {
  if (!featureEnabled("chat")) throw new Error(m.s1_chat_not_enabled());
  return import("./entries/chat");
}

// Workspace views may show archive projections, but only chat owns archive I/O.
export async function archiveRecord(id: string) {
  const history = await loadChatHistory();
  return history.archiveRecord(id);
}
export async function removeRecord(id: string) {
  const history = await loadChatHistory();
  return history.removeRecord(id);
}
export async function resumeSession(id: string, view: SessionView) {
  const history = await loadChatHistory();
  return history.resumeSession(id, view);
}
