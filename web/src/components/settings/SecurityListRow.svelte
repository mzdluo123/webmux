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

<div class="flex flex-wrap items-center justify-between gap-3 p-3">
  <div class="min-w-0 space-y-0.5">
    {@render children()}
  </div>
  {#if action}
    {@render action()}
  {/if}
</div>
