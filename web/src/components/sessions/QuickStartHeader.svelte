<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";

  let { subtitle }: { subtitle: string } = $props();
</script>

<div class="flex flex-col items-center justify-end gap-2 px-4 text-center">
  <h1 class="text-2xl font-medium tracking-tight">
    {m.s1_quick_start_heading()}
  </h1>
  <p class="max-w-md text-sm text-muted-foreground">
    {subtitle}
  </p>
</div>
