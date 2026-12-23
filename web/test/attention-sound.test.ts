import { describe, expect, test } from "vite-plus/test";
import {
  BUILTIN_SOUND_TONES,
  builtInToneDurationSeconds,
} from "../src/platform/audio-tones";
import {
  attentionSoundGroup,
  BroadcastSoundMessageSchema,
  buildAttentionSoundEventKey,
  claimUnplayedSoundEvents,
  DEFAULT_ATTENTION_SOUND_SETTINGS,
  MAX_CUSTOM_SOUND_BYTES,
  MAX_CUSTOM_SOUND_DURATION_SECONDS,
  MAX_PLAYED_SOUND_ENTRIES,
  parseAttentionSoundSettings,
  parsePlayedSoundTable,
  parseSoundChoice,
  pickBatchSound,
  resolveSoundForGroup,
  validateCustomSoundDuration,
  validateCustomSoundSize,
} from "../src/domains/notifications/attention-sound";
import { createAttentionSoundSync } from "../src/domains/notifications/attention-sound-sync";

describe("attention sound pure rules", () => {
  test("maps urgent and normal attention kinds", () => {
    expect(attentionSoundGroup("question")).toBe("urgent");
    expect(attentionSoundGroup("permission")).toBe("urgent");
    expect(attentionSoundGroup("error")).toBe("urgent");
    expect(attentionSoundGroup("done")).toBe("normal");
    expect(attentionSoundGroup("notify")).toBe("normal");
    expect(attentionSoundGroup("bell")).toBe("normal");
  });

  test("parses settings with full fallback for corrupt payloads and per-field fallback for invalid items", () => {
    expect(parseAttentionSoundSettings("")).toEqual(
      DEFAULT_ATTENTION_SOUND_SETTINGS,
    );
    expect(parseAttentionSoundSettings("{not-json")).toEqual(
      DEFAULT_ATTENTION_SOUND_SETTINGS,
    );
    expect(parseAttentionSoundSettings("[]")).toEqual(
      DEFAULT_ATTENTION_SOUND_SETTINGS,
    );

    expect(
      parseAttentionSoundSettings(
        JSON.stringify({ urgent: "pulse", normal: "soft", volume: 45 }),
      ),
    ).toEqual({ urgent: "pulse", normal: "soft", volume: 45 });

    // Unknown tone on one field falls back only for that field.
    expect(
      parseAttentionSoundSettings(
        JSON.stringify({ urgent: "unknown-tone", normal: "ding", volume: 90 }),
      ),
    ).toEqual({ urgent: "chime", normal: "ding", volume: 90 });

    // Out-of-range volume falls back to default while preserving valid tones.
    expect(
      parseAttentionSoundSettings(
        JSON.stringify({ urgent: "custom", normal: "mute", volume: 150 }),
      ),
    ).toEqual({ urgent: "custom", normal: "mute", volume: 70 });
  });

  test("picks at most one sound per batch prioritizing urgent over normal", () => {
    const bothEnabled = {
      urgent: "pulse" as const,
      normal: "soft" as const,
      volume: 80,
    };
    expect(pickBatchSound(["done", "error"], bothEnabled)).toEqual({
      group: "urgent",
      choice: "pulse",
    });
    expect(pickBatchSound(["bell", "notify"], bothEnabled)).toEqual({
      group: "normal",
      choice: "soft",
    });

    // Urgent muted falls back to normal when normal is present and unmuted.
    expect(
      pickBatchSound(["permission", "done"], {
        urgent: "mute",
        normal: "ding",
        volume: 60,
      }),
    ).toEqual({ group: "normal", choice: "ding" });

    // Default settings mute normal and sound urgent.
    expect(
      pickBatchSound(["done"], DEFAULT_ATTENTION_SOUND_SETTINGS),
    ).toBeNull();
    expect(
      pickBatchSound(["permission"], DEFAULT_ATTENTION_SOUND_SETTINGS),
    ).toEqual({ group: "urgent", choice: "chime" });

    // Volume 0 silences all groups.
    expect(
      pickBatchSound(["error"], { urgent: "chime", normal: "ding", volume: 0 }),
    ).toBeNull();
    expect(
      resolveSoundForGroup(
        { urgent: "chime", normal: "ding", volume: 0 },
        "urgent",
      ),
    ).toBeNull();
  });

  test("deduplicates cross-tab played keys and trims to 32 latest entries", () => {
    const key1 = buildAttentionSoundEventKey("sess1", {
      kind: "permission",
      since: "2026-12-10T10:00:00Z",
    });
    const key2 = buildAttentionSoundEventKey("sess2", {
      kind: "done",
      since: "2026-12-10T10:00:01Z",
    });

    const first = claimUnplayedSoundEvents(
      [],
      [
        { eventKey: key1, kind: "permission" },
        { eventKey: key1, kind: "permission" },
        { eventKey: key2, kind: "done" },
      ],
      1_000,
    );
    expect(first.claimed.map((item) => item.eventKey)).toEqual([key1, key2]);
    expect(first.nextTable).toHaveLength(2);

    const second = claimUnplayedSoundEvents(
      first.nextTable,
      [{ eventKey: key1, kind: "permission" }],
      2_000,
    );
    expect(second.claimed).toEqual([]);
    expect(second.nextTable).toEqual(first.nextTable);

    // Fill beyond 32 entries and ensure oldest entries are dropped.
    const existing = Array.from(
      { length: MAX_PLAYED_SOUND_ENTRIES },
      (_, i) => ({
        key: `old-${i}`,
        at: i,
      }),
    );
    const overflow = claimUnplayedSoundEvents(
      existing,
      [
        { eventKey: "new-a", kind: "error" },
        { eventKey: "new-b", kind: "question" },
      ],
      999,
    );
    expect(overflow.nextTable).toHaveLength(MAX_PLAYED_SOUND_ENTRIES);
    expect(overflow.nextTable[0]?.key).toBe("old-2");
    expect(overflow.nextTable.at(-1)?.key).toBe("new-b");

    expect(parsePlayedSoundTable("bad-json")).toEqual([]);
    expect(parsePlayedSoundTable(JSON.stringify(overflow.nextTable))).toEqual(
      overflow.nextTable,
    );
  });

  test("serializes cross-tab playback through the Web Lock when tabs race", async () => {
    const entered: string[] = [];
    let tail = Promise.resolve();
    const lockManager = {
      request: (
        _name: string,
        options: LockOptions,
        callback: (lock: Lock | null) => Promise<string | null>,
      ) => {
        const run = tail.then(() =>
          callback(options.ifAvailable ? null : ({} as Lock)),
        );
        tail = run.then(() => undefined);
        return run;
      },
    } as unknown as Pick<LockManager, "request">;
    const createSync = () =>
      createAttentionSoundSync({
        settingsKey: "attentionSound",
        onSettingsStorageChange: () => undefined,
        onHostChange: () => undefined,
        onCustomChanged: () => undefined,
        playbackLockManager: lockManager,
      });

    const first = createSync().withPlaybackLock(null, async () => {
      entered.push("first");
      await Promise.resolve();
      return "first";
    });
    const second = createSync().withPlaybackLock(null, async () => {
      entered.push("second");
      return "second";
    });

    await expect(first).resolves.toBe("first");
    await expect(second).resolves.toBe("second");
    expect(entered).toEqual(["first", "second"]);
  });

  test("validates custom audio size and duration boundaries", () => {
    expect(validateCustomSoundSize(0)).toBe("empty");
    expect(validateCustomSoundSize(-1)).toBe("empty");
    expect(validateCustomSoundSize(1)).toBeNull();
    expect(validateCustomSoundSize(MAX_CUSTOM_SOUND_BYTES)).toBeNull();
    expect(validateCustomSoundSize(MAX_CUSTOM_SOUND_BYTES + 1)).toBe(
      "too-large",
    );

    expect(validateCustomSoundDuration(0)).toBe("invalid");
    expect(validateCustomSoundDuration(Number.NaN)).toBe("invalid");
    expect(validateCustomSoundDuration(0.25)).toBeNull();
    expect(
      validateCustomSoundDuration(MAX_CUSTOM_SOUND_DURATION_SECONDS),
    ).toBeNull();
    expect(
      validateCustomSoundDuration(MAX_CUSTOM_SOUND_DURATION_SECONDS + 0.01),
    ).toBe("too-long");

    expect(parseSoundChoice("chime")).toBe("chime");
    expect(parseSoundChoice("bogus")).toBeNull();
    expect(
      BroadcastSoundMessageSchema.safeParse({ type: "custom-changed" }).success,
    ).toBe(true);
    expect(
      BroadcastSoundMessageSchema.safeParse({
        type: "claim",
        hostId: null,
        keys: Array.from({ length: 33 }, (_, i) => `k-${i}`),
      }).success,
    ).toBe(false);
  });

  test("all built-in synthesized tones finish within 2 seconds", () => {
    expect(BUILTIN_SOUND_TONES.length).toBeGreaterThanOrEqual(3);
    for (const tone of BUILTIN_SOUND_TONES) {
      const duration = builtInToneDurationSeconds(tone);
      expect(duration).toBeGreaterThan(0);
      expect(duration).toBeLessThanOrEqual(2);
    }
  });
});
