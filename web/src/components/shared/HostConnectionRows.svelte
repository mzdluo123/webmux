<script lang="ts">
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import { relayAuth } from "../../platform/relay-auth.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    connection,
    p2p,
  }: {
    connection: Connection;
    p2p: HostP2PState;
  } = $props();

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
