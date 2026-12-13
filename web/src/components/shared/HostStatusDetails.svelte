<script lang="ts">
  import * as Popover from "$lib/components/ui/popover";
  import type { Health } from "../../contracts/schemas";
  import type { HostP2PState } from "../../hooks/shared/host-health.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import HostMetricsList from "./HostMetricsList.svelte";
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
</script>

<Popover.Header>
  <Popover.Title>{m.s1_host_status()}</Popover.Title>
  <Popover.Description>{m.s1_host_status_description()}</Popover.Description>
</Popover.Header>
<HostMetricsList
  {connection}
  {hostname}
  showHostname
  showConnection
  {health}
  {latency}
  {measuring}
  {p2p}
/>
