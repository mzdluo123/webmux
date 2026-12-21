<script lang="ts">
  import { onDestroy, type Snippet } from "svelte";
  import { routeViews } from "../../app/route-context";
  // Routes with only +page.ts supply a target without a child component.
  let { children }: { children?: Snippet } = $props();
  const views = routeViews();
  onDestroy(views.leaveShell);
</script>

{@render views.shell()}
{@render children?.()}
