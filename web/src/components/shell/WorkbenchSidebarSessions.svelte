<script lang="ts">
  import IconChevronRight from "~icons/tabler/chevron-right";
  import IconPlus from "~icons/tabler/plus";
  import { Button } from "$lib/components/ui/button";
  import * as Collapsible from "$lib/components/ui/collapsible";
  import { ListButton } from "$lib/components/ui/list-button";
  import { Skeleton } from "$lib/components/ui/skeleton";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    ArchivedSession,
    HostSummary,
    Repository,
    SessionInfo,
  } from "../../contracts/schemas";
  import {
    openWorktree,
    quickTerminalBlocked,
  } from "../../domains/sessions/quick-terminal";
  import { resumesOnOpen } from "../../domains/sessions/archived";
  import {
    queueGroup,
    queueWorkspaceLocation,
    sessionsByPin,
  } from "../../domains/workspace/session-queue";
  import {
    workbenchLayout,
    type QueueFilter,
  } from "../../domains/workspace/workbench-layout.svelte";
  import { sessionUnread } from "../../domains/sessions/session-unread.svelte";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import TerminalButton from "../shared/TerminalButton.svelte";
  import SidebarSessionRow from "./SidebarSessionRow.svelte";
  import SidebarProjectAvatar from "./SidebarProjectAvatar.svelte";

  interface ProjectGroup {
    key: string;
    id: string;
    name: string;
    hostId?: string;
    host?: HostSummary;
    baseUrl?: string | null;
    repository?: Repository;
    configIcons: ReadonlyMap<string, string>;
    pinnedIds: ReadonlySet<string>;
    dormant: ReadonlyMap<string, ArchivedSession>;
    sessions: SessionInfo[];
  }

  let {
    sessions,
    records,
    pinned,
    repositories,
    configIcons,
    hostSources,
    activeHostId,
    current,
    loading,
    allCurrent,
    unreadCurrent = false,
    attentionCurrent,
    onfilter,
    oncreate,
    onterminal,
    onopen,
    onrename,
    onclose,
    onarchive,
    onremove,
  }: {
    sessions: readonly SessionInfo[];
    records: readonly ArchivedSession[];
    pinned: readonly SessionInfo[];
    repositories: readonly Repository[];
    configIcons: ReadonlyMap<string, string>;
    hostSources?: readonly HostSidebarSource[];
    activeHostId?: string;
    current: string;
    loading: boolean;
    allCurrent: boolean;
    unreadCurrent?: boolean;
    attentionCurrent: boolean;
    onfilter: (filter: QueueFilter) => void;
    oncreate: (repositoryId?: string, hostId?: string) => void;
    onterminal: (repository: Repository, hostId?: string) => void;
    onopen: (session: SessionInfo, hostId?: string) => void;
    onrename: (session: SessionInfo, hostId?: string) => void;
    onclose: (session: SessionInfo, hostId?: string) => void;
    onarchive?: (record: ArchivedSession, hostId?: string) => void;
    onremove: (record: ArchivedSession, hostId?: string) => void;
  } = $props();

  const multiHost = $derived(Boolean(hostSources && hostSources.length > 1));
  const queueFilter = $derived(workbenchLayout.queueFilter);
  const filtered = $derived(queueFilter !== "all");
  let menuSessionKey = $state<string | null>(null);

  const normalizedHosts = $derived.by(() => {
    if (hostSources && hostSources.length > 1) {
      return hostSources.map((source) => {
        const live = source.sessions.filter(
          (session) => session.state === "active",
        );
        const liveById = new Map(live.map((s) => [s.id, s]));
        const hostPinned = source.sessionPins
          .map((id) => liveById.get(id))
          .filter((item): item is SessionInfo => Boolean(item));
        const hostPinnedIds = new Set(hostPinned.map((s) => s.id));
        const liveIds = new Set(live.map((s) => s.id));
        const dormant = new Map(
          source.archived
            .filter(
              (record) =>
                !hostPinnedIds.has(record.id) &&
                resumesOnOpen(record) &&
                !liveIds.has(record.id),
            )
            .map((record) => [record.id, record]),
        );
        return {
          hostId: source.host.id,
          host: source.host,
          baseUrl: source.baseUrl,
          sessions: live,
          repositories: source.repositories,
          pinned: hostPinned,
          pinnedIds: hostPinnedIds,
          dormant,
          configIcons: source.configIcons,
        };
      });
    }
    const pinnedIds = new Set(pinned.map((session) => session.id));
    const liveIds = new Set(sessions.map((session) => session.id));
    const dormant = new Map(
      records
        .filter((record) => resumesOnOpen(record) && !liveIds.has(record.id))
        .map((record) => [record.id, record]),
    );
    return [
      {
        hostId: activeHostId,
        host: hostSources?.[0]?.host,
        baseUrl: hostSources?.[0]?.baseUrl ?? null,
        sessions,
        repositories,
        pinned,
        pinnedIds,
        dormant,
        configIcons,
      },
    ];
  });

  const pendingCount = $derived.by(() => {
    let total = 0;
    for (const h of normalizedHosts) {
      for (const s of h.sessions) {
        if (queueGroup(s) === "attention") total++;
      }
    }
    return total;
  });

  const unreadCount = $derived.by(() => {
    let total = 0;
    for (const h of normalizedHosts) {
      for (const s of h.sessions) {
        if (sessionUnread.isVisuallyUnread(s)) total++;
      }
    }
    return total;
  });

  const groups = $derived.by<ProjectGroup[]>(() => {
    const repoGroups: ProjectGroup[] = [];
    const directGroups: ProjectGroup[] = [];
    for (const h of normalizedHosts) {
      const visible =
        queueFilter === "all"
          ? [...h.sessions, ...h.dormant.values()]
          : (() => {
              const base =
                queueFilter === "unread"
                  ? h.sessions.filter((s) => sessionUnread.isVisuallyUnread(s))
                  : h.sessions.filter((s) => queueGroup(s) === "attention");
              const held = h.sessions.find(
                (s) =>
                  (multiHost ? `${h.hostId}:${s.id}` : s.id) === menuSessionKey,
              );
              return held && !base.includes(held) ? [...base, held] : base;
            })();
      const byRepository = new Map<string, ProjectGroup>(
        h.repositories.map((repository) => [
          repository.id,
          {
            key: multiHost ? `${h.hostId}:${repository.id}` : repository.id,
            id: repository.id,
            name: repository.name,
            hostId: h.hostId,
            host: h.host,
            baseUrl: h.baseUrl,
            repository,
            configIcons: h.configIcons,
            pinnedIds: h.pinnedIds,
            dormant: h.dormant,
            sessions: [],
          },
        ]),
      );
      const direct: ProjectGroup = {
        key: multiHost ? `${h.hostId}:direct` : "direct",
        id: "direct",
        name: m.s3_scope_direct_sessions(),
        hostId: h.hostId,
        host: h.host,
        baseUrl: h.baseUrl,
        repository: undefined,
        configIcons: h.configIcons,
        pinnedIds: h.pinnedIds,
        dormant: h.dormant,
        sessions: [],
      };
      for (const session of sessionsByPin(visible, h.pinned)) {
        const group =
          byRepository.get(session.workspace?.repositoryId ?? "") ?? direct;
        group.sessions.push(session);
      }
      for (const group of byRepository.values()) {
        if (group.sessions.length > 0) repoGroups.push(group);
      }
      if (direct.sessions.length > 0) directGroups.push(direct);
    }
    return [...repoGroups, ...directGroups];
  });

  let navigation = $state<HTMLDivElement | null>(null);
  let unreadFilter = $state<HTMLElement | null>(null);
  let attentionFilter = $state<HTMLElement | null>(null);
  $effect.pre(() => {
    if (!filtered) return;
    const matchingProjects = groups;
    const focused = document.activeElement;
    if (!focused || !navigation?.contains(focused)) return;
    const sessionId = focused
      .closest("[data-sidebar-session-id]")
      ?.getAttribute("data-sidebar-session-id");
    const projectId = focused
      .closest("[data-sidebar-project-id]")
      ?.getAttribute("data-sidebar-project-id");
    const hasSession =
      !sessionId ||
      matchingProjects.some((group) =>
        group.sessions.some((session) => session.id === sessionId),
      );
    const hasProject =
      !projectId || matchingProjects.some((group) => group.key === projectId);
    if (!hasSession || !hasProject) {
      (queueFilter === "unread" ? unreadFilter : attentionFilter)?.focus();
    }
  });
</script>

<div class="space-y-3" bind:this={navigation}>
  <SegmentedControl
    size="navigation"
    aria-label={m.s8_sidebar_session_filter()}
    value={attentionCurrent
      ? "attention"
      : unreadCurrent
        ? "unread"
        : allCurrent
          ? "all"
          : ""}
    onValueChange={(value) => {
      if (value === "all" || value === "unread" || value === "attention")
        onfilter(value);
    }}
  >
    <SegmentedControlItem value="all">{m.s3_filter_all()}</SegmentedControlItem>
    <SegmentedControlItem value="attention" bind:ref={attentionFilter}>
      <span class="min-w-0 wrap-anywhere">{m.s8_sidebar_attention()}</span>
      {#if !loading && pendingCount}
        <span class="shrink-0 font-mono tabular-nums">{pendingCount}</span>
      {/if}
    </SegmentedControlItem>
    <SegmentedControlItem value="unread" bind:ref={unreadFilter}>
      <span class="min-w-0 wrap-anywhere">{m.session_filter_unread()}</span>
      {#if !loading && unreadCount}
        <span class="shrink-0 font-mono tabular-nums">{unreadCount}</span>
      {/if}
    </SegmentedControlItem>
  </SegmentedControl>
  {#if loading}
    <div
      role="status"
      aria-label={m.s1_loading_sessions_aria()}
      class="space-y-3 px-2"
    >
      {#each [0, 1] as project (project)}
        <div class="space-y-2">
          <Skeleton class="h-7 w-3/4" />
          <Skeleton class="ms-3 h-10 w-4/5" />
          <Skeleton class="ms-3 h-10 w-2/3" />
        </div>
      {/each}
    </div>
  {:else if filtered && !groups.length}
    <p class="px-2 py-2 text-xs text-body" role="status">
      {queueFilter === "unread"
        ? m.session_queue_empty_unread()
        : m.s8_queue_empty_attention()}
    </p>
  {/if}
  {#each loading ? [] : groups as group (group.key)}
    {@const open = workbenchLayout.isProjectOpen(group.key, multiHost)}
    {@const repositoryId = group.id === "direct" ? undefined : group.id}
    {@const hostLabel = multiHost && group.host ? group.host.name : ""}
    {@const sectionLabel = hostLabel
      ? `${group.name} · ${hostLabel}`
      : group.name}
    {@const createLabel = repositoryId
      ? m.s8_sidebar_create_session({ project: sectionLabel })
      : hostLabel
        ? `${m.s8_sidebar_create_direct_session()} · ${hostLabel}`
        : m.s8_sidebar_create_direct_session()}
    <section
      aria-label={sectionLabel}
      data-sidebar-project-id={group.key}
      data-host-id={multiHost ? group.hostId : undefined}
    >
      <Collapsible.MotionRoot
        {open}
        onOpenChange={(next) =>
          workbenchLayout.setProjectOpen(group.key, next, multiHost)}
      >
        {#snippet header()}
          <div
            class="flex items-center gap-1"
            data-layout-row={repositoryId
              ? multiHost
                ? `h:${group.hostId}:r:${repositoryId}`
                : `r:${repositoryId}`
              : multiHost
                ? `h:${group.hostId}:direct`
                : "direct"}
          >
            <h2 class="min-w-0 flex-1">
              <Collapsible.Trigger>
                {#snippet child({ props })}
                  <ListButton {...props} variant="section-header">
                    <SidebarProjectAvatar
                      name={group.name}
                      {repositoryId}
                      baseUrl={group.baseUrl}
                    />
                    {#if multiHost && group.host}
                      <HostPlatformIcon
                        platform={group.host.platform}
                        distro={group.host.distro}
                        name={group.host.name}
                        size="sm"
                        class="text-body"
                        title={group.host.name}
                      />
                    {/if}
                    <span class="min-w-0 flex-1 truncate" title={sectionLabel}
                      >{group.name}</span
                    >
                    <span class="font-mono font-normal tabular-nums"
                      >{group.sessions.length}</span
                    >
                    <IconChevronRight
                      class={[
                        "size-3.5 shrink-0 motion-safe:transition-transform",
                        open && "rotate-90",
                      ]}
                      aria-hidden="true"
                    />
                  </ListButton>
                {/snippet}
              </Collapsible.Trigger>
            </h2>
            {#if group.repository}
              {@const repository = group.repository}
              {@const target = openWorktree(repository)}
              <TerminalButton
                variant="quiet"
                size="icon-touch-sm"
                label={m.quick_terminal_open_in({ project: sectionLabel })}
                hint={target.kind === "blocked"
                  ? quickTerminalBlocked(target)
                  : undefined}
                disabled={target.kind === "blocked"}
                onclick={() => onterminal(repository, group.hostId)}
              />
            {/if}
            <Button
              variant="quiet"
              size="icon-touch-sm"
              aria-label={createLabel}
              title={createLabel}
              onclick={() => oncreate(repositoryId, group.hostId)}
            >
              <IconPlus aria-hidden="true" />
            </Button>
          </div>
        {/snippet}
        <ul class="ms-3 mt-1 space-y-1" aria-label={sectionLabel}>
          {#each group.sessions as session (multiHost ? `${group.hostId}:${session.id}` : session.id)}
            {@const location = queueWorkspaceLocation(
              session,
              group.repository,
            )}
            {@const record = group.dormant.get(session.id)}
            {@const rowKey = multiHost
              ? `${group.hostId}:${session.id}`
              : session.id}
            {@const isCurrentHost =
              !multiHost || !activeHostId || group.hostId === activeHostId}
            <SidebarSessionRow
              {session}
              current={isCurrentHost ? current : ""}
              location={location.text}
              locationIsBranch={location.branch}
              icon={session.agent?.icon ??
                group.configIcons.get(session.configId ?? "") ??
                ""}
              pinned={group.pinnedIds.has(session.id)}
              compact
              onopen={(item) => onopen(item, group.hostId)}
              onrename={(item) => onrename(item, group.hostId)}
              onclose={(item) => onclose(item, group.hostId)}
              onarchive={record && onarchive
                ? () => onarchive(record, group.hostId)
                : undefined}
              onremove={record
                ? () => onremove(record, group.hostId)
                : undefined}
              onmenuopen={(isOpen) => {
                if (isOpen) menuSessionKey = rowKey;
                else if (menuSessionKey === rowKey) menuSessionKey = null;
              }}
            />
          {/each}
        </ul>
      </Collapsible.MotionRoot>
    </section>
  {/each}
</div>
