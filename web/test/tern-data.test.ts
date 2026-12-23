import { expect, test } from "vite-plus/test";
import { jsonRows } from "../src/components/terminal/tern-json";
import {
  fitColumns,
  pickRange,
  tableColumns,
  tableRows,
  truncateCell,
} from "../src/components/terminal/tern-table";

test("a growing path compresses before equal-priority columns hide from the right", () => {
  const path = "/long/directory/name/that/cannot/fit/config.ts";
  const cols = tableColumns(
    [{ id: "file", grow: 1, priority: 2 }, { id: "age" }, { id: "state" }],
    tableRows([{ id: "a", cells: { file: path, age: "yday", state: "完成" } }]),
  );
  expect(fitColumns(cols, 300, 8).map((c) => c.id)).toEqual([
    "file",
    "age",
    "state",
  ]);
  const narrow = fitColumns(cols, 260, 8);
  expect(narrow.map((c) => c.id)).toEqual(["file", "age"]);
  expect(truncateCell(path, 12, "middle")).toBe("/…/config.ts");
  expect(truncateCell("一二三四", 5, "start")).toBe("…三四");
});

test("range picks keep earlier picks and skip duplicate and disabled rows", () => {
  const rows = tableRows([
    { id: "a" },
    { id: "a" },
    { id: "b", disabled: true },
    { id: "c" },
    { id: "d" },
  ]);
  expect([...pickRange(rows, new Set(["other", "a"]), "a", "d")]).toEqual([
    "other",
    "a",
    "c",
    "d",
  ]);
});

test("large arrays split recursively with absolute indices and booleans pack in fifties", () => {
  const rows = jsonRows(Array.from({ length: 10001 }, (_, i) => i));
  expect(rows.map((r) => r.key)).toEqual(["0‥9999", "10000‥10000"]);
  expect(rows[0]?.children?.()[1]?.children?.()[0]?.children?.()[1]?.text).toBe(
    "1010 1011 1012 1013 1014 1015 1016 1017 1018 1019",
  );
  const flags = jsonRows({
    flags: Array.from({ length: 55 }, (_, i) => i >= 3),
  })[0];
  expect(flags?.text).toContain("52 true, 3 false · false at 0‥2");
  expect(flags?.children?.()[1]).toMatchObject({ key: "50", text: "■■■■■" });
  expect(jsonRows({ items: [[3, "vt"], 98] })[0]?.text).toBe('[[3, "vt"], 98]');
});
