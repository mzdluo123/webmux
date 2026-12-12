<script lang="ts">
  import { ListButton } from "$lib/components/ui/list-button";
  import type { HostSummary, SessionInfo } from "../../contracts/schemas";
  import {
    rowStatusLabels,
    rowStatus,
    sessionRowLabel,
    sessionRowTitle,
  } from "../../domains/sessions/session-status";
  import { sessionUnread } from "../../domains/sessions/session-unread.svelte";
  import LaunchConfigIcon from "../settings/LaunchConfigIcon.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import RowStatus from "../shared/RowStatus.svelte";
  import SidebarSessionName from "./SidebarSessionName.svelte";
  import SidebarSessionMenu from "./SidebarSessionMenu.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    session,
    current,
    icon,
    host,
    pinned = false,
    location,
    locationIsBranch = false,
    compact = false,
    onopen,
    onrename,
    onclose,
    onarchive,
    onremove,
    onmenuopen,
  }: {
    session: SessionInfo;
    current: string;
    icon: string;
    /** Optional host metadata shown as an OS/distro mark in multi-host mode. */
    host?: HostSummary;
    pinned?: boolean;
    location?: string;
    locationIsBranch?: boolean;
    compact?: boolean;
    onopen: (session: SessionInfo) => void;
    onrename: (session: SessionInfo) => void;
    onclose: (session: SessionInfo) => void;
    /** Only supplied for a session that resumes on open. */
    onarchive?: () => void;
    /** Only supplied for a session that resumes on open. */
    onremove?: () => void;
    onmenuopen?: (open: boolean) => void;
  } = $props();
  const locationId = $props.id();
  const dormant = $derived(onremove !== undefined);
  const unread = $derived(!dormant && sessionUnread.isVisuallyUnread(session));
  const title = $derived(
    dormant ? session.title || session.agent?.name || "" : session.title,
  );
  const label = $derived(
    dormant
      ? m.s3_session_row_label({ title, status: rowStatusLabels.dormant })
      : sessionRowLabel(session),
  );
  let showFullLabel = $state(false);

  function onLabelHover(event: PointerEvent & { currentTarget: HTMLElement }) {
    showFullLabel = Array.from(
      event.currentTarget.querySelectorAll<HTMLElement>(
        "[data-sidebar-session-text]",
      ),
    ).some((label) => label.scrollWidth > label.clientWidth);
  }
</script>

<li
  class="group/row relative"
  data-sidebar-session-id={session.id}
  data-unread={unread ? "true" : undefined}
>
  <ListButton
    variant={compact ? "navigation-compact-action" : "navigation-action"}
    aria-current={session.id === current ? "page" : undefined}
    aria-label={pinned ? m.s1_pinned_prefix({ label }) : label}
    title={dormant
      ? [label, location].filter(Boolean).join("\n")
      : locationIsBranch
        ? showFullLabel
          ? [title, location].join("\n")
          : undefined
        : sessionRowTitle(session)}
    onpointerenter={locationIsBranch ? onLabelHover : undefined}
    onpointerleave={locationIsBranch
      ? () => (showFullLabel = false)
      : undefined}
    aria-describedby={location ? locationId : undefined}
    data-allow-wrap={location ? true : undefined}
    onclick={() => onopen(session)}
  >
    <span class="relative inline-flex shrink-0">
      <LaunchConfigIcon {icon} size={compact ? "xs" : "sm"} />
      {#if unread}<span
          class="pointer-events-none absolute -top-0.5 -right-0.5 size-2 rounded-full bg-info ring-2 ring-sidebar"
          aria-hidden="true"
        ></span>{/if}
    </span>
    {#if host}
      <HostPlatformIcon
        platform={host.platform}
        distro={host.distro}
        name={host.name}
        size="xs"
        class="text-muted-foreground"
        title={host.name}
      />
    {/if}
    <SidebarSessionName
      {title}
      {location}
      {locationId}
      {locationIsBranch}
      {unread}
    />
    <RowStatus status={dormant ? "dormant" : rowStatus(session)} />
  </ListButton>
  <SidebarSessionMenu
    label={pinned ? m.s1_pinned_prefix({ label: title }) : title}
    target={onremove
      ? {
          kind: "archived",
          onresume: () => onopen(session),
          onarchive,
          onremove,
        }
      : { kind: "live", session, onrename, onclose }}
    {onmenuopen}
  />
</li>
