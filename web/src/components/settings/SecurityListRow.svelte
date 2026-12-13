<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    children,
    action,
  }: {
    children: Snippet;
    action?: Snippet;
  } = $props();
</script>

<div
  class="flex flex-wrap items-start justify-between gap-3 p-3 sm:flex-nowrap"
>
  <div class="min-w-0 flex-1 space-y-1">
    {@render children()}
  </div>
  {#if action}
    <div class="shrink-0">
      {@render action()}
    </div>
  {/if}
</div>
