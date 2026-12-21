<script lang="ts">
  import type { Snippet } from "svelte";
  import { useBottomDockLift } from "../../hooks/shared/bottom-dock.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let { items }: { items: ReadonlySet<Snippet> } = $props();
  const lift = useBottomDockLift(
    () => items.size > 0,
    "[data-bottom-dock], [data-reconnect-indicator]",
  );
</script>

{#if items.size}
  <div
    role="region"
    aria-label={m.feedback_region()}
    class="fixed inset-x-2 bottom-[var(--notice-bottom)] z-50 mx-auto max-h-[min(50dvh,calc(100dvh-var(--notice-bottom)-var(--safe-top)-1rem))] max-w-2xl space-y-2 overflow-y-auto overscroll-contain p-1"
    style:--notice-bottom={`min(60dvh, max(var(--safe-bottom), ${lift()}px) + 0.5rem)`}
  >
    {#each items as item (item)}
      {@render item()}
    {/each}
  </div>
{/if}
