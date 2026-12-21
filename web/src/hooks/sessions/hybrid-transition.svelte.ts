import { onDestroy, untrack } from "svelte";
import type { SessionInfo } from "../../contracts/schemas";
import {
  resolveHybridView,
  resolveSwitchProgressPhase,
  switchSteps,
  type SwitchTarget,
} from "../../domains/sessions/hybrid";
import { sessionProfile } from "../../domains/sessions/session-runtime";
import type { ChatSocket } from "../chat/chat-socket.svelte";
import { terminalArrived, type HybridTerminal } from "./hybrid-types";

const arrivalTimeout = 10_000;
const minimumProgress = 400;

/** Join local requests and remote transitions into one pane lifecycle. A PTY
 * destination isn't visible until the new run has actually drawn here. */
export function useHybridTransition(options: {
  terminal: HybridTerminal;
  chat: ChatSocket;
  current: () => SessionInfo | undefined;
  known: () => boolean;
  hasRecord: () => boolean;
  ended: () => boolean;
  requesting: () => SwitchTarget | null;
}) {
  const { terminal, chat } = options;
  const current = $derived(options.current());
  const where = $derived(current?.view);
  const phase = $derived(current?.transition?.phase);
  const requesting = $derived(options.requesting());
  const destination = $derived(requesting ?? current?.transition?.to ?? null);
  let arriving = $state<SwitchTarget | null>(null);
  let leftRun: string | undefined;
  let lingering = $state(false);
  let lingerTimer: ReturnType<typeof setTimeout> | undefined;
  let movingTo = $state<SwitchTarget | null>(null);
  const moving = $derived(
    !!phase || (!!requesting && where !== requesting) || !!arriving,
  );
  const view = $derived(
    resolveHybridView({
      known: options.known(),
      terminalConnection: terminal.connection,
      chatConnection: chat.connection,
      hasChatState: !!chat.state,
      hasRecord: options.hasRecord(),
      moving,
      lingering,
      where,
    }),
  );
  const target = $derived(
    view === "switching" ? (destination ?? arriving ?? movingTo) : requesting,
  );
  const progress = $derived(
    resolveSwitchProgressPhase({ view, phase, where, target }),
  );
  const steps = $derived(progress ? switchSteps(target, progress) : []);

  $effect(() => {
    if (!moving) return;
    lingering = true;
    clearTimeout(lingerTimer);
    lingerTimer = setTimeout(() => (lingering = false), minimumProgress);
  });
  onDestroy(() => clearTimeout(lingerTimer));
  $effect(() => {
    if (destination) movingTo = destination;
  });
  $effect(() => {
    if (options.ended() || arriving || !destination) return;
    if (!phase && destination === where) return;
    if (sessionProfile(current, destination).transport !== "pty") return;
    leftRun = untrack(() => terminal.info?.generation);
    arriving = destination;
  });
  $effect(() => {
    if (!arriving) return;
    // A failed or cancelled switch stays on its source side and owes no run.
    if (
      options.ended() ||
      (!phase &&
        !requesting &&
        (where !== arriving || terminalArrived(terminal, leftRun)))
    )
      arriving = null;
  });
  $effect(() => {
    if (!arriving) return;
    const timer = setTimeout(() => (arriving = null), arrivalTimeout);
    return () => clearTimeout(timer);
  });
  return {
    get view() {
      return view;
    },
    get target() {
      return target;
    },
    get steps() {
      return steps;
    },
    get side() {
      return phase ? null : (where ?? null);
    },
    get awaitingChoice() {
      return phase === "awaiting_choice";
    },
  };
}
