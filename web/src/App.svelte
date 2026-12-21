<script lang="ts">
  import { provideRouteViews } from "./app/route-context";
  import SessionHost from "./app/SessionHost.svelte";
  import AppShellSkeleton from "./components/shell/AppShellSkeleton.svelte";
  import BootSplash from "./components/shell/BootSplash.svelte";
  import ConnectionGate from "./components/shell/ConnectionGate.svelte";
  import RelayAccessOverlay from "./components/shell/RelayAccessOverlay.svelte";
  import AppOverlays from "./components/shell/AppOverlays.svelte";
  import { createUploadFailures } from "./components/shell/upload-failures";
  import RenderBoundary from "./components/shared/RenderBoundary.svelte";
  import NoticeStack from "./components/shared/NoticeStack.svelte";
  import FloatingNotice from "./components/shared/FloatingNotice.svelte";
  import { provideNoticeStack } from "./components/shared/notice-stack";
  import { onMount, untrack } from "svelte";
  import { navigate } from "./platform/api";
  import { Button } from "$lib/components/ui/button";
  import LazyPage from "./components/shared/LazyPage.svelte";
  import LazySessionSwitcher from "./components/shell/LazySessionSwitcher.svelte";
  import AppShell from "./components/shell/AppShell.svelte";
  import HostOfflineNotice from "./components/shell/HostOfflineNotice.svelte";
  import FeaturePage from "./features/FeaturePage.svelte";
  import FeatureLoadNotices from "./features/FeatureLoadNotices.svelte";
  import type * as TerminalModule from "./pages/Terminal.svelte";
  import type TerminalPage from "./pages/Terminal.svelte";
  import {
    watchSessionSwitcherShortcut,
    provideSessionSwitcher,
  } from "./hooks/shared/session-switcher";
  import {
    matchRoute,
    routeFeature,
    shellRouteFor,
  } from "./hooks/shared/route";
  import {
    hostCatalog,
    selectHost,
    selectHostPath,
  } from "./hooks/shared/hosts.svelte";
  import { openSession } from "./hooks/shared/shell.svelte";
  import { createTerminalDrafts } from "./domains/terminal/terminal-draft.svelte";
  import { activeBrowserDraftStorage } from "./domains/terminal/draft-storage";
  import { sessionPins } from "./domains/sessions/session-pins.svelte";
  import { sessionUnread } from "./domains/sessions/session-unread.svelte";
  import { sessionListSnapshot } from "./hooks/sessions/session-list.svelte";
  import {
    featureEnabled,
    featureAvailable,
    primaryFeatureEnabled,
  } from "./platform/feature-host.svelte";
  import { featureContributions } from "./features/registry.svelte";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import {
    relayBlocked,
    relayGate,
    relayReconnecting,
  } from "./platform/relay-auth.svelte";
  import { useRouteFocus } from "./hooks/shared/route-focus";
  import { createAppBootstrap } from "./app/app-bootstrap.svelte";
  import { createSessionPageLoader } from "./app/session-page-loader.svelte";
  import {
    createAppLinkHandler,
    normalizeLegacyNewPath,
  } from "./app/app-link-navigation";
  import { createSessionManager } from "./hooks/shared/session-manager.svelte";
  import { resetTerminalFeaturesCache } from "./features/terminal";
  import { m } from "$lib/paraglide/messages.js";

  let {
    children,
    committedTarget,
  }: {
    children?: import("svelte").Snippet;
    committedTarget?: () => import("./hooks/shared/route").Route | undefined;
  } = $props();
  const focusRoute = useRouteFocus();
  const drafts = createTerminalDrafts({ storage: activeBrowserDraftStorage() });
  const manager = createSessionManager();
  provideRouteViews({
    shell: shellView,
    standalone: standaloneView,
    leaveShell: () => manager.clear(),
  });
  const notices = provideNoticeStack();
  let uploads = $state.raw(createUploadFailures());

  let path = $state(normalizeLegacyNewPath(location.pathname));
  let search = $state(location.search);
  let route = $state.raw(
    untrack(() => committedTarget?.() ?? matchRoute(path)),
  );
  const activeHostKey = $derived(hostCatalog.activeId);
  const activeHostName = $derived(
    hostCatalog.activeHost?.name ??
      hostCatalog.activeRemoteId ??
      hostCatalog.activeId,
  );
  const contributions = $derived(featureContributions.entries);
  const requiredFeature = $derived(routeFeature(route));
  const isPrimaryRoute = $derived(
    route.name === "settings-tunnel" || route.name === "settings-tailscale",
  );
  const routeUnavailable = $derived(
    requiredFeature &&
      (!(isPrimaryRoute
        ? primaryFeatureEnabled(requiredFeature)
        : featureEnabled(requiredFeature)) ||
        featureContributions.errors[requiredFeature] ||
        (route.name === "git" && !featureAvailable("workspace.git-workbench"))),
  );
  const sessionId = $derived(route.name === "terminal" ? route.id : "");
  const shellRoute = $derived(shellRouteFor(route));
  let shell = $state<AppShell>();
  const terminals = $state<Record<string, TerminalPage | undefined>>({});
  const terminal = $derived(sessionId ? terminals[sessionId] : undefined);
  let switcherOpen = $state(false);
  let switcherInvoker: HTMLElement | null = null;
  let pendingSessionOpen = $state("");

  function clearWorkspace() {
    manager.clear();
    drafts.clearAll();
    sessionUnread.clearAll();
    uploads = createUploadFailures();
    pendingSessionOpen = "";
    switcherInvoker = null;
  }

  const boot = createAppBootstrap({
    route: () => route,
    preloadSessionPage: () => {
      sessionPageLoader.preload();
    },
    onPathNormalized: () => {
      path = normalizeLegacyNewPath(location.pathname);
    },
    onClearUiForAuth: (relay) => {
      switcherOpen = false;
      if (relay) return;
      clearWorkspace();
    },
    onHostSwitched: () => {
      switcherOpen = false;
      clearWorkspace();
      resetTerminalFeaturesCache();
    },
    onRebuilding: (value) => {
      if (value) {
        switcherOpen = false;
        manager.clear();
        resetTerminalFeaturesCache();
      }
    },
  });

  const canSwitch = $derived(
    boot.ready &&
      !relayGate() &&
      (shellRoute !== null ||
        route.name === "settings" ||
        route.name === "settings-tailscale" ||
        route.name === "settings-tunnel" ||
        route.name === "settings-relay"),
  );

  function openSwitcher(invoker: HTMLElement | null) {
    switcherInvoker = invoker;
    switcherOpen = true;
  }
  provideSessionSwitcher(openSwitcher);

  function restoreSwitcherFocus() {
    if (switcherInvoker?.isConnected) switcherInvoker.focus();
    switcherInvoker = null;
  }

  function selectSession(id: string, messageId?: string, hostId?: string) {
    switcherInvoker = null;
    const query = messageId
      ? `?${new URLSearchParams({ message: messageId, messageSession: id })}`
      : "";
    if (hostId && hostId !== hostCatalog.activeId) {
      pendingSessionOpen = id;
      selectHostPath(hostId, `/s/${id}${query}`);
      return;
    }
    if (messageId) {
      const anchor = terminal?.activateSession(id) ? sessionId : id;
      navigate(`/s/${anchor}${query}`);
      return;
    }
    if (terminal?.activateSession(id)) return;
    if (id === sessionId && terminal) {
      terminal.reopenSession(id);
      return;
    }
    pendingSessionOpen = id;
    openSession({ id });
  }

  // The list already names the side. The loading line must not call a chat
  // session a terminal while this page's chunk is still arriving.
  const pageLabel = $derived(
    sessionListSnapshot()?.find((session) => session.id === sessionId)?.view ===
      "chat"
      ? m.s1_page_chat()
      : m.s1_page_terminal(),
  );
  $effect.pre(() => {
    if (
      !boot.ready ||
      boot.rebuildingFeatures ||
      boot.switchingHost ||
      !shellRoute
    )
      return;
    const id = sessionId;
    const host = activeHostKey;
    void manager.scope;
    untrack(() => manager.activate(host, id));
  });
  $effect(() => {
    const list = shell?.sessionSwitcherSource().sessions.sessions;
    if (!list) return;
    untrack(() => manager.syncSessions(list));
  });
  const sessionPageLoader = createSessionPageLoader({
    load: () => import("./pages/Terminal.svelte"),
    shouldLoad: () => Boolean(boot.ready && shellRoute && sessionId),
    pageLabel: () => pageLabel,
    revision: () => manager.revision,
  });

  onMount(() => {
    const change = () => {
      const nextPath = normalizeLegacyNewPath(location.pathname);
      const pathChanged = path !== nextPath;
      if (pathChanged) switcherOpen = false;
      pendingSessionOpen = "";
      path = nextPath;
      route = committedTarget?.() ?? matchRoute(nextPath);
      search = location.search;
      if (pathChanged) focusRoute();
    };
    const link = createAppLinkHandler({
      sessionId: () => sessionId,
      activateSession: (id) => Boolean(terminal?.activateSession(id)),
      reopenSession: (id) => {
        if (!terminal) return false;
        terminal.reopenSession(id);
        return true;
      },
      setPendingSessionOpen: (id) => (pendingSessionOpen = id),
    });
    document.addEventListener("click", link);
    window.addEventListener("webmux:navigated", change);
    const disconnectShortcut = watchSessionSwitcherShortcut(
      () => canSwitch && !switcherOpen,
      openSwitcher,
    );
    const disconnectPins = sessionPins.connect();
    const stopBoot = boot.start();
    return () => {
      stopBoot();
      disconnectPins();
      manager.dispose();
      drafts.clearAll();
      document.removeEventListener("click", link);
      window.removeEventListener("webmux:navigated", change);

      disconnectShortcut();
    };
  });
</script>

<AppOverlays ready={boot.ready} {uploads} />

<RelayAccessOverlay
  checking={boot.reconnectChecking}
  returnTo={path + search + location.hash}
  hasShell={boot.ready &&
    !boot.rebuildingFeatures &&
    !routeUnavailable &&
    shellRoute !== null}
  onretry={boot.retryRelayReconnect}
/>

<div class="contents" inert={relayGate()} aria-hidden={relayGate()}>
  {#if !boot.ready}
    {#if !relayBlocked()}
      {#if boot.gate === "probing"}
        {#if boot.optimisticBoot && shellRoute !== null}
          <AppShellSkeleton terminal={route.name === "terminal"} />
        {:else}
          <BootSplash />
        {/if}
      {:else if boot.gate === "setup"}
        <LazyPage
          load={() => import("./pages/SetupPage.svelte")}
          label={m.setup_page_title()}
        >
          {#snippet children(mod)}
            <mod.default
              authStatus={boot.authStatus}
              oncomplete={boot.completeSetup}
            />
          {/snippet}
        </LazyPage>
      {:else if boot.gate === "pair"}
        <LazyPage
          load={() => import("./pages/PairDevicePage.svelte")}
          label={m.pair_page_title()}
        >
          {#snippet children(mod)}
            <mod.default
              authStatus={boot.authStatus}
              onpaired={boot.completeSetup}
              onback={boot.backToLogin}
            />
          {/snippet}
        </LazyPage>
      {:else}
        <ConnectionGate
          mode={boot.gate}
          authStatus={boot.authStatus}
          checking={boot.checking}
          error={boot.authFailed ? m.s1_token_invalid() : boot.error}
          bind:token={boot.token}
          onconnect={boot.connectWithToken}
          onretry={boot.retryConnection}
          onusetoken={boot.switchToTokenGate}
          onpasswordlogin={boot.signInWithPassword}
          onpasskeylogin={boot.signInWithPasskey}
          onrecoverylogin={boot.signInWithRecoveryCode}
          onopenpair={boot.openPairPage}
        />
      {/if}
    {/if}
  {:else if boot.rebuildingFeatures}
    <main class="mx-auto max-w-xl p-6" aria-busy="true">
      <InlineNotice>{m.s1_reconnecting_capabilities()}</InlineNotice>
    </main>
  {:else if boot.remoteHostError && !shellRoute}
    <HostOfflineNotice
      name={activeHostName}
      onretry={boot.retryConnection}
      onlocal={() => selectHost(null)}
    />
  {:else if routeUnavailable}
    <main class="mx-auto max-w-xl space-y-4 p-6">
      <h1 class="text-2xl font-semibold">{m.s1_feature_disabled()}</h1>
      <InlineNotice tone="warning"
        >{requiredFeature && featureContributions.errors[requiredFeature]
          ? m.s1_feature_load_failed({
              feature: requiredFeature,
              error: featureContributions.errors[requiredFeature],
            })
          : route.name === "git" && featureEnabled("workspace")
            ? m.s1_git_workbench_requires_features()
            : m.s1_page_requires_feature({
                feature: String(requiredFeature ?? ""),
              })}</InlineNotice
      >
      <Button href="/">{m.s1_back_to_sessions()}</Button>
    </main>
  {:else if children}
    {@render children()}
  {:else if shellRoute}
    {@render shellView()}
  {:else}
    {@render standaloneView()}
  {/if}
</div>

{#snippet standaloneView()}
  {#if route.name === "settings"}
    <LazyPage
      load={() => import("./pages/Settings.svelte")}
      label={m.s1_settings()}
    >
      {#snippet children(page)}<page.default />{/snippet}
    </LazyPage>
  {:else if route.name === "settings-relay"}
    <LazyPage
      load={() => import("./pages/RelaySettingsPage.svelte")}
      label={m.relay_title()}
    >
      {#snippet children(page)}<page.default />{/snippet}
    </LazyPage>
  {:else if !shellRoute}
    <FeaturePage {route} {search} />
  {/if}
{/snippet}

{#snippet shellView()}
  {#if shellRoute}
    <AppShell
      bind:this={shell}
      route={shellRoute}
      onHiddenSession={(id) => manager.recover(id)}
      {drafts}
      reconnection={relayReconnecting()
        ? {
            checking: boot.reconnectChecking,
            returnTo: path + search + location.hash,
            onretry: boot.retryRelayReconnect,
          }
        : undefined}
    >
      {#key activeHostKey}
        <RenderBoundary>
          {#if boot.switchingHost}
            <main class="mx-auto max-w-xl p-6" aria-busy="true">
              <InlineNotice>{m.s1_reconnecting_capabilities()}</InlineNotice>
            </main>
          {:else if boot.remoteHostError}
            <HostOfflineNotice
              name={activeHostName}
              onretry={boot.retryConnection}
              onlocal={() => selectHost(null)}
            />
          {:else}
            <SessionHost
              {manager}
              {sessionId}
              {pageLabel}
              loader={sessionPageLoader}
              renderPage={cachedSession}
            />
            {#if !sessionId}
              {#if route.name !== "sessions" || contributions.workspace}
                <FeaturePage {route} {search} />
              {:else}
                <LazyPage
                  load={() => import("./pages/SessionList.svelte")}
                  label={m.s1_sessions()}
                  >{#snippet children(page)}<page.default />{/snippet}</LazyPage
                >
              {/if}
            {/if}
          {/if}
        </RenderBoundary>
      {/key}
    </AppShell>
  {/if}
{/snippet}

{#if boot.ready && (boot.discoveryError || boot.discoveryFailureCause)}
  <FloatingNotice>
    <InlineNotice tone="warning" surface="floating"
      >{boot.discoveryError ||
        m.s1_discovery_failed({
          error: boot.discoveryFailureCause,
        })}</InlineNotice
    >
  </FloatingNotice>
{/if}

{#if boot.ready}
  <FeatureLoadNotices errors={featureContributions.errors} />
{/if}
{#if !relayGate()}
  <NoticeStack items={notices} />
{/if}

{#snippet cachedSession(
  page: typeof TerminalModule,
  id: string,
  active: boolean,
  tier: import("./domains/sessions/session-cache").SessionCacheTier,
)}
  <page.default
    bind:this={terminals[id]}
    {id}
    pageActive={active}
    cacheTier={tier}
    openTarget={pendingSessionOpen === id ? pendingSessionOpen : ""}
    onOpenTargetHandled={() => {
      if (pendingSessionOpen === id) pendingSessionOpen = "";
    }}
    onJoinSession={(joinedId: string) => {
      if (joinedId !== id) manager.evict(joinedId);
    }}
    onEvict={() => manager.evict(id)}
    {drafts}
    onUploadNotice={uploads.report}
  />
{/snippet}

{#if canSwitch}
  <LazySessionSwitcher
    bind:open={switcherOpen}
    source={shell?.sessionSwitcherSource()}
    onselect={selectSession}
    oncancel={restoreSwitcherFocus}
  />
{/if}
