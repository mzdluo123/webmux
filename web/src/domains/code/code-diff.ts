import { createTwoFilesPatch } from "diff";
import { processFile } from "@pierre/diffs";
import { m } from "$lib/paraglide/messages.js";
import type { DiffResult } from "./code-diff-model";

const DIFF_BUDGET_MS = 250;
const MAX_DIFF_LINES = 20_000;
const MAX_DIFF_BYTES = 2 * 1024 * 1024;

function exceedsLineLimit(text: string, limit: number): boolean {
  if (!text) return false;
  let lines = 1;
  let pos = 0;
  const end = text.endsWith("\n") ? text.length - 1 : text.length;
  while (pos < end) {
    const nl = text.indexOf("\n", pos);
    if (nl === -1 || nl >= end) break;
    lines++;
    if (lines > limit) return true;
    pos = nl + 1;
  }
  return false;
}

function exceedsUtf8ByteLimit(text: string, limit: number): boolean {
  if (text.length * 3 <= limit) return false;
  if (text.length > limit) return true;
  let bytes = 0;
  for (let i = 0; i < text.length; i++) {
    const code = text.charCodeAt(i);
    if (code < 0x80) {
      bytes += 1;
    } else if (code < 0x800) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff) {
      const next = i + 1 < text.length ? text.charCodeAt(i + 1) : 0;
      if (next >= 0xdc00 && next <= 0xdfff) {
        bytes += 4;
        i++;
      } else {
        bytes += 3;
      }
    } else {
      bytes += 3;
    }
    if (bytes > limit) return true;
  }
  return false;
}

// Only the Worker imports this module in the app. Parsing and the bounded
// jsdiff computation never block terminal input on the main thread.
export function computeDiff(
  oldText: string,
  newText: string,
  budget = DIFF_BUDGET_MS,
): DiffResult {
  if (
    exceedsLineLimit(oldText, MAX_DIFF_LINES) ||
    exceedsLineLimit(newText, MAX_DIFF_LINES) ||
    exceedsUtf8ByteLimit(oldText, MAX_DIFF_BYTES) ||
    exceedsUtf8ByteLimit(newText, MAX_DIFF_BYTES)
  ) {
    return {
      kind: "limited",
      reason: m.s5_diff_exceeds_size_limit(),
    };
  }
  // Fixed patch names keep tabs/newlines in real filenames out of patch
  // syntax. The captured document supplies the display name in the view.
  const patch = createTwoFilesPatch("file", "file", oldText, newText, "", "", {
    context: 3,
    stripTrailingCr: true,
    timeout: budget,
  });
  if (patch === undefined) {
    return {
      kind: "limited",
      reason: m.s5_diff_exceeds_time_budget(),
    };
  }
  const fileDiff = processFile(patch, {
    oldFile: { name: "file", contents: oldText },
    newFile: { name: "file", contents: newText },
    // Keep the original order and pairing of changed lines in the view.
    disableLineMatching: true,
    throwOnError: true,
  });
  if (!fileDiff || fileDiff.isPartial) {
    throw new Error(m.s5_diff_failed_view_full());
  }
  return {
    kind: "ready",
    fileDiff: fileDiff as Extract<DiffResult, { kind: "ready" }>["fileDiff"],
  };
}
