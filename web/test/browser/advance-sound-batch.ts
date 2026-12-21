import { vi } from "vite-plus/test";
import { activeHostId } from "../../src/platform/storage";

export async function advanceSoundBatch() {
  await vi.advanceTimersByTimeAsync(1000);
  // Web Locks are scheduled by Chromium, outside the fake clock.
  await navigator.locks.request(
    `webmux.attentionSound.playback.${activeHostId() ?? "default"}`,
    () => undefined,
  );
}
