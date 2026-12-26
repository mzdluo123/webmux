import { expect, test } from "vite-plus/test";
import { ternDiff } from "../src/domains/terminal/tern-diff";

const patch =
  "@@ -5,3 +6,2 @@\n-one\n-two\n+replacement\n end\n@@ -20 +31,2 @@\n+insert\n original";

test("split patches pair changes but keep gaps and restart line numbers at each hunk", () => {
  const rows = ternDiff(patch, true);
  expect(rows.map((row) => [row.before?.text, row.after?.text])).toEqual([
    [undefined, undefined],
    ["one", "replacement"],
    ["two", undefined],
    ["end", "end"],
    [undefined, undefined],
    [undefined, "insert"],
    ["original", "original"],
  ]);
  expect(rows.at(-1)).toMatchObject({
    before: { number: 20 },
    after: { number: 32 },
  });
});

test("inline patches retain every removed and inserted line in wire order", () => {
  const rows = ternDiff(patch, false);
  expect(
    rows
      .filter((row) => row.changed)
      .map((row) => row.before?.text ?? row.after?.text),
  ).toEqual(["one", "two", "replacement", "insert"]);
});
