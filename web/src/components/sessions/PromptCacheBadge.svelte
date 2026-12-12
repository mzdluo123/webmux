<script lang="ts">
  import IconBellRinging from "~icons/tabler/bell-ringing";
  import IconClock from "~icons/tabler/clock";
  import { Badge } from "$lib/components/ui/badge";
  import { m } from "$lib/paraglide/messages.js";
  import type { PromptCache } from "../../contracts/schemas";
  import {
    isPromptCacheWarning,
    promptCacheRemainingSeconds,
  } from "../../domains/sessions/prompt-cache.svelte";

  let {
    cache,
    now,
    activeChat,
  }: {
    cache: PromptCache | undefined;
    now: number;
    activeChat: boolean;
  } = $props();

  const remaining = $derived(
    activeChat ? promptCacheRemainingSeconds(cache, now) : null,
  );
  const warning = $derived(activeChat && isPromptCacheWarning(cache, now));
</script>

{#if warning && remaining !== null}
  <Badge
    variant="warning"
    aria-label={m.prompt_cache_countdown_label({ seconds: String(remaining) })}
    title={m.prompt_cache_countdown_label({ seconds: String(remaining) })}
  >
    {#if cache?.alertSubscribed}
      <IconBellRinging class="size-3 shrink-0" aria-hidden="true" />
    {:else}
      <IconClock class="size-3 shrink-0" aria-hidden="true" />
    {/if}
    <span class="tabular-nums"
      >{m.prompt_cache_countdown_badge({ seconds: String(remaining) })}</span
    >
  </Badge>
{:else if cache?.alertSubscribed}
  <span
    class="inline-flex shrink-0 items-center text-muted-foreground"
    aria-label={m.prompt_cache_subscribed_title()}
    title={m.prompt_cache_subscribed_title()}
  >
    <IconBellRinging class="size-3.5" aria-hidden="true" />
    <span class="sr-only">{m.prompt_cache_subscribed_badge()}</span>
  </span>
{/if}
