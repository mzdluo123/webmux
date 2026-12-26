import { expect, test } from "vite-plus/test";
import { keycaps, spokenKeys } from "../src/domains/terminal/tern-keys";

test("wire key names become Tern keycaps with spoken names", () => {
  const caps = keycaps(["Ctrl", "o", "escape", "f5", "fn", "+", 3, "PageUp"]);
  expect(caps).toEqual(["⌃", "O", "esc", "F5", "fn", "+", "⇞"]);
  expect(spokenKeys(caps)).toBe("Control O Escape F5 fn + ⇞");
  expect(keycaps(undefined)).toEqual([]);
});
