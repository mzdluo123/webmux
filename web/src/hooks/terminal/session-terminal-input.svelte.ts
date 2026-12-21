import { tick, untrack } from "svelte";
import {
  allowsTerminalInput,
  type SessionRuntime,
} from "../../domains/sessions/session-runtime";
import type { TerminalController } from "../../domains/terminal/terminal-search";
import type {
  TerminalDraft,
  TerminalDrafts,
} from "../../domains/terminal/terminal-draft.svelte";
import { createSessionTerminalDraft } from "./session-terminal-draft";

/** The sole original editor remains the physical-keyboard/IME input target. */
export function createSessionTerminalInput(options: {
  draft: TerminalDraft;
  drafts: TerminalDrafts;
  terminal: () => TerminalController;
  mounted: () => boolean;
  active: () => boolean;
  runtime: () => SessionRuntime;
  surfaceWritable: () => boolean;
  desktop: () => boolean;
  focusChat: () => void;
  focusComposer: () => void;
  editComposer: (input: string) => void;
  hideCode: () => void;
  restoreFocus: () => void;
  error: (message: string) => void;
  notice: (message: string) => void;
}) {
  const { draft, drafts } = options;
  const capabilities = $derived(options.runtime().capabilities);
  const canWrite = () =>
    allowsTerminalInput(options.runtime(), options.surfaceWritable());
  // Keep the WebMux draft while the program owns keyboard, IME and paste.
  const nativeComposer = $derived(capabilities.nativeSurface);
  $effect(() => {
    if (!nativeComposer || !untrack(() => draft.enabled)) return;
    untrack(() => drafts.setEnabled(draft, false));
    return () => drafts.setEnabled(draft, true);
  });
  const draftInput = createSessionTerminalDraft({
    draft,
    drafts,
    terminal: options.terminal,
    isMounted: options.mounted,
    isChatView: () => capabilities.promptQueue,
    canWrite,
    editComposerKey: options.editComposer,
    restoreInputFocus: options.restoreFocus,
    setError: options.error,
    setNotice: options.notice,
  });

  function focusOriginal() {
    if (capabilities.promptQueue) options.focusChat();
    else if (capabilities.terminalTools && draft.enabled)
      options.focusComposer();
    else if (canWrite()) options.terminal().focus();
  }

  return {
    beginInput: draftInput.beginInput,
    insertText: draftInput.insertText,
    controlNotice: draftInput.controlNotice,
    softInput(input: string) {
      if (canWrite()) draftInput.softInput(input);
    },
    toggleDraft() {
      if (capabilities.terminalTools) draftInput.toggleDraft();
    },
    sendDraft(resend?: boolean) {
      if (capabilities.terminalTools) draftInput.sendDraft(resend);
    },
    releaseDraftSubmission: draftInput.releaseDraftSubmission,
    resumeDraftSubmission: draftInput.resumeDraftSubmission,
    get draftSaved() {
      return draftInput.draftSaved;
    },
    get scratchSaved() {
      return draftInput.scratchSaved;
    },
    active() {
      return options.active();
    },
    focus() {
      if (!options.active()) return;
      focusOriginal();
    },
    insertReference(text: string) {
      if (capabilities.promptQueue)
        return draftInput.insertText(text, draftInput.beginInput());
      const result = draftInput.insertText(text);
      if (result === "terminal" && !options.desktop()) {
        options.hideCode();
        void tick().then(() => options.terminal().fit());
      }
      return result;
    },
  };
}
