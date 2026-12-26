// The server writes this only for a configured mount. A proxy header or a
// browser URL cannot opt an existing installation into a different namespace.
export function deploymentBase(): string {
  if (typeof document === "undefined") return "";
  return (
    document
      .querySelector?.('meta[name="webmux-base-path"]')
      ?.getAttribute("content") ?? ""
  );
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
