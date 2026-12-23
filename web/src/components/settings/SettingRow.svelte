<script lang="ts">
  import type { Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { Label } from "$lib/components/ui/label";

  let {
    label,
    forId,
    description,
    descriptionId,
    error,
    inline = false,
    showReset = false,
    resetLabel = "",
    resetDisabled = false,
    onreset,
    control,
  }: {
    label: string;
    forId?: string;
    description?: string;
    descriptionId?: string;
    error?: string;
    inline?: boolean;
    showReset?: boolean;
    resetLabel?: string;
    resetDisabled?: boolean;
    onreset?: () => void;
    control: Snippet;
  } = $props();
</script>

<div
  class={inline
    ? "flex items-center justify-between gap-4 border-b py-3.5 first:pt-0 last:border-0 last:pb-0"
    : "flex flex-col gap-2.5 border-b py-3.5 first:pt-0 last:border-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-4"}
>
  <div class="min-w-0 flex-1 space-y-1">
    {#if forId}
      <Label for={forId}>{label}</Label>
    {:else}
      <p class="text-sm font-medium">{label}</p>
    {/if}
    {#if description}
      <p id={descriptionId} class="text-xs text-muted-foreground">
        {description}
      </p>
    {/if}
    {#if error}
      <p
        id={forId ? `${forId}-error` : undefined}
        role="alert"
        class="text-xs text-destructive"
      >
        {error}
      </p>
    {/if}
  </div>
  <div class="flex shrink-0 flex-wrap items-center gap-2 sm:justify-end">
    {@render control()}
    {#if showReset && onreset}
      <Button
        variant="quiet"
        size="sm"
        disabled={resetDisabled}
        onclick={onreset}>{resetLabel}</Button
      >
    {/if}
  </div>
</div>
