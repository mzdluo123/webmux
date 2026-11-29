<script lang="ts">
  import IconGitBranch from "~icons/tabler/git-branch";

  let {
    title,
    location,
    locationId,
    locationIsBranch = false,
    archived = false,
    unread = false,
  }: {
    title: string;
    location?: string;
    locationId?: string;
    locationIsBranch?: boolean;
    archived?: boolean;
    unread?: boolean;
  } = $props();
</script>

{#if location}
  <span class="min-w-0 flex-1">
    <span class="flex min-w-0 items-center gap-1.5">
      {#if unread}<span
          class="size-1.5 shrink-0 rounded-full bg-info"
          aria-hidden="true"
        ></span>{/if}
      <span
        data-sidebar-session-text
        class={[
          "block min-w-0 truncate",
          unread && "font-semibold",
          archived && "text-muted-foreground",
        ]}>{title}</span
      >
    </span>
    <span
      class={[
        "text-xs font-normal text-muted-foreground",
        locationIsBranch ? "flex min-w-0 items-center gap-1" : "block truncate",
      ]}
      data-slot="sidebar-session-location"
      id={locationId}
    >
      {#if locationIsBranch}
        <IconGitBranch class="size-3 shrink-0" aria-hidden="true" />
      {/if}
      <span
        data-sidebar-session-text
        class="min-w-0 truncate"
        title={locationIsBranch ? undefined : location}>{location}</span
      >
    </span>
  </span>
{:else}
  <span class="flex min-w-0 flex-1 items-center gap-1.5">
    {#if unread}<span
        class="size-1.5 shrink-0 rounded-full bg-info"
        aria-hidden="true"
      ></span>{/if}
    <span
      class={[
        "min-w-0 truncate",
        unread && "font-semibold",
        archived && "text-muted-foreground",
      ]}>{title}</span
    >
  </span>
{/if}
