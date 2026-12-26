<script lang="ts">
  import { publicPath } from "../../platform/web-base";
  import type { Component } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import * as Card from "$lib/components/ui/card";
  import * as Item from "$lib/components/ui/item";
  import AccessSummaryCard from "./AccessSummaryCard.svelte";
  import PrimaryHostScopeHint from "./PrimaryHostScopeHint.svelte";

  let {
    providers,
  }: {
    providers: readonly { id: string; Component: Component }[];
  } = $props();
</script>

<Card.Root flat id="remote-access" class="scroll-mt-4">
  <Card.Header>
    <Card.Title>{m.settings_remote_access_title()}</Card.Title>
    <Card.Description>{m.settings_remote_access_desc()}</Card.Description>
    <PrimaryHostScopeHint />
  </Card.Header>
  <Card.Content>
    <Item.Group variant="divided">
      {#each providers as provider (provider.id)}
        <provider.Component />
      {/each}
      <AccessSummaryCard
        id="relay"
        title={m.relay_title()}
        description={m.relay_settings_summary()}
        statusLabel={m.relay_title()}
        href={publicPath("/settings/relay")}
        manageLabel={m.relay_manage()}
      />
    </Item.Group>
  </Card.Content>
</Card.Root>
