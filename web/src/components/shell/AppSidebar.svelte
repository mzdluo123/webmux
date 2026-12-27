<script lang="ts">
  import IconPlus from "~icons/tabler/plus";
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { sessionPins } from "../../domains/sessions/session-pins.svelte";
  import { sessionUnread } from "../../domains/sessions/session-unread.svelte";
  import type { Route } from "../../hooks/shared/route";
  import type { RelayReconnection } from "../../platform/relay-auth.svelte";
  import {
    getShell,
    openHostSession,
    openPage,
    shellUi,
  } from "../../hooks/shared/shell.svelte";
  import {
    workbenchLayout,
    type QueueFilter,
  } from "../../domains/workspace/workbench-layout.svelte";
  import { useLayoutRowsMotion } from "../../hooks/shared/layout-rows-motion.svelte";
  import { useSidebarScrollHandoff } from "../../hooks/shared/sidebar-scroll-handoff.svelte";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import ConfirmDialog from "../shared/ConfirmDialog.svelte";
  import SidebarWorkspaceTree from "./SidebarWorkspaceTree.svelte";
  import WorkbenchSidebarSessions from "./WorkbenchSidebarSessions.svelte";
  import SidebarSessionRow from "./SidebarSessionRow.svelte";
  import SidebarPinnedSessions from "./SidebarPinnedSessions.svelte";
  import SidebarFooter from "./SidebarFooter.svelte";
  import SidebarHeader from "./SidebarHeader.svelte";
  import QuickTerminalTrigger from "./QuickTerminalTrigger.svelte";
  import OfflineHostsNotice from "./OfflineHostsNotice.svelte";
  import { createSidebarArchiveActions } from "./sidebar-archive-actions.svelte";
  import {
    buildUnifiedPinnedItems,
    buildUnifiedPlainItems,
  } from "./sidebar-host-items";
  import { featureContributions } from "../../features/registry.svelte";
  import LazyDialog from "../shared/LazyDialog.svelte";
  import { m } from "$lib/paraglide/messages.js";
  const workspace = featureContributions.entries.workspace;
  const chat = featureContributions.entries.chat;
  const notifications = featureContributions.entries.notifications;

  // The sidebar body, the same on desktop and in the phone drawer: brand and
  // mode switch, the mode's primary action, its navigation, then the global
  // footer that replaced the home page header.
  let {
    route,
    collapsible = false,
    onclose,
    reconnection,
  }: {
    route: Extract<
      Route,
      { name: "sessions" | "terminal" | "handoff" | "git" }
    >;
    /** Desktop only; the drawer closes on its own. */
    collapsible?: boolean;
    onclose?: () => void;
    reconnection?: RelayReconnection;
  } = $props();
  const shell = getShell();
  const current = $derived(route.name === "terminal" ? route.id : "");
  const live = $derived(
    shell.sessions.sessions.filter((session) => session.state === "active"),
  );
  const queue = $derived(
    Boolean(workspace && workbenchLayout.value === "queue"),
  );
  const queueLoading = $derived(
    !shell.sessions.ready ||
      shell.repositories?.initialSettled === false ||
      shell.archived?.initialSettled === false,
  );
  const navigationId = $props.id();
  let navigationRows = $state<HTMLDivElement | null>(null);
  useLayoutRowsMotion(
    () => navigationRows,
    () => workbenchLayout.value,
    "[data-sidebar-session-id], [data-layout-row]",
  );
  const showWorkspaces = $derived(
    Boolean(shell.repositories?.settled || shell.repositories?.list.length),
  );
  const multiHost = $derived(shell.hostSources.length > 1);
  const pinned = $derived(sessionPins.ordered(live));
  const pinnedItems = $derived(
    multiHost ? buildUnifiedPinnedItems(shell.hostSources) : undefined,
  );
  const records = $derived(
    shell.archived?.records.filter((record) => !pinnedIDs.has(record.id)) ?? [],
  );
  const pinnedIDs = $derived(new Set(pinned.map((session) => session.id)));
  const unpinned = $derived(
    live.filter((session) => !pinnedIDs.has(session.id)),
  );
  const plainUnpinnedItems = $derived(
    multiHost ? buildUnifiedPlainItems(shell.hostSources) : undefined,
  );
  const configs = $derived(
    featureContributions.entries.launch &&
      shell.launchConfigs?.state.status === "ready"
      ? shell.launchConfigs.state.configs
      : [],
  );
  const configIcons = $derived(
    new Map(configs.map((config) => [config.id, config.icon ?? ""])),
  );
  const setup = $derived(shell.setup.value);
  const archive = createSidebarArchiveActions({
    shell,
    hasWorkspace: () => Boolean(workspace),
    chat: () => chat,
  });
  let drawer = $state<HTMLElement | null>(null);
  let navigationViewport = $state<HTMLElement | null>(null);

  useSidebarScrollHandoff(
    () => (onclose ? drawer : null),
    () => navigationViewport,
  );

  function filterQueue(filter: QueueFilter) {
    shell.repositories?.select("all");
    workbenchLayout.queueView = "queue";
    workbenchLayout.queueFilter = filter;
    if (route.name !== "sessions") openPage("/");
  }
  function scope(next: string, worktreeId?: string, hostId?: string) {
    shell.selectHostScope(hostId ?? shell.activeHostId, next, worktreeId);
  }
  function startNewSession() {
    if (
      chat &&
      workspace &&
      queue &&
      featureAvailable("workspace.manage") &&
      shell.repositories
    ) {
      shell.repositories.select("all");
      workbenchLayout.queueFilter = "all";
      workbenchLayout.queueView = "composer";
      shellUi.drawerOpen = false;
      openPage("/");
      shellUi.requestQuickStartFocus("explicit");
      return;
    }
    shell.start();
  }
</script>

{#snippet workspaces()}
  <SidebarWorkspaceTree
    sessions={unpinned}
    {records}
    showScope={route.name === "sessions"}
    {current}
    {configIcons}
    onscope={scope}
    resuming={archive.resuming}
    onresume={archive.open}
    onarchive={archive.archiveDormant}
    onremove={archive.askRemove}
  />
{/snippet}

<nav
  bind:this={drawer}
  class="flex h-full min-h-0 flex-col"
  class:sidebar-drawer={Boolean(onclose)}
  aria-label={m.s1_navigation()}
>
  <SidebarHeader
    oncollapse={collapsible ? () => shellUi.setCollapsed(true) : undefined}
    {onclose}
    onhome={() => {
      workbenchLayout.attentionOnly = false;
      workbenchLayout.queueView = "composer";
      openPage("/");
    }}
    showSessionSwitcher={collapsible}
    controls={navigationId}
    byBranch={!queue}
    onGroupingChange={workspace
      ? (checked) => {
          workbenchLayout.value = checked ? "workspaces" : "queue";
        }
      : undefined}
  />
  <div class="sidebar-actions flex flex-col gap-1.5 pt-1">
    <!-- Enlarged text moves the icon buttons to a second line together. -->
    <div class="flex flex-wrap items-center justify-end gap-1.5">
      <Button
        variant="outline"
        size="sm-touch"
        class="min-w-fit flex-1"
        aria-current={route.name === "sessions" &&
        queue &&
        workbenchLayout.queueView === "composer" &&
        Boolean(chat) &&
        featureAvailable("workspace.manage")
          ? "page"
          : undefined}
        onclick={startNewSession}
      >
        <IconPlus aria-hidden="true" />{m.s1_new_session()}
      </Button>
      <div class="flex items-center gap-1.5">
        <QuickTerminalTrigger variant="outline" />
        {#if workspace && shell.repositories}
          <Button
            variant="outline"
            size="icon-touch"
            aria-label={m.s1_refresh_workspaces()}
            title={shell.repositories.refreshing
              ? m.s1_refreshing_workspaces()
              : m.s1_refresh_workspaces()}
            aria-busy={shell.repositories.refreshing}
            onclick={() => void shell.refreshAllRepositories(true)}
          >
            <IconRefresh
              class={shell.repositories.refreshing
                ? "animate-spin motion-reduce:animate-none"
                : ""}
              aria-hidden="true"
            />
          </Button>
        {/if}
      </div>
    </div>
  </div>
  <OfflineHostsNotice />
  {#if !workspace}
    <div class="px-2 pt-2">
      <Button
        variant="ghost"
        size="sm-touch"
        class="w-full"
        aria-current={route.name === "sessions" ? "page" : undefined}
        onclick={() => openPage("/")}>{m.s1_sessions()}</Button
      >
    </div>
  {/if}
  {#if notifications}<notifications.Inbox
      sessions={live}
      triggerLabel={workspace ? m.s8_queue_notifications() : undefined}
    />{/if}
  <ScrollArea
    bind:viewportRef={navigationViewport}
    type="hover"
    class="min-h-0 flex-1 [&_[data-slot=scroll-area-viewport]]:overscroll-contain [&_[data-slot=scroll-area-viewport]>div]:!block"
  >
    <div id={navigationId} class="px-2 py-2" bind:this={navigationRows}>
      {#if (pinnedItems ? pinnedItems.length : pinned.length) > 0 && !queue}
        <SidebarPinnedSessions
          sessions={pinned}
          items={pinnedItems}
          {current}
          activeHostId={shell.activeHostId}
          {configIcons}
          {multiHost}
          showLocation={false}
        />
      {/if}

      {#if archive.resumeError || sessionPins.error || sessionUnread.error}<p
          role="alert"
          class="surface-inset mb-2 border border-destructive/40 px-3 py-2 text-xs text-destructive"
        >
          {archive.resumeError || sessionPins.error || sessionUnread.error}
        </p>{/if}
      <div>
        {#if queue}
          <WorkbenchSidebarSessions
            loading={queueLoading}
            sessions={live}
            {records}
            {pinned}
            repositories={shell.repositories?.list ?? []}
            {configIcons}
            hostSources={multiHost ? shell.hostSources : undefined}
            activeHostId={shell.activeHostId}
            {current}
            allCurrent={route.name === "sessions" &&
              workbenchLayout.queueView === "queue" &&
              workbenchLayout.queueFilter === "all" &&
              (!shell.repositories?.choice ||
                shell.repositories.choice === "all")}
            unreadCurrent={route.name === "sessions" &&
              workbenchLayout.queueView === "queue" &&
              workbenchLayout.unreadOnly}
            attentionCurrent={route.name === "sessions" &&
              workbenchLayout.queueView === "queue" &&
              workbenchLayout.attentionOnly}
            onfilter={filterQueue}
            oncreate={(repositoryId, hostId) =>
              shell.start(
                repositoryId
                  ? { kind: "repository", repositoryId }
                  : { kind: "directory", cwd: "", workspace: null },
                hostId,
              )}
            onterminal={(repository, hostId) =>
              shell.quickTerminal.openAt(repository, undefined, hostId)}
            onopen={(session, hostId) => openHostSession(hostId, session)}
            onrename={(session, hostId) => shell.rename(session, hostId)}
            onclose={(session, hostId) => shell.close(session, hostId)}
            onarchive={archive.archiveDormant}
            onremove={archive.askRemove}
          />
        {:else if workspace && shell.repositories && !shell.sessions.loading && showWorkspaces}
          {@render workspaces()}
        {:else if !workspace || !shell.repositories}
          <ul class="space-y-0.5">
            {#if plainUnpinnedItems}
              {#each plainUnpinnedItems as item (item.key)}
                <SidebarSessionRow
                  session={item.session}
                  current={item.hostId === shell.activeHostId ? current : ""}
                  icon={item.icon}
                  host={item.host}
                  onopen={(session) => openHostSession(item.hostId, session)}
                  onrename={(session) => shell.rename(session, item.hostId)}
                  onclose={(session) => shell.close(session, item.hostId)}
                />
              {/each}
            {:else}
              {#each unpinned as session (session.id)}
                <SidebarSessionRow
                  {session}
                  {current}
                  icon={session.agent?.icon ??
                    configIcons.get(session.configId ?? "") ??
                    ""}
                  onopen={(item) => openHostSession(undefined, item)}
                  onrename={shell.rename}
                  onclose={shell.close}
                />
              {/each}
            {/if}
          </ul>
        {/if}
      </div>
    </div>
  </ScrollArea>
  <SidebarFooter
    connection={shell.sessions.connection}
    hostname={setup.hostname}
    setupSettled={shell.setup.settled}
    {reconnection}
    onaddrepository={workspace && shell.repositories
      ? shell.addRepository
      : undefined}
    canAddRepository={setup.gitReady && setup.registryReady}
    onforward={shell.forward}
  />
</nav>

<ConfirmDialog
  bind:open={archive.removeOpen}
  title={m.s1_delete_record_confirm_title({
    title: archive.removing ? archive.recordTitle(archive.removing.record) : "",
  })}
  onconfirm={() => void archive.confirmRemove()}
>
  {m.s1_delete_record_confirm_body()}
</ConfirmDialog>
{#if archive.rebuilding && workspace && chat}
  {@const { record, released } = archive.rebuilding}
  <LazyDialog
    load={chat.rebuild}
    label={m.s1_rebuild_worktree()}
    onclose={() => (archive.rebuilding = null)}
  >
    {#snippet children(page)}
      <page.default
        id={record.id}
        title={archive.recordTitle(record)}
        {released}
        onclose={() => (archive.rebuilding = null)}
        onrebuilt={archive.rebuilt}
      />
    {/snippet}
  </LazyDialog>
{/if}

<style>
  nav {
    --sidebar-gutter: 8px;
  }

  .sidebar-actions {
    padding-inline: var(--sidebar-gutter);
  }

  /* Short drawers need one scroller for both the header and its navigation. */
  @media (width < 40rem) and (height <= 600px) {
    .sidebar-drawer {
      overflow-y: auto;
      overscroll-behavior: contain;
    }

    .sidebar-drawer > :global([data-slot="scroll-area"]) {
      flex: none;
    }

    .sidebar-drawer
      > :global([data-slot="scroll-area"] [data-slot="scroll-area-viewport"]) {
      height: auto;
    }
  }
</style>
