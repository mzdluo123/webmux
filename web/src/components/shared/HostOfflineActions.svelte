<script lang="ts">
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import { refreshHostCatalog } from "../../hooks/shared/hosts.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let { name }: { name: string } = $props();
</script>

<span class="status-dot status-idle shrink-0" aria-hidden="true"></span>
<span class="shrink-0 font-normal text-muted-foreground"
  >{m.host_status_offline()}</span
>
<Button
  variant="quiet"
  size="icon-xs"
  aria-label={`${m.host_retry()} · ${name}`}
  title={`${m.host_retry()} · ${name}`}
  onclick={() => refreshHostCatalog()}
>
  <IconRefresh aria-hidden="true" />
</Button>
