import { describe, expect, test } from "vite-plus/test";
import {
  buildGitRouteHref,
  forwardAuthAction,
  forwardAuthNext,
  matchRoute,
  parseGitRouteQuery,
  routeFeature,
} from "../src/hooks/shared/route";
import {
  buildSettingsHref,
  hostRoutePath,
  legacyHome,
  isSettingsPathname,
  parseHostPath,
} from "../src/platform/host-path";
import { HostListResponseSchema } from "../src/contracts/schemas";

describe("route matching", () => {
  test("keeps terminal routes core and assigns optional deep links locally", () => {
    expect(routeFeature(matchRoute("/"))).toBeUndefined();
    expect(routeFeature(matchRoute("/s/abcdefgh"))).toBeUndefined();
    expect(routeFeature(matchRoute("/new"))).toBeUndefined();
    expect(routeFeature(matchRoute("/git"))).toBe("workspace");
    expect(routeFeature(matchRoute("/code/abcdefgh"))).toBe("code");
    expect(routeFeature(matchRoute("/settings/tailscale"))).toBe("tailscale");
    expect(routeFeature(matchRoute("/settings/tunnel"))).toBe("cloudflare");
    expect(routeFeature(matchRoute("/forward-auth"))).toBe("forward");
  });
  test("matches a valid session id", () => {
    expect(matchRoute("/s/abcdefgh")).toEqual({
      name: "terminal",
      id: "abcdefgh",
    });
    expect(matchRoute("/s/234567aa")).toEqual({
      name: "terminal",
      id: "234567aa",
    });
  });

  test("matches a valid code window id", () => {
    expect(matchRoute("/code/abcdefgh")).toEqual({
      name: "code",
      id: "abcdefgh",
    });
  });

  test("matches the settings pages", () => {
    expect(matchRoute("/settings")).toEqual({ name: "settings" });
    expect(matchRoute("/settings/tailscale")).toEqual({
      name: "settings-tailscale",
    });
    expect(matchRoute("/settings/tunnel")).toEqual({ name: "settings-tunnel" });
    expect(matchRoute("/settings/relay")).toEqual({ name: "settings-relay" });
  });

  test("matches the setup and pair pages", () => {
    expect(matchRoute("/setup")).toEqual({ name: "setup" });
    expect(matchRoute("/onboarding")).toEqual({ name: "setup" });
    expect(matchRoute("/pair")).toEqual({ name: "pair" });
    expect(routeFeature(matchRoute("/setup"))).toBeUndefined();
    expect(routeFeature(matchRoute("/onboarding"))).toBeUndefined();
    expect(routeFeature(matchRoute("/pair"))).toBeUndefined();
  });

  test("matches the forward authentication page", () => {
    expect(matchRoute("/forward-auth")).toEqual({ name: "forward-auth" });
    expect(matchRoute("/forward-auth/")).toEqual({ name: "sessions" });
    // Gateway paths never reach the SPA as routes of their own.
    expect(matchRoute("/forward/5173/")).toEqual({ name: "sessions" });
  });

  test("falls back to the session list", () => {
    expect(matchRoute("/")).toEqual({ name: "sessions" });
    expect(matchRoute("/new")).toEqual({ name: "sessions" });
    expect(matchRoute("/unknown")).toEqual({ name: "sessions" });
  });

  test("keeps the current trailing-slash behavior", () => {
    expect(matchRoute("/settings/")).toEqual({ name: "sessions" });
    expect(matchRoute("/settings/tailscale/")).toEqual({ name: "sessions" });
    expect(matchRoute("/settings/tunnel/")).toEqual({ name: "sessions" });
    expect(matchRoute("/s/abcdefgh/")).toEqual({ name: "sessions" });
    expect(matchRoute("/code/abcdefgh/")).toEqual({ name: "sessions" });
  });

  test("rejects ids outside the base32 alphabet", () => {
    expect(matchRoute("/s/ABCDEFGH")).toEqual({ name: "sessions" });
    expect(matchRoute("/s/12345678")).toEqual({ name: "sessions" });
    expect(matchRoute("/s/abcdefg")).toEqual({ name: "sessions" });
    expect(matchRoute("/code/ABCDEFGH")).toEqual({ name: "sessions" });
  });

  test("matches standalone /git routes and rejects malformed segments", () => {
    expect(matchRoute("/git")).toEqual({ name: "git", repositoryId: "" });
    expect(matchRoute("/git/repo_01")).toEqual({
      name: "git",
      repositoryId: "repo_01",
    });
    const hexRepo = "0123456789abcdef0123456789abcdef";
    const hexWt = "fedcba9876543210fedcba9876543210";
    expect(matchRoute(`/git/${hexRepo}/worktrees/${hexWt}`)).toEqual({
      name: "git",
      repositoryId: hexRepo,
      worktreeId: hexWt,
    });
    expect(matchRoute("/git/")).toEqual({ name: "sessions" });
    expect(matchRoute("/git/repo_01/")).toEqual({ name: "sessions" });
    expect(matchRoute("/git/repo_01/worktrees/")).toEqual({ name: "sessions" });
    expect(matchRoute("/git/../etc")).toEqual({ name: "sessions" });
  });

  test("matches routes under /h/<hostId>/... prefixes", () => {
    expect(parseHostPath("/h/wsl")).toEqual({ hostId: "wsl", innerPath: "/" });
    expect(parseHostPath("/h/wsl/s/abcdefgh")).toEqual({
      hostId: "wsl",
      innerPath: "/s/abcdefgh",
    });
    expect(parseHostPath("/s/abcdefgh")).toEqual({
      hostId: null,
      innerPath: "/s/abcdefgh",
    });
    expect(matchRoute("/h/wsl")).toEqual({ name: "sessions" });
    expect(matchRoute("/h/wsl/s/abcdefgh")).toEqual({
      name: "terminal",
      id: "abcdefgh",
    });
    expect(matchRoute("/h/wsl/settings")).toEqual({ name: "settings" });
    expect(matchRoute("/h/wsl/git/repo_01")).toEqual({
      name: "git",
      repositoryId: "repo_01",
    });
    expect(hostRoutePath("/", null)).toBe("/");
    expect(hostRoutePath("/", "wsl")).toBe("/h/wsl");
    expect(hostRoutePath("/s/abcdefgh?x=1", "wsl")).toBe(
      "/h/wsl/s/abcdefgh?x=1",
    );
    expect(hostRoutePath("/code/abcdefgh", "wsl")).toBe("/h/wsl/code/abcdefgh");
    expect(
      hostRoutePath("/forward-auth?next=%2Fforward%2F5173%2F", "wsl"),
    ).toBe("/forward-auth?next=%2Fforward%2F5173%2F");
    expect(hostRoutePath("/settings", "wsl")).toBe("/settings");
    expect(hostRoutePath("/settings/tunnel", "wsl")).toBe("/settings/tunnel");
    expect(hostRoutePath("/settings/tailscale", "wsl")).toBe(
      "/settings/tailscale",
    );
    expect(hostRoutePath("/settings/relay", "wsl")).toBe("/settings/relay");
    expect(isSettingsPathname("/settings")).toBe(true);
    expect(isSettingsPathname("/settings/tunnel")).toBe(true);
    expect(isSettingsPathname("/s/abcdefgh")).toBe(false);
    expect(
      buildSettingsHref({
        hostId: null,
        sessionId: "abcdefgh",
        hash: "quick-commands",
      }),
    ).toBe("/settings?session=abcdefgh#quick-commands");
    expect(
      buildSettingsHref({
        hostId: "wsl",
        sessionId: "abcdefgh",
        hash: "quick-commands",
      }),
    ).toBe("/settings?host=wsl&session=abcdefgh#quick-commands");
    expect(buildSettingsHref({ hostId: "wsl" })).toBe("/settings?host=wsl");
    expect(buildSettingsHref({ hostId: "local" })).toBe("/settings");
    const parsedCatalog = HostListResponseSchema.parse({
      localId: "local",
      hosts: [
        {
          id: "local",
          name: "Windows",
          platform: "windows",
          baseUrl: "",
          local: true,
          online: true,
          sessionCount: 1,
          attentionCount: 0,
          capabilities: ["forward", "workspace"],
        },
      ],
    });
    expect(parsedCatalog.hosts[0]?.capabilities).toEqual([
      "forward",
      "workspace",
    ]);
  });
});

describe("git workbench query contract", () => {
  test("parses deep-link query params including scope=task", () => {
    expect(
      parseGitRouteQuery(
        "?view=commit&scope=task&branch=feat%2Fshell&commit=0123456789abcdef&q=router&returnSession=abcdefgh",
      ),
    ).toEqual({
      view: "commit",
      scope: "task",
      branch: "feat/shell",
      commit: "0123456789abcdef",
      q: "router",
      returnSession: "abcdefgh",
    });
    expect(
      buildGitRouteHref({
        repositoryId: "repo-1",
        worktreeId: "wt-2",
        view: "log",
        scope: "task",
      }),
    ).toBe("/git/repo-1/worktrees/wt-2?view=log&scope=task");
    expect(
      parseGitRouteQuery("?view=invalid&scope=nope&returnSession=BAD"),
    ).toEqual({});
  });

  test("builds canonical /git hrefs preserving explicit view and omitting default scope", () => {
    expect(buildGitRouteHref({ repositoryId: "" })).toBe("/git");
    expect(buildGitRouteHref({ repositoryId: "repo-1", scope: "all" })).toBe(
      "/git/repo-1",
    );
    expect(
      buildGitRouteHref({ repositoryId: "repo-1", view: "log", scope: "all" }),
    ).toBe("/git/repo-1?view=log");
    expect(
      buildGitRouteHref({
        repositoryId: "repo-1",
        worktreeId: "wt-2",
        view: "commit",
        scope: "to-push",
        branch: "feat/route",
        returnSession: "abcdefgh",
      }),
    ).toBe(
      "/git/repo-1/worktrees/wt-2?view=commit&scope=to-push&branch=feat%2Froute&returnSession=abcdefgh",
    );
  });
});

describe("forward authentication return address", () => {
  test("accepts gateway paths with their query including remote host prefixes", () => {
    expect(forwardAuthNext("?next=%2Fforward%2F5173%2F")).toBe(
      "/forward/5173/",
    );
    expect(
      forwardAuthNext(
        `?next=${encodeURIComponent("/forward/5173/app?page=2&q=a b")}`,
      ),
    ).toBe("/forward/5173/app?page=2&q=a b");
    expect(
      forwardAuthNext(
        `?next=${encodeURIComponent("/hosts/wsl/forward/5173/app?page=2")}`,
      ),
    ).toBe("/hosts/wsl/forward/5173/app?page=2");
    expect(forwardAuthAction("/forward/5173/")).toBe("/forward/_auth");
    expect(forwardAuthAction("/hosts/wsl/forward/5173/")).toBe(
      "/hosts/wsl/forward/_auth",
    );
  });

  test("rejects anything that could leave the gateway", () => {
    for (const next of [
      "",
      "/",
      "/api/sessions",
      "/forwardx/5173/",
      "https://evil.example/forward/1/",
      "//evil.example/",
      "/forward//evil.example/",
      "/forward/5173/\\evil",
      "/forward/5173/\r\nX: 1",
    ])
      expect(forwardAuthNext(`?next=${encodeURIComponent(next)}`)).toBeNull();
    expect(forwardAuthNext("")).toBeNull();
  });
});

test.each([
  ["/", "sessions", "/"],
  ["/new?q=1", "sessions", "/"],
  ["/h/wsl/new", "sessions", "/h/wsl"],
  ["/s/abcdefgh?message=a#b", "terminal", "/s/abcdefgh?message=a#b"],
  ["/h/wsl/git/foo?view=log", "git", "/h/wsl/git/foo?view=log"],
  ["/s/INVALID", "sessions", "/s/INVALID"],
  ["/unknown", "sessions", "/unknown"],
] as const)("direct entry %s", (path, name, final) => {
  const url = new URL(path, "https://example.test");
  const entries = [path as string];
  const home = legacyHome(url.pathname);
  if (home) entries.splice(0, 1, home);
  expect(entries).toEqual([final]);
  expect(matchRoute(new URL(entries[0]!, url).pathname).name).toBe(name);
});
