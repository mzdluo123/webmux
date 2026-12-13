import { afterEach, expect, test, vi } from "vite-plus/test";
import { seedSettings } from "./settings-fixture";
import { diffReview } from "../../src/domains/code/diff-review.svelte";
import type { CodeChange } from "../../src/contracts/schemas";
import {
  acquireHostSettings,
  hostWorkspaceState,
  reloadUserPreferences,
  saveHostWorkspaceState,
  saveUserPreferences,
  startSettings,
  stopSettings,
  userPreferences,
} from "../../src/domains/settings/settings.svelte";
import { emptySettings } from "../../src/domains/settings/settings-intent";
import { setActiveHostId } from "../../src/platform/storage";
import { setHostBaseUrl } from "../../src/platform/transport";

afterEach(() => {
  stopSettings();
  setHostBaseUrl(null);
  setActiveHostId(null);
  vi.unstubAllGlobals();
  localStorage.clear();
});

test("409 rebases only the local preview field and caches confirmed data", async () => {
  await seedSettings({ preview: { lines: 10, skip: 1 } });
  const requests: unknown[] = [];
  let revision = 1;
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (_input, init) => {
      const snapshot = {
        revision,
        updatedAt: "2026-10-26T00:00:00Z",
        values: { ...emptySettings, preview: { lines: 10, skip: 4 } },
      };
      if (init?.method !== "PATCH") return Response.json(snapshot);
      const body = JSON.parse(String(init.body));
      requests.push(body);
      if (body.baseRevision !== revision)
        return Response.json({ error: "conflict" }, { status: 409 });
      revision++;
      return Response.json({
        ...snapshot,
        revision,
        values: { ...snapshot.values, ...body.changes },
      });
    }),
  );
  await saveUserPreferences({ preview: { lines: 20, skip: 1 } });
  expect(requests).toEqual([
    { baseRevision: 0, changes: { preview: { lines: 20, skip: 1 } } },
    { baseRevision: 1, changes: { preview: { lines: 20, skip: 4 } } },
  ]);
  expect(userPreferences.values.preview).toEqual({ lines: 20, skip: 4 });
  expect(
    JSON.parse(localStorage.getItem("webmux.settingsCache")!).revision,
  ).toBe(2);
});

test("a failed optimistic save rolls back without caching or replaying it", async () => {
  await seedSettings({ ignoreHighPorts: false });
  const cache = localStorage.getItem("webmux.settingsCache");
  const response = Promise.withResolvers<Response>();
  const fetch = vi.fn<typeof window.fetch>(() => response.promise);
  vi.stubGlobal("fetch", fetch);
  const task = saveUserPreferences({ ignoreHighPorts: true });
  expect(userPreferences.values.ignoreHighPorts).toBe(true);
  expect(localStorage.getItem("webmux.settingsCache")).toBe(cache);
  response.resolve(
    Response.json({ error: "storage /state/settings.json" }, { status: 503 }),
  );
  await expect(task).rejects.toThrow("settings.json");
  expect(userPreferences.values.ignoreHighPorts).toBe(false);
  expect(userPreferences.ready).toBe(false);
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(localStorage.getItem("webmux.settingsCache")).toBe(cache);
});

test("a second conflict stops automatic retries and preserves the latest snapshot", async () => {
  await seedSettings();
  const fetch = vi.fn<typeof window.fetch>(async (_url, init) =>
    init?.method === "PATCH"
      ? Response.json({ error: "conflict" }, { status: 409 })
      : Response.json({
          revision: 1,
          updatedAt: "2026-10-26T00:00:00Z",
          values: { ...emptySettings, ignoreHighPorts: false },
        }),
  );
  vi.stubGlobal("fetch", fetch);
  await expect(saveUserPreferences({ ignoreHighPorts: true })).rejects.toThrow(
    "conflict",
  );
  expect(fetch).toHaveBeenCalledTimes(3);
  expect(userPreferences.values.ignoreHighPorts).toBe(false);
});

test("a reconnected snapshot replaces stale revisions after a server reset", async () => {
  await seedSettings();
  await saveUserPreferences({ ignoreHighPorts: true });
  const sockets: FakeSocket[] = [];
  class FakeSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    binaryType = "";
    onmessage?: (event: { data: string }) => void;
    constructor() {
      sockets.push(this);
    }
    close() {}
    send() {}
  }
  vi.stubGlobal("WebSocket", FakeSocket);
  startSettings();
  await expect.poll(() => userPreferences.ready).toBe(true);
  expect(userPreferences.revision).toBe(1);
  expect(sockets).toHaveLength(1);
  sockets[0].onmessage?.({
    data: JSON.stringify({
      type: "settings",
      settings: { revision: 0, updatedAt: "", values: emptySettings },
    }),
  });
  expect(userPreferences.revision).toBe(0);
  expect(userPreferences.values.ignoreHighPorts).toBeNull();
  expect(
    JSON.parse(localStorage.getItem("webmux.settingsCache")!).revision,
  ).toBe(0);
});

test("primary single-connection reuse avoids duplicate WS and cross-field 409 conflicts", async () => {
  const openedUrls: string[] = [];
  class FakeSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    binaryType = "";
    constructor(url: string) {
      openedUrls.push(url);
    }
    close() {}
    send() {}
  }
  vi.stubGlobal("WebSocket", FakeSocket);

  let serverSnapshot = {
    revision: 0,
    updatedAt: "",
    values: structuredClone(emptySettings),
  };
  const baseRevisions: number[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const url = new URL(String(input), location.href);
      if (url.pathname !== "/api/settings") {
        return Response.json({ error: "not found" }, { status: 404 });
      }
      if (init?.method === "PATCH") {
        const body = JSON.parse(String(init.body));
        baseRevisions.push(body.baseRevision);
        if (body.baseRevision !== serverSnapshot.revision) {
          return Response.json({ error: "conflict" }, { status: 409 });
        }
        serverSnapshot = {
          revision: serverSnapshot.revision + 1,
          updatedAt: "2026-12-13T00:00:00Z",
          values: { ...serverSnapshot.values, ...body.changes },
        };
      }
      return Response.json(serverSnapshot);
    }),
  );

  startSettings();
  await expect.poll(() => userPreferences.ready).toBe(true);
  // Acquiring primary from a peer handle reuses the same primary singleton.
  const handle = acquireHostSettings("local", null);
  expect(openedUrls).toHaveLength(1);
  expect(openedUrls[0]).toContain("/ws/settings");

  // Concurrent writes across userPreferences and hostWorkspaceState serialize on one revision queue.
  await Promise.all([
    saveUserPreferences({ ignoreHighPorts: false }),
    saveHostWorkspaceState({ sessionPins: ["abcd2345"] }),
  ]);
  expect(baseRevisions).toEqual([0, 1]);
  expect(userPreferences.revision).toBe(2);
  expect(hostWorkspaceState.revision).toBe(2);
  expect(userPreferences.values.ignoreHighPorts).toBe(false);
  expect(hostWorkspaceState.values.sessionPins).toEqual(["abcd2345"]);
  handle.release();
});

test("userPreferences stays readable and writable while remote host is offline and never flickers on host switch", async () => {
  const openedUrls: string[] = [];
  class FakeSocket {
    static OPEN = 1;
    readyState = 1;
    bufferedAmount = 0;
    binaryType = "";
    constructor(url: string) {
      openedUrls.push(url);
    }
    close() {}
    send() {}
  }
  vi.stubGlobal("WebSocket", FakeSocket);

  let primarySnapshot = {
    revision: 1,
    updatedAt: "2026-12-13T00:00:00Z",
    values: { ...emptySettings, preview: { lines: 12, skip: 2 } },
  };
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input, init) => {
      const path = new URL(String(input), location.href).pathname;
      if (path === "/api/settings") {
        if (init?.method === "PATCH") {
          const body = JSON.parse(String(init.body));
          primarySnapshot = {
            revision: primarySnapshot.revision + 1,
            updatedAt: "2026-12-13T00:01:00Z",
            values: { ...primarySnapshot.values, ...body.changes },
          };
        }
        return Response.json(primarySnapshot);
      }
      if (path === "/hosts/wsl/api/settings") {
        return Response.json({ error: "remote host offline" }, { status: 502 });
      }
      return Response.json({ error: "not found" }, { status: 404 });
    }),
  );

  startSettings();
  await expect.poll(() => userPreferences.ready).toBe(true);
  expect(userPreferences.values.preview).toEqual({ lines: 12, skip: 2 });

  // Switch active host to an offline remote host: userPreferences stays ready with zero flicker.
  setHostBaseUrl("/hosts/wsl");
  setActiveHostId("wsl", { inheritAuth: true });
  expect(userPreferences.ready).toBe(true);
  expect(userPreferences.values.preview).toEqual({ lines: 12, skip: 2 });

  // Editing userPreferences succeeds against primary /api/settings while WSL fails with 502.
  await saveUserPreferences({ ignoreHighPorts: false });
  expect(userPreferences.values.ignoreHighPorts).toBe(false);
  expect(userPreferences.revision).toBe(2);
  await expect.poll(() => hostWorkspaceState.error).toContain("offline");
  expect(hostWorkspaceState.ready).toBe(false);
  expect(userPreferences.ready).toBe(true);

  // Reloading userPreferences still targets primary root cache and endpoint.
  await reloadUserPreferences();
  expect(userPreferences.values.ignoreHighPorts).toBe(false);
});

test("isolates hostWorkspaceState settingsCache and diffReview storage events per hostId", async () => {
  localStorage.setItem("webmux.host.host-a.settingsCache", "{corrupt");
  localStorage.setItem(
    "webmux.host.host-b.settingsCache",
    JSON.stringify({
      revision: 3,
      updatedAt: "2026-10-26T00:00:00Z",
      values: { ...emptySettings, sessionPins: ["pin23456"] },
    }),
  );

  setActiveHostId("host-a");
  expect(hostWorkspaceState.revision).toBe(0);
  expect(localStorage.getItem("webmux.host.host-a.settingsCache")).toBeNull();

  setActiveHostId("host-b");
  expect(hostWorkspaceState.revision).toBe(3);
  expect(hostWorkspaceState.values.sessionPins).toEqual(["pin23456"]);

  const change: CodeChange = {
    path: "a.ts",
    nodeId: "n1",
    status: "modified",
    group: "working",
    reviewVersion: "v1",
  };
  setActiveHostId("host-a");
  const disconnect = diffReview.connect();
  try {
    expect(diffReview.has("repo", change)).toBe(false);
    localStorage.setItem(
      "webmux.host.host-b.diffReview",
      JSON.stringify([[JSON.stringify(["repo", "working", "n1"]), "v1"]]),
    );
    window.dispatchEvent(
      new StorageEvent("storage", {
        key: "webmux.host.host-b.diffReview",
        storageArea: localStorage,
      }),
    );
    expect(diffReview.has("repo", change)).toBe(false);

    localStorage.setItem(
      "webmux.host.host-a.diffReview",
      JSON.stringify([[JSON.stringify(["repo", "working", "n1"]), "v1"]]),
    );
    window.dispatchEvent(
      new StorageEvent("storage", {
        key: "webmux.host.host-a.diffReview",
        storageArea: localStorage,
      }),
    );
    expect(diffReview.has("repo", change)).toBe(true);
  } finally {
    disconnect();
  }
});
