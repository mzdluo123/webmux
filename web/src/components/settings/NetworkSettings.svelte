<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import * as Card from "$lib/components/ui/card";
  import { Separator } from "$lib/components/ui/separator";
  import { Switch } from "$lib/components/ui/switch";
  import { getFeatureContributions } from "../../features/context";
  import {
    setWsCompression,
    wsCompression,
  } from "../../platform/ws-compression";
  import PrimaryHostScopeHint from "./PrimaryHostScopeHint.svelte";
  import SettingRow from "./SettingRow.svelte";

  let compression = $state(wsCompression());
  const providers = $derived(getFeatureContributions().network);
</script>

<Card.Root flat id="network" class="scroll-mt-4">
  <Card.Header>
    <Card.Title>{m.s2_network_title()}</Card.Title>
    <Card.Description>{m.s2_network_desc()}</Card.Description>
  </Card.Header>
  <Card.Content class="space-y-4">
    <div>
      <SettingRow
        label={m.s2_ws_compression()}
        forId="ws-compression"
        description={m.s2_ws_compression_help()}
        descriptionId="ws-compression-help"
        inline
      >
        {#snippet control()}
          <Switch
            id="ws-compression"
            checked={compression}
            aria-describedby="ws-compression-help"
            onCheckedChange={(checked) => {
              setWsCompression(checked);
              compression = wsCompression();
            }}
          />
        {/snippet}
      </SettingRow>
      {#if providers.ForwardSettings}<providers.ForwardSettings />{/if}
    </div>
    {#if providers.P2PSettings}
      <Separator />
      <div id="p2p" class="scroll-mt-4 space-y-2">
        <PrimaryHostScopeHint />
        <providers.P2PSettings />
      </div>
    {/if}
  </Card.Content>
</Card.Root>
