<script lang="ts">
  import { onMount, untrack } from "svelte";
  import IconFolderPlus from "~icons/tabler/folder-plus";
  import IconMoon from "~icons/tabler/moon";
  import IconLogout from "~icons/tabler/logout";
  import IconSettings from "~icons/tabler/settings";
  import IconSun from "~icons/tabler/sun";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import {
    aggregateHostStrain,
    hostStrain,
  } from "../../domains/sessions/host-health";
  import { featureContributions } from "../../features/registry.svelte";
  import { toggleTheme } from "../../hooks/settings/theme";
  import { findShell } from "../../hooks/shared/shell.svelte";
  import { createHostHealth } from "../../hooks/shared/host-health.svelte";
  import { hostCatalog } from "../../hooks/shared/hosts.svelte";
  import { buildSettingsHref } from "../../platform/host-path";
  import { browserExpectedContext } from "../../platform/web-base";
  import { logoutManagedBrowserSession } from "../../platform/auth-api";
  import { errorMessage } from "../../platform/error";
  import type { Connection } from "../../platform/ws-contracts";
  import type { RelayReconnection } from "../../platform/relay-auth.svelte";
  import AgentQuotaDetails from "../shared/AgentQuotaDetails.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import HostStatusDetails from "../shared/HostStatusDetails.svelte";
  import MultiHostStatusPopover from "../shared/MultiHostStatusPopover.svelte";
  import RelayReconnectDetails from "./RelayReconnectDetails.svelte";
  import { m } from "$lib/paraglide/messages.js";

  const p2pState = $derived(
    featureContributions.entries.p2p?.p2pState ?? {
      mode: "ws",
      p2pRttMs: null,
      candidateType: "",
      ipFamily: "",
      streams: [],
    },
  );
  const forward = $derived(featureContributions.entries.forward);

  // On a healthy connection, the status entry shows the host and a dot.
  let {
    connection,
    hostname,
    setupSettled,
    rail = false,
    reconnection,
    onaddrepository,
    canAddRepository = false,
    onforward,
  }: {
    connection: Connection;
    hostname: string;
    setupSettled: boolean;
    /** The collapsed rail stacks the buttons and drops the host text. */
    rail?: boolean;
    /** Relay retry state: on the expanded sidebar this footer is the
        lower-left reconnect surface, so its details live here. */
    reconnection?: RelayReconnection;
    onaddrepository?: () => void;
    canAddRepository?: boolean;
    onforward: () => void;
  } = $props();

  const shell = findShell();
  const fallbackHealth = shell
    ? null
    : createHostHealth(() => connection === "connected");
  onMount(() => () => fallbackHealth?.dispose());

  const hostHealth = $derived(shell?.hostHealth ?? fallbackHealth!);
  const agentQuotas = $derived(shell?.agentQuotas);
  let dark = $state(document.documentElement.classList.contains("dark"));
  let detailsOpen = $state(false);
  const managedBrowser = browserExpectedContext() !== undefined;
  let signingOut = $state(false);
  let signOutError = $state("");
  async function signOut() {
    if (signingOut) return;
    signingOut = true;
    signOutError = "";
    try {
      await logoutManagedBrowserSession();
    } catch (error) {
      signOutError = errorMessage(error);
      signingOut = false;
    }
  }
  const effectiveLatency = $derived(
    p2pState.mode === "p2p" && p2pState.p2pRttMs !== null
      ? p2pState.p2pRttMs
      : hostHealth.latency,
  );
  const strain = $derived(
    connection === "connected"
      ? hostStrain(effectiveLatency, hostHealth.health)
      : "",
  );
  const multiHost = $derived(hostCatalog.multiHost);
  const onlineHostCount = $derived(hostCatalog.onlineHosts.length);
  const offlineHostCount = $derived(hostCatalog.offlineHosts.length);
  const totalHostCount = $derived(hostCatalog.hosts.length);
  const footerHosts = $derived(hostCatalog.hosts.slice(0, 3));
  const fleetStrain = $derived.by(() => {
    if (!multiHost || connection !== "connected" || !shell) return null;
    const byId = new Map(
      shell.hostSources.map((source) => [source.host.id, source]),
    );
    return aggregateHostStrain(
      hostCatalog.hosts.map((host) => {
        const source = byId.get(host.id);
        const latency =
          host.local && p2pState.mode === "p2p" && p2pState.p2pRttMs !== null
            ? p2pState.p2pRttMs
            : (source?.latency ?? null);
        return {
          name: host.name,
          online: host.online,
          latency,
          health: source?.health ?? null,
        };
      }),
    );
  });
  const anyStrain = $derived(
    multiHost ? Boolean(fleetStrain) : Boolean(strain),
  );
  const multiHostText = $derived(
    offlineHostCount > 0
      ? m.host_footer_offline_summary({
          online: String(onlineHostCount),
          total: String(totalHostCount),
          offline: String(offlineHostCount),
        })
      : m.host_footer_summary({
          online: String(onlineHostCount),
          total: String(totalHostCount),
        }),
  );
  const statusLabel = $derived(
    multiHost && connection === "connected"
      ? fleetStrain
        ? m.host_footer_strained_summary({
            summary: multiHostText,
            host: fleetStrain.hostName,
            strain: fleetStrain.strain,
          })
        : multiHostText
      : connection === "connected"
        ? hostname
          ? strain
            ? m.s1_host_online_strained({ hostname, strain })
            : m.s1_host_online({ hostname })
          : strain
            ? m.s1_online_strained({ strain })
            : m.s1_online()
        : connection === "reconnecting"
          ? m.s1_disconnected_reconnecting()
          : m.s1_connecting(),
  );
  const connectionLabel = $derived(
    connection === "connected"
      ? m.s1_connected()
      : connection === "reconnecting"
        ? m.s1_reconnecting()
        : m.s1_connecting_short(),
  );

  function detailsChanged(open: boolean) {
    detailsOpen = open;
    if (open) {
      if (multiHost && shell) {
        void shell.measureAllHostHealth();
        void shell.loadAllAgentQuotas(false);
      } else {
        void hostHealth.measure();
        void agentQuotas?.load(false);
      }
    }
  }

  $effect(() => {
    if (connection !== "connected") return;
    if (!document.hidden) untrack(() => void hostHealth.measure());
  });

  onMount(() => {
    const theme = new MutationObserver(() => {
      dark = document.documentElement.classList.contains("dark");
    });
    theme.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class"],
    });
    return () => theme.disconnect();
  });
</script>

<div
  class={rail
    ? "flex flex-col items-center gap-1 border-t py-2"
    : "flex items-center gap-1 border-t px-2 py-1.5 sm:px-3"}
>
  <span role="status" class="sr-only">{connectionLabel}</span>
  <Popover.Root open={detailsOpen} onOpenChange={detailsChanged}>
    <Popover.Trigger
      type="button"
      aria-label={m.s1_view_host_status({ status: statusLabel })}
      title={statusLabel}
      class={rail
        ? "flex size-11 cursor-pointer items-center justify-center rounded-sm hover:bg-muted/60 sm:size-8"
        : "@container/footer-trigger flex h-8 min-w-5 flex-1 cursor-pointer items-center gap-2 rounded-sm px-1 text-xs text-muted-foreground hover:bg-muted/60"}
    >
      <!-- min-h-4 is the text line: the hostname arriving later must not move the dot. -->
      <span
        aria-hidden="true"
        class="flex min-h-4 min-w-0 items-center gap-1.5"
      >
        <span
          class={`status-dot shrink-0 ${connection === "connected" && !anyStrain && offlineHostCount === 0 ? "status-running" : "status-waiting"}`}
        ></span>{#if !rail && connection === "reconnecting"}<span
            class="truncate text-warning"
            >{m.s1_disconnected_reconnecting()}</span
          >{:else if !rail && connection === "connected" && multiHost}<span
            class="hidden shrink-0 items-center gap-0.5 @min-[7rem]/footer-trigger:inline-flex"
            data-footer-host-icons
          >
            {#each footerHosts as host (host.id)}
              <HostPlatformIcon
                platform={host.platform}
                distro={host.distro}
                name={host.name}
                size="xs"
                class={host.online
                  ? "text-foreground/80"
                  : "text-muted-foreground/50"}
              />
            {/each}
          </span><span class="truncate">{multiHostText}</span
          >{:else if !rail && connection === "connected" && setupSettled}<span
            class="truncate">{hostname || m.s1_online()}</span
          >{/if}
      </span>
    </Popover.Trigger>
    <Popover.Content
      side="top"
      align="start"
      role="dialog"
      aria-label={m.s1_host_status_details()}
      class={[
        "@container/host-status max-h-(--bits-popover-content-available-height) gap-3 overflow-y-auto",
        multiHost
          ? "w-[min(22rem,calc(100vw-2rem))]"
          : "w-[min(20rem,calc(100vw-2rem))]",
      ]}
    >
      {#if multiHost && shell}
        <MultiHostStatusPopover
          {connection}
          hosts={hostCatalog.hosts}
          sources={shell.hostSources}
          p2p={p2pState}
          onrefreshquotas={() => void shell.loadAllAgentQuotas(true)}
        />
      {:else}
        <HostStatusDetails
          {connection}
          {hostname}
          health={hostHealth.health}
          latency={hostHealth.latency}
          measuring={hostHealth.measuring}
          p2p={p2pState}
        />
        {#if agentQuotas}
          <AgentQuotaDetails quotas={agentQuotas} />
        {/if}
      {/if}
      {#if reconnection}
        <div class="space-y-3 border-t pt-3">
          <RelayReconnectDetails
            checking={reconnection.checking}
            returnTo={reconnection.returnTo}
            onretry={reconnection.onretry}
          />
        </div>
      {/if}
    </Popover.Content>
  </Popover.Root>
  <div
    class={rail
      ? "flex flex-col items-center gap-1"
      : "flex shrink-0 items-center gap-0.5 sm:gap-1"}
  >
    {#if onaddrepository}
      <Button
        variant="ghost"
        size="icon-touch-sm"
        aria-label={m.s8_add_repo_title()}
        title={m.s8_add_repo_title()}
        disabled={!canAddRepository}
        onclick={onaddrepository}><IconFolderPlus aria-hidden="true" /></Button
      >
    {/if}
    {#if forward}<forward.Button
        size="icon-touch-sm"
        onclick={onforward}
      />{/if}
    <Button
      href={buildSettingsHref({ hostId: hostCatalog.activeRemoteId })}
      variant="ghost"
      size="icon-touch-sm"
      aria-label={m.s1_settings()}
      title={m.s1_settings()}><IconSettings aria-hidden="true" /></Button
    >
    {#if managedBrowser}
      <div class="relative shrink-0">
        <Button
          variant="ghost"
          size="icon-touch-sm"
          data-testid="webmux-managed-sign-out"
          aria-label={m.settings_session_logout()}
          title={m.settings_session_logout()}
          aria-busy={signingOut}
          disabled={signingOut}
          onclick={signOut}><IconLogout aria-hidden="true" /></Button
        >
        {#if signOutError}
          <p
            role="alert"
            class="absolute bottom-full right-0 z-50 mb-2 w-48 max-w-[calc(100vw-2rem)] rounded-md border bg-popover p-2 text-xs text-destructive shadow-md"
            data-testid="webmux-managed-sign-out-error"
          >
            {signOutError}
          </p>
        {/if}
      </div>
    {/if}
    <Button
      variant="ghost"
      size="icon-touch-sm"
      class="shrink-0"
      aria-label={dark ? m.s1_switch_light_theme() : m.s1_switch_dark_theme()}
      title={dark ? m.s1_switch_light_theme() : m.s1_switch_dark_theme()}
      onclick={toggleTheme}
      >{#if dark}<IconSun aria-hidden="true" />{:else}<IconMoon
          aria-hidden="true"
        />{/if}</Button
    >
  </div>
</div>
