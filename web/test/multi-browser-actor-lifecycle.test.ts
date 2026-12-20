import { afterEach, describe, expect, it, vi } from "vitest";
import {
  logoutBrowserActor,
  watchBrowserActor,
} from "../src/platform/browser-actor";

class Channel extends EventTarget {
  static instances: Channel[] = [];
  readonly messages: unknown[] = [];
  private ended = false;

  constructor(readonly name: string) {
    super();
    Channel.instances.push(this);
  }
  postMessage(message: unknown) {
    this.messages.push(message);
    for (const target of Channel.instances)
      if (target !== this && !target.ended && target.name === this.name)
        target.dispatchEvent(new MessageEvent("message", { data: message }));
  }
  close() {
    this.ended = true;
  }
}

function browser(scope: string | undefined, mount: string, expected = scope) {
  const body = { hidden: false };
  const location = {
    href: "https://fixture.example/" + mount,
    replace: vi.fn(),
  };
  const wind = Object.assign(new EventTarget(), { location });
  vi.stubGlobal("document", {
    body,
    querySelector: (key: string) =>
      key.includes("webmux-browser-scope")
        ? scope
          ? { getAttribute: () => scope }
          : null
        : key.includes("webmux-browser-expected")
          ? expected
            ? { getAttribute: () => expected }
            : null
          : { getAttribute: () => mount },
  });
  vi.stubGlobal("window", wind);
  vi.stubGlobal("location", location);
  vi.stubGlobal("BroadcastChannel", Channel);
  return { body, location, wind };
}

describe("shared-browser actor lifecycle", () => {
  afterEach(() => {
    Channel.instances = [];
    vi.unstubAllGlobals();
  });

  it("hides stale content on an auth-session change only in the same deployment", () => {
    const a = "A".repeat(43);
    const b = "B".repeat(42) + "A";
    const tab = browser(a, "/lab");
    const dispose = watchBrowserActor();
    const unrelated = new Channel("webmux:auth:/others");
    unrelated.postMessage("session:" + b);
    expect(tab.body.hidden).toBe(false);
    const same = new Channel("webmux:auth:/lab");
    same.postMessage("session:" + a);
    same.postMessage("unrecognized");
    expect(tab.location.replace).not.toHaveBeenCalled();
    same.postMessage("session:" + b);
    expect(tab.body.hidden).toBe(true);
    expect(tab.location.replace).toHaveBeenCalledOnce();
    dispose?.();
  });

  it("hides an outgoing cached page and replaces a back/forward restoration", () => {
    const tab = browser("A".repeat(43), "/lab");
    const dispose = watchBrowserActor();
    function cachedEvent(type: string) {
      return Object.assign(new Event(type), { persisted: true });
    }
    tab.wind.dispatchEvent(cachedEvent("pagehide"));
    expect(tab.body.hidden).toBe(true);
    tab.wind.dispatchEvent(cachedEvent("pageshow"));
    expect(tab.location.replace).toHaveBeenCalledOnce();
    dispose?.();
  });

  it("signs out only authenticated shared-mode tabs and leaves standalone alone", () => {
    const single = browser(undefined, "");
    expect(watchBrowserActor()).toBeUndefined();
    logoutBrowserActor();
    expect(single.body.hidden).toBe(false);
    const shared = browser("A".repeat(43), "");
    logoutBrowserActor();
    expect(shared.body.hidden).toBe(true);
    expect(shared.location.replace).toHaveBeenCalledOnce();
    expect(Channel.instances[0]?.name).toBe("webmux:auth:");
    expect(Channel.instances[0]?.messages).toEqual(["signed-out"]);
  });
});
