<script lang="ts">
  import type { ComponentProps } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import LazyModule from "../shared/LazyModule.svelte";
  import type SessionSwitcher from "./SessionSwitcher.svelte";

  const loadSessionSwitcher = () => import("./SessionSwitcher.svelte");

  let {
    open = $bindable(false),
    ...rest
  }: ComponentProps<typeof SessionSwitcher> = $props();

  let mounted = $state(false);
  $effect(() => {
    if (open) mounted = true;
  });
</script>

{#if mounted}
  <LazyModule
    load={loadSessionSwitcher}
    label={m.s1_quick_switch_session()}
    floating
    onclose={() => {
      open = false;
      mounted = false;
    }}
  >
    {#snippet children(page)}<page.default bind:open {...rest} />{/snippet}
  </LazyModule>
{/if}
