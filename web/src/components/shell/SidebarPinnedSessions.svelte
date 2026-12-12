<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type {
    HostSummary,
    Repository,
    SessionInfo,
  } from "../../contracts/schemas";
  import { queueLocation } from "../../domains/workspace/session-queue";
  import {
    getShell,
    openHostSession,
    openSession,
  } from "../../hooks/shared/shell.svelte";
  import SidebarSessionRow from "./SidebarSessionRow.svelte";

  export interface PinnedSessionItem {
    readonly key: string;
    readonly hostId: string;
    readonly host?: HostSummary;
    readonly session: SessionInfo;
    readonly icon: string;
    readonly repositories: readonly Repository[];
  }

  let {
    sessions,
    items,
    current,
    activeHostId,
    configIcons,
    showLocation,
    multiHost = false,
  }: {
    sessions: readonly SessionInfo[];
    items?: readonly PinnedSessionItem[];
    current: string;
    activeHostId?: string;
    configIcons: ReadonlyMap<string, string>;
    showLocation: boolean;
    multiHost?: boolean;
  } = $props();
  const shell = getShell();

  const entries = $derived<readonly PinnedSessionItem[]>(
    items ??
      sessions.map((session) => ({
        key: session.id,
        hostId: activeHostId ?? "",
        session,
        icon:
          session.agent?.icon ?? configIcons.get(session.configId ?? "") ?? "",
        repositories: shell.repositories?.list ?? [],
      })),
  );
</script>

<section class="mb-3 border-b pb-3" aria-label={m.s1_pinned_sessions()}>
  <h2 class="px-3 pb-1 text-xs text-muted-foreground">{m.s1_pinned()}</h2>
  <ul class="space-y-0.5">
    {#each entries as item (item.key)}
      {@const isCurrent =
        !activeHostId || !item.hostId || item.hostId === activeHostId
          ? current
          : ""}
      <SidebarSessionRow
        session={item.session}
        current={isCurrent}
        icon={item.icon}
        host={multiHost ? item.host : undefined}
        pinned
        location={showLocation
          ? queueLocation(item.session, item.repositories)
          : undefined}
        onopen={(session) =>
          item.hostId
            ? openHostSession(item.hostId, session)
            : openSession(session)}
        onrename={(session) => shell.rename(session, item.hostId || undefined)}
        onclose={(session) => shell.close(session, item.hostId || undefined)}
      />
    {/each}
  </ul>
</section>
