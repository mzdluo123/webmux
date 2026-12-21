<script lang="ts">
  import IconBellOff from "~icons/tabler/bell-off";
  import IconBellRinging from "~icons/tabler/bell-ringing";
  import IconClock from "~icons/tabler/clock";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import { m } from "$lib/paraglide/messages.js";
  import type { PromptCache } from "../../contracts/schemas";
  import {
    formatPromptCacheDuration,
    isPromptCacheWarning,
    promptCacheRemainingSeconds,
  } from "../../domains/sessions/prompt-cache.svelte";
  import { usePromptCacheNow } from "../../hooks/sessions/prompt-cache-clock.svelte";
  import { navigate } from "../../platform/api";
  import { buildSettingsHref } from "../../platform/host-path";
  import { errorMessage } from "../../platform/error";
  import { primaryFeatureEnabled } from "../../platform/feature-host.svelte";
  import { hasLocalSubscription, pushStatus } from "../../platform/push";

  let {
    cache,
    ontoggle,
  }: {
    cache: PromptCache;
    ontoggle: (subscribed: boolean) => Promise<unknown>;
  } = $props();

  const clock = usePromptCacheNow(() => [cache], true);
  const remaining = $derived(promptCacheRemainingSeconds(cache, clock.now));
  const warning = $derived(isPromptCacheWarning(cache, clock.now));
  let saving = $state(false);
  const ttlMinutes = $derived(Math.max(1, Math.round(cache.ttlSeconds / 60)));

  let open = $state(false);
  let pushReady = $state<boolean | null>(null);
  let pushChecking = $state(false);
  let localError = $state("");

  async function checkPushReadiness() {
    if (!primaryFeatureEnabled("notifications") || pushChecking) return;
    pushChecking = true;
    try {
      const [status, localSubscription] = await Promise.all([
        pushStatus(),
        hasLocalSubscription(),
      ]);
      pushReady = status.available && localSubscription;
    } catch {
      pushReady = false;
    } finally {
      pushChecking = false;
    }
  }

  function onOpenChange(next: boolean) {
    open = next;
    localError = "";
    if (next && primaryFeatureEnabled("notifications")) {
      void checkPushReadiness();
    }
  }

  async function toggleSubscription() {
    if (saving) return;
    localError = "";
    saving = true;
    const next = !cache.alertSubscribed;
    try {
      await ontoggle(next);
      if (next && primaryFeatureEnabled("notifications")) {
        void checkPushReadiness();
      }
    } catch (err: unknown) {
      localError = m.prompt_cache_save_failed({ error: errorMessage(err) });
    } finally {
      saving = false;
    }
  }

  const triggerLabel = $derived.by(() => {
    if (warning && remaining !== null) {
      return m.prompt_cache_countdown_label({ seconds: String(remaining) });
    }
    if (remaining !== null && remaining > 0) {
      return `${m.prompt_cache_dialog_title()} · ${m.prompt_cache_status_active(
        {
          remaining: formatPromptCacheDuration(remaining),
        },
      )}`;
    }
    if (cache.alertSubscribed) return m.prompt_cache_subscribed_title();
    return m.prompt_cache_dialog_title();
  });

  function openPushSettings(event: MouseEvent) {
    if (
      event.button !== 0 ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    event.preventDefault();
    open = false;
    navigate(buildSettingsHref({ hash: "push" }));
  }
</script>

<Popover.Root {open} {onOpenChange}>
  <Popover.Trigger>
    {#snippet child({ props })}
      <Button
        {...props}
        variant="quiet"
        size="xs"
        class="shrink-0"
        aria-label={triggerLabel}
        title={triggerLabel}
      >
        {#if cache.alertSubscribed}
          <IconBellRinging
            class={["size-4 shrink-0", warning && "text-warning"]}
            aria-hidden="true"
          />
        {:else}
          <IconClock
            class={["size-4 shrink-0", warning && "text-warning"]}
            aria-hidden="true"
          />
        {/if}
        {#if warning && remaining !== null}
          <span class="font-medium text-warning tabular-nums">{remaining}s</span
          >
        {:else if remaining !== null && remaining > 0}
          <span class="tabular-nums max-sm:hidden"
            >{formatPromptCacheDuration(remaining)}</span
          >
        {/if}
      </Button>
    {/snippet}
  </Popover.Trigger>
  <Popover.Content
    role="dialog"
    aria-label={m.prompt_cache_dialog_title()}
    align="end"
    side="top"
    collisionPadding={16}
    class="max-h-(--bits-popover-content-available-height) w-[min(18rem,calc(100vw-2rem))] gap-3 overflow-y-auto"
  >
    <Popover.Header>
      <Popover.Title>{m.prompt_cache_dialog_title()}</Popover.Title>
      <Popover.Description>
        {m.prompt_cache_dialog_desc({ minutes: String(ttlMinutes) })}
      </Popover.Description>
    </Popover.Header>
    <div class="space-y-3 text-xs">
      <p class={["tabular-nums", warning ? "font-medium text-warning" : ""]}>
        {#if remaining !== null && remaining > 0}
          {m.prompt_cache_status_active({
            remaining: formatPromptCacheDuration(remaining),
          })}
        {:else if remaining === 0}
          {m.prompt_cache_status_expired()}
        {:else}
          {m.prompt_cache_status_idle()}
        {/if}
      </p>
      <Button
        variant="ghost"
        size="sm"
        class="w-full justify-start"
        aria-pressed={cache.alertSubscribed}
        disabled={saving}
        onclick={() => void toggleSubscription()}
      >
        {#if cache.alertSubscribed}
          <IconBellRinging class="size-4 shrink-0" aria-hidden="true" />
          <span
            >{m.prompt_cache_toggle_on({
              seconds: String(cache.warnBeforeSeconds),
            })}</span
          >
        {:else}
          <IconBellOff class="size-4 shrink-0" aria-hidden="true" />
          <span
            >{m.prompt_cache_toggle_off({
              seconds: String(cache.warnBeforeSeconds),
            })}</span
          >
        {/if}
      </Button>
      {#if localError}
        <p role="alert" class="text-destructive">{localError}</p>
      {/if}
      {#if primaryFeatureEnabled("notifications") && pushReady === false}
        <p class="leading-relaxed text-body">
          {m.prompt_cache_push_hint()}
          <a
            href={buildSettingsHref({ hash: "push" })}
            class="ml-1 font-medium text-foreground underline underline-offset-2"
            onclick={openPushSettings}>{m.prompt_cache_open_push_settings()}</a
          >
        </p>
      {/if}
    </div>
  </Popover.Content>
</Popover.Root>
