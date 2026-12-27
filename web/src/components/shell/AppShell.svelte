<script lang="ts">
  import { onDestroy, onMount, untrack, type Snippet } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import IconLayoutSidebarLeftExpand from "~icons/tabler/layout-sidebar-left-expand";
  import IconPlus from "~icons/tabler/plus";
  import { Button } from "$lib/components/ui/button";
  import type { Route } from "../../hooks/shared/route";
  import {
    openHostSession,
    openPage,
    openSession,
    setShell,
    shellUi,
    sidebarWidthMax,
    sidebarWidthMin,
  } from "../../hooks/shared/shell.svelte";
  import { dragWidth, keyWidth } from "../../hooks/shared/splitter";
  import { provideSidebarProjectAvatars } from "../../hooks/shared/sidebar-project-avatars";
  import { watchSessionPages } from "../../hooks/shared/session-page-visibility";
  import { useActiveSessionRead } from "../../hooks/sessions/active-session-read.svelte";
  import { workbenchLayout } from "../../domains/workspace/workbench-layout.svelte";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import { hostCatalog } from "../../hooks/shared/hosts.svelte";
  import type { TerminalDrafts } from "../../domains/terminal/terminal-draft.svelte";
  import { watchGlobalShortcut } from "../../hooks/shared/global-shortcut";
  import { quickTerminalShortcut } from "../../hooks/shared/quick-terminal.svelte";
  import {
    relayGate,
    type RelayReconnection,
  } from "../../platform/relay-auth.svelte";
  import CoreShellDialogs from "./CoreShellDialogs.svelte";
  import { featureContributions } from "../../features/registry.svelte";
  import { createShellHostFleet } from "../../features/shell-host-fleet.svelte";
  import { createShellController } from "../../features/shell-controller.svelte";
  import AppSidebar from "./AppSidebar.svelte";
  import LazySidebarDrawer from "./LazySidebarDrawer.svelte";
  import RelayReconnectIndicator from "./RelayReconnectIndicator.svelte";
  import SidebarFooter from "./SidebarFooter.svelte";
  import SidebarRailSessions from "./SidebarRailSessions.svelte";
  import QuickTerminalTrigger from "./QuickTerminalTrigger.svelte";
  import SessionSwitcherTrigger from "./SessionSwitcherTrigger.svelte";
  import { m } from "$lib/paraglide/messages.js";

  // The layout around the home page, quick start and session pages: the
  // sidebar (a rail when collapsed on desktop, a left drawer on phones) and
  // the page. Navigating between hosts keeps this instance mounted so the
  // unified sidebar's scroll, folds and peer feeds survive intact.
  let {
    route,
    drafts,
    reconnection,
    onHiddenSession,
    onNotice = () => {},
    children,
  }: {
    route: Extract<
      Route,
      { name: "sessions" | "terminal" | "handoff" | "git" }
    >;
    drafts: TerminalDrafts;
    reconnection?: RelayReconnection;
    onHiddenSession?: (id: string) => void;
    /** Shows a failure of a shell action over the page; "" clears it. */
    onNotice?: (message: string) => void;
    children: Snippet;
  } = $props();

  const ownDrafts = untrack(() => drafts);
  const contributions = featureContributions.entries;
  const workspace = contributions.workspace;
  const fleet = createShellHostFleet(ownDrafts, () =>
    route.name === "terminal" ? route.id : undefined,
  );
  let pendingHostAction = $state<{ hostId: string; run: () => void } | null>(
    null,
  );
  const controller = createShellController({
    drafts: ownDrafts,
    fleet,
    route: () => route,
    onPendingHostAction(hostId, run) {
      pendingHostAction = { hostId, run };
    },
    onNotice: (message) => onNotice(message),
  });
  const { shell, dialogs } = controller;

  const resources = $derived(fleet.active);
  const sessions = $derived(resources.sessions);
  const setup = $derived(resources.setup);
  const archived = $derived(resources.archived);
  const repositories = $derived(resources.repositories);
  const launchConfigs = $derived(resources.launchConfigs);

  export function sessionSwitcherSource() {
    return {
      sessions,
      repositories,
      archived,
      hostSources: fleet.hostSources,
      activeHostId: fleet.activeHostId,
    };
  }

  $effect(() => {
    const activeId = hostCatalog.activeId;
    const hosts = hostCatalog.hosts;
    untrack(() => fleet.syncHost(activeId, hosts));
  });
  $effect(() => {
    const pending = pendingHostAction;
    if (!pending || fleet.activeHostId !== pending.hostId) return;
    if (repositories && !repositories.initialSettled) return;
    untrack(() => {
      pendingHostAction = null;
      pending.run();
    });
  });

  useActiveSessionRead(
    () => controller.activeSessionId,
    () => sessions.sessions,
  );

  setShell(shell);
  provideSidebarProjectAvatars();
  onMount(() =>
    watchGlobalShortcut(
      quickTerminalShortcut,
      () => !relayGate(),
      shell.quickTerminal.run,
    ),
  );
  onDestroy(() => {
    fleet.dispose();
    shellUi.drawerOpen = false;
  });

  // The new-session dialog belongs to the page it was opened on: a created
  // session navigates away, and the dialog must not follow it there.
  const page = $derived(
    route.name === "terminal"
      ? `${fleet.activeHostId}:${route.id}`
      : route.name === "git"
        ? `${fleet.activeHostId}:git:${route.repositoryId}:${route.worktreeId ?? ""}`
        : `${fleet.activeHostId}:${route.name}`,
  );
  $effect(() => {
    void page;
    untrack(() => (dialogs.creating = null));
  });

  const askedFor = new SvelteSet<string>();
  $effect(() => {
    if (!repositories?.settled || !workspace) return;
    const hostKey = fleet.activeHostId;
    const unknown = workspace
      .unknownWorkspaces(sessions.sessions, repositories.list)
      .map((key) => `${hostKey}:${key}`)
      .filter((key) => !askedFor.has(key));
    if (!unknown.length) return;
    for (const key of unknown) askedFor.add(key);
    untrack(() => void repositories.refresh(true));
  });

  function startFromRail() {
    if (
      contributions.chat &&
      workspace &&
      workbenchLayout.value === "queue" &&
      featureAvailable("workspace.manage") &&
      repositories
    ) {
      repositories.select("all");
      workbenchLayout.attentionOnly = false;
      workbenchLayout.queueView = "composer";
      openPage("/");
      shellUi.requestQuickStartFocus("explicit");
      return;
    }
    shell.start();
  }
  const setWidth = (width: number) => shellUi.setWidth(width);
  function resizeStart(event: PointerEvent) {
    dragWidth(event, shellUi.width, setWidth);
  }
  function resizeKey(event: KeyboardEvent) {
    keyWidth(
      event,
      shellUi.width,
      { min: sidebarWidthMin, max: sidebarWidthMax },
      setWidth,
    );
  }
</script>

<div
  class="app-shell group/shell"
  data-collapsed={shellUi.collapsed}
  style:--app-sidebar-full-width={`${shellUi.width}px`}
>
  <nav class="app-sidebar app-sidebar-rail" aria-label={m.s1_rail_navigation()}>
    <Button
      variant="ghost"
      size="icon-touch"
      aria-label={m.s1_expand_sidebar()}
      title={hostCatalog.otherAttentionCount > 0
        ? `${m.s1_expand_sidebar()} · ${m.host_other_attention_title({ count: String(hostCatalog.otherAttentionCount) })}`
        : m.s1_expand_sidebar()}
      onclick={() => {
        if (matchMedia("(max-width: 1023px)").matches)
          shellUi.drawerOpen = true;
        else shellUi.setCollapsed(false);
      }}
      ><span class="relative inline-flex items-center justify-center"
        ><IconLayoutSidebarLeftExpand
          aria-hidden="true"
        />{#if hostCatalog.otherAttentionCount > 0}<span
            class="status-dot status-waiting absolute -top-0.5 -right-0.5"
            aria-hidden="true"
          ></span>{/if}</span
      ></Button
    >
    <Button
      variant="ghost"
      size="icon-touch"
      aria-label={m.s1_new_session()}
      title={m.s1_new_session()}
      onclick={startFromRail}><IconPlus aria-hidden="true" /></Button
    >
    <QuickTerminalTrigger variant="ghost" />

    <SessionSwitcherTrigger size="icon-touch" />
    <SidebarRailSessions
      sessions={sessions.sessions.filter(
        (item) => item.state === "active" && item.status !== "exited",
      )}
      items={fleet.hostSources.length > 1
        ? fleet.hostSources.flatMap((source) =>
            source.sessions
              .filter(
                (item) => item.state === "active" && item.status !== "exited",
              )
              .map((session) => ({
                key: `${source.host.id}:${session.id}`,
                hostId: source.host.id,
                host: source.host,
                session,
              })),
          )
        : undefined}
      activeHostId={fleet.activeHostId}
      multiHost={fleet.hostSources.length > 1}
      current={route.name === "terminal" ? route.id : ""}
      onopen={openSession}
      onopenHost={openHostSession}
    />
    <div class="mt-auto w-full">
      <SidebarFooter
        rail
        connection={sessions.connection}
        hostname={setup.value.hostname}
        setupSettled={setup.settled}
        {reconnection}
        onaddrepository={workspace && repositories
          ? shell.addRepository
          : undefined}
        canAddRepository={setup.value.gitReady && setup.value.registryReady}
        onforward={shell.forward}
      />
    </div>
  </nav>
  <aside class="app-sidebar app-sidebar-full" aria-label={m.s1_sidebar()}>
    <AppSidebar {route} {reconnection} collapsible />
    <!-- A focusable separator with aria-valuenow is an interactive widget (WAI-ARIA window splitter). -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      class="app-sidebar-divider"
      role="separator"
      aria-orientation="vertical"
      aria-label={m.s1_resize_sidebar()}
      title={m.s1_drag_to_resize_sidebar()}
      aria-valuemin={sidebarWidthMin}
      aria-valuemax={sidebarWidthMax}
      aria-valuenow={shellUi.width}
      tabindex="0"
      onpointerdown={resizeStart}
      onkeydown={resizeKey}
    ></div>
  </aside>
  <div
    class="app-shell-main"
    {@attach (root) => {
      const id = route.name === "terminal" ? route.id : "";
      if (id && onHiddenSession)
        return watchSessionPages(root, () => onHiddenSession?.(id));
    }}
  >
    {@render children()}
  </div>
  {#if reconnection}
    <RelayReconnectIndicator
      checking={reconnection.checking}
      returnTo={reconnection.returnTo}
      onretry={reconnection.onretry}
      class="left-[calc(var(--app-sidebar-width)+0.5rem)] lg:group-data-[collapsed=false]/shell:hidden"
    />
  {/if}
</div>
{#if contributions.notifications}<contributions.notifications.Toasts />{/if}

<LazySidebarDrawer {route} {reconnection} />

<CoreShellDialogs
  {shell}
  bind:creating={dialogs.creating}
  bind:renaming={dialogs.renaming}
  bind:closing={dialogs.closing}
  bind:forwarding={dialogs.forwarding}
  {repositories}
  {launchConfigs}
  {archived}
  onrefreshworktrees={() => resources.refreshWorktrees()}
/>
{#if workspace}
  <workspace.Dialogs
    {shell}
    bind:removingWorktree={dialogs.removingWorktree}
    bind:choosingHome={dialogs.choosingHome}
    bind:viewingRepository={dialogs.viewingRepository}
    bind:viewingWorktree={dialogs.viewingWorktree}
    bind:switchingBranch={dialogs.switchingBranch}
    bind:releasingWorktree={dialogs.releasingWorktree}
    bind:operating={dialogs.operating}
    bind:adding={dialogs.adding}
    bind:configuring={dialogs.configuring}
    onrefreshworktrees={() => resources.refreshWorktrees()}
  />
{/if}
