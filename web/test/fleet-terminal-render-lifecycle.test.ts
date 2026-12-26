import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  attachExistingTerminal,
  fleetAttachURL,
  fleetReplay,
} from "../scripts/fleet-terminal/transport.ts";

const origin = "https://fleet.example";
const proof = "a".repeat(43);
const terminal = { node: "node-a", terminal: "existing" };
const encode = new TextEncoder();

class TestSocket extends EventTarget {
  static OPEN = 1;
  static last: TestSocket | undefined;
  readyState = TestSocket.OPEN;
  bufferedAmount = 0;
  readonly sent: unknown[] = [];
  constructor(
    readonly url: string,
    readonly protocol: string,
  ) {
    super();
    TestSocket.last = this;
  }
  close() {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.dispatchEvent(new Event("close"));
  }
  send(packet: unknown) {
    this.sent.push(packet);
  }
  deliver(data: string | ArrayBuffer) {
    this.dispatchEvent(new MessageEvent("message", { data }));
  }
}
function framed(tag: number, value: string) {
  const bytes = encode.encode(value);
  const frame = new Uint8Array(bytes.length + 1);
  frame[0] = tag;
  frame.set(bytes, 1);
  return frame;
}
function position(start: string, end: string, mode = "append") {
  return framed(3, JSON.stringify({ start, end, mode, truncated: false }));
}

describe("fleet terminal render lifecycle", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("WebSocket", TestSocket);
    vi.stubGlobal("location", { origin });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    TestSocket.last = undefined;
  });

  function attach(append: (bytes: Uint8Array) => Promise<void>, offset = 0n) {
    const session = attachExistingTerminal(
      "/lab",
      terminal,
      {
        append,
        reset: async () => {},
      },
      offset ? { resume: proof, offset } : undefined,
    );
    const socket = TestSocket.last;
    if (!socket) throw new Error("socket was not made");
    socket.dispatchEvent(new Event("open"));
    socket.deliver(JSON.stringify({ resume: proof }));
    socket.deliver(position(String(offset), String(offset)).buffer);
    return { session, socket };
  }
  it("cancels a blocked paint on bounded queue overflow without retaining its cursor", async () => {
    const started = Promise.withResolvers<void>();
    const blocked = Promise.withResolvers<void>();
    const { session, socket } = attach(async () => {
      started.resolve();
      await blocked.promise;
    });
    expect(await session.ready).toBe(true);
    socket.deliver(framed(1, "pending paint").buffer);
    await started.promise;
    for (let next = 0; next < 64; next++)
      socket.deliver(framed(1, "queued").buffer);
    expect(socket.readyState).toBe(3);
    try {
      await session.closed;
      expect(session.renderUnconfirmed()).toBe(true);
      expect(session.checkpoint()).toBeUndefined();
    } finally {
      blocked.resolve();
    }
  });
  it("bounds an active paint deadline even without queue growth", async () => {
    const started = Promise.withResolvers<void>();
    const blocked = Promise.withResolvers<void>();
    const { session, socket } = attach(async () => {
      started.resolve();
      await blocked.promise;
    });
    expect(await session.ready).toBe(true);
    socket.deliver(framed(1, "pending").buffer);
    await started.promise;
    try {
      await vi.advanceTimersByTimeAsync(4999);
      expect(socket.readyState).toBe(1);
      await vi.advanceTimersByTimeAsync(1);
      await session.closed;
      expect(socket.readyState).toBe(3);
      expect(session.checkpoint()).toBeUndefined();
    } finally {
      blocked.resolve();
    }
  });
  it("preserves healthy resume without resending client input", async () => {
    const append = vi.fn(async () => {});
    const { session, socket } = attach(append, 15n);
    expect(await session.ready).toBe(true);
    expect(socket.url).toBe(fleetAttachURL("/lab", origin));
    expect(socket.sent).toEqual([
      JSON.stringify({ ...terminal, offset: "15", resume: proof }),
    ]);
    socket.deliver(framed(1, "next").buffer);
    await vi.advanceTimersByTimeAsync(0);
    expect(append).toHaveBeenCalledOnce();
    session.close();
    await session.closed;
    expect(session.checkpoint()).toEqual({ resume: proof, offset: 19n });
    expect(socket.sent).toHaveLength(1);
  });
  it("closes a browser half-open socket without losing its confirmed cursor", async () => {
    const append = vi.fn(async () => {});
    const { session, socket } = attach(append, 15n);
    expect(await session.ready).toBe(true);
    socket.deliver(framed(1, "next").buffer);
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(20_000);
    socket.deliver('{"heartbeat":true}');
    await vi.advanceTimersByTimeAsync(29_999);
    expect(socket.readyState).toBe(1);
    await vi.advanceTimersByTimeAsync(1);
    await session.closed;
    expect(socket.readyState).toBe(3);
    expect(session.checkpoint()).toEqual({ resume: proof, offset: 19n });
    expect(append).toHaveBeenCalledOnce();
    expect(socket.sent).toHaveLength(1);
  });
  it("rejects an unknown control message rather than treating it as liveness", async () => {
    const { session, socket } = attach(async () => {});
    expect(await session.ready).toBe(true);
    socket.deliver('{"heartbeat":true,"offset":"99"}');
    await session.closed;
    expect(socket.readyState).toBe(3);
    expect(session.checkpoint()).toEqual({ resume: proof, offset: 0n });
  });
  it("advances a reset cursor only after all requested bytes render", async () => {
    const blocked = Promise.withResolvers<void>();
    const replay = fleetReplay(6n, {
      append: async () => {},
      reset: () => blocked.promise,
    });
    await replay.frame(position("9", "13", "reset"));
    const written = replay.frame(framed(2, "next"));
    expect(replay.offset()).toBe(6n);
    blocked.resolve();
    await written;
    expect(replay.offset()).toBe(13n);
  });
});
