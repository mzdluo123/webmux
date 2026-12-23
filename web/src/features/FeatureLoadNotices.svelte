<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import FloatingNotice from "../components/shared/FloatingNotice.svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import type { FeatureID } from "../contracts/feature-schemas";

  let { errors }: { errors: Partial<Record<FeatureID, string>> } = $props();
  let dismissed = $state<Partial<Record<FeatureID, string>>>({});
  const visibleErrors = $derived(
    Object.entries(errors).filter(
      ([id, message]) => dismissed[id as FeatureID] !== message,
    ),
  );
</script>

{#each visibleErrors as [id, message] (id)}
  <FloatingNotice>
    <InlineNotice tone="warning" surface="floating">
      {m.s1_feature_load_notice({ id, message: message ?? "" })}
      {#snippet actions()}
        <Button
          variant="ghost"
          size="sm"
          aria-label={m.s1_dismiss_feature_notice_aria({ id })}
          onclick={() => (dismissed = { ...dismissed, [id]: message })}
          >{m.s1_dismiss_notice()}</Button
        >
        <Button variant="outline" size="sm" onclick={() => location.reload()}
          >{m.s1_reload_page()}</Button
        >
      {/snippet}
    </InlineNotice>
  </FloatingNotice>
{/each}
