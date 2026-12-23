import { m } from "$lib/paraglide/messages.js";
import { api, apiBlob } from "../../platform/api";
import { CodeContextSchema, CodeLocationSchema } from "../../contracts/schemas";
import { encodeBase64Url } from "../../platform/base64url";

// No filesystem-root fallback: only the authenticated session's code context
// may answer a path named by PTY output, and only after a user gesture.
export async function mediaReader(
  sessionId: string,
  rev: string,
  signal: AbortSignal,
) {
  const id = encodeURIComponent(sessionId);
  const base = `/sessions/${id}/code`;
  const { contextId, rootPath, rootKind } = await api(
    `${base}/context`,
    CodeContextSchema,
    "GET",
    undefined,
    signal,
  );
  const root = rootPath.replace(/\/+$/, "");
  const unavailable = m.s4_tern_no_preview();
  if (!root || rootKind === "filesystem") throw new Error(unavailable);
  let cwd = rev ? "" : undefined;
  let remaining = 64 * 1024 * 1024;
  return async (path: string) => {
    if (!path || path.length > 4096 || /[\p{Cc}\p{Cf}]/u.test(path))
      throw new Error(unavailable);
    const absolute = path.startsWith("/");
    if (absolute && !path.startsWith(root + "/")) throw new Error(unavailable);
    if (!absolute && cwd === undefined) {
      const location = await api(
        `${base}/locate?${new URLSearchParams({ contextId, path: "." })}`,
        CodeLocationSchema,
        "GET",
        undefined,
        signal,
      );
      cwd = location.path;
    }
    // Resolve independently of the worktree file: at a revision the file or
    // its directory need not exist on disk.
    const parts: string[] = [];
    for (const part of (absolute
      ? path.slice(root.length + 1)
      : `${cwd}/${path}`
    ).split("/")) {
      if (!part || part === ".") continue;
      if (part !== "..") parts.push(part);
      else if (!parts.pop()) throw new Error(unavailable);
    }
    if (!parts.length) throw new Error(unavailable);
    const query = new URLSearchParams({
      contextId,
      nodeId: encodeBase64Url(parts.join("/")),
    });
    if (rev) query.set("rev", rev);
    const blob = await apiBlob(`${base}/node?${query}`, signal, (bytes) => {
      if (bytes > remaining) throw new Error(unavailable);
    });
    remaining -= blob.size;
    if (remaining < 0) throw new Error(unavailable);
    return blob;
  };
}

export async function mediaType(blob: Blob, path: string) {
  const bytes = await blob.slice(0, 512).arrayBuffer();
  // TextDecoder("latin1") maps 0x89 in the PNG signature to Windows-1252.
  const header = String.fromCharCode(...new Uint8Array(bytes));
  if (header.startsWith("%PDF-")) return "application/pdf";
  if (header.startsWith("glTF") || /\.(gltf|obj|stl|ply)$/i.test(path))
    return "model";
  if (header.startsWith("\x89PNG")) return "image/png";
  if (header.startsWith("\xff\xd8\xff")) return "image/jpeg";
  if (header.startsWith("GIF8")) return "image/gif";
  if (header.startsWith("RIFF") && header.startsWith("WEBP", 8))
    return "image/webp";
  if (header.startsWith("BM")) return "image/bmp";
  if (/<svg(?:\s|>)/i.test(header) || /\.svg$/i.test(path))
    return "image/svg+xml";
  if (header.startsWith("ftyp", 4))
    return header.startsWith("avif", 8)
      ? "image/avif"
      : /\.m4a$/i.test(path)
        ? "audio/mp4"
        : "video/mp4";
  if (header.startsWith("RIFF") && header.startsWith("WAVE", 8))
    return "audio/wav";
  if (header.startsWith("\x1aE\xdf\xa3"))
    return /\.weba$/i.test(path) ? "audio/webm" : "video/webm";
  if (header.startsWith("OggS"))
    return /\.ogv$/i.test(path) ? "video/ogg" : "audio/ogg";
  if (header.startsWith("fLaC")) return "audio/flac";
  if (header.startsWith("ID3") || /\.mp3$/i.test(path)) return "audio/mpeg";
  return blob.type;
}
