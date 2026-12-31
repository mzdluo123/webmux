<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitRemoteUpdateController } from "../../hooks/workspace/git-remote-update-controller.svelte";
  import GitDialogFooter from "./GitDialogFooter.svelte";
  import GitForcePushReview from "./GitForcePushReview.svelte";
  import GitRemoteBranchDeleteReview from "./GitRemoteBranchDeleteReview.svelte";
  import GitRemoteUpdateOutcome from "./GitRemoteUpdateOutcome.svelte";
  import GitReviewBody from "./GitReviewBody.svelte";

  // Review and outcome of the two updates that discard commits at a remote.
  let { update }: { update: GitRemoteUpdateController } = $props();

  const deleting = $derived(update.kind === "remote_branch_delete");
</script>

<ResponsiveDialog
  title={deleting ? m.s6_remote_delete_title() : m.s6_force_title()}
  description={deleting ? m.s6_remote_delete_desc() : m.s6_force_desc()}
  drawerFullScreen
  pinDrawerHeader
  truncateDrawerTitle
  busy={update.dialog.submitting}
  class="sm:max-w-[min(760px,calc(100vw-2rem))]"
  onclose={() => update.close()}
>
  <GitReviewBody
    testId="git-remote-update-dialog"
    resetScrollOn={update.dialog.error || update.result?.operationId}
  >
    {#if update.dialog.error}
      <InlineNotice tone="danger">
        {update.dialog.error}
        {#snippet actions()}
          <Button
            size="sm"
            variant="outline"
            disabled={update.dialog.loading ||
              update.dialog.submitting ||
              update.fetching}
            onclick={() => void update.refreshPreview()}
          >
            {m.s6_reset_refresh()}
          </Button>
        {/snippet}
      </InlineNotice>
    {/if}

    {#if update.result}
      <GitRemoteUpdateOutcome result={update.result} />
    {:else if update.forcePush}
      <GitForcePushReview {update} preview={update.forcePush} />
    {:else if update.deletion}
      <GitRemoteBranchDeleteReview {update} preview={update.deletion} />
    {:else if update.dialog.loading}
      <p class="py-4 text-xs text-muted-foreground" role="status">
        {m.s6_remote_update_loading()}
      </p>
    {/if}
  </GitReviewBody>

  {#snippet footer()}
    {#if update.result}
      <div class="flex flex-wrap justify-end gap-2 pt-1">
        <Button variant="outline" onclick={() => update.close()}>
          {m.s6_close()}
        </Button>
        {#if update.result.outcome !== "completed"}
          <Button
            wrap
            disabled={update.fetching}
            onclick={() => void update.fetchAndReview()}
            data-testid="git-remote-update-fetch-btn"
          >
            {update.fetching
              ? m.s6_remote_update_fetching()
              : m.s6_remote_update_fetch_review()}
          </Button>
        {/if}
      </div>
    {:else}
      <GitDialogFooter
        submitting={update.dialog.submitting}
        canConfirm={update.canConfirm}
        wrap
        confirmLabel={deleting
          ? m.s6_remote_delete_confirm()
          : m.s6_force_confirm()}
        submittingLabel={m.s6_executing_ellipsis()}
        confirmVariant="destructive"
        confirmTestId="git-remote-update-confirm-btn"
        onConfirm={() => void update.confirm()}
        onClose={() => update.close()}
      />
    {/if}
  {/snippet}
</ResponsiveDialog>
