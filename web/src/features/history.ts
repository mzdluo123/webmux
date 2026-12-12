import { m } from "$lib/paraglide/messages.js";
import { featureEnabled } from "../platform/feature-host.svelte";
import type { SessionView } from "../contracts/schemas";
import type { ResumeChoice } from "../domains/sessions/recoverable";

async function loadChatHistory() {
  if (!featureEnabled("chat")) throw new Error(m.s1_chat_not_enabled());
  return import("./entries/chat");
}

// Workspace views may show archive projections, but only chat owns archive I/O.
export async function archiveRecord(id: string, baseUrl?: string | null) {
  const history = await loadChatHistory();
  return history.archiveRecord(id, baseUrl);
}
export async function removeRecord(id: string, baseUrl?: string | null) {
  const history = await loadChatHistory();
  return history.removeRecord(id, baseUrl);
}
export async function resumeSession(
  id: string,
  view: SessionView,
  choice?: ResumeChoice,
  baseUrl?: string | null,
) {
  const history = await loadChatHistory();
  return history.resumeSession(id, view, choice, baseUrl);
}
