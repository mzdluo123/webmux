<script lang="ts">
  import * as Popover from "$lib/components/ui/popover";
  import {
    BUSY_LOAD_RATIO,
    formatBytes,
    SLOW_LATENCY_MS,
  } from "../../domains/sessions/host-health";
  import type { Health } from "../../contracts/schemas";
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import { relayAuth } from "../../platform/relay-auth.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    connection,
    hostname,
    health,
    latency,
    measuring,
    p2p,
  }: {
    connection: Connection;
    hostname: string;
    health: Health | null;
    latency: number | null;
    measuring: boolean;
    p2p: HostP2PState;
  } = $props();

  const effectiveLatency = $derived(
    p2p.mode === "p2p" && p2p.p2pRttMs !== null ? p2p.p2pRttMs : latency,
  );
  const connectionLabel = $derived(
    connection === "connected"
      ? m.s1_connected()
      : connection === "reconnecting"
        ? m.s1_reconnecting()
        : m.s1_connecting_short(),
  );
  const p2pDetail = $derived(
    p2p.candidateType
      ? `${p2p.candidateType}${p2p.ipFamily ? `/${p2p.ipFamily}` : ""}`
      : "",
  );
  const relayTransport = $derived(
    m.relay_mixed_streams({
      count: String(
        p2p.streams.filter(
          ({ path }) => path === "webrtc-direct" || path === "webrtc-turn",
        ).length,
      ),
    }),
  );
</script>

<Popover.Header>
  <Popover.Title>{m.s1_host_status()}</Popover.Title>
  <Popover.Description>{m.s1_host_status_description()}</Popover.Description>
</Popover.Header>
<dl
  class="grid grid-cols-1 gap-x-4 gap-y-2 text-xs @min-[12rem]/host-status:grid-cols-[auto_minmax(0,1fr)]"
>
  <dt class="text-muted-foreground">{m.s1_hostname()}</dt>
  <dd class="min-w-0 truncate font-medium" title={hostname}>
    {hostname || m.s1_hostname_unavailable()}
  </dd>
  <dt class="text-muted-foreground">{m.s1_connection_status()}</dt>
  <dd class={connection === "connected" ? "text-success" : "text-warning"}>
    {connectionLabel}
  </dd>
  <dt class="text-muted-foreground">{m.s1_transport_path()}</dt>
  <dd
    class="grid min-w-0 grid-cols-1 wrap-anywhere"
    class:text-success={p2p.mode === "p2p"}
  >
    {#if relayAuth.authenticated}
      <!-- Reserve space across optimized stream count updates on Relay sessions. -->
      <span
        class="invisible col-start-1 row-start-1 tabular-nums"
        aria-hidden="true">{m.relay_mixed_streams({ count: "99" })}</span
      >
    {/if}
    <span class="col-start-1 row-start-1">
      {relayAuth.authenticated
        ? relayTransport
        : p2p.mode === "p2p"
          ? p2pDetail
            ? m.s1_transport_p2p_detail({ detail: p2pDetail })
            : m.s1_transport_p2p()
          : "WebSocket"}
    </span>
  </dd>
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
  {#if health?.load}
    <dt class="text-muted-foreground">{m.s1_system_load()}</dt>
    <dd
      class={health.load.one > health.load.cpus * BUSY_LOAD_RATIO
        ? "text-warning"
        : ""}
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
    <dd>
      {m.s1_memory_value({
        available: formatBytes(health.memory.available),
        total: formatBytes(health.memory.total),
      })}
    </dd>
  {/if}
  {#if health?.swap}
    <dt class="text-muted-foreground">{m.s1_swap()}</dt>
    <dd>
      {m.s1_swap_value({
        used: formatBytes(health.swap.used),
        total: formatBytes(health.swap.total),
      })}
    </dd>
  {/if}
</dl>
