import { processPatch, type FileDiffMetadata } from "@pierre/diffs";

export const MAX_PATCH_BYTES = 4 * 1024 * 1024;

/**
 * Indexes the text diffs of a patch by path. A changed file type is written
 * as a deletion plus an addition; the addition is the one shown. Binary and
 * mode-only changes have no hunks and are left out.
 */
export function patchFileDiffs(
  patchText: string,
  cacheKey: string,
): Map<string, FileDiffMetadata> {
  const diffs = new Map<string, FileDiffMetadata>();
  if (!patchText) return diffs;
  for (const file of processPatch(patchText, { cacheKeyPrefix: cacheKey })
    .files) {
    if (file.hunks.length > 0) diffs.set(file.name, file);
  }
  return diffs;
}

export function bytesToBase64(bytes: Uint8Array): string {
  let binary = "";
  // String.fromCharCode takes its bytes as arguments, so convert in slices.
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000));
  }
  return btoa(binary);
}

export function base64ToBytes(value: string): Uint8Array<ArrayBuffer> {
  return Uint8Array.from(atob(value), (char) => char.charCodeAt(0));
}
