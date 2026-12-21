import { expect, test } from "vite-plus/test";
import { ternAnsi } from "../src/domains/terminal/tern-ansi";

test("tool output separates SGR from text and discards terminal commands", () => {
  const runs = ternAnsi(
    "\x1b]52;c;secret\x07\x1b[1;31merror\x1b[0m: \x1b[38;2;40;50;60m重试\x1b[39m\x1b[6n\n",
  );
  expect(runs.map(({ text, style }) => [text, style])).toEqual([
    ["error", { bold: true, fg: "var(--destructive)" }],
    [": ", {}],
    ["重试", { fg: "rgb(40 50 60)" }],
    ["\n", {}],
  ]);
});

test("invalid RGB and indexed color cannot consume a later reset", () => {
  const runs = ternAnsi("\x1b[38;5;196ma\x1b[48;2;300;0;1mb\x1b[0mc");
  expect(runs.map((run) => run.style)).toEqual([
    { fg: "rgb(255 0 0)" },
    { fg: "rgb(255 0 0)" },
    {},
  ]);
});
