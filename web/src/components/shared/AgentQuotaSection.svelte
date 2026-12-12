<script lang="ts">
  import type { Snippet } from "svelte";
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";

  let {
    busy,
    onrefresh,
    children,
  }: {
    busy: boolean;
    onrefresh: () => void;
    children: Snippet;
  } = $props();
</script>

<section
  data-agent-quota-details
  aria-label={m.quota_section_title()}
  class="space-y-3 border-t pt-3 text-xs"
>
  <div class="flex items-center justify-between gap-2">
    <h3 class="font-medium text-foreground">{m.quota_section_title()}</h3>
    <Button variant="outline" size="xs" disabled={busy} onclick={onrefresh}>
      <IconRefresh
        class={["size-3.5 shrink-0", busy && "animate-spin"]}
        aria-hidden="true"
      />
      <span>{busy ? m.quota_refreshing() : m.quota_refresh_now()}</span>
    </Button>
  </div>
  {@render children()}
</section>
