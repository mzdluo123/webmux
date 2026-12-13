<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { hostCatalog } from "../../hooks/shared/hosts.svelte";

  const primaryName = $derived.by(() => {
    if (!hostCatalog.multiHost) return "";
    const local = hostCatalog.hosts.find((host) => host.local);
    return local?.name ?? hostCatalog.localId;
  });
</script>

{#if primaryName}
  <p class="text-xs text-muted-foreground">
    {m.settings_primary_host_scope({ name: primaryName })}
  </p>
{/if}
