import { sessionEffects } from "./session-effects.svelte";
import { expect, test, vi } from "vite-plus/test";
import { flushSync, tick } from "svelte";
import { createSessionManager } from "../../src/hooks/shared/session-manager.svelte";
import { createSessionPageLoader } from "../../src/app/session-page-loader.svelte";
import { DESKTOP_CACHE_CONFIG } from "../../src/domains/sessions/session-cache";

test("cross-host commits isolate equal IDs and ignore late failures", async () => {
  const manager = createSessionManager();
  const pending = Promise.withResolvers<string>();
  const current = Promise.withResolvers<string>();
  const load = vi
    .fn()
    .mockReturnValueOnce(pending.promise)
    .mockReturnValueOnce(current.promise);
  let loader!: ReturnType<typeof createSessionPageLoader<string>>;
  const stop = sessionEffects(() => {
    loader = createSessionPageLoader<string>({
      load,
      shouldLoad: () => Boolean(manager.activeId),
      revision: () => manager.revision,
      pageLabel: () => manager.activeId,
    });
  });
  try {
    manager.activate("local", "a");
    flushSync();
    manager.activate("remote", "a");
    expect(manager.pages.map((p) => p.key)).toEqual(["remote/a"]);
    pending.reject(new Error("old host"));
    await tick();
    await tick();
    expect(loader.error).toBe("");
    current.resolve("ready");
    await vi.waitFor(() => expect(loader.module).toBe("ready"));
  } finally {
    stop();
    manager.dispose();
  }
});

test("hidden shrink retains the foreground while clearing Warm and Cool entries", async () => {
  const manager = createSessionManager({
    config: () => ({ ...DESKTOP_CACHE_CONFIG, maxWarm: 1 }),
    hiddenShrinkMs: 1,
  });
  try {
    for (const id of ["a", "b", "c"]) manager.activate("host", id);
    expect(manager.pages.map((p) => p.tier)).toEqual([
      "cool",
      "warm",
      "active",
    ]);
    Object.defineProperty(document, "hidden", {
      configurable: true,
      value: true,
    });
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.waitFor(() =>
      expect(manager.pages.map((p) => p.id)).toEqual(["c"]),
    );
  } finally {
    Reflect.deleteProperty(document, "hidden");
    manager.dispose();
    document.dispatchEvent(new Event("visibilitychange"));
  }
});

test("activity and background eviction preserve the active viewport binding", () => {
  const manager = createSessionManager();
  try {
    manager.activate("host", "a");
    manager.activate("host", "b");
    const pages = manager.pages;
    const foreground = pages.find((p) => p.active);
    manager.syncSessions([]);
    expect(manager.pages).toBe(pages);
    manager.evict("a");
    expect(manager.pages[0]).toBe(foreground);
  } finally {
    manager.dispose();
  }
});
