<script lang="ts">
  import IconBrandApple from "~icons/tabler/brand-apple";
  import IconBrandWindows from "~icons/tabler/brand-windows";
  import IconServer from "~icons/tabler/server";
  import IconTerminal2 from "~icons/tabler/terminal-2";
  import { Badge } from "$lib/components/ui/badge";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import type { HostSummary } from "../../contracts/schemas";
  import { hostCatalog, selectHost } from "../../hooks/shared/hosts.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let { onselect }: { onselect?: () => void } = $props();

  const hosts = $derived(hostCatalog.hosts);
  const selected = $derived(hostCatalog.activeId);

  function platformKind(
    platform: string,
  ): "windows" | "darwin" | "wsl" | "other" {
    if (platform === "windows") return "windows";
    if (platform === "darwin") return "darwin";
    if (platform === "wsl") return "wsl";
    return "other";
  }

  function hostTitle(host: HostSummary): string {
    const parts = [host.name];
    if (!host.online) {
      parts.push(m.host_status_offline());
    } else if (host.attentionCount > 0) {
      parts.push(
        m.host_attention_count({ count: String(host.attentionCount) }),
      );
    } else if (host.sessionCount > 0) {
      parts.push(m.host_session_count({ count: String(host.sessionCount) }));
    }
    return parts.join(" · ");
  }

  function handleChange(next: string) {
    if (!next || next === selected) return;
    selectHost(next);
    onselect?.();
  }
</script>

{#if hostCatalog.multiHost}
  <div class="host-switcher border-b border-border/60 pb-1.5">
    <SegmentedControl
      size="navigation"
      wrap={hosts.length > 2}
      value={selected}
      onValueChange={handleChange}
      aria-label={m.host_switcher_label()}
    >
      {#each hosts as host (host.id)}
        {@const kind = platformKind(host.platform)}
        <SegmentedControlItem
          value={host.id}
          title={hostTitle(host)}
          aria-label={hostTitle(host)}
        >
          {#if kind === "windows"}
            <IconBrandWindows class="size-3.5 shrink-0" aria-hidden="true" />
          {:else if kind === "darwin"}
            <IconBrandApple class="size-3.5 shrink-0" aria-hidden="true" />
          {:else if kind === "wsl"}
            <IconTerminal2 class="size-3.5 shrink-0" aria-hidden="true" />
          {:else}
            <IconServer class="size-3.5 shrink-0" aria-hidden="true" />
          {/if}
          <span class="min-w-0 truncate">{host.name}</span>
          {#if !host.online}
            <span class="status-dot status-idle shrink-0" aria-hidden="true"
            ></span>
          {:else if host.attentionCount > 0}
            <Badge variant="warning" aria-hidden="true">
              {host.attentionCount}
            </Badge>
          {/if}
        </SegmentedControlItem>
      {/each}
    </SegmentedControl>
  </div>
{/if}

<style>
  .host-switcher {
    padding-inline: var(--sidebar-gutter);
  }
</style>
