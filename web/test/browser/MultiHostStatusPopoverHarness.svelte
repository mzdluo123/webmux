<script lang="ts">
  import * as Popover from "$lib/components/ui/popover";
  import MultiHostStatusPopover from "../../src/components/shared/MultiHostStatusPopover.svelte";
  import type { HostSummary } from "../../src/contracts/schemas";
  import type { HostP2PState } from "../../src/hooks/shared/host-health.svelte";
  import type { HostSidebarSource } from "../../src/hooks/shared/shell.svelte";
  import type { Connection } from "../../src/platform/ws-contracts";

  let {
    connection = "connected",
    hosts,
    sources,
    p2p = {
      mode: "ws",
      p2pRttMs: null,
      candidateType: "",
      ipFamily: "",
      streams: [],
    },
    onrefreshquotas = () => {},
  }: {
    connection?: Connection;
    hosts: readonly HostSummary[];
    sources: readonly HostSidebarSource[];
    p2p?: HostP2PState;
    onrefreshquotas?: () => void;
  } = $props();
</script>

<div class="@container/host-status w-[min(22rem,calc(100vw-2rem))] p-3">
  <Popover.Root open>
    <MultiHostStatusPopover
      {connection}
      {hosts}
      {sources}
      {p2p}
      {onrefreshquotas}
    />
  </Popover.Root>
</div>
