import {
  reloadUserPreferences,
  stopSettings,
  userPreferences,
} from "../../src/domains/settings/settings.svelte";
import { emptySettings } from "../../src/domains/settings/settings-intent";
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import Settings from "../../src/pages/Settings.svelte";
import { FeatureIDSchema } from "../../src/contracts/feature-schemas";
import {
  initializeTheme,
  themePreference,
} from "../../src/hooks/settings/theme";
import { bottomToolbar } from "../../src/hooks/terminal/bottom-toolbar-preference.svelte";
import {
  startHostCatalog,
  stopHostCatalog,
  syncHostFromPath,
} from "../../src/hooks/shared/hosts.svelte";
import {
  activeHostId,
  clearHostStorage,
  setActiveHostId,
  store,
  stored,
} from "../../src/platform/storage";
import { setHostBaseUrl } from "../../src/platform/transport";
import {
  enableCreationFeatures,
  resetCreationFeatures,
} from "./feature-fixture";

beforeEach(() => {
  localStorage.clear();
  initializeTheme();
  themePreference.refresh();
  bottomToolbar.refresh();
  return enableCreationFeatures(FeatureIDSchema.options);
});

const originalURL = location.href;

afterEach(async () => {
  vi.restoreAllMocks();
  await cleanup();
  await userEvent.cleanup();
  resetCreationFeatures();
  stopHostCatalog();
  stopSettings();
  vi.unstubAllGlobals();
  history.replaceState(null, "", originalURL);
  setHostBaseUrl(null);
  setActiveHostId(null);
  localStorage.clear();
  themePreference.refresh();
  bottomToolbar.refresh();
  await page.viewport(1024, 900);
});

function stubBackend() {
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input) => {
      const path = new URL(String(input), location.href).pathname;
      if (path === "/api/settings")
        return Response.json({
          revision: 0,
          updatedAt: "",
          values: emptySettings,
        });
      if (path === "/api/launch-configs") return Response.json([]);
      if (path === "/api/launch-configs/presets") return Response.json([]);
      if (path === "/api/agent-tools")
        return Response.json({ checkedAt: "", tools: [] });
      if (path === "/api/config")
        return Response.json({ defaultCwd: "/tmp", portDetection: true });
      if (path === "/api/tailscale")
        return Response.json({
          mode: "off",
          state: "off",
          available: true,
        });
      return Response.json({ error: "unavailable" }, { status: 503 });
    }),
  );
}

async function openSettings() {
  stubBackend();
  stopSettings();
  await reloadUserPreferences();
  render(Settings);
}

for (const width of [1280, 393, 320]) {
  test(`5-category navigation switches views cleanly with zero horizontal overflow at ${width}px`, async () => {
    await page.viewport(width, 851);
    await openSettings();
    const nav = page.getByRole("navigation", { name: "设置分区" });
    const current = () =>
      nav.element().querySelector("a[data-active]")?.getAttribute("href");
    await expect.poll(current).toBe("#general");
    await expect
      .element(page.getByText("外观与阅读", { exact: true }))
      .toBeVisible();
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
      innerWidth,
    );

    // Switch to Network & Access: merged Remote Access card + Network card.
    await nav
      .getByRole("link", { name: "网络与远程访问", exact: true })
      .click();
    await expect.poll(current).toBe("#access");
    await expect
      .element(page.getByText("远程访问入口", { exact: true }))
      .toBeVisible();
    await expect
      .element(page.getByRole("link", { name: "管理官方 Relay" }))
      .toBeVisible();
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
      innerWidth,
    );

    // Switch to Environment & Tools.
    await nav.getByRole("link", { name: "环境与效率", exact: true }).click();
    await expect.poll(current).toBe("#workspace");
    await expect
      .element(page.getByText("快捷指令", { exact: true }))
      .toBeVisible();
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
      innerWidth,
    );
  });
}

test("legacy hashes auto-switch category and focus target section", async () => {
  await page.viewport(1280, 851);
  history.replaceState(null, "", "/settings#tailscale");
  await openSettings();
  const nav = page.getByRole("navigation", { name: "设置分区" });
  const current = () =>
    nav.element().querySelector("a[data-active]")?.getAttribute("href");
  await expect.poll(current).toBe("#access");
  await expect.poll(() => document.activeElement?.id).toBe("tailscale");

  location.hash = "#agent-tools";
  await expect.poll(current).toBe("#workspace");
  await expect.poll(() => document.activeElement?.id).toBe("launch-configs");

  location.hash = "#preview";
  await expect.poll(current).toBe("#general");
  await expect.poll(() => document.activeElement?.id).toBe("preview");

  location.hash = "#push";
  await expect.poll(current).toBe("#notifications");
  await expect.poll(() => document.activeElement?.id).toBe("push");

  location.hash = "#security";
  await expect.poll(current).toBe("#security");
  await expect.poll(() => document.activeElement?.id).toBe("security");
});

test("normalizes /h/wsl/settings to /settings, edits while remote host is offline, and returns to source terminal", async () => {
  const patches: unknown[] = [];
  class FakeSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    binaryType = "";
    close() {}
    send() {}
  }
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const path = new URL(String(input), location.href).pathname;
      if (path === "/api/hosts") {
        return Response.json({
          localId: "local",
          hosts: [
            {
              id: "local",
              name: "Windows Main",
              platform: "windows",
              baseUrl: "",
              local: true,
              online: true,
              sessionCount: 1,
              attentionCount: 0,
            },
            {
              id: "wsl",
              name: "Ubuntu WSL",
              platform: "wsl",
              distro: "ubuntu",
              baseUrl: "/hosts/wsl",
              local: false,
              online: false,
              sessionCount: 0,
              attentionCount: 0,
            },
          ],
        });
      }
      if (path === "/api/settings") {
        if (init?.method === "PATCH") {
          const body = JSON.parse(String(init.body));
          patches.push(body);
          return Response.json({
            revision: patches.length,
            updatedAt: "",
            values: { ...emptySettings, ...body.changes },
          });
        }
        return Response.json({
          revision: 0,
          updatedAt: "",
          values: emptySettings,
        });
      }
      if (path === "/api/config") {
        return Response.json({ defaultCwd: "/tmp", portDetection: true });
      }
      if (path.startsWith("/hosts/wsl/")) {
        return Response.json({ error: "remote offline" }, { status: 502 });
      }
      return Response.json({ error: "unavailable" }, { status: 503 });
    }),
  );

  startHostCatalog();
  await expect.poll(() => document.querySelector("html") !== null).toBe(true);

  history.replaceState(null, "", "/h/wsl/settings?session=abcd2345#preview");
  const normalized = syncHostFromPath(location.pathname);
  expect(normalized).toBe("/settings");
  expect(activeHostId()).toBeNull();
  expect(location.pathname).toBe("/settings");
  expect(new URLSearchParams(location.search).get("host")).toBe("wsl");
  expect(new URLSearchParams(location.search).get("session")).toBe("abcd2345");
  expect(location.hash).toBe("#preview");

  stopSettings();
  await reloadUserPreferences();
  render(Settings);

  // User preference editing succeeds on primary even while WSL is offline.
  await page.getByRole("switch", { name: "代码行号" }).click();
  await vi.waitFor(() => expect(patches).toHaveLength(1));
  expect(patches[0]).toEqual({
    baseRevision: 0,
    changes: { codeReader: { lineNumbers: "hide", diffOverflow: "scroll" } },
  });

  // Back button returns directly to source remote host terminal.
  const backButton = page.getByRole("button", { name: "返回终端" });
  await expect.element(backButton).toBeVisible();
  // This isolated page relies on the root layout to commit host changes.
  window.addEventListener(
    "webmux:navigated",
    () => syncHostFromPath(location.pathname),
    { once: true },
  );
  await backButton.click();
  expect(location.pathname).toBe("/h/wsl/s/abcd2345");
  expect(activeHostId()).toBe("wsl");
});

test("standalone navigation follows the measured header height", async () => {
  await page.viewport(393, 851);
  const nativeMatchMedia = window.matchMedia.bind(window);
  vi.spyOn(window, "matchMedia").mockImplementation(
    (query) =>
      ({
        matches:
          query === "(display-mode: standalone)"
            ? true
            : nativeMatchMedia(query).matches,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as MediaQueryList,
  );
  await openSettings();
  const nav = page.getByRole("navigation", { name: "设置分区" });
  await expect
    .element(nav.getByRole("link", { name: "通用", exact: true }))
    .toBeVisible();
  const header = document.querySelector<HTMLElement>(
    ".safe-area-page > .app-header",
  )!;
  const navigation = document.querySelector<HTMLElement>(
    ".settings-navigation",
  )!;
  await expect
    .poll(() =>
      Math.round(
        parseFloat(navigation.style.top) -
          header.getBoundingClientRect().height,
      ),
    )
    .toBe(0);
});

test("network switch toggles ignoreHighPorts between false and default null", async () => {
  const patches: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const path = new URL(String(input), location.href).pathname;
      if (path === "/api/settings") {
        if (init?.method === "PATCH") {
          const body = JSON.parse(String(init.body));
          patches.push(body);
          return Response.json({
            revision: patches.length,
            updatedAt: "",
            values: { ...emptySettings, ...body.changes },
          });
        }
        return Response.json({
          revision: 0,
          updatedAt: "",
          values: emptySettings,
        });
      }
      if (path === "/api/config")
        return Response.json({ defaultCwd: "/tmp", portDetection: true });
      return Response.json({ error: "unavailable" }, { status: 503 });
    }),
  );
  stopSettings();
  await reloadUserPreferences();
  history.replaceState(null, "", "/settings#network");
  render(Settings);

  const toggle = page.getByRole("switch", {
    name: "忽略 30000 及以上端口的转发提示",
  });
  await expect.element(toggle).toHaveAttribute("aria-checked", "true");
  await toggle.click();
  await expect.element(toggle).toHaveAttribute("aria-checked", "false");
  expect(patches).toEqual([
    { baseRevision: 0, changes: { ignoreHighPorts: false } },
  ]);

  await toggle.click();
  await expect.element(toggle).toHaveAttribute("aria-checked", "true");
  expect(patches).toEqual([
    { baseRevision: 0, changes: { ignoreHighPorts: false } },
    { baseRevision: 1, changes: { ignoreHighPorts: null } },
  ]);
});

test("core settings navigation and sections exclude every disabled provider", async () => {
  await enableCreationFeatures([]);
  await openSettings();
  const nav = page.getByRole("navigation", { name: "设置分区" });
  expect(nav.element().querySelector('a[href="#workspace"]')).toBeNull();
  for (const id of [
    "code-reader",
    "quick-commands",
    "voice",
    "launch-configs",
  ]) {
    expect(document.getElementById(id)).toBeNull();
  }
  await nav.getByRole("link", { name: "网络与远程访问", exact: true }).click();
  expect(document.getElementById("access")).toBeNull();
  expect(document.getElementById("tailscale")).toBeNull();
  await expect
    .element(
      page.getByRole("switch", { name: "压缩实时连接（permessage-deflate）" }),
    )
    .toBeVisible();
  await nav.getByRole("link", { name: "通知与应用", exact: true }).click();
  expect(document.getElementById("push")).toBeNull();
  const paths = vi
    .mocked(fetch)
    .mock.calls.map(
      ([input]) => new URL(String(input), location.href).pathname,
    );
  expect(
    paths.some((path) =>
      /launch-configs|agent-tools|voice|push|tunnel|tailscale|p2p/.test(path),
    ),
  ).toBe(false);
});

test("local and active feature preference saves do not submit or erase inactive feature preferences", async () => {
  await enableCreationFeatures(["forward"]);
  const values = {
    ...emptySettings,
    ignoreHighPorts: false,
    codeReader: { lineNumbers: "hide" as const, diffOverflow: "wrap" as const },
  };
  const patches: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const path = new URL(String(input), location.href).pathname;
      if (path === "/api/settings") {
        if (init?.method === "PATCH") {
          const body = JSON.parse(String(init.body));
          patches.push(body);
          return Response.json({
            revision: 1,
            updatedAt: "",
            values: { ...values, ...body.changes },
          });
        }
        return Response.json({ revision: 0, updatedAt: "", values });
      }
      if (path === "/api/config")
        return Response.json({ defaultCwd: "/tmp", portDetection: true });
      throw new Error(`Disabled provider requested: ${path}`);
    }),
  );
  stopSettings();
  await reloadUserPreferences();
  render(Settings);
  await page.getByRole("radio", { name: "深色", exact: true }).click();
  expect(localStorage.getItem("webmux.theme")).toBe("dark");
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  expect(patches).toEqual([]);

  await page.getByRole("switch", { name: "显示底部工具栏" }).click();
  expect(localStorage.getItem("webmux.bottomToolbar")).toBe("1");
  expect(bottomToolbar.shown).toBe(true);
  expect(patches).toEqual([]);

  const nav = page.getByRole("navigation", { name: "设置分区" });
  await nav.getByRole("link", { name: "网络与远程访问", exact: true }).click();
  await page
    .getByRole("switch", { name: "忽略 30000 及以上端口的转发提示" })
    .click();
  await vi.waitFor(() => expect(patches).toHaveLength(1));
  expect(patches).toEqual([
    { baseRevision: 0, changes: { ignoreHighPorts: null } },
  ]);
  expect(userPreferences.values.codeReader).toEqual(values.codeReader);
  expect(userPreferences.values.ignoreHighPorts).toBeNull();
  expect(
    page.getByRole("switch", { name: "代码行号" }).elements(),
  ).toHaveLength(0);
});

test("effective theme changes notify the terminal theme endpoint in order and broadcast across online hosts", async () => {
  const notifications: { path: string; body: string }[] = [];
  class FakeSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    binaryType = "";
    close() {}
    send() {}
  }
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const path = new URL(String(input), location.href).pathname;
      if (path.endsWith("/api/terminal/theme")) {
        notifications.push({ path, body: String(init?.body) });
        return new Response(null, { status: 204 });
      }
      if (path === "/api/hosts") {
        return Response.json({
          localId: "local",
          hosts: [
            {
              id: "local",
              name: "Windows Main",
              platform: "windows",
              baseUrl: "",
              local: true,
              online: true,
              sessionCount: 0,
              attentionCount: 0,
            },
            {
              id: "wsl",
              name: "Ubuntu WSL",
              platform: "wsl",
              baseUrl: "/hosts/wsl",
              local: false,
              online: true,
              sessionCount: 0,
              attentionCount: 0,
            },
            {
              id: "offline-box",
              name: "Offline",
              platform: "linux",
              baseUrl: "/hosts/offline-box",
              local: false,
              online: false,
              sessionCount: 0,
              attentionCount: 0,
            },
          ],
        });
      }
      if (path === "/api/settings")
        return Response.json({
          revision: 0,
          updatedAt: "",
          values: emptySettings,
        });
      if (path === "/api/config")
        return Response.json({ defaultCwd: "/tmp", portDetection: true });
      return Response.json({ error: "unavailable" }, { status: 503 });
    }),
  );
  startHostCatalog();
  await vi.waitFor(() =>
    expect(
      vi
        .mocked(fetch)
        .mock.calls.some(([input]) => String(input).includes("/api/hosts")),
    ).toBe(true),
  );
  stopSettings();
  await reloadUserPreferences();
  render(Settings);

  themePreference.set("light");
  themePreference.set("dark");
  await vi.waitFor(() =>
    expect(
      notifications.filter((n) => n.body === JSON.stringify({ theme: "dark" })),
    ).toHaveLength(2),
  );
  const darkPaths = notifications
    .filter((n) => n.body === JSON.stringify({ theme: "dark" }))
    .map((n) => n.path)
    .sort();
  expect(darkPaths).toEqual([
    "/api/terminal/theme",
    "/hosts/wsl/api/terminal/theme",
  ]);
});

test("theme and bottom toolbar stay device-local, work offline, hide reset buttons at defaults, and sync across same-browser windows", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async () =>
      Response.json({ error: "unavailable" }, { status: 503 }),
    ),
  );
  stopSettings();
  await reloadUserPreferences();
  render(Settings);

  const group = page.getByRole("radiogroup", { name: "主题", exact: true });
  const toolbarSwitch = page.getByRole("switch", { name: "显示底部工具栏" });
  await expect.element(group).toBeVisible();
  await expect.element(toolbarSwitch).toBeEnabled();
  // Reset button is hidden when value is at default.
  expect(
    page.getByRole("button", { name: "恢复默认工具栏" }).elements(),
  ).toHaveLength(0);

  await group.getByRole("radio", { name: "深色", exact: true }).click();
  await toolbarSwitch.click();
  expect(localStorage.getItem("webmux.theme")).toBe("dark");
  expect(localStorage.getItem("webmux.bottomToolbar")).toBe("1");
  expect(document.documentElement.classList.contains("dark")).toBe(true);
  expect(bottomToolbar.shown).toBe(true);
  await expect
    .element(page.getByRole("button", { name: "恢复默认工具栏" }))
    .toBeVisible();

  setActiveHostId("remote-a");
  store("token", "ephemeral");
  clearHostStorage("remote-a");
  expect(stored("token")).toBe("");
  expect(stored("theme")).toBe("dark");
  expect(stored("bottomToolbar")).toBe("1");
  setActiveHostId(null);

  localStorage.setItem("webmux.theme", "light");
  window.dispatchEvent(
    new StorageEvent("storage", {
      key: "webmux.theme",
      newValue: "light",
      storageArea: localStorage,
    }),
  );
  localStorage.setItem("webmux.bottomToolbar", "0");
  window.dispatchEvent(
    new StorageEvent("storage", {
      key: "webmux.bottomToolbar",
      newValue: "0",
      storageArea: localStorage,
    }),
  );
  expect(document.documentElement.classList.contains("dark")).toBe(false);
  expect(bottomToolbar.mode).toBe("hidden");
  await expect
    .element(group.getByRole("radio", { name: "浅色", exact: true }))
    .toHaveAttribute("aria-checked", "true");
  await expect.element(toolbarSwitch).toHaveAttribute("aria-checked", "false");

  await group.getByRole("radio", { name: "跟随系统", exact: true }).click();
  await page.getByRole("button", { name: "恢复默认工具栏" }).click();
  expect(localStorage.getItem("webmux.theme")).toBeNull();
  expect(localStorage.getItem("webmux.bottomToolbar")).toBeNull();
  expect(themePreference.value).toBe("system");
  expect(bottomToolbar.mode).toBe("auto");
  expect(
    page.getByRole("button", { name: "恢复默认工具栏" }).elements(),
  ).toHaveLength(0);

  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("quota exceeded", "QuotaExceededError");
  });
  await group.getByRole("radio", { name: "深色", exact: true }).click();
  await toolbarSwitch.click();
  expect(localStorage.getItem("webmux.theme")).toBeNull();
  expect(localStorage.getItem("webmux.bottomToolbar")).toBeNull();
  expect(themePreference.value).toBe("dark");
  expect(bottomToolbar.shown).toBe(true);
  expect(document.documentElement.classList.contains("dark")).toBe(true);

  await cleanup();
  render(Settings);
  await expect
    .element(
      page
        .getByRole("radiogroup", { name: "主题", exact: true })
        .getByRole("radio", { name: "深色", exact: true }),
    )
    .toHaveAttribute("aria-checked", "true");
  await expect
    .element(page.getByRole("switch", { name: "显示底部工具栏" }))
    .toHaveAttribute("aria-checked", "true");
  expect(document.documentElement.classList.contains("dark")).toBe(true);
});

test("drafts card summarizes and clears drafts across all hosts including removed hosts", async () => {
  const now = Date.now();
  localStorage.setItem(
    "webmux.draft.aaaaaaaa",
    JSON.stringify({
      v: 1,
      sessionId: "aaaaaaaa",
      generation: "0123456789abcdef",
      text: "primary",
      savedAt: now,
      submission: null,
    }),
  );
  localStorage.setItem(
    "webmux.host.wsl.draft.aaaaaaaa",
    JSON.stringify({
      v: 1,
      sessionId: "aaaaaaaa",
      generation: "0123456789abcdef",
      text: "wsl",
      savedAt: now,
      submission: null,
    }),
  );
  localStorage.setItem(
    "webmux.host.removed.scratch.bbbbbbbb",
    JSON.stringify({
      v: 1,
      sessionId: "bbbbbbbb",
      generation: "0123456789abcdef",
      entries: [
        { id: "s-000001", text: "note 1", createdAt: now, updatedAt: now },
      ],
      savedAt: now,
    }),
  );
  await openSettings();
  await expect
    .element(page.getByText("本机保存了 2 个会话的草稿，1 条暂存"))
    .toBeVisible();
  await page.getByRole("button", { name: "清除本机草稿" }).click();
  await page.getByRole("button", { name: "确认清除", exact: true }).click();
  await expect
    .element(page.getByText("本机保存了 0 个会话的草稿，0 条暂存"))
    .toBeVisible();
  expect(localStorage.getItem("webmux.draft.aaaaaaaa")).toBeNull();
  expect(localStorage.getItem("webmux.host.wsl.draft.aaaaaaaa")).toBeNull();
  expect(
    localStorage.getItem("webmux.host.removed.scratch.bbbbbbbb"),
  ).toBeNull();
});
