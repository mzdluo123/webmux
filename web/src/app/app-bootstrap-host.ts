import { appPathname } from "../platform/web-base";
import {
  CapabilitiesSchema,
  type Capabilities,
} from "../contracts/feature-schemas";
import type { AuthStatus } from "../contracts/auth-schemas";
import { APIError, api, primaryApi } from "../platform/api";
import { fetchAuthStatus } from "../platform/auth-api";
import { errorMessage } from "../platform/error";
import {
  activeHostId,
  activeHostInheritsAuth,
  store,
  stored,
  storeRoot,
  storedRoot,
} from "../platform/storage";
import {
  clearCachedHostCapabilities,
  getCachedHostCapabilities,
  hasCachedHostCapabilitiesFor,
  resetFeatureCapabilities,
  resetPrimaryFeatureCapabilities,
  setCachedHostCapabilities,
  setFeatureCapabilities,
  setPrimaryFeatureCapabilities,
} from "../platform/feature-host.svelte";
import {
  disposeFeatureContributions,
  loadFeatureContributions,
} from "../features/registry.svelte";
import { clearHomeCache } from "../domains/workspace/home-cache";
import { clearSessionListSnapshot } from "../hooks/sessions/session-list.svelte";
import type { Route } from "../hooks/shared/route";

export function isAuthFlowPath(pathname: string): boolean {
  return (
    pathname === "/setup" || pathname === "/onboarding" || pathname === "/pair"
  );
}

export function hasReturningSession(
  tokenFromFragment: boolean,
  connectedKey: string,
): boolean {
  if (tokenFromFragment || isAuthFlowPath(appPathname(location.pathname)))
    return false;
  return readAuthKey(connectedKey) === "1" || readAuthKey("token") !== "";
}

export function resolvePreAuthGate(
  st: AuthStatus | null,
  routeName: string,
  connectedKey: string,
): { gate: BootstrapGate; error: string } | null {
  if (st?.state === "uninitialized") {
    writeAuthKey(connectedKey, null);
    return { gate: "setup", error: "" };
  }
  if (st?.state === "storage_error") {
    writeAuthKey(connectedKey, null);
    return { gate: "storage_error", error: st.error ?? "" };
  }
  if (routeName === "pair" && st?.state === "ready") {
    return { gate: "pair", error: "" };
  }
  return null;
}

export function readAuthKey(key: string): string {
  return activeHostInheritsAuth() ? storedRoot(key) : stored(key);
}

export function writeAuthKey(key: string, value: string | null): void {
  if (activeHostInheritsAuth()) storeRoot(key, value);
  else store(key, value);
}

export function clearCapabilitiesCache(): void {
  clearCachedHostCapabilities();
}

export function hasCachedHostCapabilities(): boolean {
  return hasCachedHostCapabilitiesFor(activeHostId());
}

export function prefetchHostCapabilities(
  signal: AbortSignal,
): Promise<Capabilities> {
  const promise = api(
    "/capabilities",
    CapabilitiesSchema,
    "GET",
    undefined,
    signal,
  );
  void promise.catch(() => undefined);
  return promise;
}

export async function recoverDiscoveryFailure(
  route: () => Route,
): Promise<void> {
  if (activeHostId() !== null) {
    resetFeatureCapabilities();
    const latestRoute = route();
    await loadFeatureContributions(
      {
        forwardAuth: latestRoute.name === "forward-auth",
        codePopout: latestRoute.name === "code",
      },
      { preservePrimaryRuntimes: true },
    );
    return;
  }
  clearHostCapabilities();
}

export async function loadHostCapabilities(options: {
  signal: AbortSignal;
  isCurrent: () => boolean;
  existingPromise?: Promise<Capabilities>;
  preferCache?: boolean;
  preservePrimaryRuntimes?: boolean;
  onNormalized: () => void;
  route: () => Route;
}): Promise<boolean> {
  const hostId = activeHostId();
  const cachedPrimary = getCachedHostCapabilities(null);
  const primaryPromise =
    hostId !== null && !cachedPrimary
      ? primaryApi(
          "/capabilities",
          CapabilitiesSchema,
          "GET",
          undefined,
          options.signal,
        )
          .then((caps) => {
            if (!options.isCurrent()) return undefined;
            setPrimaryFeatureCapabilities(caps);
            return caps;
          })
          .catch(() => undefined)
      : undefined;
  const cached = options.preferCache
    ? getCachedHostCapabilities(hostId)
    : undefined;
  let capabilities: Capabilities;
  if (cached && !primaryPromise) {
    capabilities = cached;
  } else {
    const hostPromise = cached
      ? Promise.resolve(cached)
      : (options.existingPromise ??
        api(
          "/capabilities",
          CapabilitiesSchema,
          "GET",
          undefined,
          options.signal,
        ));
    try {
      capabilities = await hostPromise;
    } catch (err) {
      if (primaryPromise) await primaryPromise;
      throw err;
    }
    if (primaryPromise) await primaryPromise;
    if (!options.isCurrent()) return false;
  }
  setCachedHostCapabilities(hostId, capabilities);
  if (hostId === null) {
    setPrimaryFeatureCapabilities(capabilities);
  } else if (cachedPrimary) {
    setPrimaryFeatureCapabilities(cachedPrimary);
  }
  setFeatureCapabilities(capabilities);
  options.onNormalized();
  const latestRoute = options.route();
  await loadFeatureContributions(
    {
      forwardAuth: latestRoute.name === "forward-auth",
      codePopout: latestRoute.name === "code",
    },
    { preservePrimaryRuntimes: options.preservePrimaryRuntimes },
  );
  return options.isCurrent();
}

export function clearHostCapabilities(
  options: { includePrimary?: boolean } = {},
): void {
  resetFeatureCapabilities();
  if (options.includePrimary) resetPrimaryFeatureCapabilities();
  disposeFeatureContributions();
}

export function clearHostRuntimeCaches(): void {
  clearHostCapabilities({ includePrimary: true });
  clearHomeCache();
  clearSessionListSnapshot();
}

export function isSameOriginAggregatedSwitch(
  primaryAuthenticated: boolean,
  prevInherited: boolean,
  nextInherited: boolean,
  hostId: string | null,
  multiHost: boolean,
): boolean {
  return (
    primaryAuthenticated &&
    (nextInherited || (hostId === null && (prevInherited || multiHost)))
  );
}

export function routeFeatureContext(route: Route) {
  return {
    forwardAuth: route.name === "forward-auth",
    codePopout: route.name === "code",
  };
}

export function classifyDiscoveryError(err: unknown): {
  remoteHostError: string;
  discoveryFailureCause: string;
} {
  const message = errorMessage(err);
  return activeHostInheritsAuth()
    ? { remoteHostError: message, discoveryFailureCause: "" }
    : { remoteHostError: "", discoveryFailureCause: message };
}

export function applyAuthStatusGate(
  st: AuthStatus,
  wasReady: boolean,
  submittedToken: boolean,
  hasToken: boolean,
): { gate: BootstrapGate; error: string; authFailed: boolean } {
  if (st.state === "uninitialized") {
    return { gate: "setup", error: "", authFailed: false };
  }
  if (st.state === "storage_error") {
    return { gate: "storage_error", error: st.error ?? "", authFailed: false };
  }
  return {
    gate: "auth",
    error: "",
    authFailed:
      st.state !== "ready" && (wasReady || submittedToken || hasToken),
  };
}

export async function probeBootstrapAuthStatus(
  signal: AbortSignal,
): Promise<AuthStatus | null> {
  try {
    return await fetchAuthStatus(signal);
  } catch (err) {
    if (err instanceof APIError && err.status === 404) return null;
    throw err;
  }
}

export type BootstrapGate =
  | "probing"
  | "auth"
  | "offline"
  | "setup"
  | "pair"
  | "storage_error";

export async function resolveBootstrapFailure(options: {
  err: unknown;
  signal: AbortSignal;
  isCurrent: () => boolean;
  onAuthStatus: (status: AuthStatus | null) => void;
  currentAuthStatus: () => AuthStatus | null;
  routeName: string;
  submittedToken: boolean;
  hasToken: boolean;
  connectedKey: string;
}): Promise<{
  gate: BootstrapGate;
  error: string;
  authFailed: boolean;
} | null> {
  const { err, signal, isCurrent } = options;
  if (err instanceof APIError && err.status === 401) {
    writeAuthKey(options.connectedKey, null);
    try {
      const st = await probeBootstrapAuthStatus(signal);
      if (!isCurrent()) return null;
      options.onAuthStatus(st);
      if (st?.state === "uninitialized") {
        return { gate: "setup", error: "", authFailed: false };
      }
      if (st?.state === "storage_error") {
        return {
          gate: "storage_error",
          error: st.error ?? "",
          authFailed: false,
        };
      }
    } catch {
      // Keep 401 gate below.
    }
    return {
      gate: options.routeName === "pair" ? "pair" : "auth",
      authFailed:
        options.currentAuthStatus()?.state !== "ready" &&
        (options.submittedToken || options.hasToken),
      error: "",
    };
  }
  if (err instanceof APIError && err.status === 503) {
    try {
      const st = await probeBootstrapAuthStatus(signal);
      if (!isCurrent()) return null;
      options.onAuthStatus(st);
      if (st?.state === "storage_error") {
        return {
          gate: "storage_error",
          error: st.error ?? "",
          authFailed: false,
        };
      }
    } catch {
      // Fall through to offline gate.
    }
  }
  return { gate: "offline", authFailed: false, error: errorMessage(err) };
}
