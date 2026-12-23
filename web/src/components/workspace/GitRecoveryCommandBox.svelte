<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import IconCheck from "~icons/tabler/check";
  import IconCopy from "~icons/tabler/copy";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { useCopied } from "../../hooks/shared/copied.svelte";

  let {
    label,
    copyLabel,
    command,
    testId,
    copyButton = $bindable(null),
    bounded = false,
  }: {
    label: string;
    copyLabel: string;
    command: string;
    testId?: string;
    copyButton?: HTMLButtonElement | null;
    bounded?: boolean;
  } = $props();

  const copyFeedback = useCopied();

  function handleCopy() {
    if (!command) return;
    void copyFeedback.copy(command);
  }
</script>

<div class="space-y-1.5 surface-inset p-3 text-xs">
  <div class="flex items-center justify-between gap-2">
    <span class="font-semibold text-foreground">{label}</span>
    <Button
      bind:ref={copyButton}
      size="icon-sm"
      variant="ghost"
      aria-label={copyFeedback.failed
        ? `${copyLabel}: ${m.s1_copy_failed_clipboard()}`
        : copyLabel}
      title={copyFeedback.failed
        ? `${copyLabel}: ${m.s1_copy_failed_clipboard()}`
        : copyLabel}
      onclick={handleCopy}
    >
      {#if copyFeedback.copied}
        <IconCheck class="text-success" aria-hidden="true" />
      {:else}
        <IconCopy aria-hidden="true" />
      {/if}
    </Button>
  </div>
  {#if copyFeedback.failed}<p class="text-warning" role="status">
      {m.s3_copy_failed_manual()}
    </p>{/if}
  {#if bounded}
    <ScrollArea
      viewportClasses="max-h-20 overscroll-contain"
      viewportProps={{ tabindex: 0, "aria-label": label }}
    >
      {@render recoveryCommand()}
    </ScrollArea>
  {:else}
    {@render recoveryCommand()}
  {/if}
</div>

{#snippet recoveryCommand()}
  <code
    class="block font-mono break-all text-foreground select-all"
    data-testid={testId}>{command}</code
  >
{/snippet}
