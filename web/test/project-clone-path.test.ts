import { describe, expect, test } from "vite-plus/test";
import {
  currentDirectoryOf,
  directoryLeafName,
  ensureDirectoryPrefix,
  isRootDirectory,
  trimDirectoryPath,
} from "../src/domains/workspace/directory-path";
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

  test("handles Windows drive and UNC paths without mixing separators", () => {
    expect(
      suggestProjectClonePath(
        "C:\\Users\\RuabbitX",
        "https://github.com/rainchan/webmux.git",
      ),
    ).toBe("C:\\Users\\RuabbitX\\webmux");
    expect(
      suggestProjectClonePath("C:\\", "https://github.com/rainchan/webmux.git"),
    ).toBe("C:\\webmux");
    expect(
      suggestProjectClonePath(
        "C:/Users/RuabbitX",
        "https://github.com/rainchan/webmux.git",
      ),
    ).toBe("C:/Users/RuabbitX/webmux");

    expect(parentDirectoryOf("C:\\Users\\RuabbitX\\webmux")).toBe(
      "C:\\Users\\RuabbitX",
    );
    expect(parentDirectoryOf("C:\\Users\\RuabbitX\\")).toBe("C:\\Users");
    expect(parentDirectoryOf("C:\\Users")).toBe("C:\\");
    expect(parentDirectoryOf("C:\\")).toBe("C:\\");
    expect(parentDirectoryOf("C:/")).toBe("C:/");
    expect(parentDirectoryOf("\\\\server\\share\\repo")).toBe(
      "\\\\server\\share",
    );
    expect(parentDirectoryOf("\\\\server\\share")).toBe("\\\\server\\share");

    expect(
      rebaseClonePath(
        "C:\\Users\\RuabbitX\\webmux",
        "D:\\Work",
        "https://github.com/rainchan/webmux.git",
        false,
      ),
    ).toBe("D:\\Work\\webmux");
    expect(
      rebaseClonePath(
        "C:\\Users\\RuabbitX\\custom-dir",
        "D:\\Work",
        "https://github.com/rainchan/webmux.git",
        true,
      ),
    ).toBe("D:\\Work\\custom-dir");
    expect(
      rebaseClonePath(
        "C:\\Users\\RuabbitX\\custom-dir",
        "D:\\",
        "https://github.com/rainchan/webmux.git",
        true,
      ),
    ).toBe("D:\\custom-dir");

    expect(ensureDirectoryPrefix("C:\\Users\\RuabbitX")).toBe(
      "C:\\Users\\RuabbitX\\",
    );
    expect(ensureDirectoryPrefix("C:\\")).toBe("C:\\");
    expect(ensureDirectoryPrefix("C:")).toBe("C:\\");
    expect(currentDirectoryOf("C:\\Users\\RuabbitX\\so")).toBe(
      "C:\\Users\\RuabbitX\\",
    );
    expect(directoryLeafName("C:\\Users\\RuabbitX\\sources")).toBe("sources");
    expect(directoryLeafName("C:\\Users\\RuabbitX\\.git")).toBe(".git");
    expect(isRootDirectory("C:\\")).toBe(true);
    expect(isRootDirectory("C:/")).toBe(true);
    expect(isRootDirectory("C:\\Users")).toBe(false);
    expect(trimDirectoryPath("C:\\")).toBe("C:\\");
    expect(trimDirectoryPath("C:\\Users\\RuabbitX\\")).toBe(
      "C:\\Users\\RuabbitX",
    );
  });
});
