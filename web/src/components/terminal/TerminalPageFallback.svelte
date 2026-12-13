<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";

  let {
    label,
    error = "",
  }: {
    label: string;
    error?: string;
  } = $props();
</script>

<main class="mx-auto max-w-xl p-6" aria-busy={!error}>
  {#if error}
    <InlineNotice tone="warning">{error}</InlineNotice>
  {:else}
    <InlineNotice>{m.s1_loading_target({ label })}</InlineNotice>
  {/if}
</main>
