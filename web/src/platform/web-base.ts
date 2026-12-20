// The server writes this only for a configured mount. A proxy header or a
// browser URL cannot opt an existing installation into a different namespace.
export function deploymentBase(): string {
  if (typeof document === "undefined") return "";
  const managingBase =
    document.documentElement?.getAttribute("data-webmux-base");
  if (managingBase !== null && managingBase !== undefined) return managingBase;
  return (
    document
      .querySelector?.('meta[name="webmux-base-path"]')
      ?.getAttribute("content") ?? ""
  );
}

// An absent marker is the unmodified single-user app; a malformed shared
// marker is distinct and must never fall back to historical unscoped state.
export function browserStateScope(): string | null | undefined {
  if (typeof document === "undefined") return undefined;
  const root = document.documentElement?.getAttribute(
    "data-webmux-browser-scope",
  );
  const meta = document.querySelector?.('meta[name="webmux-browser-scope"]');
  if (root == null && !meta) return undefined;
  const value = root ?? meta?.getAttribute("content");
  return value && /^[A-Za-z0-9_-]{43}$/.test(value) ? value : null;
}

export function publicPath(value: string): string {
  const base = deploymentBase();
  if (!base || !value.startsWith("/") || value.startsWith("//")) return value;
  const path = value.split(/[?#]/, 1)[0];
  return path === base || path?.startsWith(base + "/") ? value : base + value;
}

export function appPathname(pathname: string): string {
  const base = deploymentBase();
  return base && pathname.startsWith(base + "/")
    ? pathname.slice(base.length)
    : pathname;
}

// A still-open document proves which authenticated session it was loaded for.
// This label is not a credential; current cookie auth remains mandatory.
export function browserExpectedContext(): string | undefined {
  if (typeof browserStateScope() !== "string") return undefined;
  const value =
    document.documentElement?.getAttribute("data-webmux-browser-expected") ??
    document
      .querySelector('meta[name="webmux-browser-expected"]')
      ?.getAttribute("content");
  return value && /^[A-Za-z0-9_-]{43}$/.test(value) ? value : undefined;
}

export function expectedBrowserTarget(target: string): string {
  if (browserStateScope() === undefined) return target;
  const expected = browserExpectedContext();
  if (!expected)
    throw new Error("Invalid authenticated browser request context");
  const url = new URL(target, location.origin);
  const origin = url.protocol === "wss:" ? `https://${url.host}` : url.origin;
  const base = deploymentBase();
  if (
    origin !== location.origin ||
    !(
      url.pathname.startsWith(`${base}/api/`) ||
      url.pathname.startsWith(`${base}/ws/`)
    )
  )
    return target;
  url.searchParams.set("__webmux_expected", expected);
  return target.startsWith("/")
    ? url.pathname + url.search + url.hash
    : url.href;
}
