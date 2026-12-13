<script lang="ts">
  import type { Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import * as Item from "$lib/components/ui/item";
  import TunnelStateBadge from "./TunnelStateBadge.svelte";
  import type { TunnelInfo } from "../../contracts/schemas";

  // Compact summary row for one remote access provider (Cloudflare Tunnel,
  // Tailscale, Official Relay) inside the unified Remote Access card.
  let {
    id,
    title,
    description,
    statusLabel,
    state,
    error,
    loadingText = "",
    href,
    manageLabel,
    summary,
    detail,
  }: {
    id: string;
    title: string;
    description: string;
    /** Accessible name of the status region. */
    statusLabel: string;
    /** Undefined while the status is still being read (or omitted for static rows). */
    state?: TunnelInfo["state"];
    error?: string;
    loadingText?: string;
    href: string;
    manageLabel: string;
    /** Next to the state badge, e.g. the mode. */
    summary?: Snippet;
    /** Under the state line, e.g. the public address. */
    detail?: Snippet;
  } = $props();
</script>

<Item.Root
  variant="divided"
  {id}
  tabindex={-1}
  class="scroll-mt-4 flex-wrap sm:flex-nowrap"
>
  <Item.Content class="min-w-0">
    <div class="flex flex-wrap items-center gap-2">
      <Item.Title>{title}</Item.Title>
      {#if state}
        <span
          aria-label={statusLabel}
          role="status"
          class="inline-flex flex-wrap items-center gap-2"
        >
          <TunnelStateBadge {state} />
          {#if summary}{@render summary()}{/if}
        </span>
      {:else if !error && loadingText}
        <span
          aria-label={statusLabel}
          class="text-xs text-muted-foreground"
          role="status">{loadingText}</span
        >
      {/if}
    </div>
    {#if error}
      <p role="alert" class="text-xs text-destructive wrap-anywhere">{error}</p>
    {:else if state && detail}
      <div class="text-xs text-muted-foreground">{@render detail()}</div>
    {:else}
      <Item.Description>{description}</Item.Description>
    {/if}
  </Item.Content>
  <Item.Actions class="shrink-0">
    <Button {href} variant="outline" size="sm">{manageLabel}</Button>
  </Item.Actions>
</Item.Root>
