<script lang="ts">
  import type { HostSummary } from "../../contracts/schemas";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import HostOfflineActions from "./HostOfflineActions.svelte";
  import HostPlatformIcon from "./HostPlatformIcon.svelte";
  import HostStatusDetails from "./HostStatusDetails.svelte";
  import AgentQuotaDetails from "./AgentQuotaDetails.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    hosts,
    sources,
    p2p,
    onrefreshquotas,
  }: {
    hosts: readonly HostSummary[];
    sources: readonly HostSidebarSource[];
    p2p: HostP2PState;
    onrefreshquotas: () => void;
  } = $props();

  const sourceById = $derived(
    new Map(sources.map((source) => [source.host.id, source])),
  );
</script>

<div class="space-y-3">
  {#each hosts as host, index (host.id)}
    {@const source = sourceById.get(host.id)}
    <section
      class={index > 0 ? "space-y-2 border-t pt-3" : "space-y-2"}
      aria-label={host.name}
    >
      <div class="flex items-center gap-2 text-xs font-medium">
        <HostPlatformIcon
          platform={host.platform}
          distro={host.distro}
          name={host.name}
          size="sm"
          class="text-muted-foreground"
        />
        <span class="min-w-0 flex-1 truncate">{host.name}</span>
        {#if host.online}
          <span class="status-dot status-running shrink-0" aria-hidden="true"
          ></span>
          <span class="shrink-0 font-normal text-muted-foreground"
            >{m.host_status_online()}</span
          >
        {:else}
          <HostOfflineActions name={host.name} />
        {/if}
      </div>
      {#if host.online && source}
        <HostStatusDetails
          connection={source.connection}
          hostname={source.setup?.hostname || host.name}
          health={source.health}
          latency={source.latency}
          measuring={source.measuring}
          p2p={source.isActive
            ? p2p
            : {
                mode: "ws",
                p2pRttMs: null,
                candidateType: "",
                ipFamily: "",
                streams: [],
              }}
        />
        {#if source.quotaReport || source.quotaLoading || source.quotaError}
          <AgentQuotaDetails
            quotas={{
              report: source.quotaReport,
              loading: source.quotaLoading,
              refreshing: source.quotaRefreshing,
              error: source.quotaError,
              load: async () => onrefreshquotas(),
              dispose: () => undefined,
            }}
          />
        {/if}
      {:else if !host.online && host.error}
        <p class="text-xs text-muted-foreground">{host.error}</p>
      {/if}
    </section>
  {/each}
</div>
