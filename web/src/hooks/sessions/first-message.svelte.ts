import { m } from "$lib/paraglide/messages.js";
import { uploadQuickStartFile } from "../../platform/api";
import { featureAvailable } from "../../platform/feature-host.svelte";
import type { ChatUploads, useChatUpload } from "../shared/upload.svelte";

export interface FirstMessage {
  prompt: string;
  /** Absent when the files feature is off: the message is text only. */
  readonly uploads: ChatUploads | undefined;
  /** Why attachments cannot be added now; "" when they can. */
  readonly unavailable: string;
  /** What keeps the attachments from being sent; "" when nothing does. */
  readonly problem: string;
  /** The last upload failure or refusal; "" when there is none. */
  readonly error: string;
  /** Takes over a pasted file; pasted text keeps its native handling. */
  paste(event: ClipboardEvent): void;
}

// The new-session dialog's first message. Files are staged on the host that
// will run the session, then handed to it by the create request.
export function useFirstMessage(options: {
  prompt: string;
  createUploads: typeof useChatUpload | undefined;
  baseUrl: string | null;
  /** The chosen launch is a known agent: a shell would run the file paths. */
  agent: () => boolean;
}): FirstMessage {
  let prompt = $state(options.prompt);
  let uploadError = $state("");
  let refused = $state(false);
  const uploads = options.createUploads?.(
    (file, progress, signal) =>
      uploadQuickStartFile(file, progress, signal, options.baseUrl),
    (message) => {
      uploadError = message;
      refused = false;
    },
  );
  const unavailable = $derived(
    !featureAvailable("files.upload")
      ? m.s3_first_msg_attach_unavailable()
      : options.agent()
        ? ""
        : m.s3_first_msg_attach_agent_only(),
  );
  const problem = $derived(
    !uploads?.attachments.length
      ? ""
      : unavailable ||
          (prompt.trim() ? "" : m.s3_first_msg_attach_needs_text()),
  );
  return {
    get prompt() {
      return prompt;
    },
    set prompt(value) {
      prompt = value;
    },
    uploads,
    get unavailable() {
      return unavailable;
    },
    get problem() {
      return problem;
    },
    get error() {
      return refused && unavailable ? unavailable : uploadError;
    },
    paste(event) {
      if (!unavailable) {
        uploads?.filePaste(event);
        return;
      }
      const data = event.clipboardData;
      if (!data?.files.length || data.types.includes("text/plain")) return;
      event.preventDefault();
      refused = true;
    },
  };
}
