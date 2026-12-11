import { m } from "$lib/paraglide/messages.js";
import { SvelteURLSearchParams } from "svelte/reactivity";
import {
  applyFrame,
  emptyChat,
  resumePoint,
  type ChatModel,
} from "../../domains/chat/chat-model";
import {
  ChatFrameSchema,
  type ChatEvent,
  type ChatState,
} from "../../contracts/schemas";
import { connect } from "../../platform/ws";
import type { Connection, SocketConnection } from "../../platform/ws-contracts";

export interface ChatSocket {
  /** The timeline reduced from every applied event. */
  readonly model: ChatModel;
  /** The latest whole chat state; undefined until the first snapshot. */
  readonly state: ChatState | undefined;
  readonly connection: Connection;
  readonly error: string;
  /** Opens the stream once; later calls do nothing. */
  open(): void;
  /** Reopens a stream that ended (a session that came back). */
  reconnect(): void;
  /** Suspends the underlying socket while preserving model and resume cursor. */
  suspend(): void;
  /** Resumes a suspended socket using the saved generation + seq cursor. */
  resume(): void;
  dispose(): void;
}

// The chat channel of one hybrid session (`/ws/s/{id}/chat`, text JSON frames
// in docs/protocol/http-hybrid.md): a snapshot, the event backlog, then live
// events and state. Reconnects resume after the last applied event, so a
// returning page receives only what it missed. `onLive` sees events that
// arrived after the backlog, for notices that must reach other views.
export function createChatSocket(
  id: string,
  onLive: (events: ChatEvent[]) => void = () => {},
): ChatSocket {
  let model = $state.raw(emptyChat());
  let state = $state.raw<ChatState>();
  let connection = $state<Connection>("connecting");
  let error = $state("");
  let socket: SocketConnection | undefined;
  let suspended = false;
  // The first events frame after a snapshot is the backlog.
  let backlog = true;
  let pendingEvents: ChatEvent[] = [];
  let pendingGeneration: string | undefined;
  let flushFrame: number | undefined;

  function cancelFlush() {
    if (flushFrame !== undefined) {
      cancelAnimationFrame(flushFrame);
      flushFrame = undefined;
    }
  }

  function flushPending() {
    cancelFlush();
    if (!pendingEvents.length) return;
    const items = pendingEvents;
    const generation = pendingGeneration;
    pendingEvents = [];
    pendingGeneration = undefined;
    model = applyFrame(model, { type: "events", generation, items });
    onLive(items);
  }

  function scheduleFlush() {
    if (flushFrame !== undefined) return;
    if (
      typeof requestAnimationFrame !== "function" ||
      (typeof document !== "undefined" && document.hidden)
    ) {
      flushPending();
      return;
    }
    flushFrame = requestAnimationFrame(() => {
      flushFrame = undefined;
      flushPending();
    });
  }

  function open() {
    if (socket) return;
    socket = connect(
      () => {
        flushPending();
        const query = new SvelteURLSearchParams();
        const point = resumePoint(model);
        if (point) {
          query.set("generation", point.generation);
          query.set("seq", String(point.seq));
        }
        query.set("backfill", "tail");
        const search = query.toString();
        return `/ws/s/${id}/chat${search ? `?${search}` : ""}`;
      },
      (data) => {
        if (typeof data !== "string")
          throw new Error(m.s3_chat_frame_must_be_json());
        const frame = ChatFrameSchema.parse(JSON.parse(data));
        if (frame.type === "events") {
          if (
            backlog ||
            frame.more ||
            (frame.generation && frame.generation !== model.generation)
          ) {
            flushPending();
            model = applyFrame(model, frame);
            if (!backlog && frame.items?.length) onLive(frame.items);
            backlog = false;
            return;
          }
          if (frame.items?.length) {
            if (
              pendingEvents.length &&
              pendingGeneration !== frame.generation
            ) {
              flushPending();
            }
            pendingGeneration = frame.generation;
            pendingEvents.push(...frame.items);
            scheduleFlush();
          }
          return;
        }
        flushPending();
        model = applyFrame(model, frame);
        if (frame.type === "backfill") return;
        if (frame.type === "snapshot") backlog = true;
        state = frame.state;
      },
      (next) => {
        connection = next;
        if (next === "connected") error = "";
      },
      (message) => {
        error = message;
      },
    );
    if (suspended) socket.suspend();
  }

  return {
    get model() {
      return model;
    },
    get state() {
      return state;
    },
    get connection() {
      return connection;
    },
    get error() {
      return error;
    },
    open,
    reconnect() {
      flushPending();
      suspended = false;
      socket?.reconnect();
    },
    suspend() {
      flushPending();
      suspended = true;
      socket?.suspend();
    },
    resume() {
      if (!suspended) return;
      suspended = false;
      socket?.resume();
    },
    dispose() {
      cancelFlush();
      pendingEvents = [];
      pendingGeneration = undefined;
      suspended = false;
      socket?.close();
      socket = undefined;
    },
  };
}
