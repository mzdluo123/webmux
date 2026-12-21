import { tick, untrack } from "svelte";
import type { ArchivedSession, SessionInfo } from "../../contracts/schemas";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";
import { initialTerminalConnection } from "../../domains/sessions/session-runtime";
import type {
  TerminalDraft,
  TerminalDrafts,
} from "../../domains/terminal/terminal-draft.svelte";
import { createHeaderTerminalView } from "../../domains/terminal/session-terminal-io";
import type { useHybrid } from "../sessions/hybrid.svelte";
import { terminalSession } from "../sessions/terminal-session";
import { allowAutomaticInputFocus } from "../shared/input-focus";
import { useSessionRecovery } from "./session-recovery.svelte";
import type { TerminalClipboard, TerminalUserInput } from "./terminal-input";
import { useTerminal } from "./terminal.svelte";

/** Own the long-lived streams for a keyed pane. Switching renderers must not
 * remount xterm, discard a draft, or open a second terminal connection. */
export function useSessionStreams(options: {
  id: string;
  draft: TerminalDraft;
  drafts: TerminalDrafts;
  useHybrid?: typeof useHybrid;
  chatAvailable: () => boolean;
  seed?: { session?: SessionInfo; record?: ArchivedSession };
  subscribeRemoved?: (listener: (id: string) => void) => () => void;
  cacheTier: () => SessionCacheTier;
  container: () => HTMLDivElement;
  clipboard: TerminalClipboard;
  userInput: TerminalUserInput;
  keyboardDismissed: () => boolean;
  sizeLocked: () => boolean;
  keyboardHeld: () => boolean;
  active: () => boolean;
  panelVisible: () => boolean;
  closing: () => boolean;
  feedSession: () => SessionInfo | undefined;
  reopen: (session: SessionInfo) => void;
  onremoved: () => void;
}) {
  const { id, draft, drafts, seed, cacheTier, chatAvailable } = options;
  const initial = untrack(() =>
    chatAvailable()
      ? initialTerminalConnection(seed?.record ?? seed?.session)
      : "connecting",
  );
  const pageActive = $derived(cacheTier() === "active");
  function terminalVisible(): boolean {
    return visible;
  }
  const terminal = useTerminal(
    options.container,
    id,
    options.clipboard,
    terminalVisible,
    options.userInput,
    options.keyboardDismissed,
    options.sizeLocked,
    () => options.active() && allowAutomaticInputFocus(),
    false,
    options.keyboardHeld,
    initial,
  );
  const hybrid = options.useHybrid
    ? options.useHybrid(
        id,
        terminal,
        drafts,
        draft,
        false,
        options.subscribeRemoved,
        chatAvailable,
        cacheTier,
        {
          initialRecord: seed?.record,
          initialSession: seed?.session,
          isResuming: () => recovery.resuming,
        },
      )
    : terminalSession(terminal);
  const visible = $derived(
    pageActive &&
      options.panelVisible() &&
      !hybrid.runtime.showAcp &&
      hybrid.view !== "switching",
  );
  const recovery = useSessionRecovery({
    id: () => id,
    pageActive: () => pageActive,
    closing: options.closing,
    hasChat: () => !!options.useHybrid,
    terminalConnection: () => terminal.connection,
    chatConnection: () =>
      options.useHybrid ? hybrid.chat.connection : undefined,
    recoverable: () => hybrid.recoverable,
    liveSession: () => hybrid.liveSession,
    feedSession: options.feedSession,
    reopen: options.reopen,
  });
  const headerTerminal = createHeaderTerminalView(
    hybrid,
    terminal,
    () => recovery.resuming,
  );
  let seenHybrid = false;
  $effect(() => {
    terminal.setCacheTier(cacheTier());
  });
  $effect(() => {
    if (hybrid.known) seenHybrid = true;
    if (hybrid.missing && seenHybrid) untrack(options.onremoved);
  });
  $effect(() => {
    if (!terminalVisible()) return;
    if (window.scrollX || window.scrollY) window.scrollTo(0, 0);
    void tick().then(() => terminal.fit());
  });

  return { terminal, hybrid, headerTerminal, recovery, terminalVisible };
}
