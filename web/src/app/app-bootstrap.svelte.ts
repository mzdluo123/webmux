import { appPathname } from "../platform/web-base";
import { consumeTokenFragment, navigate } from "../platform/api";
import {
  clearCachedStepUp,
  fetchAuthStatus,
  loginWithPasskey,
  loginWithPassword,
  loginWithRecoveryCode,
} from "../platform/auth-api";
import { errorMessage } from "../platform/error";
import type { AuthStatus } from "../contracts/auth-schemas";
import type { Capabilities } from "../contracts/feature-schemas";
import {
  startSettings,
  stopSettings,
  syncActiveHostSettings,
} from "../domains/settings/settings.svelte";
import { prepareHostAuthentication } from "../hooks/shared/host-authentication";
import { runOnboardingEnterTransition } from "../hooks/shared/onboarding-enter-transition";
import { useRelayAuthRecovery } from "../hooks/shared/relay-auth-recovery.svelte";
import type { Route } from "../hooks/shared/route";
import {
  activeHostId,
  activeHostInheritsAuth,
  onActiveHostChange,
} from "../platform/storage";
import {
  applyAuthStatusGate,
  classifyDiscoveryError,
  clearCapabilitiesCache,
  clearHostCapabilities,
  clearHostRuntimeCaches,
  hasCachedHostCapabilities,
  hasReturningSession,
  isAuthFlowPath,
  isSameOriginAggregatedSwitch,
  loadHostCapabilities,
  prefetchHostCapabilities,
  probeBootstrapAuthStatus,
  recoverDiscoveryFailure,
  readAuthKey,
  resolveBootstrapFailure,
  resolvePreAuthGate,
  routeFeatureContext,
  writeAuthKey,
  type BootstrapGate,
} from "./app-bootstrap-host";
import {
  hostCatalog,
  startHostCatalog,
  stopHostCatalog,
} from "../hooks/shared/hosts.svelte";
import { clearRelayAuth, resetRelayAuth } from "../platform/relay-auth";
import { relayAuth, relayBlocked } from "../platform/relay-auth.svelte";
import { watchFeatureHostRefresh } from "../features/host-refresh";

const BOOT_CONNECTED_KEY = "connected";

export type BootGate = BootstrapGate;

export interface AppBootstrapCallbacks {
  route: () => Route;
  preloadSessionPage: () => void;
  onPathNormalized: () => void;
  onClearUiForAuth: (relay: boolean) => void;
  onHostSwitched: () => void;
  onRebuilding: (value: boolean) => void;
}

/** Coordinates initial authentication, Passkey onboarding, capability discovery, relay recovery and host switching. */
export function createAppBootstrap(callbacks: AppBootstrapCallbacks) {
  let ready = $state(false);
  let rebuildingFeatures = $state(false);
  let switchingHost = $state(false);
  let checking = $state(true);
  let gate = $state<BootGate>("probing");
  let authStatus = $state<AuthStatus | null>(null);
  let optimisticBoot = $state(
    hasReturningSession(
      location.hash.startsWith("#token="),
      BOOT_CONNECTED_KEY,
    ),
  );
  let token = $state(readAuthKey("token"));
  let error = $state("");
  let authFailed = $state(false);
  let discoveryError = $state("");
  let discoveryFailureCause = $state("");
  let remoteHostError = $state("");

  let primaryAuthenticated = false;
  let submittedToken = false;
  let pendingOnboardingTransition = false;
  let bootstrapEpoch = 0;
  let bootstrapAbort: AbortController | undefined;
  let reloadAggregated: (() => Promise<void>) | undefined;

  const reconnect = useRelayAuthRecovery(
    () => ready,
    () => void check(),
  );

  function clearDiscoveryErrors() {
    discoveryError = "";
    discoveryFailureCause = "";
    remoteHostError = "";
  }

  async function probeAuthStatus(
    signal: AbortSignal,
  ): Promise<AuthStatus | null> {
    const st = await probeBootstrapAuthStatus(signal);
    authStatus = st;
    return st;
  }

  async function check(preferToken = false) {
    checking = true;
    submittedToken = preferToken;
    const currentRoute = callbacks.route();
    const optimistic = !preferToken && optimisticBoot;
    if (optimistic && currentRoute.name === "terminal") {
      callbacks.preloadSessionPage();
    }
    bootstrapAbort?.abort();
    const controller = new AbortController();
    bootstrapAbort = controller;
    const epoch = ++bootstrapEpoch;
    try {
      clearHostCapabilities({ includePrimary: true });

      // A mounted gateway needs its own authentication mode on every page load.
      const routePath = appPathname(location.pathname);
      if (
        !optimistic ||
        routePath !== location.pathname ||
        isAuthFlowPath(routePath)
      ) {
        const st = await probeAuthStatus(controller.signal);
        if (epoch !== bootstrapEpoch) return;
        const preGate = resolvePreAuthGate(
          st,
          currentRoute.name,
          BOOT_CONNECTED_KEY,
        );
        if (preGate) {
          optimisticBoot = false;
          gate = preGate.gate;
          error = preGate.error;
          authFailed = false;
          return;
        }
      }

      let capabilitiesPromise: Promise<Capabilities> | undefined;
      const authenticated = await prepareHostAuthentication(
        preferToken,
        controller.signal,
        () => epoch === bootstrapEpoch,
        optimistic
          ? () => {
              capabilitiesPromise = prefetchHostCapabilities(controller.signal);
            }
          : undefined,
      );
      if (!authenticated) {
        if (relayAuth.reason === "reconnecting") reconnect.start();
        return;
      }
      primaryAuthenticated = true;
      startHostCatalog();
      clearDiscoveryErrors();
      try {
        const loaded = await loadHostCapabilities({
          signal: controller.signal,
          isCurrent: () => epoch === bootstrapEpoch,
          existingPromise: capabilitiesPromise,
          onNormalized: () => {
            callbacks.onPathNormalized();
            const latestRoute = callbacks.route();
            if (latestRoute.name === "setup" || latestRoute.name === "pair")
              navigate("/");
          },
          route: callbacks.route,
        });
        if (!loaded) return;
      } catch (discoveryFailure) {
        if (epoch !== bootstrapEpoch) return;
        await recoverDiscoveryFailure(callbacks.route);
        if (epoch !== bootstrapEpoch) return;
        ({ remoteHostError, discoveryFailureCause } =
          classifyDiscoveryError(discoveryFailure));
        callbacks.onPathNormalized();
      }
      if (epoch !== bootstrapEpoch) return;
      const animateOnboardingEnter = pendingOnboardingTransition;
      pendingOnboardingTransition = false;
      const commitReady = () => {
        ready = true;
        gate = "probing";
        optimisticBoot = true;
        authFailed = false;
        submittedToken = false;
        error = "";
      };
      writeAuthKey(BOOT_CONNECTED_KEY, "1");
      startSettings();
      if (animateOnboardingEnter) {
        await runOnboardingEnterTransition(commitReady);
      } else {
        commitReady();
      }
    } catch (err) {
      if (epoch === bootstrapEpoch) {
        pendingOnboardingTransition = false;
        optimisticBoot = false;
        const resolved = await resolveBootstrapFailure({
          err,
          signal: controller.signal,
          isCurrent: () => epoch === bootstrapEpoch,
          onAuthStatus: (st) => (authStatus = st),
          currentAuthStatus: () => authStatus,
          routeName: callbacks.route().name,
          submittedToken,
          hasToken: token.length > 0,
          connectedKey: BOOT_CONNECTED_KEY,
        });
        if (resolved && epoch === bootstrapEpoch) {
          gate = resolved.gate;
          error = resolved.error;
          authFailed = resolved.authFailed;
        }
      }
    } finally {
      if (epoch === bootstrapEpoch) checking = false;
    }
  }

  function start(): () => void {
    const featureRefresh = watchFeatureHostRefresh({
      ready: () => ready && !relayBlocked(),
      epoch: () => bootstrapEpoch,
      context: () => routeFeatureContext(callbacks.route()),
      onRebuilding: (value) => {
        rebuildingFeatures = value;
        callbacks.onRebuilding(value);
      },
      onError: (message) => (discoveryError = message),
    });

    const resetAuth = (clearSavedConnection: boolean) => {
      const relay = relayAuth.relay;
      if (relay && relayAuth.authenticated) clearRelayAuth("reconnecting");
      else if (!relay) {
        reconnect.cancel();
        clearRelayAuth();
      }
      const wasReady = ready;
      pendingOnboardingTransition = false;
      bootstrapEpoch++;
      bootstrapAbort?.abort();
      featureRefresh.cancel();
      stopSettings();
      clearCachedStepUp();
      checking = false;
      error = "";
      remoteHostError = "";
      callbacks.onClearUiForAuth(relay);
      if (relay) {
        if (relayAuth.reason === "reconnecting") reconnect.start();
        else reconnect.cancel();
        return;
      }
      primaryAuthenticated = false;
      stopHostCatalog();
      rebuildingFeatures = false;
      switchingHost = false;
      clearCapabilitiesCache();
      clearHostRuntimeCaches();
      ready = false;
      if (clearSavedConnection) {
        writeAuthKey(BOOT_CONNECTED_KEY, null);
        optimisticBoot = false;
        void fetchAuthStatus()
          .then((st) => {
            authStatus = st;
            const resolved = applyAuthStatusGate(
              st,
              wasReady,
              submittedToken,
              token.length > 0,
            );
            gate = resolved.gate;
            error = resolved.error;
            authFailed = resolved.authFailed;
          })
          .catch(() => {
            gate = "auth";
            authFailed = wasReady || submittedToken || token.length > 0;
          });
      }
    };

    const reloadAggregatedHost = async (preferCache = true) => {
      bootstrapAbort?.abort();
      const controller = new AbortController();
      bootstrapAbort = controller;
      const epoch = ++bootstrapEpoch;
      featureRefresh.cancel();
      rebuildingFeatures = false;
      callbacks.onHostSwitched();
      clearDiscoveryErrors();
      const cached = preferCache && hasCachedHostCapabilities();
      if (!cached) switchingHost = true;
      try {
        const loaded = await loadHostCapabilities({
          signal: controller.signal,
          isCurrent: () => epoch === bootstrapEpoch,
          preferCache,
          preservePrimaryRuntimes: true,
          onNormalized: callbacks.onPathNormalized,
          route: callbacks.route,
        });
        if (!loaded) return;
        syncActiveHostSettings();
      } catch (err) {
        if (epoch !== bootstrapEpoch) return;
        ({ remoteHostError, discoveryFailureCause } =
          classifyDiscoveryError(err));
      } finally {
        if (epoch === bootstrapEpoch) {
          switchingHost = false;
        }
      }
    };

    reloadAggregated = () => reloadAggregatedHost(false);
    let lastInheritedAuth = activeHostInheritsAuth();
    const auth = () => resetAuth(true);
    window.addEventListener("webmux:auth", auth);
    window.addEventListener("webmux:relay-check", auth);
    const tokenFromFragment = consumeTokenFragment();
    if (tokenFromFragment) {
      token = readAuthKey("token");
      optimisticBoot = false;
    }
    const disconnectHost = onActiveHostChange(() => {
      const prevInherited = lastInheritedAuth;
      lastInheritedAuth = activeHostInheritsAuth();
      if (
        isSameOriginAggregatedSwitch(
          primaryAuthenticated,
          prevInherited,
          lastInheritedAuth,
          activeHostId(),
          hostCatalog.multiHost,
        )
      ) {
        void reloadAggregatedHost();
        return;
      }
      resetRelayAuth();
      resetAuth(false);
      token = readAuthKey("token");
      authStatus = null;
      authFailed = false;
      submittedToken = false;
      gate = "probing";
      optimisticBoot = hasReturningSession(false, BOOT_CONNECTED_KEY);
      void check();
    });
    void check(tokenFromFragment);
    return () => {
      reloadAggregated = undefined;
      reconnect.cancel();
      disconnectHost();
      stopHostCatalog();
      featureRefresh.dispose();
      bootstrapAbort?.abort();
      bootstrapEpoch++;
      clearHostCapabilities({ includePrimary: true });
      stopSettings();
      window.removeEventListener("webmux:auth", auth);
      window.removeEventListener("webmux:relay-check", auth);
    };
  }

  function clearErrors() {
    error = "";
    authFailed = false;
  }

  async function signInWith(action: () => Promise<unknown>) {
    checking = true;
    clearErrors();
    try {
      await action();
      token = readAuthKey("token");
      await check(true);
    } catch (err) {
      error = errorMessage(err);
      checking = false;
    }
  }

  return {
    get ready() {
      return ready;
    },
    get rebuildingFeatures() {
      return rebuildingFeatures;
    },
    get switchingHost() {
      return switchingHost;
    },
    get checking() {
      return checking;
    },
    get gate() {
      return gate;
    },
    get authStatus() {
      return authStatus;
    },
    get optimisticBoot() {
      return optimisticBoot;
    },
    get token() {
      return token;
    },
    set token(value: string) {
      token = value;
    },
    get error() {
      return error;
    },
    get authFailed() {
      return authFailed;
    },
    get discoveryError() {
      return discoveryError;
    },
    get discoveryFailureCause() {
      return discoveryFailureCause;
    },
    get remoteHostError() {
      return remoteHostError;
    },
    get reconnectChecking() {
      return reconnect.checking;
    },
    start,
    connectWithToken() {
      writeAuthKey("token", token);
      clearErrors();
      void check(true);
    },
    signInWithPassword: (password: string) =>
      signInWith(() => loginWithPassword(password)),
    signInWithPasskey: () => signInWith(loginWithPasskey),
    signInWithRecoveryCode: (code: string) =>
      signInWith(() => loginWithRecoveryCode(code)),
    async completeSetup() {
      pendingOnboardingTransition = gate === "setup";
      token = readAuthKey("token");
      navigate("/");
      await check(true);
    },
    openPairPage() {
      clearErrors();
      gate = "pair";
      if (appPathname(location.pathname) !== "/pair") navigate("/pair");
    },
    backToLogin() {
      clearErrors();
      gate = "auth";
      if (appPathname(location.pathname) === "/pair") navigate("/");
    },
    retryConnection() {
      clearErrors();
      if (
        primaryAuthenticated &&
        activeHostInheritsAuth() &&
        reloadAggregated
      ) {
        void reloadAggregated();
      } else {
        void check();
      }
    },
    switchToTokenGate() {
      gate = "auth";
      clearErrors();
    },
    retryRelayReconnect: () => reconnect.start(),
  };
}
