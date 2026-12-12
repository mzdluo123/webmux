<script lang="ts">
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import type { HostSummary } from "../../contracts/schemas";
  import HostPlatformIcon from "./HostPlatformIcon.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    hosts,
    value,
    size = "form",
    disabled = false,
    label = m.host_target_label(),
    onchange,
  }: {
    hosts: readonly HostSummary[];
    value: string;
    size?: "form" | "navigation" | "header";
    disabled?: boolean;
    label?: string;
    onchange: (hostId: string) => void;
  } = $props();
</script>

{#if hosts.length > 1}
  <SegmentedControl
    {size}
    wrap={hosts.length > 2}
    {value}
    {disabled}
    aria-label={label}
    onValueChange={(next) => {
      if (next && next !== value) onchange(next);
    }}
  >
    {#each hosts as host (host.id)}
      <SegmentedControlItem
        value={host.id}
        disabled={!host.online}
        title={host.online
          ? host.name
          : `${host.name} · ${m.host_status_offline()}`}
      >
        <HostPlatformIcon
          platform={host.platform}
          distro={host.distro}
          name={host.name}
          size="sm"
        />
        <span class="min-w-0 truncate">{host.name}</span>
        {#if !host.online}
          <span class="status-dot status-idle shrink-0" aria-hidden="true"
          ></span>
        {/if}
      </SegmentedControlItem>
    {/each}
  </SegmentedControl>
{/if}
