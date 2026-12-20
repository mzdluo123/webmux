import { expectedBrowserTarget, publicPath } from "./web-base";
const BUILD_HEADER = "X-WebMux-Frontend-Build";
const BUILD_META_SELECTOR = 'meta[name="webmux-build"]';
const RELOAD_GUARD_KEY = "webmux.buildReload";
const RELOAD_COOLDOWN_MS = 30_000;
const PROBE_COOLDOWN_MS = 5_000;

let reloading = false;
let lastProbeAt = 0;

/** Returns the frontend build hash embedded into index.html, or empty in dev. */
export function clientBuildId(): string {
  if (
    typeof document === "undefined" ||
    typeof document.querySelector !== "function"
  )
    return "";
  return (
    document
      .querySelector(BUILD_META_SELECTOR)
      ?.getAttribute("content")
      ?.trim() ?? ""
  );
}

function readReloadGuard(): { build: string; at: number } | null {
  if (typeof sessionStorage === "undefined") return null;
  try {
    const raw = sessionStorage.getItem(RELOAD_GUARD_KEY);
    if (!raw) return null;
    const sep = raw.indexOf(":");
    if (sep <= 0) return null;
    const build = raw.slice(0, sep);
    const at = Number(raw.slice(sep + 1));
    if (!build || !Number.isFinite(at)) return null;
    return { build, at };
  } catch {
    return null;
  }
}

function writeReloadGuard(build: string, at: number) {
  if (typeof sessionStorage === "undefined") return;
  try {
    sessionStorage.setItem(RELOAD_GUARD_KEY, `${build}:${at}`);
  } catch {
    // Private browsing or blocked storage still permits a single reload.
  }
}

function clearReloadGuard() {
  if (typeof sessionStorage === "undefined") return;
  try {
    sessionStorage.removeItem(RELOAD_GUARD_KEY);
  } catch {
    // Ignore storage failures.
  }
}

function reloadForBuild(targetBuild: string): boolean {
  if (reloading || typeof location === "undefined") return false;
  const now = Date.now();
  const guard = readReloadGuard();
  if (
    guard &&
    guard.build === targetBuild &&
    now - guard.at < RELOAD_COOLDOWN_MS
  )
    return false;
  reloading = true;
  writeReloadGuard(targetBuild, now);
  location.reload();
  return true;
}

/** Reloads when the primary server serves a different embedded frontend build. */
export function checkFrontendBuild(
  serverBuild: string | null | undefined,
): boolean {
  const current = clientBuildId();
  const next = serverBuild?.trim() ?? "";
  if (!current || !next) return false;
  if (current === next) {
    clearReloadGuard();
    return false;
  }
  return reloadForBuild(next);
}

function isSameOrigin(origin: string | undefined): boolean {
  if (!origin || typeof location === "undefined") return true;
  try {
    return new URL(origin, location.href).origin === location.origin;
  } catch {
    return false;
  }
}

/** Checks a same-origin HTTP response for a newer embedded frontend build. */
export function checkFrontendBuildResponse(
  response: Pick<Response, "headers">,
  transportOrigin?: string | (() => string),
): boolean {
  if (!clientBuildId()) return false;
  const origin =
    typeof transportOrigin === "function" ? transportOrigin() : transportOrigin;
  if (!isSameOrigin(origin)) return false;
  return checkFrontendBuild(response.headers.get(BUILD_HEADER));
}

/** Probes the primary server for a newer frontend build (throttled). */
export async function probeFrontendBuild(force = false): Promise<boolean> {
  if (reloading || !clientBuildId() || typeof fetch === "undefined")
    return false;
  const now = Date.now();
  if (!force && now - lastProbeAt < PROBE_COOLDOWN_MS) return false;
  lastProbeAt = now;
  try {
    const response = await fetch(
      expectedBrowserTarget(publicPath("/api/auth/status")),
      {
        cache: "no-store",
      },
    );
    return checkFrontendBuild(response.headers.get(BUILD_HEADER));
  } catch {
    return false;
  }
}

/** Watches chunk preload failures and foreground resumes for frontend updates. */
export function watchFrontendBuild(): () => void {
  if (
    typeof window === "undefined" ||
    typeof document === "undefined" ||
    typeof window.addEventListener !== "function" ||
    typeof document.addEventListener !== "function"
  )
    return () => {};
  const onPreloadError = () => {
    void probeFrontendBuild(true);
  };
  const onVisibilityChange = () => {
    if (!document.hidden) void probeFrontendBuild();
  };
  window.addEventListener("vite:preloadError", onPreloadError);
  document.addEventListener("visibilitychange", onVisibilityChange);
  return () => {
    window.removeEventListener("vite:preloadError", onPreloadError);
    document.removeEventListener("visibilitychange", onVisibilityChange);
  };
}
