<script lang="ts">
  import { untrack } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { userPreferences } from "../../domains/settings/settings.svelte";
  import { findShell } from "../../hooks/shared/shell.svelte";
  import {
    createHostLaunchController,
    hostRequestBaseUrl,
    hostSupportsLaunch,
    type LaunchConfigsFixture,
  } from "../../hooks/settings/host-launch-configs.svelte";
  import { errorMessage } from "../../platform/error";
  import IconPlus from "~icons/tabler/plus";
  import IconRocket from "~icons/tabler/rocket";
  import IconTerminal from "~icons/tabler/terminal-2";
  import { AdvancedSection } from "$lib/components/ui/advanced-section";
  import * as AlertDialog from "$lib/components/ui/alert-dialog";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as Empty from "$lib/components/ui/empty";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import * as Item from "$lib/components/ui/item";
  import { joinArgs } from "../../platform/api";
  import type {
    HostSummary,
    LaunchConfigSummary,
  } from "../../contracts/schemas";
  import type { MergedLaunchRow } from "../../domains/settings/agent-tools";
  import {
    LAUNCH_CONFIGS_LIMIT,
    type StartupShell,
  } from "../../domains/settings/launch-configs";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import AgentToolRow from "./AgentToolRow.svelte";
  import AgentToolsToolbar from "./AgentToolsToolbar.svelte";
  import LaunchConfigDialog from "./LaunchConfigDialog.svelte";
  import LaunchPresetMenu from "./LaunchPresetMenu.svelte";

  let {
    host,
    defaultShell,
    showHostHeader = false,
    divided = false,
    hidden = false,
    fixture,
    onretryhost,
  }: {
    host?: HostSummary;
    defaultShell?: "" | StartupShell;
    showHostHeader?: boolean;
    divided?: boolean;
    hidden?: boolean;
    fixture?: LaunchConfigsFixture;
    onretryhost?: () => void;
  } = $props();

  const shell = findShell();
  const baseUrl = untrack(() => hostRequestBaseUrl(host));
  const controller = createHostLaunchController(
    () => ({ host, baseUrl, defaultShell, fixture }),
    () => {
      if (!host || host.id === shell?.activeHostId) {
        void shell?.launchConfigs?.load();
      }
    },
  );

  let dialogOpen = $state(false);
  let editingId = $state<string>();
  let deleting = $state<LaunchConfigSummary>();
  let deleteOpen = $state(false);
  let deleteBusy = $state(false);
  let deleteError = $state("");
  let loadedOnce = false;

  const isOffline = $derived(Boolean(host && !host.online));
  const unsupported = $derived(Boolean(host && !hostSupportsLaunch(host)));
  const headingId = $derived(host ? `launch-host-${host.id}` : undefined);
  const activeListAria = $derived(
    host
      ? m.s2_launch_host_list_aria({ host: host.name })
      : m.s2_launch_list_aria(),
  );
  const installedListAria = $derived(
    host
      ? m.s2_launch_host_installed_aria({ host: host.name })
      : m.agent_tools_installed_list_aria(),
  );
  const uninstalledListAria = $derived(
    host
      ? m.s2_launch_host_uninstalled_aria({ host: host.name })
      : m.agent_tools_uninstalled_list_aria(),
  );

  function editLaunchConfig(id?: string) {
    editingId = id;
    dialogOpen = true;
  }

  async function deleteLaunchConfig() {
    if (!deleting) return;
    deleteBusy = true;
    deleteError = "";
    try {
      await controller.deleteConfig(deleting.id);
      deleteOpen = false;
    } catch (err) {
      deleteError = errorMessage(err);
    } finally {
      deleteBusy = false;
    }
  }

  $effect(() => {
    if (fixture) return;
    const online = host ? host.online : true;
    const supported = host ? hostSupportsLaunch(host) : true;
    if (online && supported && !loadedOnce) {
      loadedOnce = true;
      void controller.loadAll(false);
    }
  });
</script>

{#snippet launchCreateActions(
  variant: "default" | "outline",
  disabled: boolean,
)}
  <Button {variant} {disabled} onclick={() => editLaunchConfig()}
    ><IconPlus aria-hidden="true" />{m.s2_launch_new_title()}</Button
  >
  <LaunchPresetMenu
    presets={controller.presets}
    configs={controller.configs}
    busy={disabled || controller.presetBusy}
    onrestore={(name) => void controller.restorePresets(name)}
  />
{/snippet}

{#snippet launchEmptyCard(busy: boolean, title: string)}
  <Empty.Root variant="outline" aria-busy={busy ? "true" : undefined}>
    <Empty.Header>
      <Empty.Media variant="icon"><IconRocket aria-hidden="true" /></Empty.Media
      >
      <Empty.Title role={busy ? "status" : undefined}>{title}</Empty.Title>
      <Empty.Description>{m.s2_launch_empty_desc()}</Empty.Description>
    </Empty.Header>
    <Empty.Content>
      <div class="flex flex-wrap items-center justify-center gap-2">
        {@render launchCreateActions("default", busy)}
      </div>
    </Empty.Content>
  </Empty.Root>
{/snippet}

{#snippet mergedRowItem(row: MergedLaunchRow, compact = false)}
  {#if row.kind === "config"}
    <AgentToolRow
      config={row.config}
      tool={row.tool}
      showToolDetails={row.showToolDetails}
      {compact}
      settingsReady={userPreferences.ready}
      onedit={() => editLaunchConfig(row.config.id)}
      ondelete={() => {
        deleting = row.config;
        deleteError = "";
        deleteOpen = true;
      }}
    />
  {:else}
    <AgentToolRow tool={row.tool} {compact} />
  {/if}
{/snippet}

{#snippet panelBody()}
  {#if isOffline && host}
    <InlineNotice tone="warning">
      <p>{m.s2_launch_host_offline({ host: host.name })}</p>
      {#snippet actions()}
        {#if onretryhost}
          <Button variant="outline" size="sm" onclick={onretryhost}
            >{m.host_retry()}</Button
          >
        {/if}
      {/snippet}
    </InlineNotice>
  {:else if unsupported && host}
    <InlineNotice tone="info">
      <p>{m.s2_launch_host_unsupported({ host: host.name })}</p>
    </InlineNotice>
  {:else if controller.initialLoading}
    {@render launchEmptyCard(true, m.s2_launch_loading())}
  {:else if controller.state === "unavailable"}
    <InlineNotice tone="danger">
      <p>{m.s2_launch_unavailable()}</p>
      <p class="mt-1 font-mono text-xs">{controller.error}</p>
    </InlineNotice>
    <Button variant="outline" onclick={() => void controller.loadAll(true)}
      >{m.s2_reload()}</Button
    >
  {:else}
    <AgentToolsToolbar
      state={controller.agentInspector.state}
      report={controller.agentInspector.report}
      error={controller.agentInspector.error}
      checkError={controller.agentInspector.checkError}
      checking={controller.agentInspector.checking}
      rescanning={controller.agentInspector.rescanning}
      busy={controller.agentInspector.busy}
      primaryAction={!showHostHeader &&
        controller.configs.length > 0 &&
        controller.activeRows.length > 0}
      onrescan={() => void controller.agentInspector.load(true)}
      oncheck={() => void controller.agentInspector.checkUpdates()}
    />

    {#if controller.configs.length === 0}
      {@render launchEmptyCard(false, m.s2_launch_empty_title())}
      {#if controller.activeRows.length > 0}
        <Item.Group variant="divided" aria-label={installedListAria}>
          {#each controller.activeRows as row (row.key)}
            {@render mergedRowItem(row)}
          {/each}
        </Item.Group>
      {/if}
    {:else if controller.activeRows.length === 0}
      <Empty.Root variant="outline">
        <Empty.Header>
          <Empty.Media variant="icon"
            ><IconTerminal aria-hidden="true" /></Empty.Media
          >
          <Empty.Title>{m.agent_tools_empty_installed_title()}</Empty.Title>
          <Empty.Description
            >{m.agent_tools_empty_installed_desc()}</Empty.Description
          >
        </Empty.Header>
        <Empty.Content>
          <div class="flex flex-wrap items-center justify-center gap-2">
            {@render launchCreateActions("default", controller.launchFull)}
          </div>
        </Empty.Content>
      </Empty.Root>
    {:else}
      <Item.Group variant="divided" aria-label={activeListAria}>
        {#each controller.activeRows as row (row.key)}
          {@render mergedRowItem(row)}
        {/each}
      </Item.Group>
      <div class="flex flex-wrap items-center gap-3">
        {@render launchCreateActions("outline", controller.launchFull)}
        {#if controller.launchFull}<span class="text-xs text-muted-foreground"
            >{m.s2_launch_limit_hint({
              limit: String(LAUNCH_CONFIGS_LIMIT),
            })}</span
          >{/if}
      </div>
    {/if}

    {#if controller.presetError}
      <InlineNotice tone="danger">
        {controller.presets.length === 0
          ? m.s2_launch_presets_unavailable({ error: controller.presetError })
          : m.s2_launch_presets_restore_err({ error: controller.presetError })}
        {#snippet actions()}
          {#if controller.presets.length === 0}
            <Button
              variant="outline"
              size="sm"
              onclick={() => void controller.loadPresets()}
              >{m.s2_launch_presets_reload()}</Button
            >
          {/if}
        {/snippet}
      </InlineNotice>
    {/if}

    {#if controller.uninstalledRows.length > 0}
      <AdvancedSection
        title={m.agent_tools_uninstalled_toggle({
          count: String(controller.uninstalledRows.length),
        })}
        bind:open={controller.uninstalledOpen}
      >
        <Item.Group variant="divided" aria-label={uninstalledListAria}>
          {#each controller.uninstalledRows as row (row.key)}
            {@render mergedRowItem(row, true)}
          {/each}
        </Item.Group>
      </AdvancedSection>
    {/if}
  {/if}
{/snippet}

{#if host}
  <section
    aria-labelledby={headingId}
    data-launch-host={host.id}
    {hidden}
    class={divided ? "space-y-4 border-t border-border pt-5" : "space-y-4"}
  >
    <div
      class={showHostHeader ? "flex flex-wrap items-center gap-2" : "sr-only"}
    >
      <HostPlatformIcon
        platform={host.platform}
        distro={host.distro}
        name={host.name}
        size="sm"
      />
      <h3 id={headingId} class="text-sm font-semibold text-foreground">
        {host.name}
      </h3>
      {#if host.local}
        <Badge variant="outline">{m.host_primary_badge()}</Badge>
      {/if}
      {#if !host.online}
        <Badge variant="outline">{m.host_status_offline()}</Badge>
      {/if}
    </div>
    {@render panelBody()}
  </section>
{:else}
  {@render panelBody()}
{/if}

<LaunchConfigDialog
  bind:open={dialogOpen}
  configId={editingId}
  defaultShell={controller.defaultShell}
  {host}
  hostBaseUrl={baseUrl}
  onsaved={(saved) => void controller.handleConfigSaved(saved)}
/>
<AlertDialog.Root bind:open={deleteOpen}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>{m.s2_launch_delete_title()}</AlertDialog.Title>
      <AlertDialog.Description
        >{host
          ? m.s2_launch_delete_host_desc({
              host: host.name,
              name: deleting?.name ?? "",
            })
          : m.s2_launch_delete_desc({
              name: deleting?.name ?? "",
            })}</AlertDialog.Description
      >
    </AlertDialog.Header>
    {#if deleting}<p
        class="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs"
      >
        {joinArgs(deleting.cmd)}
      </p>{/if}
    {#if deleteError}<InlineNotice tone="danger">{deleteError}</InlineNotice
      >{/if}
    <AlertDialog.Footer>
      <AlertDialog.Cancel disabled={deleteBusy}
        >{m.s2_cancel()}</AlertDialog.Cancel
      >
      <Button
        variant="destructive"
        disabled={deleteBusy}
        onclick={deleteLaunchConfig}>{m.s2_delete()}</Button
      >
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
