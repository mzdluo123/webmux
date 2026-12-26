<script lang="ts">
  import type { Snippet } from "svelte";
  let { children, sessionId }: { children: Snippet; sessionId?: string } =
    $props();
</script>

<div
  data-user-message={sessionId}
  class="relative ml-auto w-fit max-w-[85%] min-w-0 space-y-1.5 rounded-lg bg-layer px-4 py-3 text-sm leading-relaxed text-foreground wrap-anywhere"
>
  {@render children()}
</div>
