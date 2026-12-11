<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { worktreeUpstreamConfirmation as confirmation } from "../../platform/worktree-upstream";
  import LazyModule from "../shared/LazyModule.svelte";

  const loadWorktreeUpstreamDialog = () =>
    import("../shared/WorktreeUpstreamDialog.svelte");

  let {
    ready,
    uploadNotice = $bindable(""),
  }: { ready: boolean; uploadNotice?: string } = $props();
</script>

{#if $confirmation}
  <LazyModule load={loadWorktreeUpstreamDialog}>
    {#snippet children(page)}<page.default />{/snippet}
  </LazyModule>
{/if}

{#if ready && uploadNotice}
  <div
    class="fixed inset-x-2 top-2 z-50 flex items-start gap-2 rounded-md border bg-card p-3 text-sm shadow-lg"
    role="alert"
  >
    <p class="min-w-0 flex-1 break-all">{uploadNotice}</p>
    <Button variant="outline" size="sm" onclick={() => (uploadNotice = "")}
      >{m.s1_close()}</Button
    >
  </div>
{/if}
