<script lang="ts" generics="T">
  import { untrack, type Snippet } from "svelte";
  import FloatingNotice from "./FloatingNotice.svelte";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { InlineNotice } from "$lib/components/ui/inline-notice";

  let {
    load,
    label,
    onclose,
    children,
  }: {
    load: () => Promise<T>;
    label: string;
    onclose: () => void;
    children: Snippet<[T]>;
  } = $props();
  const pending = untrack(() => load());
</script>

{#await pending then page}
  {@render children(page)}
{:catch}
  <FloatingNotice>
    <InlineNotice tone="danger" surface="floating">
      {m.s1_load_target_failed_retry({ label })}
      {#snippet actions()}
        <Button variant="outline" size="sm" onclick={onclose}
          >{m.s1_close()}</Button
        >
      {/snippet}
    </InlineNotice>
  </FloatingNotice>
{/await}
