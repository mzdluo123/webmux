<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { worktreeUpstreamConfirmation as confirmation } from "../../platform/worktree-upstream";
  import LazyDialog from "../shared/LazyDialog.svelte";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import FloatingNotice from "../shared/FloatingNotice.svelte";
  import { openSession } from "../../hooks/shared/shell.svelte";
  import type { createUploadFailures } from "./upload-failures";

  const loadWorktreeUpstreamDialog = () =>
    import("../shared/WorktreeUpstreamDialog.svelte");

  let {
    ready,
    uploads,
  }: { ready: boolean; uploads: ReturnType<typeof createUploadFailures> } =
    $props();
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

{#if ready}
  {#each uploads.items as [id, messages] (id)}
    <FloatingNotice>
      <InlineNotice tone="danger" surface="floating">
        <p class="font-medium">
          {m.feedback_upload_failed({ id, count: String(messages.length) })}
        </p>
        {#each messages as message, index (index)}
          <p>{message}</p>
        {/each}
        {#snippet actions()}
          <Button
            size="sm-touch"
            variant="outline"
            onclick={() => openSession({ id })}
            >{m.s3_qs_enter_session()}</Button
          >
          <Button
            size="sm-touch"
            variant="ghost"
            aria-label={m.feedback_upload_close({ id })}
            onclick={() => uploads.items.delete(id)}>{m.s1_close()}</Button
          >
        {/snippet}
      </InlineNotice>
    </FloatingNotice>
  {/each}
{/if}
