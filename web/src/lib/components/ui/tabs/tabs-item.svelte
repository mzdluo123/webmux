<script lang="ts">
  import type { Snippet } from "svelte";
  import type { HTMLAttributes } from "svelte/elements";
  import { cn, type WithElementRef } from "$lib/utils.js";

  // Wraps a Tabs.Trigger together with an adjacent action (e.g. close button)
  // so the active underline spans the full tab cell.
  let {
    ref = $bindable(null),
    class: className,
    children,
    ...restProps
  }: WithElementRef<HTMLAttributes<HTMLDivElement>> & {
    children?: Snippet;
  } = $props();
</script>

<div
  bind:this={ref}
  data-slot="tabs-item"
  class={cn(
    "relative flex shrink-0 items-center self-stretch border-r first:border-l [&>[data-slot=tabs-trigger]]:h-auto [&>[data-slot=tabs-trigger]]:max-w-48 [&>[data-slot=tabs-trigger]]:after:hidden after:pointer-events-none after:absolute after:inset-x-1 after:bottom-0 after:h-0.5 after:rounded-sm after:bg-primary after:opacity-0 after:transition-opacity has-[>[aria-selected=true]]:after:opacity-100",
    className,
  )}
  {...restProps}
>
  {@render children?.()}
</div>
