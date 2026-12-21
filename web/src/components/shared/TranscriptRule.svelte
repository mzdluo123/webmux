<script lang="ts">
  import type { Snippet } from "svelte";
  let { children }: { children: Snippet } = $props();
</script>

<div class="flex items-center gap-3 py-1 text-xs text-muted-foreground">
  <span class="h-px flex-1 bg-border"></span>
  <span class="min-w-0 text-center wrap-anywhere">{@render children()}</span>
  <span class="h-px flex-1 bg-border"></span>
</div>
