<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";

  let {
    name,
    onretry,
    onlocal,
  }: {
    name: string;
    onretry: () => void;
    onlocal: () => void;
  } = $props();
</script>

<main class="mx-auto max-w-xl space-y-4 p-6">
  <h1 class="text-2xl font-semibold">
    {m.host_offline_title({ name })}
  </h1>
  <InlineNotice tone="warning">
    {m.host_offline_description()}
  </InlineNotice>
  <div class="flex flex-wrap gap-2">
    <Button onclick={onretry}>{m.host_retry()}</Button>
    <Button variant="outline" onclick={onlocal}>
      {m.host_switch_to_local()}
    </Button>
  </div>
</main>
