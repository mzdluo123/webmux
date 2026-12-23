import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { advanceSoundBatch } from "./advance-sound-batch";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import { resetAttentionSound } from "../../src/domains/notifications/attention-sound.svelte";
import type { AttentionAudioPlayer } from "../../src/platform/audio-playback";
import {
  attentionToasts,
  attentionDeferred,
  deferAttention,
  dismissAttentionToast,
  observeAttentionRemoved,
  observeAttentionSession,
  observeAttentionSnapshot,
  pauseAttentionToast,
  resetAttentionToasts,
  resumeAttentionToast,
  setAttentionToastInteraction,
  setToastNotificationsEnabled,
  wakeAttention,
} from "../../src/domains/notifications/attention-toast.svelte";
import AttentionToasts from "../../src/components/notifications/AttentionToasts.svelte";
import type { SessionInfo } from "../../src/contracts/schemas";

function makeSession(overrides: Partial<SessionInfo> = {}): SessionInfo {
  return {
    id: "sessaaaa",
    title: "修复登录逻辑",
    cwd: "/workspace/webmux",
    reportedCwd: null,
    configId: "",
    createdAt: "2026-11-05T10:00:00Z",
    lastActiveAt: "2026-11-05T10:01:00Z",
    status: "running",
    exitCode: null,
    attention: null,
    clients: 1,
    preview: "",
    ...overrides,
  };
}

beforeEach(() => {
  localStorage.removeItem("webmux.toastNotifications");
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
  resetAttentionSound();
  resetAttentionToasts();
  history.replaceState(null, "", "/");
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  localStorage.removeItem("webmux.toastNotifications");
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
  resetAttentionSound();
  resetAttentionToasts();
  history.replaceState(null, "", "/");
});

test("first snapshot establishes baseline without emitting toasts, and subsequent attention emits a toast", async () => {
  render(AttentionToasts);
  observeAttentionSnapshot([
    makeSession({
      id: "sessaaaa",
      status: "waiting",
      attention: {
        kind: "question",
        source: "agent",
        since: "2026-11-05T10:01:00Z",
      },
    }),
  ]);
  expect(attentionToasts.list).toEqual([]);
  expect(page.getByRole("region", { name: "会话通知" }).elements()).toEqual([]);

  const waiting = makeSession({
    id: "sessbbbb",
    title: "构建发布脚本",
    status: "waiting",
    attention: {
      kind: "permission",
      source: "agent",
      since: "2026-11-05T10:02:00Z",
    },
  });
  observeAttentionSession(waiting);
  const region = page.getByRole("region", { name: "会话通知" });
  await expect.element(region).toBeVisible();
  await expect
    .element(region.getByText("等待授权", { exact: true }))
    .toBeVisible();
  await expect
    .element(region.getByText("构建发布脚本", { exact: true }))
    .toBeVisible();
  await expect
    .element(region.getByText("Agent 请求执行工具操作", { exact: true }))
    .toBeVisible();

  // Dismissing via the close button does not navigate and prevents duplicate spinner re-emission.
  await region
    .getByRole("button", { name: "关闭 构建发布脚本 的通知" })
    .click();
  expect(location.pathname).toBe("/");
  expect(attentionToasts.list).toEqual([]);
  observeAttentionSession({ ...waiting, preview: "| spinner" });
  expect(attentionToasts.list).toEqual([]);
});

test("upgrading attention replaces the session's toast and clears on resolution or removal", () => {
  observeAttentionSnapshot([
    makeSession({ id: "sessaaaa" }),
    makeSession({ id: "sessbbbb" }),
  ]);
  observeAttentionSession(
    makeSession({
      id: "sessaaaa",
      status: "waiting",
      attention: {
        kind: "done",
        source: "agent",
        since: "2026-11-05T10:02:00Z",
      },
    }),
  );
  expect(attentionToasts.list[0]).toMatchObject({
    sessionId: "sessaaaa",
    kind: "done",
    label: "本轮完成",
    detail: "等待你的下一步",
    urgent: false,
  });

  observeAttentionSession(
    makeSession({
      id: "sessaaaa",
      status: "waiting",
      attention: {
        kind: "error",
        source: "agent",
        since: "2026-11-05T10:03:00Z",
      },
    }),
  );
  expect(attentionToasts.list).toHaveLength(1);
  expect(attentionToasts.list[0]).toMatchObject({
    sessionId: "sessaaaa",
    kind: "error",
    label: "出错停止",
    detail: "点击查看错误原因",
    urgent: true,
  });

  // Clearing attention on the session automatically removes its toast.
  observeAttentionSession(
    makeSession({
      id: "sessaaaa",
      status: "running",
      attention: null,
    }),
  );
  expect(attentionToasts.list).toEqual([]);

  // Reconnect snapshot emits alerts raised while disconnected and removes vanished sessions.
  observeAttentionSnapshot([
    makeSession({
      id: "sessbbbb",
      title: "数据库迁移",
      status: "waiting",
      attention: {
        kind: "question",
        source: "agent",
        since: "2026-11-05T10:04:00Z",
      },
    }),
  ]);
  expect(attentionToasts.list.map((t) => t.sessionId)).toEqual(["sessbbbb"]);
  observeAttentionRemoved("sessbbbb");
  expect(attentionToasts.list).toEqual([]);
});

test("toasts auto-dismiss after timeout, pause on hover/focus, and respect the device toggle", () => {
  vi.useFakeTimers();
  resetAttentionToasts(3_000);
  observeAttentionSnapshot([]);
  observeAttentionSession(
    makeSession({
      id: "sessaaaa",
      status: "waiting",
      attention: {
        kind: "bell",
        source: "terminal",
        since: "2026-11-05T10:05:00Z",
      },
    }),
  );
  expect(attentionToasts.list).toHaveLength(1);

  vi.advanceTimersByTime(2_000);
  pauseAttentionToast("sessaaaa");
  vi.advanceTimersByTime(5_000);
  expect(attentionToasts.list).toHaveLength(1);

  resumeAttentionToast("sessaaaa");
  vi.advanceTimersByTime(3_000);
  expect(attentionToasts.list).toEqual([]);

  observeAttentionSession(
    makeSession({
      id: "sessbbbb",
      status: "waiting",
      attention: {
        kind: "question",
        source: "agent",
        since: "2026-11-05T10:06:00Z",
      },
    }),
  );
  expect(attentionToasts.list).toHaveLength(1);
  setToastNotificationsEnabled(false);
  expect(attentionToasts.enabled).toBe(false);
  expect(attentionToasts.list).toEqual([]);

  observeAttentionSession(
    makeSession({
      id: "sesscccc",
      status: "waiting",
      attention: {
        kind: "permission",
        source: "agent",
        since: "2026-11-05T10:07:00Z",
      },
    }),
  );
  expect(attentionToasts.list).toEqual([]);
  dismissAttentionToast("sesscccc");
});

test("snooze expiry uses the latest session title without replaying updates", () => {
  vi.useFakeTimers();
  observeAttentionSnapshot([]);
  const session = makeSession({
    attention: {
      kind: "question",
      source: "agent",
      since: "2026-11-05T10:07:00Z",
    },
  });
  observeAttentionSession(session);
  deferAttention(session, 1_000);
  expect(attentionDeferred(session)).toBe(true);
  expect(attentionToasts.list).toEqual([]);

  const renamed = { ...session, title: "重命名后的任务" };
  observeAttentionSnapshot([renamed]);
  expect(attentionToasts.list).toEqual([]);
  vi.advanceTimersByTime(1_000);
  expect(attentionDeferred(renamed)).toBe(false);
  expect(attentionToasts.list).toMatchObject([
    { sessionId: session.id, title: renamed.title },
  ]);
});

test("new attention cancels snooze and resolved or removed sessions never return", () => {
  vi.useFakeTimers();
  observeAttentionSnapshot([]);
  const session = makeSession({
    attention: {
      kind: "question",
      source: "agent",
      since: "2026-11-05T10:07:00Z",
    },
  });
  observeAttentionSession(session);
  deferAttention(session, 1_000);
  const upgraded = makeSession({
    attention: {
      kind: "error",
      source: "agent",
      since: "2026-11-05T10:08:00Z",
    },
  });
  observeAttentionSession(upgraded);
  expect(attentionDeferred(upgraded)).toBe(false);
  expect(attentionToasts.list).toMatchObject([{ kind: "error" }]);
  deferAttention(upgraded, 1_000);
  observeAttentionSession({ ...upgraded, attention: null });
  vi.advanceTimersByTime(1_000);
  expect(attentionToasts.list).toEqual([]);

  observeAttentionSession(session);
  deferAttention(session, 1_000);
  observeAttentionSnapshot([]);
  vi.advanceTimersByTime(1_000);
  expect(attentionDeferred(session)).toBe(false);
  expect(attentionToasts.list).toEqual([]);
});

test("attention sound follows new attention rules independently of toast switch", async () => {
  vi.useFakeTimers();
  const playTone = vi.fn(async () => true);
  const player: AttentionAudioPlayer = {
    ensureUnlockListeners: vi.fn(),
    detachUnlockListeners: vi.fn(),
    isUnlocked: () => true,
    unlockFromGesture: vi.fn(async () => true),
    playTone,
    playBuffer: vi.fn(async () => true),
    decodeAudio: vi.fn(async () => ({ duration: 1 }) as AudioBuffer),
    stopActive: vi.fn(),
    dispose: vi.fn(),
  };
  resetAttentionSound({ player, batchMs: 1000 });
  resetAttentionToasts();

  // Baseline snapshot does not play sound.
  const initial = makeSession({
    id: "sessaaaa",
    status: "waiting",
    attention: {
      kind: "question",
      source: "agent",
      since: "2026-11-05T10:01:00Z",
    },
  });
  observeAttentionSnapshot([initial]);
  await advanceSoundBatch();
  expect(playTone).not.toHaveBeenCalled();

  // Duplicate attention key does not trigger sound.
  observeAttentionSession({ ...initial, preview: "spinner" });
  await advanceSoundBatch();
  expect(playTone).not.toHaveBeenCalled();

  // Reconnect snapshot with a brand-new attention triggers sound once even when toasts are disabled.
  setToastNotificationsEnabled(false);
  observeAttentionSnapshot([
    initial,
    makeSession({
      id: "sessbbbb",
      status: "waiting",
      attention: {
        kind: "permission",
        source: "agent",
        since: "2026-11-05T10:02:00Z",
      },
    }),
  ]);
  await advanceSoundBatch();
  expect(attentionToasts.list).toEqual([]);
  expect(playTone).toHaveBeenCalledTimes(1);
  expect(playTone).toHaveBeenCalledWith("chime", 70, {
    fromUserGesture: false,
  });

  // Snooze expiry triggers sound once after delay.
  const snoozed = makeSession({
    id: "sessbbbb",
    status: "waiting",
    attention: {
      kind: "permission",
      source: "agent",
      since: "2026-11-05T10:02:00Z",
    },
  });
  deferAttention(snoozed, 5_000);
  await vi.advanceTimersByTimeAsync(5_000);
  await advanceSoundBatch();
  expect(playTone).toHaveBeenCalledTimes(2);

  // Manual wakeAttention does not play sound.
  deferAttention(snoozed, 5_000);
  wakeAttention(snoozed);
  await advanceSoundBatch();
  expect(playTone).toHaveBeenCalledTimes(2);

  // Exited session with stale attention does not play sound.
  observeAttentionSession(
    makeSession({
      id: "sesscccc",
      status: "exited",
      attention: {
        kind: "error",
        source: "agent",
        since: "2026-11-05T10:03:00Z",
      },
    }),
  );
  await advanceSoundBatch();
  expect(playTone).toHaveBeenCalledTimes(2);

  // Resolving attention before the 1s batch settles cancels the queued sound.
  observeAttentionSession(
    makeSession({
      id: "sessdddd",
      status: "waiting",
      attention: {
        kind: "question",
        source: "agent",
        since: "2026-11-05T10:04:00Z",
      },
    }),
  );
  observeAttentionSession(
    makeSession({
      id: "sessdddd",
      status: "running",
      attention: null,
    }),
  );
  await advanceSoundBatch();
  expect(playTone).toHaveBeenCalledTimes(2);
});
test("host scopes baselines and keeps cross-host toast navigation metadata", () => {
  observeAttentionSnapshot(
    [
      makeSession({
        id: "shared",
        status: "waiting",
        attention: {
          kind: "question",
          source: "agent",
          since: "2026-11-05T11:00:00Z",
        },
      }),
    ],
    "host-a",
  );
  observeAttentionSnapshot(
    [
      makeSession({
        id: "shared",
        status: "waiting",
        attention: {
          kind: "question",
          source: "agent",
          since: "2026-11-05T11:00:00Z",
        },
      }),
    ],
    "host-b",
  );
  observeAttentionSession(
    makeSession({
      id: "shared",
      status: "waiting",
      attention: {
        kind: "error",
        source: "agent",
        since: "2026-11-05T11:01:00Z",
      },
    }),
    "host-a",
  );
  expect(attentionToasts.list[0]).toMatchObject({
    hostId: "host-a",
    sessionId: "shared",
    urgent: true,
  });
});

test("deferred attention waits for a fresh host snapshot before waking", () => {
  vi.useFakeTimers();
  const session = makeSession({
    id: "deferred",
    status: "waiting",
    attention: {
      kind: "question",
      source: "agent",
      since: "2026-11-05T11:02:00Z",
    },
  });
  observeAttentionSession(session, "host-a");
  deferAttention(session, 100, "host-a");
  vi.advanceTimersByTime(100);
  expect(attentionToasts.list).toEqual([]);
  observeAttentionSnapshot([session], "host-a");
  vi.advanceTimersByTime(1_000);
  expect(attentionToasts.list).toMatchObject([
    { hostId: "host-a", sessionId: "deferred" },
  ]);
});

test("merges ordinary completions and keeps urgent attention visible", () => {
  observeAttentionSnapshot([], "host-a");
  for (const [id, since] of [
    ["done-a", "2026-11-05T11:03:00Z"],
    ["done-b", "2026-11-05T11:04:00Z"],
  ]) {
    observeAttentionSession(
      makeSession({
        id,
        status: "waiting",
        attention: { kind: "done", source: "agent", since },
      }),
      "host-a",
    );
  }
  expect(attentionToasts.list).toMatchObject([
    { kind: "done", count: 2, sessionIds: ["done-a", "done-b"] },
  ]);
  observeAttentionSession(
    makeSession({
      id: "urgent",
      status: "waiting",
      attention: {
        kind: "permission",
        source: "agent",
        since: "2026-11-05T11:05:00Z",
      },
    }),
    "host-a",
  );
  expect(attentionToasts.list.map((toast) => toast.sessionId)).toEqual([
    "urgent",
    "done-b",
  ]);
});

test("pointer and focus holds both pause dismissal, and preference changes clear toasts", () => {
  vi.useFakeTimers();
  resetAttentionToasts(100);
  observeAttentionSnapshot([], "host-a");
  const session = makeSession({
    id: "held",
    status: "waiting",
    attention: {
      kind: "question",
      source: "agent",
      since: "2026-11-05T11:06:00Z",
    },
  });
  observeAttentionSession(session, "host-a");
  setAttentionToastInteraction("held", "pointer", true, "host-a");
  setAttentionToastInteraction("held", "focus", true, "host-a");
  observeAttentionSession(
    {
      ...session,
      attention: {
        kind: "permission",
        source: "agent",
        since: "2026-11-05T11:06:30Z",
      },
    },
    "host-a",
  );
  setAttentionToastInteraction("held", "pointer", false, "host-a");
  vi.advanceTimersByTime(500);
  expect(attentionToasts.list).toHaveLength(1);
  setAttentionToastInteraction("held", "focus", false, "host-a");
  vi.advanceTimersByTime(100);
  expect(attentionToasts.list).toEqual([]);

  observeAttentionSession(
    {
      ...session,
      id: "preference",
      attention: {
        kind: "question",
        source: "agent",
        since: "2026-11-05T11:07:00Z",
      },
    },
    "host-a",
  );
  localStorage.setItem("webmux.toastNotifications", "0");
  window.dispatchEvent(
    new StorageEvent("storage", {
      key: "webmux.toastNotifications",
      newValue: "0",
    }),
  );
  expect(attentionToasts.enabled).toBe(false);
  expect(attentionToasts.list).toEqual([]);
});
