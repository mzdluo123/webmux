import { readFileSync } from "node:fs";
import { describe, expect, it } from "vite-plus/test";

type Parsed = {
  title: string;
  body: string;
  tag: string;
  sessionId: string;
  hostId: string;
};
type Client = { url: string };
type SW = {
  parsePush(text: string): Parsed;
  clickPath(data: unknown): string;
  chooseClient(
    clients: Client[],
    origin: string,
    path: string,
  ): { client: Client | null; navigate: boolean };
};

// sw.js is a classic script served as-is; evaluate it outside a service
// worker scope so it registers no listeners and exposes its pure functions.
const source = readFileSync(
  new URL("../public/sw.js", import.meta.url),
  "utf8",
);
const sw = new Function(
  source + "\nreturn { parsePush, clickPath, chooseClient };",
)() as SW;

// Runs the worker's real push listener and returns the shown notification.
function receivePush(text: string) {
  const listeners = new Map<string, (event: unknown) => void>();
  const shown: { title: string; options: NotificationOptions }[] = [];
  const scope = {
    addEventListener: (type: string, listener: (event: unknown) => void) =>
      listeners.set(type, listener),
    registration: {
      scope: "https://term.example.com/",
      showNotification: async (title: string, options: NotificationOptions) => {
        shown.push({ title, options });
      },
    },
  };
  new Function("self", "ServiceWorkerGlobalScope", source)(scope, class {});
  listeners.get("push")?.({
    data: { text: () => text },
    waitUntil: () => undefined,
  });
  return shown;
}

const payload = (sessionId: string, navigate = "", hostId?: string) =>
  JSON.stringify({
    web_push: 8030,
    notification: {
      title: "deploy",
      body: "需要回答",
      navigate,
      tag: "webmux-" + sessionId,
    },
    webmux: {
      v: 1,
      ...(hostId ? { hostId } : {}),
      sessionId,
      kind: "question",
    },
  });

describe("push payload", () => {
  it("shows the session title, kind text and per-session tag", () => {
    expect(sw.parsePush(payload("abcdefgh"))).toEqual({
      title: "deploy",
      body: "需要回答",
      tag: "webmux-abcdefgh",
      sessionId: "abcdefgh",
      hostId: "",
    });
    expect(sw.parsePush(payload("abcdefgh", "", "wsl"))).toEqual({
      title: "deploy",
      body: "需要回答",
      tag: "webmux-abcdefgh",
      sessionId: "abcdefgh",
      hostId: "wsl",
    });
  });

  it.each(["not json", "", "null", "[]", '{"notification":7}'])(
    "falls back for %j",
    (text) => {
      expect(sw.parsePush(text)).toEqual({
        title: "WebMux",
        body: "有会话需要关注",
        tag: "webmux",
        sessionId: "",
        hostId: "",
      });
    },
  );
});

describe("shown notification", () => {
  it("alerts again when it replaces the session's previous one", () => {
    expect(receivePush(payload("abcdefgh"))).toEqual([
      {
        title: "deploy",
        options: expect.objectContaining({
          tag: "webmux-abcdefgh",
          renotify: true,
        }),
      },
    ]);
  });

  // Browsers throw a TypeError for renotify with an empty tag, and a push that
  // shows nothing can cost the subscription.
  it.each([
    ["missing", { title: "deploy" }],
    ["empty", { title: "deploy", tag: "" }],
    ["not a string", { title: "deploy", tag: 7 }],
  ])("uses the fallback tag when the tag is %s", (_, notification) => {
    expect(receivePush(JSON.stringify({ notification }))).toEqual([
      {
        title: "deploy",
        options: expect.objectContaining({ tag: "webmux", renotify: true }),
      },
    ]);
  });
});

describe("notification click", () => {
  it("opens only this origin's session path", () => {
    expect(sw.clickPath(sw.parsePush(payload("abcdefgh")))).toBe("/s/abcdefgh");
    expect(sw.clickPath(sw.parsePush(payload("abcdefgh", "", "wsl")))).toBe(
      "/h/wsl/s/abcdefgh",
    );
    expect(sw.clickPath({ hostId: "wsl", sessionId: "" })).toBe("/h/wsl");
    expect(sw.clickPath({ hostId: "../evil", sessionId: "abcdefgh" })).toBe(
      "/s/abcdefgh",
    );
    const hostile = sw.parsePush(
      payload("../../evil", "https://evil.example/"),
    );
    expect(sw.clickPath(hostile)).toBe("/");
    expect(sw.clickPath({ sessionId: "ABCDEFGH" })).toBe("/");
    expect(sw.clickPath(null)).toBe("/");
  });

  it("focuses the session window, else reuses a same-origin window", () => {
    const origin = "https://term.example.com";
    const list = { url: origin + "/" };
    const session = { url: origin + "/s/abcdefgh" };
    const other = { url: "https://other.example/s/abcdefgh" };
    expect(
      sw.chooseClient([list, session, other], origin, "/s/abcdefgh"),
    ).toEqual({
      client: session,
      navigate: false,
    });
    expect(sw.chooseClient([other, list], origin, "/s/abcdefgh")).toEqual({
      client: list,
      navigate: true,
    });
    expect(sw.chooseClient([other], origin, "/s/abcdefgh")).toEqual({
      client: null,
      navigate: false,
    });
  });
});
