import type { StreamPosition } from "../contracts/schemas";
import type {
  ClientTransport,
  InteractiveStreamKind,
  TransportPath,
} from "./transport";

export type Connection =
  | "connecting"
  | "connected"
  | "reconnecting"
  | "exited"
  | "missing"
  // 4409: a hybrid session moved to its other side. Terminal: the page
  // switches view and reconnects explicitly once the terminal is back.
  | "moved";

export interface ManagedStreamStatus {
  id: number;
  kind: InteractiveStreamKind | "other";
  path: TransportPath;
  state: Connection;
  inputUncertain: boolean;
}

export interface HandoffOptions {
  targetPath?: TransportPath;
  allowReconnect?: boolean;
}

export interface SocketConnection {
  // False is definitely rejected. True includes an uncertain send outcome,
  // reported via onError, which callers must never replay. Only controls coalesce.
  send(kind: number, payload: Uint8Array): boolean;
  close(): void;
  // Explicit recovery may reopen an exited or moved session, not a missing one.
  reconnect(): void;
  // Suspends an idle background connection without entering reconnect backoff.
  suspend(): void;
  // Reopens a suspended connection using the latest target path and resume state.
  resume(): void;
  // Probes an OPEN socket via `resume` when none is in flight, replacing a
  // silent mobile connection after resumeTimeout.
  probe(): void;
  // Clears a latched input-uncertainty flag after explicit user recovery/dismissal.
  clearUncertainty(): void;
}

export interface ConnectOptions {
  // Asks the server for a reply on a socket that still claims OPEN when the
  // page returns to the foreground, and returns true once it sent one. Any
  // message within resumeTimeout proves the connection healthy; silence
  // replaces it. Returning false requests a fresh attachment. Streams without
  // a probe retain their socket on ordinary tab switches.
  resume?: (send: SocketConnection["send"]) => boolean;
  // Terminal consumers validate against their current rendered recovery point.
  canHandoff?: (position: StreamPosition) => boolean;
  // Pin this stream to the primary entry origin, ignoring active host basePath.
  primary?: boolean;
  // Route this stream over an explicit host transport (for background multi-host sync).
  transport?: ClientTransport;
  // Suppress dispatching the global webmux:auth event on close for secondary hosts.
  ignoreAuthEvent?: boolean;
}
