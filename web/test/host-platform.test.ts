import { describe, expect, test } from "vite-plus/test";
import { resolveHostIconKind } from "../src/hooks/shared/host-platform";
import { multiHostWorkbenchTree } from "../src/domains/workspace/workbench-tree";
import type {
  HostSummary,
  Repository,
  SessionInfo,
} from "../src/contracts/schemas";

describe("resolveHostIconKind", () => {
  test("maps Windows, macOS, explicit Linux/WSL distros, and fallback Linux", () => {
    expect(resolveHostIconKind({ platform: "windows", name: "RainbitX" })).toBe(
      "windows",
    );
    expect(resolveHostIconKind({ platform: "darwin", name: "MacBook" })).toBe(
      "darwin",
    );
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "debian", name: "WSL" }),
    ).toBe("debian");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "ubuntu", name: "WSL" }),
    ).toBe("ubuntu");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "arch", name: "WSL" }),
    ).toBe("arch");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "fedora", name: "WSL" }),
    ).toBe("fedora");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "alpine", name: "WSL" }),
    ).toBe("alpine");
    expect(
      resolveHostIconKind({
        platform: "wsl",
        distro: "opensuse-tumbleweed",
        name: "WSL",
      }),
    ).toBe("opensuse");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "kali", name: "WSL" }),
    ).toBe("kali");
    expect(
      resolveHostIconKind({ platform: "wsl", distro: "nixos", name: "WSL" }),
    ).toBe("nixos");
    expect(
      resolveHostIconKind({ platform: "linux", distro: "rocky", name: "Box" }),
    ).toBe("redhat");
    expect(resolveHostIconKind({ platform: "wsl", name: "WSL" })).toBe("linux");
    expect(resolveHostIconKind({ platform: "freebsd", name: "Box" })).toBe(
      "server",
    );
  });

  test("infers distro from WSL display names when distro field is omitted", () => {
    expect(resolveHostIconKind({ platform: "wsl", name: "WSL (Debian)" })).toBe(
      "debian",
    );
    expect(
      resolveHostIconKind({ platform: "wsl", name: "WSL (Ubuntu-24.04)" }),
    ).toBe("ubuntu");
    expect(
      resolveHostIconKind({ platform: "wsl", name: "WSL (FedoraLinux-42)" }),
    ).toBe("fedora");
    expect(
      resolveHostIconKind({
        platform: "wsl",
        name: "WSL (openSUSE-Tumbleweed)",
      }),
    ).toBe("opensuse");
  });
});

describe("multiHostWorkbenchTree", () => {
  const winHost: HostSummary = {
    id: "local",
    name: "RainbitX",
    platform: "windows",
    baseUrl: "",
    local: true,
    online: true,
    sessionCount: 1,
    attentionCount: 0,
  };
  const wslHost: HostSummary = {
    id: "wsl",
    name: "WSL (Debian)",
    platform: "wsl",
    distro: "debian",
    baseUrl: "/hosts/wsl",
    local: false,
    online: true,
    sessionCount: 1,
    attentionCount: 1,
  };

  function makeRepo(id: string, name: string, path: string): Repository {
    return {
      id,
      name,
      commonDir: `${path}/.git`,
      anchorPath: path,
      availability: "available",
      error: "",
      checkedAt: "2026-12-12T10:00:00Z",
      lastFetchedAt: null,
      initInstruction: "",
      worktrees: [
        {
          id: `wt-${id}`,
          repositoryId: id,
          path,
          kind: "main",
          branch: "main",
          head: "abc1234",
          detached: false,
          locked: false,
          lockReason: "",
          prunable: false,
          available: true,
          dirty: false,
          hasUntracked: false,
          hasIgnored: false,
          error: "",
          upstream: null,
          ahead: null,
          behind: null,
          upstreamGone: false,
          lastCommit: null,
          changes: null,
          operation: null,
        },
      ],
    };
  }

  function makeSession(
    id: string,
    title: string,
    repoId: string,
    waiting = false,
  ): SessionInfo {
    return {
      id,
      generation: "1",
      title,
      cwd: "/tmp",
      cmd: ["bash"],
      status: waiting ? "waiting" : "running",
      exitCode: null,
      preview: "",
      createdAt: "2026-12-12T10:00:00Z",
      lastActiveAt: "2026-12-12T10:00:00Z",
      cols: 80,
      rows: 24,
      clients: 0,
      workspace: {
        repositoryId: repoId,
        worktreeId: `wt-${repoId}`,
        worktreePath: "/tmp",
      },
      attention: waiting
        ? {
            kind: "question",
            source: "agent",
            since: "2026-12-12T10:00:00Z",
          }
        : null,
      unread: waiting,
      reportedCwd: null,
      state: "active",
      views: ["terminal"],
      view: "terminal",
      transition: null,
      agent: null,
      listeningPorts: [],
    };
  }

  test("combines hosts into one tree with namespaced keys and host metadata even on colliding IDs", () => {
    const nodes = multiHostWorkbenchTree([
      {
        host: winHost,
        baseUrl: null,
        repositories: [makeRepo("same-repo", "webmux", "C:\\src\\webmux")],
        sessions: [makeSession("same-sess", "Win Dev", "same-repo", false)],
        home: {},
        records: [],
        pins: {},
      },
      {
        host: wslHost,
        baseUrl: "/hosts/wsl",
        repositories: [makeRepo("same-repo", "webmux", "/home/dev/webmux")],
        sessions: [makeSession("same-sess", "WSL Build", "same-repo", true)],
        home: {},
        records: [],
        pins: {},
      },
    ]);

    expect(nodes[0]?.kind).toBe("all");
    expect(nodes[0]?.count).toBe(2);
    expect(nodes[0]?.waiting).toBe(1);
    expect(nodes[0]?.unread).toBe(1);

    const repos = nodes.filter((n) => n.kind === "repository");
    expect(repos).toHaveLength(2);
    expect(repos[0]?.key).toBe("h:local:r:same-repo");
    expect(repos[0]?.host?.platform).toBe("windows");
    expect(repos[1]?.key).toBe("h:wsl:r:same-repo");
    expect(repos[1]?.host?.distro).toBe("debian");
    expect(repos[1]?.baseUrl).toBe("/hosts/wsl");
  });
});
