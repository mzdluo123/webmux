// Terminal output is untrusted. Keep local paths separate from network URLs;
// never resolve a program's address against WebMux's own origin.
export function mediaTarget(raw: string, origin: string, allowPath = false) {
  if (!raw || /[\p{Cc}\p{Cf}]/u.test(raw)) return;
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    if (allowPath && !/^\s*(?:[a-z][\w+.-]*:|[/\\]{2})/i.test(raw))
      return { path: raw };
    return;
  }
  if (url.username || url.password) return;
  if (url.protocol === "file:" && !url.host) {
    try {
      const path = decodeURIComponent(url.pathname);
      if (!/[\p{Cc}\p{Cf}]/u.test(path)) return { path };
    } catch {
      return;
    }
  }
  if (
    (url.protocol === "https:" || url.protocol === "http:") &&
    url.origin !== origin
  )
    return { href: url.href };
}

export function pageSize(value: unknown, height = false) {
  if (typeof value !== "number" && typeof value !== "string") return;
  const match = /^(\d*\.?\d+)(px|%|vw|vh|em|ch)?$/.exec(String(value));
  if (!match || !(Number(match[1]) > 0) || !Number.isFinite(Number(match[1])))
    return;
  return `${match[1]}${height && match[2] === "%" ? "vh" : match[2] || "px"}`;
}

export function mediaBound(value: unknown, width = false) {
  if (width && typeof value === "number" && value >= 0)
    return `${Math.min(1, value) * 100}%`;
  if (typeof value === "string" && /^(?:\d*\.)?\d+(lines|ch)$/.test(value))
    return value.replace(/lines$/, "lh");
}

export function attachmentMeta(
  name: string,
  ext: string,
  mime: string,
  size: unknown,
) {
  const type = (
    ext.replace(/^\./, "") ||
    /\.([^.]+)$/.exec(name)?.[1] ||
    mime.split("/")[1] ||
    ""
  ).toUpperCase();
  if (typeof size !== "number" || size < 0) return type;
  const units = ["B", "KB", "MB", "GB", "TB"];
  let amount = size,
    unit = 0;
  while (amount >= 1000 && unit < units.length - 1) {
    amount /= 1000;
    unit++;
  }
  return [type, `${Number(amount.toFixed(amount < 10 ? 1 : 0))} ${units[unit]}`]
    .filter(Boolean)
    .join(" · ");
}

// Decode once before checking the path. Nested folders are useful for texture
// packs, but neither host URLs nor parent directories are a model dependency.
export function modelResource(uri: string) {
  let path: string;
  try {
    path = decodeURIComponent(uri);
  } catch {
    return;
  }
  if (
    !path ||
    /[\\:?#\p{Cc}\p{Cf}]/u.test(path) ||
    path.startsWith("/") ||
    path.split("/").includes("..")
  )
    return;
  return path;
}

export function imageBlob(src: string | undefined) {
  if (
    !src ||
    !/^data:image\/(?:png|apng|jpe?g|gif|webp|avif|bmp|svg\+xml);base64,/i.test(
      src,
    )
  )
    return;
  if (/^data:image\/svg\+xml;/i.test(src) && src.length > 349556) return;
  return src;
}
