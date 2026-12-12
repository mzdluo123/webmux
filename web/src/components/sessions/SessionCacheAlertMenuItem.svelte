<script lang="ts">
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { SessionInfo } from "../../contracts/schemas";
  import { promptCacheAlerts } from "../../domains/sessions/prompt-cache.svelte";

  let { session }: { session: Pick<SessionInfo, "id" | "state" | "agent"> } =
    $props();

  const cache = $derived(
    session.state === "active" ? session.agent?.promptCache : undefined,
  );
  const saving = $derived(promptCacheAlerts.isSaving(session.id));
</script>

{#if cache}
  <DropdownMenu.Item
    disabled={saving}
    onSelect={() =>
      void promptCacheAlerts.toggle(session.id, cache.alertSubscribed)}
  >
    {cache.alertSubscribed
      ? m.prompt_cache_menu_unsubscribe()
      : m.prompt_cache_menu_subscribe()}
  </DropdownMenu.Item>
{/if}
