<script lang="ts">
  import { hostCatalog } from "../../hooks/shared/hosts.svelte";
  import HostOfflineActions from "../shared/HostOfflineActions.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";

  const offlineHosts = $derived(hostCatalog.offlineHosts);
</script>

{#if offlineHosts.length > 0}
  <div class="offline-hosts space-y-1 pt-1.5" role="status">
    {#each offlineHosts as host (host.id)}
      <div
        class="flex items-center gap-1.5 rounded-md border border-border/70 bg-muted/40 px-2 py-1 text-xs text-muted-foreground"
        data-offline-host={host.id}
      >
        <HostPlatformIcon
          platform={host.platform}
          distro={host.distro}
          name={host.name}
          size="xs"
        />
        <span
          class="min-w-0 flex-1 truncate text-foreground/80"
          title={host.name}>{host.name}</span
        >
        <HostOfflineActions name={host.name} />
      </div>
    {/each}
  </div>
{/if}

<style>
  .offline-hosts {
    padding-inline: var(--sidebar-gutter);
  }
</style>
