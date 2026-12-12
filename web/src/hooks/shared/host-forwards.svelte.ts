import {
  ForwardRequestSchema,
  ForwardSchema,
  ForwardsSchema,
  ForwardUpdateSchema,
  NoContentSchema,
  type Forward,
  type ForwardRequest,
  type ForwardUpdate,
} from "../../contracts/schemas";
import {
  addForward,
  changeForward,
  forwardHref,
  forwardLink,
  forwards,
  removeForward,
  setForwardPreview,
} from "../../domains/workspace/forwards.svelte";
import { hostApi } from "../../platform/api";

export interface HostForwardsController {
  readonly list: readonly Forward[];
  readonly loading: boolean;
  add(request: ForwardRequest): Promise<Forward>;
  change(port: number, update: ForwardUpdate): Promise<Forward>;
  remove(port: number): Promise<void>;
  setPreview(port: number, start: boolean): Promise<Forward>;
  href(forward: Forward): string | undefined;
  link(path: string): string;
  setBaseUrl(baseUrl: string | null): void;
  dispose(): void;
}

/** Provides forward list and mutations for either the active host or a peer host. */
export function createHostForwardsController(
  initialBaseUrl: string | null = null,
): HostForwardsController {
  let baseUrl = $state<string | null>(initialBaseUrl);
  let peerList = $state.raw<Forward[]>([]);
  let loading = $state(false);
  let abort: AbortController | undefined;

  async function loadPeer(url: string) {
    abort?.abort();
    const controller = new AbortController();
    abort = controller;
    loading = true;
    try {
      const result = await hostApi(
        url,
        "/forwards",
        ForwardsSchema,
        "GET",
        undefined,
        controller.signal,
        { ignoreAuthEvent: true },
      );
      if (!controller.signal.aborted && baseUrl === url) {
        peerList = [...result].sort((a, b) => a.port - b.port);
      }
    } catch {
      if (!controller.signal.aborted && baseUrl === url) peerList = [];
    } finally {
      if (!controller.signal.aborted && baseUrl === url) loading = false;
    }
  }

  function upsertPeerForward(entry: Forward): Forward {
    peerList = [
      ...peerList.filter((item) => item.port !== entry.port),
      entry,
    ].sort((a, b) => a.port - b.port);
    return entry;
  }

  if (initialBaseUrl) void loadPeer(initialBaseUrl);

  return {
    get list() {
      return baseUrl ? peerList : forwards.list;
    },
    get loading() {
      return baseUrl ? loading : false;
    },
    async add(request) {
      if (!baseUrl) return addForward(request);
      const created = await hostApi(
        baseUrl,
        "/forwards",
        ForwardSchema,
        "POST",
        request,
        undefined,
        { bodySchema: ForwardRequestSchema, ignoreAuthEvent: true },
      );
      return upsertPeerForward(created);
    },
    async change(port, update) {
      if (!baseUrl) return changeForward(port, update);
      const updated = await hostApi(
        baseUrl,
        `/forwards/${port}`,
        ForwardSchema,
        "PATCH",
        update,
        undefined,
        { bodySchema: ForwardUpdateSchema, ignoreAuthEvent: true },
      );
      return upsertPeerForward(updated);
    },
    async remove(port) {
      if (!baseUrl) return removeForward(port);
      await hostApi(
        baseUrl,
        `/forwards/${port}`,
        NoContentSchema,
        "DELETE",
        undefined,
        undefined,
        { ignoreAuthEvent: true },
      );
      peerList = peerList.filter((item) => item.port !== port);
    },
    async setPreview(port, start) {
      if (!baseUrl) return setForwardPreview(port, start);
      const updated = await hostApi(
        baseUrl,
        `/forwards/${port}/preview`,
        ForwardSchema,
        start ? "POST" : "DELETE",
        undefined,
        undefined,
        { ignoreAuthEvent: true },
      );
      return upsertPeerForward(updated);
    },
    href(forward) {
      if (!baseUrl) return forwardHref(forward);
      return forward.mode === "cloudflare"
        ? forward.previewUrl
        : forward.path
          ? `${baseUrl}${forward.path}`
          : "";
    },
    link(path) {
      if (!baseUrl) return forwardLink(path);
      if (!path) return "";
      const origin = typeof location !== "undefined" ? location.origin : "";
      return `${origin}${baseUrl}${path}`;
    },
    setBaseUrl(next) {
      if (next === baseUrl) return;
      baseUrl = next;
      peerList = [];
      abort?.abort();
      if (next) void loadPeer(next);
      else loading = false;
    },
    dispose() {
      abort?.abort();
    },
  };
}
