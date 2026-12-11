<script lang="ts" module>
  const moduleCache = new WeakMap<() => Promise<unknown>, unknown>();
</script>

<script lang="ts" generics="T">
  import { untrack, type Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { InlineNotice } from "$lib/components/ui/inline-notice";

  let {
    load,
    label,
    children,
  }: {
    load: () => Promise<T>;
    label?: string;
    children: Snippet<[T]>;
  } = $props();

  let resolved = $state.raw<T | undefined>(
    untrack(() => moduleCache.get(load) as T | undefined),
  );
  let failed = $state(false);

  $effect(() => {
    const loader = load;
    const hit = moduleCache.get(loader) as T | undefined;
    if (hit !== undefined) {
      resolved = hit;
      failed = false;
      return;
    }
    let active = true;
    failed = false;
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
{:else if failed && label}
  <div class="p-4">
    <InlineNotice tone="danger">
      {m.s1_load_target_failed_retry({ label })}
    </InlineNotice>
  </div>
{/if}
