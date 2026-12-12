import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";

function createStorage() {
  const store = new Map<string, string>();
  return {
    getItem: (key: string) => store.get(key) ?? null,
    setItem: (key: string, value: string) => {
      store.set(key, value);
    },
    removeItem: (key: string) => {
      store.delete(key);
    },
    store,
  };
}

function stubBrowser(options: { buildId?: string; hidden?: boolean } = {}) {
  const reload = vi.fn();
  const storage = createStorage();
  const listeners = new Map<string, Set<() => void>>();
  const addListener = (target: string) => (type: string, fn: () => void) => {
    const key = `${target}:${type}`;
    let set = listeners.get(key);
    if (!set) {
      set = new Set();
      listeners.set(key, set);
    }
    set.add(fn);
  };
  const removeListener = (target: string) => (type: string, fn: () => void) => {
    listeners.get(`${target}:${type}`)?.delete(fn);
  };
  const doc = {
    hidden: options.hidden ?? false,
    querySelector: (selector: string) =>
      selector === 'meta[name="webmux-build"]' && options.buildId
        ? { getAttribute: () => options.buildId }
        : null,
    addEventListener: addListener("document"),
    removeEventListener: removeListener("document"),
  };
  const win = {
    addEventListener: addListener("window"),
    removeEventListener: removeListener("window"),
  };
  vi.stubGlobal("document", doc);
  vi.stubGlobal("window", win);
  vi.stubGlobal("sessionStorage", storage);
  vi.stubGlobal("location", {
    href: "https://webmux.example/s/abc12345",
    origin: "https://webmux.example",
    reload,
  });
  return {
    reload,
    storage,
    doc,
    dispatch(target: "window" | "document", type: string) {
      for (const fn of listeners.get(`${target}:${type}`) ?? []) fn();
    },
  };
}

beforeEach(() => {
  vi.resetModules();
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-12-12T12:00:00Z"));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("does nothing when index.html has no build meta (dev mode)", async () => {
  const { reload } = stubBrowser({ buildId: "" });
  const mod = await import("../src/platform/build-version");
  expect(mod.clientBuildId()).toBe("");
  expect(mod.checkFrontendBuild("deadbeef00000001")).toBe(false);
  expect(reload).not.toHaveBeenCalled();
});

test("reloads once when primary server returns a different build id", async () => {
  const { reload, storage } = stubBrowser({ buildId: "aaaa1111bbbb2222" });
  const mod = await import("../src/platform/build-version");

  expect(mod.checkFrontendBuild("aaaa1111bbbb2222")).toBe(false);
  expect(reload).not.toHaveBeenCalled();

  expect(mod.checkFrontendBuild("cccc3333dddd4444")).toBe(true);
  expect(reload).toHaveBeenCalledTimes(1);
  expect(storage.getItem("webmux.buildReload")).toContain("cccc3333dddd4444:");

  // A second mismatch in the same page does not double-reload.
  expect(mod.checkFrontendBuild("cccc3333dddd4444")).toBe(false);
  expect(reload).toHaveBeenCalledTimes(1);
});

test("suppresses reload loops for the same target build during cooldown", async () => {
  const { reload, storage } = stubBrowser({ buildId: "aaaa1111bbbb2222" });
  storage.setItem("webmux.buildReload", `cccc3333dddd4444:${Date.now()}`);
  const mod = await import("../src/platform/build-version");

  expect(mod.checkFrontendBuild("cccc3333dddd4444")).toBe(false);
  expect(reload).not.toHaveBeenCalled();

  // After the cooldown expires, reloading is allowed again.
  vi.advanceTimersByTime(31_000);
  expect(mod.checkFrontendBuild("cccc3333dddd4444")).toBe(true);
  expect(reload).toHaveBeenCalledTimes(1);
});

test("clears reload guard once client and server builds match", async () => {
  const { storage } = stubBrowser({ buildId: "cccc3333dddd4444" });
  storage.setItem("webmux.buildReload", `cccc3333dddd4444:${Date.now()}`);
  const mod = await import("../src/platform/build-version");

  expect(mod.checkFrontendBuild("cccc3333dddd4444")).toBe(false);
  expect(storage.getItem("webmux.buildReload")).toBeNull();
});

test("ignores build headers from cross-origin transports", async () => {
  const { reload } = stubBrowser({ buildId: "aaaa1111bbbb2222" });
  const mod = await import("../src/platform/build-version");
  const response = new Response(null, {
    headers: { "X-WebMux-Frontend-Build": "cccc3333dddd4444" },
  });

  expect(
    mod.checkFrontendBuildResponse(response, "https://other-host.example"),
  ).toBe(false);
  expect(reload).not.toHaveBeenCalled();

  expect(
    mod.checkFrontendBuildResponse(response, "https://webmux.example/hosts/h1"),
  ).toBe(true);
  expect(reload).toHaveBeenCalledTimes(1);
});

test("probes /api/auth/status on preload error and visibility resume", async () => {
  const { reload, doc, dispatch } = stubBrowser({
    buildId: "aaaa1111bbbb2222",
    hidden: false,
  });
  const fetchMock = vi.fn(
    async () =>
      new Response("{}", {
        headers: { "X-WebMux-Frontend-Build": "aaaa1111bbbb2222" },
      }),
  );
  vi.stubGlobal("fetch", fetchMock);
  const mod = await import("../src/platform/build-version");
  const stop = mod.watchFrontendBuild();

  dispatch("document", "visibilitychange");
  await vi.runAllTicks();
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(fetchMock).toHaveBeenCalledWith("/api/auth/status", {
    cache: "no-store",
  });
  expect(reload).not.toHaveBeenCalled();

  // Rapid visibility changes are throttled.
  doc.hidden = false;
  dispatch("document", "visibilitychange");
  await vi.runAllTicks();
  expect(fetchMock).toHaveBeenCalledTimes(1);

  // Preload errors force an immediate probe and reload on mismatch.
  fetchMock.mockResolvedValueOnce(
    new Response("{}", {
      headers: { "X-WebMux-Frontend-Build": "eeee5555ffff6666" },
    }),
  );
  dispatch("window", "vite:preloadError");
  await vi.runAllTicks();
  expect(fetchMock).toHaveBeenCalledTimes(2);
  expect(reload).toHaveBeenCalledTimes(1);

  stop();
});
