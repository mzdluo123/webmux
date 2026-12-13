<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import * as Card from "$lib/components/ui/card";
  import { InfoHint } from "$lib/components/ui/info-hint";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import type { HostSummary } from "../../contracts/schemas";
  import type { StartupShell } from "../../domains/settings/launch-configs";
  import type { LaunchConfigsFixture } from "../../hooks/settings/host-launch-configs.svelte";
  import {
    hostCatalog,
    refreshHostCatalog,
  } from "../../hooks/shared/hosts.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import LaunchHostPanel from "./LaunchHostPanel.svelte";

  type MultiHostLaunchEntry = {
    host: HostSummary;
    fixture?: LaunchConfigsFixture;
  };

  let {
    defaultShell = "",
    fixture,
    multiHostFixture,
  }: {
    defaultShell?: "" | StartupShell;
    fixture?: LaunchConfigsFixture;
    multiHostFixture?: readonly MultiHostLaunchEntry[];
  } = $props();

  let selectedHost = $state("all");

  const hostEntries = $derived.by<readonly MultiHostLaunchEntry[] | null>(
    () => {
      if (multiHostFixture && multiHostFixture.length > 0) {
        return multiHostFixture;
      }
      if (!fixture && hostCatalog.multiHost) {
        return hostCatalog.hosts.map((host) => ({ host }));
      }
      return null;
    },
  );

  $effect(() => {
    if (
      hostEntries &&
      selectedHost !== "all" &&
      !hostEntries.some((entry) => entry.host.id === selectedHost)
    ) {
      selectedHost = "all";
    }
  });
</script>

<Card.Root
  flat
  role="region"
  id="launch-configs"
  class="scroll-mt-4"
  aria-labelledby="launch-configs-title"
>
  <Card.Header>
    <Card.Title id="launch-configs-title">{m.s2_launch_title()}</Card.Title>
    <Card.Description
      ><span class="flex items-center gap-1"
        >{m.s2_launch_desc()}<InfoHint label={m.s2_launch_title()}
          >{m.s2_launch_hint()}</InfoHint
        ></span
      ></Card.Description
    >
  </Card.Header>
  <Card.Content class="space-y-4">
    {#if hostEntries}
      <SegmentedControl
        size="default"
        wrap
        value={selectedHost}
        aria-label={m.s2_launch_host_filter_aria()}
        onValueChange={(next) => {
          if (next) selectedHost = next;
        }}
      >
        <SegmentedControlItem value="all">
          <span>{m.host_status_all_hosts()}</span>
        </SegmentedControlItem>
        {#each hostEntries as entry (entry.host.id)}
          <SegmentedControlItem
            value={entry.host.id}
            title={entry.host.online
              ? entry.host.name
              : `${entry.host.name} · ${m.host_status_offline()}`}
          >
            <HostPlatformIcon
              platform={entry.host.platform}
              distro={entry.host.distro}
              name={entry.host.name}
              size="sm"
            />
            <span class="min-w-0 truncate">{entry.host.name}</span>
            {#if !entry.host.online}
              <span class="status-dot status-idle shrink-0" aria-hidden="true"
              ></span>
            {/if}
          </SegmentedControlItem>
        {/each}
      </SegmentedControl>

      <div class="space-y-5">
        {#each hostEntries as entry, index (entry.host.id)}
          <LaunchHostPanel
            host={entry.host}
            fixture={entry.fixture}
            showHostHeader={selectedHost === "all"}
            divided={selectedHost === "all" && index > 0}
            hidden={selectedHost !== "all" && selectedHost !== entry.host.id}
            onretryhost={refreshHostCatalog}
          />
        {/each}
      </div>
    {:else}
      <LaunchHostPanel {defaultShell} {fixture} />
    {/if}
  </Card.Content>
</Card.Root>
