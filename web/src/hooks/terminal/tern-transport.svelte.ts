import { untrack } from "svelte";
import type { TernFrame } from "../../contracts/tern-schemas";

export type { TernFrame } from "../../contracts/tern-schemas";
type Listener = (frame: TernFrame) => void;
const encoder = new TextEncoder();

export interface TernTransport {
  readonly sessionId?: string;
  readonly writable: boolean;
  /** Observing a live surface that this client may take over. */
  readonly claimable: boolean;
  readonly cols: number;
  readonly rows: number;
  subscribe(listener: Listener): () => void;
  send(frame: TernFrame, event: Record<string, unknown>): boolean;
  /** Takes control if needed; resolves true once input can reach the PTY. */
  claim(): Promise<boolean>;
}

// Each attachment starts with a position followed by an authoritative surface
// snapshot. The snapshot can precede SessionInfo (and therefore the renderer).
// Keep at most that one frame, never a second history of the program's output.
export function createTernTransport(options: {
  sessionId?: string;
  controlling(): boolean;
  claimable(): boolean;
  claim(): void;
  /** The terminal under the surface has finished its own replay too. */
  accepting(): boolean;
  replay(): void;
  send(event: Uint8Array): boolean;
}) {
  let listener: Listener | undefined;
  let generation: string | undefined;
  let latest: TernFrame | undefined;
  let awaitingReplay = false;
  let ready = $state(false);
  let enhanced = $state(false);
  let opened = $state(false);
  let cols = $state(0);
  let rows = $state(0);
  let claiming: { promise: Promise<boolean>; settle(): void } | undefined;

  function replay() {
    if (awaitingReplay) return;
    ready = false;
    awaitingReplay = true;
    options.replay();
  }

  const transport: TernTransport = {
    sessionId: options.sessionId,
    get writable() {
      return ready && options.controlling();
    },
    get claimable() {
      return ready && options.claimable();
    },
    get cols() {
      return cols;
    },
    get rows() {
      return rows;
    },
    subscribe(next) {
      listener = next;
      untrack(() => {
        if (!latest || awaitingReplay) return;
        if (latest.kind === "snapshot") next(latest);
        else replay();
      });
      return () => {
        if (listener === next) listener = undefined;
      };
    },
    send(frame, event) {
      // Identity also fences stale DOM handlers after a same-revision replay.
      if (!listener || frame !== latest || !transport.writable) return false;
      const { generation, revision } = frame;
      const bytes = encoder.encode(
        JSON.stringify({ generation, revision, event }),
      );
      // The PTY event budget excludes the WebSocket envelope. Only measure
      // that envelope for payloads close to the boundary.
      const limit = event.ev === "change" ? 900 << 10 : 65536;
      if (bytes.length > limit) {
        const overhead =
          encoder.encode(JSON.stringify({ generation, revision, event: null }))
            .length - 4;
        if (bytes.length - overhead > limit) return false;
      }
      if (options.send(bytes)) return true;
      // Do not retry interactions. Recover unsent credits from the server's
      // pending set, otherwise a saturated socket could permanently stall omp.
      if (event.ev === "ack") replay();
      return false;
    },
    claim() {
      if (options.accepting()) return Promise.resolve(true);
      if (claiming) return claiming.promise;
      if (!transport.writable && !transport.claimable)
        return Promise.resolve(false);
      const { promise, resolve } = Promise.withResolvers<boolean>();
      const settle = () => {
        clearTimeout(timer);
        claiming = undefined;
        resolve(options.accepting());
      };
      const timer = setTimeout(settle, 5000);
      claiming = { promise, settle };
      options.claim();
      return promise;
    },
  };

  return {
    transport,
    get opened() {
      return opened;
    },
    get enhanced() {
      return enhanced;
    },
    get claiming() {
      return !!claiming;
    },
    resize(width: number, height: number) {
      cols = width;
      rows = height;
    },
    position(run?: string) {
      ready = false;
      awaitingReplay = false;
      if (generation !== run) {
        opened = false;
        enhanced = false;
        if (generation && latest)
          listener?.({
            generation,
            revision: latest.revision,
            kind: "snapshot",
            messages: [],
          });
      }
      generation = run;
      latest = undefined;
    },
    pause() {
      ready = false;
    },
    takeover() {
      // The previous controller's cumulative ack isn't broadcast to observers.
      if (latest && ready) replay();
    },
    receive(frame: TernFrame) {
      if (frame.generation !== generation) return;
      if (frame.kind === "delta") {
        if (awaitingReplay || (latest && frame.revision <= latest.revision))
          return;
        if (!latest || frame.revision !== latest.revision + 1) {
          replay();
          return;
        }
      } else {
        if (latest && frame.revision < latest.revision) return;
        awaitingReplay = false;
      }
      latest = frame;
      enhanced = true;
      ready = true;
      if (frame.messages.length) opened = true;
      else if (frame.kind === "delta") opened = false;
      listener?.(frame);
    },
    settleClaim() {
      claiming?.settle();
    },
  };
}
