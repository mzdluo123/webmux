import { fleetPublicPath } from "./path.js";

const route = "/__webmux/coordinator/attach";
const protocol = "webmux-fleet-attach-v1";
const max = (1n << 64n) - 1n;
const frameLimit = (2 << 20) + 1;
const output = 1,
  snapshot = 2,
  position = 3,
  exit = 4,
  input = 17,
  resize = 18;
const resumePattern = /^[A-Za-z0-9_-]{43}$/;
const decoder = new TextDecoder("utf-8", { fatal: true });
const encoder = new TextEncoder();

export type Cursor = Readonly<{ resume: string; offset: bigint }>;
export type ExistingTerminal = Readonly<{ node: string; terminal: string }>;
export type TerminalSink = {
  /** Must resolve only after all bytes from this call are rendered. */
  append: (bytes: Uint8Array) => Promise<void>;
  /** Atomically discard the old display and render the approved snapshot. */
  reset: (bytes: Uint8Array, truncated: boolean) => Promise<void>;
};

export function fleetAttachURL(basePath: string, origin: string): string {
  const target = new URL(origin);
  if (
    target.protocol !== "https:" ||
    target.origin !== origin ||
    target.username ||
    target.password
  ) {
    throw new Error("secure coordinator origin required");
  }
  target.protocol = "wss:";
  target.pathname = fleetPublicPath(basePath, route);
  return target.href;
}

function uint64(x: unknown): bigint {
  if (typeof x !== "string" || !/^(0|[1-9][0-9]{0,19})$/.test(x))
    throw new Error("invalid byte cursor");
  const n = BigInt(x);
  if (n > max) throw new Error("invalid byte cursor");
  return n;
}

function fields(raw: unknown, expected: readonly string[]) {
  if (raw === null || typeof raw !== "object" || Array.isArray(raw))
    throw new Error("invalid coordinator frame");
  const f = Object.keys(raw);
  if (f.length !== expected.length || !expected.every((k) => f.includes(k)))
    throw new Error("invalid coordinator frame");
  return raw as Record<string, unknown>;
}

/** One serial decoded stream. Never accept native run IDs or floating offsets. */
export function fleetReplay(initial: bigint, sink: TerminalSink) {
  let committed = initial;
  let expected: {
    end: bigint;
    start: bigint;
    reset: boolean;
    truncated: boolean;
  } | null = null;
  const ready = () =>
    expected !== null && !expected.reset && committed >= expected.end;
  return {
    offset: () => committed,
    ready,
    async frame(bytes: Uint8Array) {
      if (!bytes.length || bytes.length > frameLimit)
        throw new Error("invalid stream frame size");
      const p = bytes.subarray(1);
      switch (bytes[0]) {
        case position: {
          if (expected || p.length > 512)
            throw new Error("unexpected position");
          const f = fields(JSON.parse(decoder.decode(p)), [
            "start",
            "end",
            "mode",
            "truncated",
          ]);
          const start = uint64(f.start),
            end = uint64(f.end);
          if (
            start > end ||
            typeof f.truncated !== "boolean" ||
            (f.mode !== "append" && f.mode !== "reset") ||
            (f.mode === "append" && (start !== committed || f.truncated)) ||
            (f.mode === "reset" && f.truncated && start !== end)
          )
            throw new Error("unexpected position");
          expected = {
            start,
            end,
            reset: f.mode === "reset",
            truncated: f.truncated,
          };
          return "continue";
        }
        case snapshot:
          if (
            !expected?.reset ||
            (!expected.truncated &&
              BigInt(p.length) !== expected.end - expected.start)
          ) {
            throw new Error("unexpected replay snapshot");
          }
          await sink.reset(p, expected.truncated);
          committed = expected.end;
          expected.reset = false;
          return "continue";
        case output: {
          if (!expected || expected.reset || !p.length)
            throw new Error("unexpected terminal output");
          const next = committed + BigInt(p.length);
          if (next > max || (committed < expected.end && next > expected.end))
            throw new Error("oversized replay");
          await sink.append(p);
          committed = next;
          return "continue";
        }
        case exit:
          if (!ready()) throw new Error("early terminal exit");
          return "exit";
        default:
          throw new Error("invalid stream frame");
      }
    },
  };
}

/** Only an authenticated shell with an existing target calls this. There is no
 * auto-start, filesystem, worker URL, or automatic input resend. On a transient
 * failure wait for closed before opening its same target with the checkpoint. */
const renderAckLimitMs = 5000;

// Release protocol memory even if a renderer callback never runs. A timed-out
// or interrupted render may have applied some bytes; never resume from it.
function renderAck(
  work: () => Promise<void>,
  signal: AbortSignal,
): Promise<void> {
  if (signal.aborted) return Promise.reject(new Error("render interrupted"));
  return new Promise((resolve, reject) => {
    const settle = (ok: boolean) => {
      clearTimeout(timer);
      signal.removeEventListener("abort", abort);
      if (ok) resolve();
      else reject(new Error("render not acknowledged"));
    };
    const abort = () => settle(false);
    const timer = setTimeout(abort, renderAckLimitMs);
    signal.addEventListener("abort", abort, { once: true });
    void Promise.resolve()
      .then(() => {
        if (signal.aborted) return;
        return work();
      })
      .then(() => settle(true), abort);
  });
}

export function attachExistingTerminal(
  basePath: string,
  target: ExistingTerminal,
  sink: TerminalSink,
  cursor?: Cursor,
) {
  if (
    !/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(target.node) ||
    !/^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/.test(target.terminal) ||
    (cursor &&
      (!resumePattern.test(cursor.resume) ||
        cursor.offset < 0n ||
        cursor.offset > max))
  ) {
    throw new Error("invalid existing terminal choice");
  }
  const client = new WebSocket(
    fleetAttachURL(basePath, location.origin),
    protocol,
  );
  client.binaryType = "arraybuffer";
  let inRender = false,
    renderUnconfirmed = false;
  const renderLifetime = new AbortController();
  const render = async (work: () => Promise<void>) => {
    inRender = true;
    try {
      await renderAck(work, renderLifetime.signal);
    } catch (error) {
      renderUnconfirmed = true;
      throw error;
    } finally {
      inRender = false;
    }
  };
  const replay = fleetReplay(cursor?.offset ?? 0n, {
    append: (bytes) => render(() => sink.append(bytes)),
    reset: (bytes, truncated) => render(() => sink.reset(bytes, truncated)),
  });
  let checkpointResume = cursor?.resume ?? "";
  let liveTimer: ReturnType<typeof setTimeout> | undefined;
  let welcomed = false,
    stopped = false,
    count = 0,
    queuedBytes = 0;
  let queue = Promise.resolve();
  let resolveClosed!: () => void;
  let resolveReady!: (ok: boolean) => void;
  const ready = new Promise<boolean>((resolve) => {
    resolveReady = resolve;
  });
  const closed = new Promise<void>((resolve) => {
    resolveClosed = resolve;
  });
  const finish = () => {
    if (stopped) return;
    stopped = true;
    clearTimeout(liveTimer);
    if (inRender) renderUnconfirmed = true;
    renderLifetime.abort();
    resolveReady(false);
    client.close();
    void queue.finally(resolveClosed);
  };
  const refreshLiveness = () => {
    clearTimeout(liveTimer);
    liveTimer = setTimeout(finish, 30_000);
  };
  client.addEventListener("open", () => {
    if (stopped || client.protocol !== protocol) {
      finish();
      return;
    }
    refreshLiveness();
    client.send(
      JSON.stringify({
        node: target.node,
        terminal: target.terminal,
        offset: String(cursor?.offset ?? 0n),
        ...(cursor ? { resume: cursor.resume } : {}),
      }),
    );
  });
  client.addEventListener("close", finish);
  client.addEventListener("error", finish);
  client.addEventListener("message", (event) => {
    if (stopped) return;
    const value: unknown = event.data;
    if (welcomed && value === '{"heartbeat":true}') {
      refreshLiveness();
      return;
    }
    const n =
      typeof value === "string"
        ? value.length
        : value instanceof ArrayBuffer
          ? value.byteLength
          : frameLimit + 1;
    if (n > frameLimit || count >= 64 || queuedBytes + n > 2 * frameLimit) {
      finish();
      return;
    }
    count++;
    queuedBytes += n;
    queue = queue
      .then(async () => {
        if (stopped) return;
        if (!welcomed) {
          if (typeof value !== "string" || n > 128)
            throw new Error("invalid attachment approval");
          const f = fields(JSON.parse(value), ["resume"]);
          if (
            typeof f.resume !== "string" ||
            !resumePattern.test(f.resume) ||
            (cursor && f.resume !== cursor.resume)
          )
            throw new Error("attachment continuity lost");
          checkpointResume = f.resume;
          welcomed = true;
          return;
        }
        if (!(value instanceof ArrayBuffer))
          throw new Error("invalid attachment bytes");
        if ((await replay.frame(new Uint8Array(value))) === "exit") finish();
        else if (replay.ready()) resolveReady(true);
      })
      .catch(finish)
      .finally(() => {
        count--;
        queuedBytes -= n;
      });
  });
  const send = (tag: number, bytes: Uint8Array) => {
    if (
      stopped ||
      !welcomed ||
      !replay.ready() ||
      client.readyState !== WebSocket.OPEN ||
      client.bufferedAmount > 65536 ||
      !bytes.length ||
      bytes.length > 4096
    )
      return false;
    const frame = new Uint8Array(bytes.length + 1);
    frame[0] = tag;
    frame.set(bytes, 1);
    client.send(frame);
    return true;
  };
  return {
    sendInput: (bytes: Uint8Array) => send(input, bytes),
    resize: (cols: number, rows: number) =>
      Number.isInteger(cols) &&
      Number.isInteger(rows) &&
      cols > 0 &&
      rows > 0 &&
      send(resize, encoder.encode(JSON.stringify({ cols, rows }))),
    close: finish,
    closed,
    ready,
    renderUnconfirmed: () => renderUnconfirmed,
    checkpoint: (): Cursor | undefined =>
      !renderUnconfirmed && checkpointResume
        ? { resume: checkpointResume, offset: replay.offset() }
        : undefined,
  };
}
