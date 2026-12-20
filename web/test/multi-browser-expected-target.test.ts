import { afterEach, describe, expect, it, vi } from "vitest";
import { expectedBrowserTarget } from "../src/platform/web-base";

const expected = "B".repeat(42) + "A";
function browser(scope?: string, marker?: string, base = "/lab") {
  vi.stubGlobal("location", { origin: "https://fixture.example" });
  vi.stubGlobal("document", {
    querySelector(selector: string) {
      const v = selector.includes("browser-scope")
        ? scope
        : selector.includes("browser-expected")
          ? marker
          : base;
      return v === undefined ? null : { getAttribute: () => v };
    },
  });
}

describe("managed frontend expected-session target", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("adds a unique current label only to the configured same-origin API and WebSocket", () => {
    browser("A".repeat(43), expected);
    expect(expectedBrowserTarget("/lab/api/sessions?view=brief")).toBe(
      "/lab/api/sessions?view=brief&__webmux_expected=" + expected,
    );
    expect(
      expectedBrowserTarget(
        "wss://fixture.example/lab/ws/s/example?compress=1",
      ),
    ).toBe(
      "wss://fixture.example/lab/ws/s/example?compress=1&__webmux_expected=" +
        expected,
    );
    for (const untouched of [
      "/another/api/sessions",
      "/lab/assets/start.js",
      "https://unrelated.example/lab/api/sessions",
    ])
      expect(expectedBrowserTarget(untouched)).toBe(untouched);
  });
  it("retains trusted boot context when SPA hydration replaces head metadata", () => {
    browser(undefined);
    const attrs = new Map([
      ["data-webmux-base", "/lab/remote"],
      ["data-webmux-browser-scope", "A".repeat(43)],
      ["data-webmux-browser-expected", expected],
    ]);
    vi.stubGlobal("document", {
      documentElement: {
        getAttribute: (key: string) => attrs.get(key) ?? null,
      },
      querySelector: () => null,
    });
    expect(expectedBrowserTarget("/lab/remote/api/sessions")).toBe(
      "/lab/remote/api/sessions?__webmux_expected=" + expected,
    );
    expect(expectedBrowserTarget("/api/sessions")).toBe("/api/sessions");
  });
  it("fails closed only for a managed page with a missing expectation", () => {
    browser();
    expect(expectedBrowserTarget("/api/sessions")).toBe("/api/sessions");
    browser("A".repeat(43));
    expect(() => expectedBrowserTarget("/lab/api/sessions")).toThrow();
  });
});
