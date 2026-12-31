import { tick } from "svelte";
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import AttentionToasts from "../../src/components/notifications/AttentionToasts.svelte";
import PushSettings from "../../src/components/settings/PushSettings.svelte";
import { FeatureIDSchema } from "../../src/contracts/feature-schemas";
import {
  dismissPushKeyNotice,
  showPushKeyNotice,
} from "../../src/domains/notifications/push-key-notice.svelte";
import { start } from "../../src/features/entries/notifications";
import type * as PushModule from "../../src/platform/push";
import {
  resetFeatureCapabilities,
  setFeatureCapabilities,
} from "../../src/platform/feature-host.svelte";

const push = vi.hoisted(() => ({ sync: vi.fn(), enable: vi.fn() }));
vi.mock("../../src/platform/push", async (original) => ({
  ...(await original<typeof PushModule>()),
  sync: push.sync,
  enable: push.enable,
}));

const message = "推送密钥已变更，请重新开启";
let stop: (() => void) | undefined;

// Runs the app's startup sync to completion with the given outcome.
async function startWith(outcome: () => Promise<string>) {
  push.sync.mockImplementation(outcome);
  stop = start({ forwardAuth: false, codePopout: false });
  expect(push.sync).toHaveBeenCalledOnce();
  await push.sync.mock.results[0]?.value.catch(() => undefined);
  await tick();
}

beforeEach(() => {
  setFeatureCapabilities({
    version: 2,
    features: FeatureIDSchema.options.map((id) => ({
      id,
      enabled: true,
      status: "ready" as const,
    })),
    capabilities: [{ id: "notifications.push", available: true }],
  });
});

afterEach(async () => {
  stop?.();
  stop = undefined;
  await cleanup();
  dismissPushKeyNotice();
  resetFeatureCapabilities();
  push.sync.mockReset();
  push.enable.mockReset();
  vi.unstubAllGlobals();
});

test("a key change found at startup is shown with a way to re-enable push", async () => {
  const requestPermission = vi.fn();
  vi.stubGlobal("Notification", { permission: "granted", requestPermission });
  render(AttentionToasts);
  await startWith(async () => "key-changed");

  const region = page.getByRole("region", { name: "会话通知" });
  await expect.element(region.getByText(message)).toBeVisible();
  await expect
    .element(region.getByRole("link", { name: "前往推送设置" }))
    .toHaveAttribute("href", "/settings#push");
  expect(requestPermission).not.toHaveBeenCalled();
  expect(push.enable).not.toHaveBeenCalled();

  await region.getByRole("button", { name: "关闭提示" }).click();
  await expect.element(region).not.toBeInTheDocument();
});

test.each([
  ["none", async () => "none"],
  ["unavailable", async () => "unavailable"],
  ["synced", async () => "synced"],
  ["a failed sync", () => Promise.reject(new Error("offline"))],
])("startup shows nothing for %s", async (_, outcome) => {
  render(AttentionToasts);
  await startWith(outcome);
  expect(page.getByText(message).elements()).toHaveLength(0);
});

test("settings keeps the reason visible until push is enabled again", async () => {
  vi.stubGlobal("Notification", { permission: "granted" });
  push.sync.mockResolvedValue("none");
  push.enable.mockRejectedValueOnce(new Error("offline"));
  showPushKeyNotice();
  render(PushSettings, {
    support: {
      secure: true,
      serviceWorker: true,
      pushManager: true,
      notification: true,
      ios: false,
      standalone: false,
      permission: "granted",
    },
    loadStatus: async () => ({
      enabled: true,
      available: true,
      publicKey: "BP4z",
      subscriptions: 0,
    }),
  });
  const notice = page.getByText(message);
  await expect.element(notice).toBeVisible();

  const toggle = page.getByRole("switch", { name: "在本设备开启推送" });
  await toggle.click();
  await expect.element(page.getByText("offline")).toBeVisible();
  await expect.element(notice).toBeVisible();

  await toggle.click();
  await expect.element(notice).not.toBeInTheDocument();
});
