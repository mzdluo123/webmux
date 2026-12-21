<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { worktreeUpstreamConfirmation as confirmation } from "../../platform/worktree-upstream";
  import LazyDialog from "../shared/LazyDialog.svelte";

  const loadWorktreeUpstreamDialog = () =>
    import("../shared/WorktreeUpstreamDialog.svelte");

  let {
    ready,
    uploadNotice = $bindable(""),
  }: { ready: boolean; uploadNotice?: string } = $props();
</script>

{#if $confirmation}
  <LazyDialog
    load={loadWorktreeUpstreamDialog}
    label={m.worktree_upstream_title()}
    onclose={() => confirmation.choose(null)}
  >
    {#snippet children(page)}<page.default />{/snippet}
  </LazyDialog>
{/if}

{#if ready && uploadNotice}
  <div
    class="fixed inset-x-2 top-2 z-50 flex items-start gap-2 rounded-lg border border-border bg-card p-3 text-sm shadow-panel"
    role="alert"
  >
    <p class="min-w-0 flex-1 break-all">{uploadNotice}</p>
    <Button variant="outline" size="sm" onclick={() => (uploadNotice = "")}
      >{m.s1_close()}</Button
    >
  </div>
{/if}
