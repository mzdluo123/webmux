import { m } from "$lib/paraglide/messages.js";
import { SvelteSet } from "svelte/reactivity";
import {
  sessionProfile,
  sessionRuntime,
} from "../../domains/sessions/session-runtime";
import { useHybridConnection } from "./hybrid-connection.svelte";
import { useHybridTransition } from "./hybrid-transition.svelte";
import { setBrowserChrome } from "../../platform/browser-chrome";
import { answerSwitch, changeView, chatActions } from "../../platform/chat-api";
import { errorMessage } from "../../platform/error";
import {
  buildHybridNotices,
  deriveHybridHeaderInfo,
  eligibilityText,
  hybridEndKey,
  switchConfirmations,
  type HybridAmbiguous,
  type HybridConfirm,
  type SwitchTarget,
} from "../../domains/sessions/hybrid";
export type { HybridNotice, HybridView } from "../../domains/sessions/hybrid";
export type { HybridSession } from "./hybrid-types";
import {
  returnQueuedDraft,
  type HybridSession,
  type HybridTerminal,
} from "./hybrid-types";
import { createHybridRecordLookup } from "./hybrid-record.svelte";
import { sessionConflict } from "../../domains/sessions/session-conflict";
import {
  type AgentConnector,
  type ArchivedSession,
  type ChatEvent,
  type SessionInfo,
} from "../../contracts/schemas";
import type {
  TerminalDraft,
  TerminalDrafts,
} from "../../domains/terminal/terminal-draft.svelte";
import { createChatSocket } from "../chat/chat-socket.svelte";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";

interface UseHybridOptions {
  initialRecord?: ArchivedSession;
  initialSession?: SessionInfo;
  isResuming?: () => boolean;
}

// The hybrid side of the session page: the chat channel, where the session
// is, switching (with the D21 choice and the confirmation before a running
// turn is interrupted), switch notices, and the record fallback once the
// session is gone. Ordinary sessions only ever see view "terminal".
export function useHybrid(
  id: string,
  terminal: HybridTerminal,
  drafts: TerminalDrafts,
  draft: TerminalDraft,
  manageChrome = true,
  subscribeRemoved?: (listener: (id: string) => void) => () => void,
  available: () => boolean = () => true,
  cacheTier: () => SessionCacheTier = () => "active",
  options?: UseHybridOptions,
): HybridSession {
  const initialRecord = options?.initialRecord;
  const initialSession =
    options?.initialSession?.state === "active" &&
    options.initialSession.view === "chat"
      ? options.initialSession
      : undefined;
  const isResuming = options?.isResuming ?? (() => false);
  const chat = createChatSocket(id, live);
  const actions = chatActions(id);
  const connection = useHybridConnection({
    id,
    terminal,
    chat,
    initialSession: initialRecord ? undefined : initialSession,
    available,
    cacheTier,
  });
  const current = $derived(connection.current);
  let requesting = $state<SwitchTarget | null>(null);
  let confirming = $state<HybridConfirm | null>(null);
  let answering = $state(false);
  let error = $state("");
  let notice = $state("");
  let dropped = $state.raw<string[]>([]);
  const dismissed = new SvelteSet<string>();
  let ambiguous = $state.raw<HybridAmbiguous | null>(null);
  // The connector a switch to chat reported missing.
  let switchConnector = $state.raw<AgentConnector>();
  // The install banner was closed on this page view.
  let connectorDismissed = $state(false);
  const state = $derived(chat.state);
  const endKey = $derived(
    hybridEndKey({
      terminalConnection: terminal.connection,
      chatConnection: chat.connection,
      state: current?.state,
      hasRecovery: !!state?.recovery,
    }),
  );
  const ended = $derived(endKey !== undefined);
  const recordLookup = createHybridRecordLookup({
    id,
    initialRecord,
    available,
    ended: () => ended,
    endKey: () => endKey,
    terminalConnection: () => terminal.connection,
    isResuming,
    subscribeRemoved,
  });
  const known = $derived(
    available() && (connection.streaming || !!state || !!recordLookup.record),
  );
  const transition = useHybridTransition({
    terminal,
    chat,
    current: () => current,
    known: () => known,
    hasRecord: () => !!recordLookup.record,
    ended: () => ended,
    requesting: () => requesting,
  });
  const view = $derived(transition.view);
  const side = $derived(transition.side);
  const where = $derived(current?.view);
  const chatProfile = $derived(sessionProfile(current, "chat"));
  const info = $derived(
    recordLookup.record ??
      (chatProfile.transport === "pty"
        ? current
        : deriveHybridHeaderInfo(
            where,
            connection.fromServer,
            current,
            terminal.info,
            state,
          )),
  );
  const runtime = $derived(sessionRuntime(info, view));
  $effect(() => {
    if (!manageChrome || cacheTier() !== "active" || view !== "chat" || !info)
      return;
    setBrowserChrome(`${info.title} · WebMux`, info.status === "running");
  });

  // Notices reaching this device off-timeline (e.g. returned prompts).
  function live(events: ChatEvent[]) {
    if (view === "chat") return;
    for (const event of events)
      if (event.kind === "notice" && event.notice.level !== "error")
        notice = event.notice.text;
  }

  let ambiguousTarget: SwitchTarget = "chat";
  async function run(to: SwitchTarget, agentSessionId?: string) {
    requesting = to;
    error = "";
    dropped = [];
    ambiguous = null;
    for (const key of dismissed)
      if (key.startsWith("failure:")) dismissed.delete(key);
    try {
      const result = await changeView(id, to, agentSessionId);
      if (result.draft) notice = returnQueuedDraft(drafts, draft, result.draft);
      dropped = result.dropped;
    } catch (err) {
      const conflict = sessionConflict(err);
      if (conflict?.reason === "session_ambiguous" && conflict.candidates) {
        ambiguousTarget = to;
        ambiguous = {
          message: conflict.error,
          candidates: conflict.candidates,
        };
      } else if (
        conflict?.reason === "connector_missing" &&
        conflict.connector
      ) {
        switchConnector = conflict.connector;
        connectorDismissed = false;
      } else error = errorMessage(err);
    } finally {
      requesting = null;
    }
  }

  const chatUnavailable = $derived(
    side !== "terminal"
      ? ""
      : state
        ? eligibilityText(state.eligibility)
        : m.s3_connecting_chat_channel(),
  );
  const connector = $derived.by(() => {
    if (connectorDismissed) return undefined;
    const eligibility = state?.eligibility;
    if (side === "terminal" && eligibility?.reason === "connector_missing")
      return eligibility.connector ?? switchConnector;
    return switchConnector;
  });

  const notices = $derived(
    buildHybridNotices(state, where, error, notice, dropped, dismissed),
  );

  return {
    get known() {
      return known;
    },
    get view() {
      return view;
    },
    get runtime() {
      return runtime;
    },
    get connection() {
      return runtime.showAcp ? chat.connection : terminal.connection;
    },
    chat,
    actions,
    get info() {
      return info;
    },
    get side() {
      return side;
    },
    get target() {
      return transition.target;
    },
    get steps() {
      return transition.steps;
    },
    get chatUnavailable() {
      return chatUnavailable;
    },
    get confirming() {
      return confirming;
    },
    get awaitingChoice() {
      return transition.awaitingChoice;
    },
    get answering() {
      return answering;
    },
    get notices() {
      return notices;
    },
    get recoverable() {
      return recordLookup.record;
    },
    get liveSession() {
      return recordLookup.liveSession;
    },
    get missing() {
      return recordLookup.missing;
    },
    get checkingRecord() {
      return recordLookup.checking;
    },
    get lookupError() {
      return recordLookup.error;
    },
    retryLookup() {
      recordLookup.retry();
    },
    get connector() {
      return connector;
    },
    get ambiguous() {
      return ambiguous;
    },
    request(to) {
      if (requesting || view === "switching" || !side || to === side) return;
      notice = "";
      if (to === "chat" && chatUnavailable) {
        notice = m.s3_cannot_switch_to_chat_now({ reason: chatUnavailable });
        return;
      }
      const running =
        runtime.transport === "acp"
          ? !!state?.turn.running
          : terminal.info?.status === "running";
      if (running)
        confirming = {
          to,
          title: switchConfirmations[to].title,
          body: switchConfirmations[
            chatProfile.transport === "pty" ? "chat" : to
          ].body,
        };
      else void run(to);
    },
    confirm() {
      const pending = confirming;
      confirming = null;
      if (pending) void run(pending.to);
    },
    cancelConfirm() {
      confirming = null;
    },
    async choose(choice) {
      answering = true;
      try {
        await answerSwitch(id, choice);
      } catch (err) {
        error = errorMessage(err);
      } finally {
        answering = false;
      }
    },
    pick(agentSessionId) {
      if (requesting || !agentSessionId) return;
      void run(ambiguousTarget, agentSessionId);
    },
    cancelPick() {
      ambiguous = null;
    },
    dismissConnector() {
      connectorDismissed = true;
    },
    dismiss(key) {
      if (key.startsWith("notice:")) notice = "";
      else if (key.startsWith("dropped:")) dropped = [];
      else {
        if (key.startsWith("failure:")) error = "";
        dismissed.add(key);
      }
    },
  };
}
