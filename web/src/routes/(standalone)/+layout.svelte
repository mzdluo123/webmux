<script lang="ts">
  import type { Snippet } from "svelte";
  import { routeViews } from "../../app/route-context";
  let { children }: { children?: Snippet } = $props();
  const views = routeViews();
</script>

{@render views.standalone()}
{@render children?.()}
