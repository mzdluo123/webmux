import type { SessionInfo, SessionView } from "../../contracts/schemas";
import type { Connection } from "../../platform/ws-contracts";
import type { HybridView } from "./hybrid";

type Configuration = Pick<SessionInfo, "ternChat">;
type Session = Pick<
  SessionInfo,
  "view" | "state" | "transition" | "agent" | "ternChat"
>;

const terminal = { mode: "terminal", transport: "pty" } as const;
const acp = { mode: "acp-chat", transport: "acp" } as const;
const tern = { mode: "tern-chat", transport: "pty" } as const;

/** A logical chat view need not own an ACP agent. The same rule applies to
 * launch options, switch destinations and already-running sessions. */
export function sessionProfile(
  config: Configuration | undefined,
  view: SessionView,
) {
  if (view === "terminal") return terminal;
  return config?.ternChat ? tern : acp;
}

type SessionProfile = typeof terminal | typeof acp | typeof tern;
type SessionLifecycle = "active" | "switching" | "archived";

interface SessionCapabilities {
  readonly terminalInput: boolean;
  readonly terminalTools: boolean;
  readonly promptQueue: boolean;
  readonly nativeSurface: boolean;
  readonly webmuxInput: boolean;
  readonly quickCommands: boolean;
  readonly handoffSource: boolean;
  readonly handoffTarget: boolean;
}

export type SessionRuntime = SessionProfile & {
  readonly lifecycle: SessionLifecycle;
  readonly showAcp: boolean;
  readonly capabilities: SessionCapabilities;
};

/** The local pane can already be switching before REST reports a transition,
 * or still be waiting for the new generation after it settles. Preserve the
 * underlying mode, but don't route input during either interval. */
export function sessionRuntime(
  session?: Session,
  pane?: HybridView,
): SessionRuntime {
  const view =
    pane === "terminal" || pane === "chat"
      ? pane
      : (session?.view ?? "terminal");
  const profile = sessionProfile(session, view);
  const lifecycle: SessionLifecycle =
    pane === "recovery" || (session && session.state !== "active")
      ? "archived"
      : pane === "switching" || session?.transition
        ? "switching"
        : "active";
  const active = lifecycle === "active";
  const terminalTools = active && profile.mode === "terminal";
  const promptQueue = active && profile.mode === "acp-chat";
  // Keep the native renderer subscribed under switch progress for cumulative
  // acknowledgements. The overlay is inert and terminalInput is off.
  const nativeSurface =
    lifecycle !== "archived" && profile.mode === "tern-chat";
  const identified = !!session?.agent?.sessionId;
  return {
    ...profile,
    lifecycle,
    // Archived ACP sessions can retain the transcript behind the recovery UI.
    showAcp:
      profile.mode === "acp-chat" &&
      pane !== "recovery" &&
      lifecycle !== "switching",
    capabilities: {
      terminalInput: active && profile.transport === "pty",
      terminalTools,
      promptQueue,
      nativeSurface,
      webmuxInput: terminalTools || promptQueue,
      quickCommands: active,
      handoffSource:
        lifecycle !== "switching" &&
        identified &&
        sessionProfile(session, "chat").transport === "acp",
      handoffTarget: promptQueue && identified && !session?.agent?.work,
    },
  };
}

/** A Tern observer must explicitly take control even for raw keys or paste. */
export function allowsTerminalInput(
  runtime: SessionRuntime,
  surfaceWritable: boolean,
) {
  return (
    runtime.capabilities.terminalInput &&
    (!runtime.capabilities.nativeSurface || surfaceWritable)
  );
}

/** An active ACP seed skips the initial PTY attempt. A 4409 must wait for
 * authoritative metadata before opening either kind of PTY again. */
export function initialTerminalConnection(
  session?: Session,
): "connecting" | "missing" | "moved" {
  if (session && session.state !== "active") return "missing";
  return session && sessionProfile(session, session.view).transport === "acp"
    ? "moved"
    : "connecting";
}

export function shouldReattachTerminal(
  session: Session,
  connection: Connection,
) {
  return (
    connection === "moved" &&
    session.state === "active" &&
    !session.transition &&
    sessionProfile(session, session.view).transport === "pty"
  );
}
