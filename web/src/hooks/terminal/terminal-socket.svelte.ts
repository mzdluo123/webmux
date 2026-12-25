import { createTerminalSubmissions } from "./terminal-submissions";
import type { Terminal } from "@xterm/xterm";
import type { ControlState, SessionInfo } from "../../contracts/schemas";
import {
  clientIdentity,
  createHoverCoalescer,
  encodeIdsQuery,
  encodeTerminalSize,
  formatTerminalSocketPath,
  newSubmissionId,
} from "../../domains/terminal/terminal-protocol";
import { connect } from "../../platform/ws";
import { wsCompression } from "../../platform/ws-compression";
import type { Connection, SocketConnection } from "../../platform/ws-contracts";
import { TerminalReplay } from "./terminal-replay.svelte";
import {
  resetBrowserChrome,
  setBrowserChrome,
} from "../../platform/browser-chrome";
import { registerTerminalProtocolHandlers } from "./terminal-sync";
import {
  decodeTerminalFrame,
  parseTerminalJsonFrame,
  type TerminalSocketAttachment,
  type TerminalSocketView,
} from "./terminal-socket-view";
import { createTerminalInputError } from "./terminal-input-error";
import { createTernTransport } from "./tern-transport.svelte";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";

// Terminal stream of one session (`/ws/s/{id}`, docs/protocol/websocket.md).
export function createTerminalSocket(
  id: string,
  manageChrome = true,
  initialConnection: "connecting" | "missing" | "moved" = "connecting",
) {
  let info = $state<SessionInfo>();
  let connection = $state<Connection>(initialConnection);
  const replay = new TerminalReplay(initialConnection === "connecting");
  let exitCode = $state<number | null>(null);
  const inputError = createTerminalInputError();
  let error = $state(inputError.capture(""));
  let control = $state<ControlState>();
  let terminal: Terminal | undefined;
  let socket: SocketConnection | undefined;
  let cacheTier: SessionCacheTier = "active";
  const encoder = new TextEncoder();
  const decoder = new TextDecoder();
  const identity = clientIdentity();
  const controlling = () =>
    !!control && control.controller?.clientId === identity.id;
  const live = () => connection === "connected" && exitCode === null;
  const claim = () => {
    if (control && !controlling()) socket?.send(5, new Uint8Array());
  };
  const tern = createTernTransport({
    sessionId: id,
    controlling: () => live() && controlling(),
    claimable: () => live() && !!control && !controlling(),
    claim,
    accepting: () => accepting() && tern.transport.writable,
    replay: () => socket?.send(2, new Uint8Array()),
    send: (event) => socket?.send(8, event) ?? false,
  });
  const accepting = () =>
    connection === "connected" &&
    !replay.restoring &&
    exitCode === null &&
    (replay.generation === undefined || replay.synced) &&
    (!tern.enhanced || tern.transport.writable);
  // A takeover replays the surface and the grid; both must finish.
  $effect(() => {
    if (accepting() && tern.transport.writable) tern.settleClaim();
  });
  const submission = () => {
    const run = replay.generation ?? info?.generation;
    if (!terminal || !socket || !run || !accepting()) return undefined;
    return { term: terminal, ws: socket, run };
  };
  const hover = createHoverCoalescer((report) => {
    if (!replay.replaying && accepting() && controlling())
      socket?.send(6, encoder.encode(report));
  });

  const submissions = createTerminalSubmissions(
    submission,
    () => (connection === "connected" ? socket : undefined),
    () => hover.flush(),
  );

  function attach(
    term: Terminal,
    view: TerminalSocketView,
  ): TerminalSocketAttachment {
    let disposed = false;
    let exited = false;
    terminal = term;
    const stream = replay.attach(term, view, {
      currentRun: () => info?.generation,
      reply: (text) => socket?.send(6, encoder.encode(text)),
      requestReset() {
        // A scheduled reconnect already brings a fresh snapshot.
        if (connection === "connected" && !ws.send(2, new Uint8Array()))
          ws.reconnect();
      },
    });
    let sentSize = "";
    const sendSize = () => {
      tern.resize(term.cols, term.rows);
      const size = `${term.cols}:${term.rows}`;
      if (
        cacheTier === "active" &&
        controlling() &&
        view.isVisible() &&
        term.cols > 0 &&
        term.rows > 0 &&
        sentSize !== size &&
        ws.send(1, encodeTerminalSize(term.cols, term.rows))
      )
        sentSize = size;
    };
    // DEC mode 2031 reports: CSI ? 997 ; 1 n is dark, 2 is light.
    const root = document.documentElement;
    const reportScheme = () => {
      if (cacheTier !== "active") return;
      const dark = root.classList.contains("dark");
      term.input(`\x1b[?997;${dark ? 1 : 2}n`, false);
    };
    let schemeReports = false;
    const ws = connect(
      () =>
        formatTerminalSocketPath(
          id,
          identity,
          replay.synced,
          replay.generation,
          replay.offset,
          wsCompression(),
        ),
      (data) => {
        if (typeof data === "string") return;
        const { code, payload } = decodeTerminalFrame(data);
        if (code === 0) stream.write(payload);
        else if (code === 1) stream.reset(payload);
        else {
          const parsed = parseTerminalJsonFrame(code, payload, decoder);
          if (!parsed) return;
          if (parsed.kind === "position") {
            tern.position(parsed.value.generation);
            stream.position(parsed.value);
          } else if (parsed.kind === "surface") {
            const frame = parsed.value;
            tern.receive(frame);
            if (frame.generation === replay.generation && frame.messages.length)
              replay.drawn = frame.generation;
          } else if (parsed.kind === "submission") {
            submissions.update(parsed.value.id, parsed.value.state);
          } else if (parsed.kind === "control") {
            const wasControlling = controlling();
            const wasObserving = !!control && !wasControlling;
            control = parsed.value;
            if (wasObserving && controlling()) tern.takeover();
            if (!wasControlling) sentSize = "";
            if (
              control.colorSchemeReports &&
              (!schemeReports || (controlling() && !wasControlling))
            )
              reportScheme();
            schemeReports = control.colorSchemeReports;
            view.fit();
            sendSize();
          } else if (parsed.kind === "info") {
            info = parsed.value;
            if (manageChrome && cacheTier === "active")
              setBrowserChrome(
                info.title + " · WebMux",
                info.status === "running",
              );
          } else if (parsed.kind === "exit") {
            exited = true;
            exitCode = parsed.exitCode;
            tern.pause();
            if (stream.stale && !document.hidden) restoreExited();
          }
        }
      },
      (state) => {
        connection = state;
        if (
          manageChrome &&
          cacheTier === "active" &&
          (state === "reconnecting" || state === "missing")
        )
          resetBrowserChrome();
        if (state === "connected") {
          sentSize = "";
          view.fit();
          submissions.reconnect(ws);
        } else {
          tern.pause();
          hover.cancel();
        }
        if (state === "connecting" || state === "reconnecting") {
          // The ring may have wrapped since the last position was received.
          // Exited recovery must obtain the server's final safe reset, not raw HTTP bytes.
          if (exited && stream.stale) {
            stream.invalidate();
            exited = false;
          }
          // A synced terminal stays visible and is extended in place; the view
          // still shows a non-blocking reconnect hint from the connection state.
          if (!replay.synced) replay.restoring = true;
          schemeReports = false;
          submissions.disconnected();
        }
        if (state === "missing") replay.restoring = false;
      },
      (message) => {
        error = inputError.capture(message);
      },
      {
        resume(send) {
          return !stream.stale && send(4, encodeIdsQuery([newSubmissionId()]));
        },
        canHandoff(position) {
          return position.mode === "reset" || replay.overlap(position).accept;
        },
      },
    );
    socket = ws;
    if (cacheTier === "cool") ws.suspend();
    const resize = term.onResize(sendSize);
    const disposeProtocol = registerTerminalProtocolHandlers(
      term,
      () => replay.replaying,
      (text) => view.copy(text),
      reportScheme,
    );
    function restoreExited() {
      if (disposed) return;
      // Force a reset even if this terminal used to have a valid resume point.
      replay.synced = false;
      ws.reconnect();
    }
    const visible = () => {
      // Live sessions reattach automatically; exited ones need explicit recovery.
      if (!document.hidden && stream.stale && exited) {
        restoreExited();
      }
    };
    document.addEventListener("visibilitychange", visible);

    return {
      dispose() {
        disposed = true;
        hover.cancel();
        document.removeEventListener("visibilitychange", visible);
        stream.dispose();
        resize.dispose();
        disposeProtocol();
        tern.position();
        ws.close();
        if (manageChrome) resetBrowserChrome();
        terminal = undefined;
        socket = undefined;
      },
    };
  }

  const dismissError = () => {
    socket?.clearUncertainty();
    error = inputError.clearUncertain(error);
  };
  // Reattaches after a hybrid 4409 switch from a fresh snapshot.
  const reconnect = () => {
    dismissError();
    replay.synced = false;
    socket?.reconnect();
  };

  const setCacheTier = (nextTier: SessionCacheTier) => {
    if (cacheTier === nextTier) return;
    const prevTier = cacheTier;
    cacheTier = nextTier;
    if (nextTier === "cool") {
      tern.pause();
      hover.cancel();
      socket?.suspend();
    } else if (prevTier === "cool") {
      socket?.resume();
    }
  };

  return {
    tern: tern.transport,
    get surfaceOpened() {
      return tern.opened;
    },
    get info() {
      return info;
    },
    get connection() {
      return connection;
    },
    get restoring() {
      return replay.restoring;
    },
    get drawn() {
      return replay.drawn;
    },
    get exitCode() {
      return exitCode;
    },
    get error() {
      return inputError.render(error);
    },
    get historyTruncated() {
      return replay.historyTruncated;
    },
    get control() {
      return control;
    },
    get controlling() {
      return controlling();
    },
    // Until the server reports control, fit locally without resizing the PTY.
    get observing() {
      return !!control && !controlling();
    },
    // Connected, restored and still running: input can reach the program.
    get accepting() {
      return accepting();
    },
    get submittable() {
      return !!submission();
    },
    get clientId() {
      return identity.id;
    },
    attach,
    sendInput(input: string) {
      // Keys typed before a takeover lands are dropped, not a send failure.
      if (tern.claiming) return false;
      hover.flush();
      const sent =
        accepting() && (socket?.send(0, encoder.encode(input)) ?? false);
      error = inputError.sent(sent, error);
      if (sent) socket?.probe();
      return sent;
    },
    sendReply(reply: string) {
      if (!replay.replaying) socket?.send(6, encoder.encode(reply));
    },
    sendHover(report: string) {
      if (!replay.replaying && accepting() && controlling())
        hover.schedule(report);
    },
    claim,
    submit: submissions.submit,
    track: submissions.track,
    untrack: submissions.untrack,
    dismissError,
    resync() {
      dismissError();
      if (exitCode === null) socket?.send(2, new Uint8Array());
      else reconnect();
    },
    reconnect,
    setCacheTier,
  };
}
