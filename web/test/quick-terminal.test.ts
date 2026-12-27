import { afterEach, describe, expect, it, vi } from "vite-plus/test";
import {
  createShellSession,
  openWorktree,
  quickTerminalHint,
  resolveQuickTerminal,
  type QuickTerminalPage,
} from "../src/domains/sessions/quick-terminal";
import { repository, session, worktree } from "./browser/shell-fixture";

const linked = worktree({ id: "otter", kind: "linked", branch: "wt/otter" });
const webmux = repository({ worktrees: [linked, worktree()] });
const bare = repository({
  id: "bare1",
  name: "bare",
  worktrees: [worktree({ kind: "bare", branch: null }), linked],
});
const gone = repository({
  id: "gone1",
  name: "gone",
  worktrees: [worktree({ available: false })],
});

const plan = (page: QuickTerminalPage, settled = true) =>
  resolveQuickTerminal({ page, repositories: [webmux, bare, gone], settled });
const home = (choice: string | null, worktreeId: string | null = null) =>
  ({ kind: "home", choice, worktreeId }) as const;
const at = (repositoryId: string, worktreeId: string, label: string) => ({
  kind: "open",
  location: { kind: "worktree", repositoryId, worktreeId },
  label,
});
const inDefault = { kind: "open", location: { kind: "default" } };

describe("quick terminal location", () => {
  it("splits beside a session and opens a page once its panes are full", () => {
    const source = session({
      cwd: "/work/app",
      reportedCwd: { path: "/tmp", host: "", remote: false, since: "" },
    });
    expect(plan({ kind: "session", full: false })).toEqual({
      kind: "blocked",
      reason: "loading",
    });
    expect(plan({ kind: "session", missing: true, full: false })).toEqual(
      inDefault,
    );
    expect(plan({ kind: "session", session: source, full: false })).toEqual({
      kind: "split",
    });
    expect(plan({ kind: "session", session: source, full: true })).toEqual({
      kind: "open",
      location: { kind: "session", session: source },
      full: true,
    });
  });

  it("follows the home scope and ignores a remembered repository that is gone", () => {
    for (const choice of [null, "all", "direct"])
      expect(plan(home(choice), false)).toEqual(inDefault);
    expect(plan(home("repo1"))).toEqual(at("repo1", "main", "webmux · main"));
    expect(plan(home("repo1", "otter"))).toEqual(
      at("repo1", "otter", "webmux · wt/otter"),
    );
    expect(plan(home("deleted"), false)).toEqual({
      kind: "blocked",
      reason: "loading",
    });
    expect(plan(home("deleted"))).toEqual(inDefault);
  });

  it("stays in the addressed Git worktree instead of falling back", () => {
    const git = (repositoryId: string, worktreeId?: string) =>
      ({ kind: "git", repositoryId, worktreeId }) as const;
    expect(plan(git("repo1", "otter"))).toEqual(
      at("repo1", "otter", "webmux · wt/otter"),
    );
    expect(plan(git("repo1"))).toEqual(at("repo1", "main", "webmux · main"));
    expect(plan(git("repo1", "deleted"), false)).toMatchObject({
      reason: "loading",
    });
    for (const page of [git("repo1", "deleted"), git("deleted"), git("gone1")])
      expect(plan(page)).toMatchObject({ kind: "blocked", reason: "worktree" });
    expect(plan({ kind: "other" })).toEqual(inDefault);
  });

  it("prefers the main worktree and skips bare and unavailable ones", () => {
    expect(openWorktree(bare)).toEqual(at("bare1", "otter", "bare · wt/otter"));
    expect(openWorktree(gone)).toMatchObject({ label: "gone" });
    expect(openWorktree(bare, bare.worktrees[0])).toMatchObject({
      kind: "blocked",
    });
    expect(
      openWorktree(repository({ availability: "unavailable" })),
    ).toMatchObject({ kind: "blocked" });
  });

  it("names the target and the shortcut, or the reason, in its hint", () => {
    const hint = (page: QuickTerminalPage) =>
      quickTerminalHint(plan(page), "~", "⌘ J");
    expect(hint(home("repo1"))).toBe("快速终端：在 webmux · main 打开（⌘ J）");
    expect(hint(home(null))).toBe("快速终端：在 ~ 打开（⌘ J）");
    expect(hint(home("gone1"))).toBe("快速终端不可用：gone 没有可用工作树");
    expect(hint({ kind: "session", session: session(), full: false })).toBe(
      "快速终端：在当前会话旁打开（⌘ J）",
    );
  });
});

describe("quick terminal request", () => {
  afterEach(() => vi.restoreAllMocks());

  it("sends only the location, to the host that owns it", async () => {
    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(async () =>
        Response.json(
          { session: session(), configWarnings: [] },
          { status: 201 },
        ),
      );
    await createShellSession({ kind: "default" });
    await createShellSession(
      { kind: "worktree", repositoryId: "repo1", worktreeId: "otter" },
      "/hosts/peer",
    );
    const sent = fetchMock.mock.calls.map(([url, init]) => ({
      url,
      body: JSON.parse(String(init?.body)),
    }));
    expect(sent).toEqual([
      {
        url: "/api/sessions",
        body: { clientRequestId: expect.any(String) },
      },
      {
        url: expect.stringMatching(/\/hosts\/peer\/api\/sessions$/),
        body: {
          clientRequestId: expect.any(String),
          workspace: { repositoryId: "repo1", worktreeId: "otter" },
        },
      },
    ]);
    expect(sent[0]!.body.clientRequestId).not.toBe(
      sent[1]!.body.clientRequestId,
    );
  });
});
