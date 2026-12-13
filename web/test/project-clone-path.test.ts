import { describe, expect, test } from "vite-plus/test";
import {
  parentDirectoryOf,
  rebaseClonePath,
  suggestProjectClonePath,
} from "../src/domains/workspace/project-clone-path";

describe("project-clone-path", () => {
  test("suggests a clone target path from HTTPS, SSH, and SCP-style remotes", () => {
    expect(
      suggestProjectClonePath(
        "/home/demo/sources",
        "https://github.com/rainchan/webmux.git",
      ),
    ).toBe("/home/demo/sources/webmux");
    expect(
      suggestProjectClonePath(
        "/home/demo/sources/",
        "git@github.com:rainchan/webmux.git/",
      ),
    ).toBe("/home/demo/sources/webmux");
    expect(
      suggestProjectClonePath("~", "ssh://git@example.com/team/repo-1"),
    ).toBe("~/repo-1");
    expect(
      suggestProjectClonePath("/home/demo", "https://example.com/a/b?x=1"),
    ).toBe("");
  });

  test("extracts existing parent directory prefixes for browsing", () => {
    expect(parentDirectoryOf("/home/demo/sources/webmux")).toBe(
      "/home/demo/sources",
    );
    expect(parentDirectoryOf("/home/demo/sources/webmux/")).toBe(
      "/home/demo/sources",
    );
    expect(parentDirectoryOf("~/webmux")).toBe("~");
    expect(parentDirectoryOf("/webmux")).toBe("/");
    expect(parentDirectoryOf("~")).toBe("~");
    expect(parentDirectoryOf("/")).toBe("/");
    expect(parentDirectoryOf("")).toBe("");
  });

  test("rebases automatic paths using the remote repo name and preserves manual target names", () => {
    expect(
      rebaseClonePath(
        "/home/demo/sources/webmux",
        "/data/work",
        "https://github.com/rainchan/webmux.git",
        false,
      ),
    ).toBe("/data/work/webmux");
    expect(rebaseClonePath("", "/data/work", "", false)).toBe("/data/work");
    expect(
      rebaseClonePath(
        "/home/demo/sources/custom-dir",
        "/data/work",
        "https://github.com/rainchan/webmux.git",
        true,
      ),
    ).toBe("/data/work/custom-dir");
    expect(
      rebaseClonePath(
        "/home/demo/sources/custom-dir",
        "/",
        "https://github.com/rainchan/webmux.git",
        true,
      ),
    ).toBe("/custom-dir");
  });
});
