<script lang="ts">
  import { publicPath } from "../../platform/web-base";
  import { m } from "$lib/paraglide/messages.js";
  import AccessSummaryCard from "./AccessSummaryCard.svelte";
  import { useMountedRead } from "../../hooks/shared/remote-request.svelte";
  import { ConfigSchema } from "../../contracts/schemas";

  const read = useMountedRead("/config", ConfigSchema, { primary: true });
  const tunnel = $derived(read.value?.tunnel);
</script>

<AccessSummaryCard
  id="access"
  title={m.s2_tunnel_card_title()}
  description={m.s2_tunnel_card_desc()}
  statusLabel={m.s2_tunnel_status_label()}
  state={tunnel?.state}
  error={read.error}
  loadingText={m.s2_tunnel_loading()}
  href={publicPath("/settings/tunnel")}
  manageLabel={m.s2_tunnel_manage()}
>
  {#snippet summary()}
    <span class="text-xs text-muted-foreground"
      >{tunnel?.named ? "Named Tunnel" : "Quick Tunnel"}</span
    >
  {/snippet}
  {#snippet detail()}
    {#if tunnel?.publicUrl || tunnel?.hostname}
      <p class="wrap-anywhere">
        {tunnel.publicUrl || tunnel.hostname}
      </p>
    {:else}
      <p>{m.s2_tunnel_card_desc()}</p>
    {/if}
  {/snippet}
</AccessSummaryCard>
