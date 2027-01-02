import { describe, expect, it } from "vite-plus/test";
import type { GitWorkingChange } from "../src/contracts/git-workbench-schemas";
import {
  assignPaths,
  changeSections,
  createList,
} from "../src/domains/workspace/git-changelists-model";
import {
  base64ToBytes,
  bytesToBase64,
  patchFileDiffs,
} from "../src/domains/workspace/git-patch-model";

function change(
  path: string,
  group: GitWorkingChange["group"],
  oldPath?: string,
): GitWorkingChange {
  return {
    id: `${group}:${path}`,
    path,
    oldPath,
    group,
    status: oldPath ? "R" : "M",
    binary: false,
    hunkStageAvailable: false,
    preStagedFromCli: false,
    identityKey: "",
    hunks: [],
  };
}

const lists = [
  { id: "a", name: "解析器", paths: ["parser.go", "old.go", "gone.go"] },
  { id: "b", name: "文档", paths: ["README.md"] },
];

function outline(changes: GitWorkingChange[], given = lists) {
  return changeSections(changes, given).map((section) => [
    section.key,
    section.items.map((item) => item.id),
    section.idlePaths,
  ]);
}

describe("changelist grouping", () => {
  it("keeps both halves of a partly staged file in one list and unknown paths ungrouped", () => {
    expect(
      outline([
        change("parser.go", "staged"),
        change("parser.go", "unstaged"),
        change("new.go", "untracked"),
      ]),
    ).toEqual([
      [
        "list:a",
        ["staged:parser.go", "unstaged:parser.go"],
        ["old.go", "gone.go"],
      ],
      ["list:b", [], ["README.md"]],
      ["list:", ["untracked:new.go"], []],
    ]);
  });

  it("lets a rename follow its old path until the new path is assigned", () => {
    const renamed = [change("new.go", "staged", "old.go")];
    expect(outline(renamed)[0]).toEqual([
      "list:a",
      ["staged:new.go"],
      ["parser.go", "gone.go"],
    ]);
    const moved = assignPaths(lists, ["new.go"], "b") as typeof lists;
    expect(outline(renamed, moved)[1]?.[1]).toEqual(["staged:new.go"]);
  });

  it("shows conflicts first and never hides them inside a list", () => {
    expect(outline([change("parser.go", "conflicted")])[0]).toEqual([
      "conflicted",
      ["conflicted:parser.go"],
      [],
    ]);
  });

  it("returns the files of a deleted list to the ungrouped section", () => {
    expect(outline([change("parser.go", "unstaged")], [])).toEqual([
      ["list:", ["unstaged:parser.go"], []],
    ]);
  });

  it("never leaves a path in two lists", () => {
    const next = createList(lists, "新", ["README.md", "parser.go"]);
    expect(next.flatMap((list) => list.paths).sort()).toEqual([
      "README.md",
      "gone.go",
      "old.go",
      "parser.go",
    ]);
    expect(
      assignPaths(lists, ["parser.go"], null).flatMap((list) => list.paths),
    ).not.toContain("parser.go");
  });
});

describe("patch text", () => {
  it("survives base64 with bytes that are not UTF-8", () => {
    const bytes = Uint8Array.from(
      { length: 70_000 },
      (_, index) => index % 256,
    );
    expect(base64ToBytes(bytesToBase64(bytes))).toEqual(bytes);
  });

  it("indexes text hunks by path and does not split on content that looks like mail", () => {
    const patch = [
      "diff --git a/目录/a.txt b/目录/a.txt",
      "index 1111111..2222222 100644",
      "--- a/目录/a.txt",
      "+++ b/目录/a.txt",
      "@@ -1,2 +1,2 @@",
      " From abc Mon Sep 17",
      "-old",
      "+new",
      "diff --git a/run.sh b/run.sh",
      "old mode 100644",
      "new mode 100755",
      "diff --git a/link b/link",
      "deleted file mode 100644",
      "index 3333333..0000000",
      "--- a/link",
      "+++ /dev/null",
      "@@ -1 +0,0 @@",
      "-text",
      "diff --git a/link b/link",
      "new file mode 120000",
      "index 0000000..4444444",
      "--- /dev/null",
      "+++ b/link",
      "@@ -0,0 +1 @@",
      "+target",
      "\\ No newline at end of file",
      "",
    ].join("\n");
    const diffs = patchFileDiffs(patch, "sha");
    expect([...diffs.keys()]).toEqual(["目录/a.txt", "link"]);
    expect(diffs.get("目录/a.txt")?.additionLines.join("")).toContain("new");
    expect(diffs.get("link")?.additionLines.join("")).toContain("target");
    expect(patchFileDiffs("", "sha").size).toBe(0);
  });
});
