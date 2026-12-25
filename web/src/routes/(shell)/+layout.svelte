<script lang="ts">
  import { onDestroy, type Snippet } from "svelte";
  import { routeViews } from "../../app/route-context";
  let { children }: { children?: Snippet } = $props();
  const views = routeViews();
  onDestroy(views.leaveShell);
</script>

{@render views.shell()}
{@render children?.()}
