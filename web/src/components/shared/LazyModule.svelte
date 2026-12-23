<script lang="ts" module>
  const moduleCache = new WeakMap<() => Promise<unknown>, unknown>();
</script>

<script lang="ts" generics="T">
  import { untrack, type Snippet } from "svelte";
  import FloatingNotice from "./FloatingNotice.svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";

  let {
    load,
    label,
    floating = false,
    onclose,
    children,
  }: {
    load: () => Promise<T>;
    label: string;
    floating?: boolean;
    onclose?: () => void;
    children: Snippet<[T]>;
  } = $props();

  let resolved = $state.raw<T | undefined>(
    untrack(() => moduleCache.get(load) as T | undefined),
  );
  let failed = $state(false);
  let attempt = $state(0);

  $effect(() => {
    const loader = load;
    void attempt;
    const hit = moduleCache.get(loader) as T | undefined;
    if (hit !== undefined) {
      resolved = hit;
      failed = false;
      return;
    }
    resolved = undefined;
    failed = false;
    let active = true;
    void loader()
      .then((mod) => {
        moduleCache.set(loader, mod);
        if (active) resolved = mod;
      })
      .catch(() => {
        if (active) failed = true;
      });
    return () => {
      active = false;
    };
  });
</script>

{#if resolved !== undefined}
  {@render children(resolved)}
{:else if failed}
  <FloatingNotice {floating}>
    <div class:p-4={!floating}>
      <InlineNotice tone="danger" surface={floating ? "floating" : undefined}>
        {m.s1_load_target_failed_retry({ label })}
        {#snippet actions()}
          <Button variant="outline" size="sm" onclick={() => (attempt += 1)}
            >{m.host_retry()}</Button
          >
          {#if onclose}
            <Button variant="outline" size="sm" onclick={onclose}
              >{m.s1_close()}</Button
            >
          {/if}
        {/snippet}
      </InlineNotice>
    </div>
  </FloatingNotice>
{/if}
