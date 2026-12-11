import { afterEach, expect, test, vi } from "vite-plus/test";
import { computeDiff } from "../src/domains/code/code-diff";
import {
  calculateDiff,
  resetDiffWorkerPool,
} from "../src/domains/code/code-diff-client";

class FakeWorker {
  static instances: FakeWorker[] = [];
  onmessage?: (event: { data: unknown }) => void;
  onerror?: (event: { preventDefault: () => void }) => void;
  onmessageerror?: () => void;
  postMessage = vi.fn();
  terminate = vi.fn();
  constructor() {
    FakeWorker.instances.push(this);
  }
  reply(snapshotId: string) {
    this.onmessage?.({
      data: { snapshotId, result: computeDiff("", "") },
    });
  }
}
afterEach(() => {
  resetDiffWorkerPool();
  vi.unstubAllGlobals();
  vi.useRealTimers();
  FakeWorker.instances = [];
});

test("cancels obsolete work, reuses idle Worker, and terminates on mismatch or idle expiry", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("Worker", FakeWorker);
  const first = new AbortController();
  const job = calculateDiff("old", "a", "b", first.signal);
  const rejected = expect(job).rejects.toMatchObject({ name: "AbortError" });
  const previous = FakeWorker.instances[0]!;
  first.abort();
  await rejected;
  expect(previous.terminate).toHaveBeenCalledTimes(1);

  const latest = calculateDiff("new", "c", "d", new AbortController().signal);
  const worker = FakeWorker.instances[1]!;
  previous.reply("old");
  worker.reply("new");
  expect(await latest).toEqual(computeDiff("", ""));
  expect(worker.terminate).toHaveBeenCalledTimes(0);

  // Subsequent job reuses the parked idle Worker instead of spawning a third one.
  const reused = calculateDiff(
    "reused",
    "e",
    "f",
    new AbortController().signal,
  );
  expect(FakeWorker.instances).toHaveLength(2);
  worker.reply("reused");
  expect(await reused).toEqual(computeDiff("", ""));

  // Snapshot mismatch terminates the reused Worker immediately.
  const wrong = calculateDiff("expected", "", "", new AbortController().signal);
  expect(FakeWorker.instances).toHaveLength(2);
  worker.reply("another snapshot");
  await expect(wrong).rejects.toThrow("快照不匹配");
  expect(worker.terminate).toHaveBeenCalledTimes(1);

  // Idle Worker terminates automatically after the idle window.
  const parked = calculateDiff("park", "", "", new AbortController().signal);
  const third = FakeWorker.instances[2]!;
  third.reply("park");
  await parked;
  expect(third.terminate).toHaveBeenCalledTimes(0);
  await vi.advanceTimersByTimeAsync(30_000);
  expect(third.terminate).toHaveBeenCalledTimes(1);
});

test("reports a stalled or unavailable Worker and releases it", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("Worker", FakeWorker);
  const job = calculateDiff("s", "a", "b", new AbortController().signal);
  await vi.advanceTimersByTimeAsync(10000);
  expect(await job).toMatchObject({ kind: "limited" });
  expect(FakeWorker.instances[0]!.terminate).toHaveBeenCalledTimes(1);
  vi.stubGlobal(
    "Worker",
    class {
      constructor() {
        throw new Error("unavailable");
      }
    },
  );
  await expect(
    calculateDiff("s", "", "", new AbortController().signal),
  ).rejects.toThrow("无法启动");
  const aborted = new AbortController();
  aborted.abort();
  await expect(
    calculateDiff("s", "", "", aborted.signal),
  ).rejects.toMatchObject({
    name: "AbortError",
  });
});
