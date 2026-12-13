<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import * as Card from "../src/lib/components/ui/card";
  import * as Item from "../src/lib/components/ui/item";
  import AccessSummaryCard from "../src/components/settings/AccessSummaryCard.svelte";
  import AppearanceSettings from "../src/components/settings/AppearanceSettings.svelte";
  import DraftsSettings from "../src/components/settings/DraftsSettings.svelte";
  import InstallSettings from "../src/components/settings/InstallSettings.svelte";
  import NetworkSettings from "../src/components/settings/NetworkSettings.svelte";
  import PreviewSettings from "../src/components/settings/PreviewSettings.svelte";
  import SettingsNavigation from "../src/components/settings/SettingsNavigation.svelte";
  import SettingsPageHeader from "../src/components/settings/SettingsPageHeader.svelte";
  import ShortcutsSettings from "../src/components/settings/ShortcutsSettings.svelte";

  let {
    initialCategory = "general",
  }: {
    initialCategory?: "general" | "access" | "notifications";
  } = $props();

  let active = $state<string>("general");
  $effect(() => {
    active = initialCategory;
  });

  const sections = $derived([
    { id: "general", label: m.settings_cat_general() },
    { id: "access", label: m.settings_cat_access() },
    { id: "notifications", label: m.settings_cat_notifications() },
  ]);
</script>

<div class="safe-area-page min-h-dvh">
  <SettingsPageHeader
    switcher={false}
    href="/"
    label={m.s1_back_to_workspace()}
  />
  <div class="settings-layout mx-auto max-w-6xl px-4 sm:px-8">
    <SettingsNavigation {sections} {active} onselect={(id) => (active = id)} />
    <main class="min-w-0 space-y-6 py-6 sm:py-10">
      <div class="space-y-1">
        <h1 class="text-2xl font-semibold tracking-tight sm:text-3xl">
          {m.s1_settings()}
        </h1>
        <p class="text-sm text-muted-foreground">
          {m.s1_settings_sync_summary()}
        </p>
      </div>
      {#if active === "general"}
        <AppearanceSettings />
        <PreviewSettings />
        <DraftsSettings />
        <ShortcutsSettings />
      {:else if active === "access"}
        <Card.Root flat id="remote-access">
          <Card.Header>
            <Card.Title>{m.settings_remote_access_title()}</Card.Title>
            <Card.Description
              >{m.settings_remote_access_desc()}</Card.Description
            >
          </Card.Header>
          <Card.Content>
            <Item.Group variant="divided">
              <AccessSummaryCard
                id="access"
                title={m.s2_tunnel_card_title()}
                description={m.s2_tunnel_card_desc()}
                statusLabel={m.s2_tunnel_status_label()}
                state="running"
                href="/settings/tunnel"
                manageLabel={m.s2_tunnel_manage()}
              >
                {#snippet summary()}
                  <span class="text-xs text-muted-foreground">Named Tunnel</span
                  >
                {/snippet}
                {#snippet detail()}
                  <p class="wrap-anywhere">https://mux.example.com</p>
                {/snippet}
              </AccessSummaryCard>
              <AccessSummaryCard
                id="tailscale"
                title={m.s2_ts_card_title()}
                description={m.s2_ts_card_desc()}
                statusLabel={m.s2_ts_status_label()}
                state="running"
                href="/settings/tailscale"
                manageLabel={m.s2_ts_manage()}
              >
                {#snippet summary()}
                  <span class="text-xs text-muted-foreground"
                    >{m.s2_ts_mode_serve()}</span
                  >
                  <span class="text-xs text-muted-foreground"
                    >devbox.tailnet.ts.net</span
                  >
                {/snippet}
                {#snippet detail()}
                  <p class="wrap-anywhere">https://devbox.tailnet.ts.net</p>
                {/snippet}
              </AccessSummaryCard>
              <AccessSummaryCard
                id="relay"
                title={m.relay_title()}
                description={m.relay_settings_summary()}
                statusLabel={m.relay_title()}
                href="/settings/relay"
                manageLabel={m.relay_manage()}
              />
            </Item.Group>
          </Card.Content>
        </Card.Root>
        <NetworkSettings />
      {:else}
        <InstallSettings />
      {/if}
    </main>
  </div>
</div>

<style>
  .settings-layout {
    display: grid;
    min-width: 0;
  }
  @media (min-width: 1024px) {
    .settings-layout {
      grid-template-columns: 12rem minmax(0, 1fr);
      gap: 2rem;
    }
  }
</style>
