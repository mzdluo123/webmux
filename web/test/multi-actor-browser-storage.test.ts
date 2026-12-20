import { afterEach, describe, expect, it, vi } from "vitest";
import {
  resolveStorageKey,
  store,
  stored,
  storedRoot,
  storeRoot,
} from "../src/platform/storage";

describe("authenticated multi-user browser storage", () => {
  const a = "A".repeat(43);
  const b = "B".repeat(42) + "A";
  let base = "";
  let scope: string | undefined;
  const local = new Map<string, string>();

  function browser(next: string | undefined, mount = "") {
    scope = next;
    base = mount;
    vi.stubGlobal("document", {
      querySelector: (key: string) =>
        key.includes("webmux-browser-scope")
          ? scope === undefined
            ? null
            : { getAttribute: () => scope }
          : { getAttribute: () => base },
    });
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => local.get(key) ?? null,
      setItem: (key: string, value: string) => local.set(key, value),
      removeItem: (key: string) => local.delete(key),
    });
  }

  afterEach(() => {
    local.clear();
    vi.unstubAllGlobals();
  });

  it("partitions actor state while retaining device display settings", () => {
    browser(a, "/lab");
    store("recentDirs", "synthetic-a");
    store("theme", "dark");
    store("unifiedWorkbenchTree", "actor-specific-tree");
    expect(stored("recentDirs")).toBe("synthetic-a");
    browser(b, "/lab");
    expect(stored("recentDirs")).toBe("");
    expect(stored("unifiedWorkbenchTree")).toBe("");
    expect(stored("theme")).toBe("dark");
    store("recentDirs", "synthetic-b");
    browser(a, "/other");
    expect(stored("recentDirs")).toBe("");
    browser(a, "/lab");
    expect(stored("recentDirs")).toBe("synthetic-a");
  });

  it("never adopts historical unscoped data or stores a bearer in shared mode", () => {
    browser(undefined, "/lab");
    storeRoot("recentDirs", "historical");
    storeRoot("token", "standalone-token-fixture");
    const actualStandaloneKey = resolveStorageKey("token");
    browser(a, "/lab");
    expect(storedRoot("recentDirs")).toBe("");
    expect(storedRoot("token")).toBe("");
    storeRoot("token", "unexpected-bearer");
    store("token", "unexpected-bearer");
    expect(Array.from(local.values())).not.toContain("unexpected-bearer");
    browser(undefined, "/lab");
    expect(resolveStorageKey("token")).toBe(actualStandaloneKey);
    expect(storedRoot("token")).toBe("standalone-token-fixture");
    expect(storedRoot("recentDirs")).toBe("historical");
  });

  it("never falls back to unscoped browser state on an invalid marker", () => {
    browser(undefined);
    store("customCommand", "synthetic-private");
    browser("invalid");
    expect(stored("customCommand")).toBe("");
    expect(() => resolveStorageKey("customCommand")).toThrow();
  });
});
