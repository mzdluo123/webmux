<script lang="ts">
  import type { ComponentProps } from "svelte";
  import LazyModule from "../shared/LazyModule.svelte";
  import type ConnectionGate from "./ConnectionGate.svelte";

  const loadConnectionGate = () => import("./ConnectionGate.svelte");

  let {
    token = $bindable(""),
    ...rest
  }: ComponentProps<typeof ConnectionGate> = $props();
</script>

<LazyModule load={loadConnectionGate}>
  {#snippet children(page)}<page.default bind:token {...rest} />{/snippet}
</LazyModule>
