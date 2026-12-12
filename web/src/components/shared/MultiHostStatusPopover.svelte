<script lang="ts">
  import { onMount } from "svelte";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import type { AgentQuotaEntry, HostSummary } from "../../contracts/schemas";
  import { hostStrain } from "../../domains/sessions/host-health";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import AgentQuotaCard from "./AgentQuotaCard.svelte";
  import AgentQuotaSection from "./AgentQuotaSection.svelte";
  import HostConnectionRows from "./HostConnectionRows.svelte";
  import HostMetricsList from "./HostMetricsList.svelte";
  import HostOfflineActions from "./HostOfflineActions.svelte";
  import HostPlatformIcon from "./HostPlatformIcon.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    connection,
    hosts,
    sources,
    p2p,
    onrefreshquotas,
  }: {
    connection: Connection;
    hosts: readonly HostSummary[];
    sources: readonly HostSidebarSource[];
    p2p: HostP2PState;
    onrefreshquotas: () => void;
  } = $props();

  let now = $state(Date.now());
  let quotaFilter = $state("all");

  onMount(() => {
    const timer = setInterval(() => {
      now = Date.now();
    }, 30_000);
    return () => clearInterval(timer);
  });

  const sourceById = $derived(
    new Map(sources.map((source) => [source.host.id, source])),
  );

  const onlineCount = $derived(hosts.filter((host) => host.online).length);
  const offlineCount = $derived(hosts.length - onlineCount);
  const summaryText = $derived(
    offlineCount > 0
      ? m.host_footer_offline_summary({
          online: String(onlineCount),
          total: String(hosts.length),
          offline: String(offlineCount),
        })
      : m.host_footer_summary({
          online: String(onlineCount),
          total: String(hosts.length),
        }),
  );

  function effectiveHostLatency(
    host: HostSummary,
    source: HostSidebarSource,
  ): number | null {
    if (host.local && p2p.mode === "p2p" && p2p.p2pRttMs !== null) {
      return p2p.p2pRttMs;
    }
    return source.latency;
  }

  function distinctHostname(
    host: HostSummary,
    source: HostSidebarSource,
  ): string {
    const raw = source.setup?.hostname?.trim() ?? "";
    if (!raw || raw === host.name) return "";
    return raw;
  }

  interface HostQuotaRow {
    readonly host: HostSummary;
    readonly source: HostSidebarSource;
    readonly agents: readonly AgentQuotaEntry[];
  }

  const quotaRows = $derived.by<HostQuotaRow[]>(() => {
    const rows: HostQuotaRow[] = [];
    for (const host of hosts) {
      if (!host.online) continue;
      const source = sourceById.get(host.id);
      if (!source) continue;
      const hasQuotaState = Boolean(
        source.quotaReport ||
        source.quotaLoading ||
        source.quotaRefreshing ||
        source.quotaError,
      );
      if (!hasQuotaState) continue;
      const agents = (source.quotaReport?.agents ?? []).filter(
        (agent) => agent.status === "available" && agent.windows.length > 0,
      );
      rows.push({ host, source, agents });
    }
    return rows;
  });

  const showQuotaSection = $derived(quotaRows.length > 0);
  const anyQuotaBusy = $derived(
    quotaRows.some(
      (row) => row.source.quotaLoading || row.source.quotaRefreshing,
    ),
  );
  const anyQuotaInitialLoading = $derived(
    quotaRows.some((row) => row.source.quotaLoading && !row.source.quotaReport),
  );

  const filterableQuotaHosts = $derived(
    quotaRows
      .filter((row) => row.agents.length > 0 || Boolean(row.source.quotaError))
      .map((row) => row.host),
  );
  const activeQuotaFilter = $derived(
    quotaFilter === "all" ||
      filterableQuotaHosts.some((host) => host.id === quotaFilter)
      ? quotaFilter
      : "all",
  );

  const visibleQuotaCards = $derived.by(() => {
    const items: Array<{
      readonly key: string;
      readonly host: HostSummary;
      readonly agent: AgentQuotaEntry;
    }> = [];
    for (const row of quotaRows) {
      if (activeQuotaFilter !== "all" && row.host.id !== activeQuotaFilter) {
        continue;
      }
      for (const agent of row.agents) {
        items.push({
          key: `${row.host.id}:${agent.id}`,
          host: row.host,
          agent,
        });
      }
    }
    return items;
  });

  const visibleQuotaErrors = $derived(
    quotaRows.filter(
      (row) =>
        Boolean(row.source.quotaError) &&
        row.agents.length === 0 &&
        (activeQuotaFilter === "all" || row.host.id === activeQuotaFilter),
    ),
  );
</script>

<div class="space-y-3">
  <Popover.Header>
    <Popover.Title>{m.s1_host_status()}</Popover.Title>
    <Popover.Description>{summaryText}</Popover.Description>
  </Popover.Header>

  <dl
    class="grid grid-cols-1 gap-x-4 gap-y-1.5 text-xs @min-[12rem]/host-status:grid-cols-[auto_minmax(0,1fr)]"
  >
    <HostConnectionRows {connection} {p2p} />
  </dl>

  {#each hosts as host (host.id)}
    {@const source = sourceById.get(host.id)}
    {@const strain =
      host.online && source
        ? hostStrain(effectiveHostLatency(host, source), source.health)
        : ""}
    {@const extraHostname = source ? distinctHostname(host, source) : ""}
    <section
      class="space-y-2 border-t pt-3"
      aria-label={host.name}
      data-multi-host-section={host.id}
    >
      <div class="flex items-center gap-2 text-xs">
        <HostPlatformIcon
          platform={host.platform}
          distro={host.distro}
          name={host.name}
          size="sm"
          class="text-muted-foreground"
        />
        <span
          class="min-w-0 flex-1 truncate font-medium text-foreground"
          title={host.name}>{host.name}</span
        >
        {#if host.local}
          <Badge variant="outline">{m.host_primary_badge()}</Badge>
        {/if}
        {#if host.online}
          <span
            class={`status-dot shrink-0 ${strain ? "status-waiting" : "status-running"}`}
            aria-hidden="true"
          ></span>
          <span
            class={strain
              ? "shrink-0 font-normal text-warning"
              : "shrink-0 font-normal text-muted-foreground"}
            >{strain || m.host_status_online()}</span
          >
        {:else}
          <HostOfflineActions name={host.name} />
        {/if}
      </div>
      {#if host.online && source}
        <HostMetricsList
          connection={source.connection}
          hostname={extraHostname}
          showHostname={Boolean(extraHostname)}
          health={source.health}
          latency={source.latency}
          measuring={source.measuring}
          sessionCount={host.sessionCount}
          p2p={host.local ? p2p : undefined}
        />
      {:else if !host.online}
        <p class="text-xs text-muted-foreground">
          {host.error || m.host_offline_description()}
        </p>
      {/if}
    </section>
  {/each}

  {#if showQuotaSection}
    <AgentQuotaSection busy={anyQuotaBusy} onrefresh={onrefreshquotas}>
      {#if filterableQuotaHosts.length > 1}
        <SegmentedControl
          size="default"
          wrap
          value={activeQuotaFilter}
          onValueChange={(next) => {
            if (next) quotaFilter = next;
          }}
          aria-label={m.host_quota_filter_label()}
        >
          <SegmentedControlItem value="all">
            <span>{m.host_status_all_hosts()}</span>
          </SegmentedControlItem>
          {#each filterableQuotaHosts as host (host.id)}
            <SegmentedControlItem value={host.id}>
              <HostPlatformIcon
                platform={host.platform}
                distro={host.distro}
                name={host.name}
                size="xs"
              />
              <span class="max-w-28 truncate">{host.name}</span>
            </SegmentedControlItem>
          {/each}
        </SegmentedControl>
      {/if}

      {#if anyQuotaInitialLoading && visibleQuotaCards.length === 0 && visibleQuotaErrors.length === 0}
        <p class="text-muted-foreground">{m.quota_loading()}</p>
      {:else if visibleQuotaCards.length === 0 && visibleQuotaErrors.length === 0}
        <p class="text-muted-foreground">{m.quota_empty()}</p>
      {:else}
        {#if visibleQuotaCards.length > 0}
          <div class="space-y-3">
            {#each visibleQuotaCards as item (item.key)}
              <AgentQuotaCard
                agent={item.agent}
                {now}
                host={activeQuotaFilter === "all"
                  ? {
                      id: item.host.id,
                      name: item.host.name,
                      platform: item.host.platform,
                      distro: item.host.distro,
                    }
                  : undefined}
              />
            {/each}
          </div>
        {/if}
        {#if visibleQuotaErrors.length > 0}
          <div class="space-y-2">
            {#each visibleQuotaErrors as row (row.host.id)}
              <div class="flex items-center justify-between gap-2">
                <p class="min-w-0 text-muted-foreground">
                  {m.host_quota_error_for({ host: row.host.name })}
                </p>
                <Button
                  variant="outline"
                  size="xs"
                  disabled={anyQuotaBusy}
                  onclick={onrefreshquotas}
                >
                  <span>{m.quota_retry()}</span>
                </Button>
              </div>
            {/each}
          </div>
        {/if}
      {/if}
    </AgentQuotaSection>
  {/if}
</div>
