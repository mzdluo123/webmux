import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import AttentionSoundSettings from "../../src/components/settings/AttentionSoundSettings.svelte";
import {
  resetAttentionSound,
  updateAttentionSoundSettings,
} from "../../src/domains/notifications/attention-sound.svelte";
import type { AttentionAudioPlayer } from "../../src/platform/audio-playback";
import type { StoredCustomSound } from "../../src/platform/attention-sound-store";

function setupDeps(
  options: {
    initialRecord?: StoredCustomSound | null;
    decode?: (data: ArrayBuffer) => Promise<AudioBuffer>;
    failSave?: boolean;
  } = {},
) {
  let saved = options.initialRecord ?? null;
  const playTone = vi.fn(async () => true);
  const playBuffer = vi.fn(async () => true);
  const player: AttentionAudioPlayer = {
    ensureUnlockListeners: vi.fn(),
    detachUnlockListeners: vi.fn(),
    isUnlocked: () => true,
    unlockFromGesture: vi.fn(async () => true),
    playTone,
    playBuffer,
    decodeAudio: vi.fn(
      options.decode ?? (async () => ({ duration: 1.8 }) as AudioBuffer),
    ),
    stopActive: vi.fn(),
    dispose: vi.fn(),
  };
  resetAttentionSound({
    player,
    loadCustom: async () => saved,
    saveCustom: async (record) => {
      if (options.failSave) throw new Error("disk full");
      saved = record;
    },
    deleteCustom: async () => {
      saved = null;
    },
  });
  return { playTone, playBuffer, getSaved: () => saved };
}

function selectAudioFile(file: File) {
  const input = document.querySelector<HTMLInputElement>(
    'input[type="file"][aria-label="选择自定义提示音音频文件"]',
  );
  if (!input) throw new Error("Missing custom audio file input");
  const transfer = new DataTransfer();
  transfer.items.add(file);
  input.files = transfer.files;
  input.dispatchEvent(new Event("change", { bubbles: true }));
}

beforeEach(() => {
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
});

afterEach(async () => {
  await cleanup();
  await userEvent.cleanup();
  localStorage.removeItem("webmux.attentionSound");
  localStorage.removeItem("webmux.attentionSound.played");
  resetAttentionSound();
  vi.restoreAllMocks();
});

test("renders default settings, persists selection changes, disables preview at volume 0, and previews sounds", async () => {
  const { playTone } = setupDeps();
  render(AttentionSoundSettings);

  await expect
    .element(page.getByRole("combobox", { name: "紧急提醒", exact: true }))
    .toHaveTextContent("叮咚（默认）");
  await expect
    .element(page.getByRole("combobox", { name: "普通提醒", exact: true }))
    .toHaveTextContent("静音");
  await expect.element(page.getByText("70%")).toBeVisible();

  const urgentPreview = page.getByRole("button", {
    name: "试听紧急提醒提示音",
  });
  const normalPreview = page.getByRole("button", {
    name: "试听普通提醒提示音",
  });
  await expect.element(urgentPreview).toBeEnabled();
  await expect.element(normalPreview).toBeDisabled();

  await urgentPreview.click();
  expect(playTone).toHaveBeenCalledWith("chime", 70, { fromUserGesture: true });

  // Normal alerts dropdown labels chime without "(默认)".
  await page.getByRole("combobox", { name: "普通提醒", exact: true }).click();
  await expect
    .element(page.getByRole("option", { name: "叮咚", exact: true }))
    .toBeVisible();
  await page.getByRole("option", { name: "轻柔" }).click();
  await expect.element(normalPreview).toBeEnabled();
  expect(
    JSON.parse(localStorage.getItem("webmux.attentionSound") ?? "{}"),
  ).toEqual({ urgent: "chime", normal: "soft", volume: 70 });

  await normalPreview.click();
  expect(playTone).toHaveBeenLastCalledWith("soft", 70, {
    fromUserGesture: true,
  });

  // Setting volume to 0 disables both preview buttons.
  updateAttentionSoundSettings({ volume: 0 });
  await expect.element(page.getByText("0%")).toBeVisible();
  await expect.element(urgentPreview).toBeDisabled();
  await expect.element(normalPreview).toBeDisabled();
});

test("uploads, replaces, selects, and removes custom audio, restoring keyboard focus to upload button", async () => {
  const { playBuffer } = setupDeps();
  render(AttentionSoundSettings);

  await expect
    .element(page.getByRole("button", { name: "上传音频…" }))
    .toBeVisible();

  selectAudioFile(
    new File([new Uint8Array([1, 2, 3, 4])], "custom-chime.mp3", {
      type: "audio/mpeg",
    }),
  );
  await expect.element(page.getByText("custom-chime.mp3")).toBeVisible();

  // Replace with a second file.
  selectAudioFile(
    new File([new Uint8Array([5, 6, 7, 8])], "second-bell.wav", {
      type: "audio/wav",
    }),
  );
  await expect.element(page.getByText("second-bell.wav")).toBeVisible();

  await page.getByRole("combobox", { name: "紧急提醒", exact: true }).click();
  await page.getByRole("option", { name: "自定义音频" }).click();
  await expect
    .element(page.getByRole("combobox", { name: "紧急提醒", exact: true }))
    .toHaveTextContent("自定义音频");

  await page.getByRole("button", { name: "试听紧急提醒提示音" }).click();
  expect(playBuffer).toHaveBeenCalledTimes(1);

  const removeButton = page.getByRole("button", { name: "删除音频" });
  (removeButton.element() as HTMLButtonElement).focus();
  await removeButton.click();

  await expect
    .element(page.getByRole("combobox", { name: "紧急提醒", exact: true }))
    .toHaveTextContent("叮咚（默认）");
  expect(page.getByText("second-bell.wav").elements()).toEqual([]);

  const uploadButton = page.getByRole("button", { name: "上传音频…" });
  await expect.element(uploadButton).toBeVisible();
  await expect.element(uploadButton).toHaveFocus();
});

test("shows distinct rejection notices for empty, oversized, undecodable, over-duration, and storage errors without altering selection", async () => {
  let mode: "decode-error" | "too-long" | "ok" = "decode-error";
  setupDeps({
    failSave: true,
    decode: async () => {
      if (mode === "decode-error") throw new Error("EncodingError");
      if (mode === "too-long") return { duration: 15 } as AudioBuffer;
      return { duration: 2 } as AudioBuffer;
    },
  });
  updateAttentionSoundSettings({ urgent: "pulse", normal: "mute", volume: 80 });
  render(AttentionSoundSettings);

  // 1. Empty file
  selectAudioFile(new File([], "empty.mp3", { type: "audio/mpeg" }));
  await expect
    .element(page.getByText("所选音频文件为空", { exact: false }))
    .toBeVisible();

  // 2. Over 1 MiB
  selectAudioFile(
    new File([new Uint8Array(1024 * 1024 + 10)], "big.mp3", {
      type: "audio/mpeg",
    }),
  );
  await expect
    .element(page.getByText("文件超过 1 MiB 上限", { exact: false }))
    .toBeVisible();

  // 3. Undecodable
  mode = "decode-error";
  selectAudioFile(
    new File([new Uint8Array([9, 9, 9])], "broken.bin", {
      type: "audio/mpeg",
    }),
  );
  await expect
    .element(page.getByText("当前浏览器无法播放该文件", { exact: false }))
    .toBeVisible();

  // 4. Over 10 seconds
  mode = "too-long";
  selectAudioFile(
    new File([new Uint8Array([1, 2, 3])], "song.mp3", {
      type: "audio/mpeg",
    }),
  );
  await expect
    .element(page.getByText("音频时长超过 10 秒上限", { exact: false }))
    .toBeVisible();

  // 5. Storage write failure
  mode = "ok";
  selectAudioFile(
    new File([new Uint8Array([1, 2, 3])], "good.wav", {
      type: "audio/wav",
    }),
  );
  await expect
    .element(page.getByText("无法在本机保存自定义音频：disk full"))
    .toBeVisible();

  // Original selection remained unchanged.
  await expect
    .element(page.getByRole("combobox", { name: "紧急提醒", exact: true }))
    .toHaveTextContent("急促");
});

test("recovers cleanly when custom audio is missing: shows warning, falls back on preview, and clears warning on re-upload", async () => {
  localStorage.setItem(
    "webmux.attentionSound",
    JSON.stringify({ urgent: "custom", normal: "mute", volume: 70 }),
  );
  const { playTone } = setupDeps({ initialRecord: null });
  render(AttentionSoundSettings);

  await expect
    .element(
      page.getByText("自定义音频不可用，已改播默认内置音色", { exact: false }),
    )
    .toBeVisible();
  await expect
    .element(page.getByRole("combobox", { name: "紧急提醒", exact: true }))
    .toHaveTextContent("自定义音频");

  // Preview falls back to default chime tone.
  await page.getByRole("button", { name: "试听紧急提醒提示音" }).click();
  expect(playTone).toHaveBeenCalledWith("chime", 70, { fromUserGesture: true });

  // Uploading a valid file clears the warning.
  selectAudioFile(
    new File([new Uint8Array([1, 2, 3, 4])], "restored.wav", {
      type: "audio/wav",
    }),
  );
  await expect.element(page.getByText("restored.wav")).toBeVisible();
  expect(
    page
      .getByText("自定义音频不可用，已改播默认内置音色", { exact: false })
      .elements(),
  ).toEqual([]);
});
