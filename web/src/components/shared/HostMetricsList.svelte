<script lang="ts">
  import {
    BUSY_CPU_PERCENT,
    BUSY_LOAD_RATIO,
    formatBytes,
    SLOW_LATENCY_MS,
  } from "../../domains/sessions/host-health";
  import type { Health } from "../../contracts/schemas";
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import HostConnectionRows from "./HostConnectionRows.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    connection,
    hostname = "",
    showHostname = false,
    showConnection = false,
    health,
    latency,
    measuring,
    p2p,
    sessionCount,
  }: {
    connection: Connection;
    hostname?: string;
    showHostname?: boolean;
    showConnection?: boolean;
    health: Health | null;
    latency: number | null;
    measuring: boolean;
    p2p?: HostP2PState;
    sessionCount?: number;
  } = $props();

  const effectiveLatency = $derived(
    p2p && p2p.mode === "p2p" && p2p.p2pRttMs !== null ? p2p.p2pRttMs : latency,
  );

  function formatCpuPercent(percent: number): string {
    return Number.isInteger(percent) ? String(percent) : percent.toFixed(1);
  }
</script>

<dl
  class="grid grid-cols-1 gap-x-4 gap-y-1.5 text-xs @min-[12rem]/host-status:grid-cols-[auto_minmax(0,1fr)]"
>
  {#if showHostname}
    <dt class="text-muted-foreground">{m.s1_hostname()}</dt>
    <dd class="min-w-0 truncate font-medium" title={hostname}>
      {hostname || m.s1_hostname_unavailable()}
    </dd>
  {/if}
  {#if showConnection && p2p}
    <HostConnectionRows {connection} {p2p} />
  {/if}
  <dt class="text-muted-foreground">{m.s1_network_latency()}</dt>
  <dd
    class={[
      "tabular-nums whitespace-nowrap",
      effectiveLatency !== null &&
        effectiveLatency > SLOW_LATENCY_MS &&
        "text-warning",
    ]}
  >
    {#if connection !== "connected"}{m.s1_not_available()}{:else if measuring && effectiveLatency === null}{m.s1_measuring()}{:else if effectiveLatency !== null}{effectiveLatency}
      ms{:else}{m.s1_not_available()}{/if}
  </dd>
  {#if health?.cpu}
    <dt class="text-muted-foreground">{m.s1_cpu_usage()}</dt>
    <dd
      class={[
        "tabular-nums",
        health.cpu.percent > BUSY_CPU_PERCENT && "text-warning",
      ]}
      title={m.s1_cpu_usage_title({ cpus: health.cpu.cpus })}
    >
      {m.s1_cpu_usage_value({
        percent: formatCpuPercent(health.cpu.percent),
        cpus: health.cpu.cpus,
      })}
    </dd>
  {/if}
  {#if health?.load}
    <dt class="text-muted-foreground">{m.s1_system_load()}</dt>
    <dd
      class={[
        "tabular-nums",
        health.load.one > health.load.cpus * BUSY_LOAD_RATIO && "text-warning",
      ]}
      title={m.s1_system_load_title({ cpus: health.load.cpus })}
    >
      {m.s1_system_load_value({
        one: health.load.one.toFixed(2),
        five: health.load.five.toFixed(2),
        fifteen: health.load.fifteen.toFixed(2),
        cpus: health.load.cpus,
      })}
    </dd>
  {/if}
  {#if health?.memory}
    <dt class="text-muted-foreground">{m.s1_memory()}</dt>
    <dd class="tabular-nums">
      {m.s1_memory_value({
        available: formatBytes(health.memory.available),
        total: formatBytes(health.memory.total),
      })}
    </dd>
  {/if}
  {#if health?.swap}
    <dt class="text-muted-foreground">{m.s1_swap()}</dt>
    <dd class="tabular-nums">
      {m.s1_swap_value({
        used: formatBytes(health.swap.used),
        total: formatBytes(health.swap.total),
      })}
    </dd>
  {/if}
  {#if sessionCount !== undefined}
    <dt class="text-muted-foreground">{m.host_status_active_sessions()}</dt>
    <dd class="tabular-nums">{sessionCount}</dd>
  {/if}
</dl>
