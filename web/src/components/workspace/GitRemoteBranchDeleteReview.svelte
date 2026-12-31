<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitRemoteBranchDeletePreview } from "../../contracts/schemas";
  import type { GitRemoteUpdateController } from "../../hooks/workspace/git-remote-update-controller.svelte";
  import BranchCommitList from "./BranchCommitList.svelte";
  import GitRemoteTargetSummary from "./GitRemoteTargetSummary.svelte";
  import GitRemoteUpdateConfirmations from "./GitRemoteUpdateConfirmations.svelte";
  import PreviewIssues from "./PreviewIssues.svelte";

  let {
    update,
    preview,
  }: {
    update: GitRemoteUpdateController;
    preview: GitRemoteBranchDeletePreview;
  } = $props();

  const oid = $derived(preview.expectedOid.slice(0, 8));
  const editable = $derived(preview.blockers.length === 0);
</script>

<PreviewIssues blockers={preview.blockers} warnings={[]} />
{#if editable}
  <InlineNotice tone="danger">
    {m.s6_remote_delete_risk({ remote: preview.remote })}
  </InlineNotice>
{/if}
<PreviewIssues blockers={[]} warnings={preview.warnings} />

{#if preview.remote}
  <GitRemoteTargetSummary
    {preview}
    change={{ label: m.s6_remote_delete_commit(), value: preview.expectedOid }}
  />
{/if}

{#if editable}
  <div
    class="min-w-0 surface-panel p-3"
    data-testid="git-remote-delete-unmerged"
  >
    {#if preview.unmerged === null}
      <h4 class="text-xs font-medium">{m.s6_remote_delete_unmerged_title()}</h4>
      <p class="mt-1.5 text-sm text-destructive">
        {m.s6_remote_delete_unknown({ oid })}
      </p>
    {:else if preview.unmerged.total === 0}
      <p class="text-sm">{m.s6_remote_delete_merged()}</p>
    {:else}
      <ScrollArea viewportClasses="max-h-56" viewportProps={{ tabindex: 0 }}>
        <BranchCommitList
          title={m.s6_remote_delete_unmerged_title()}
          commits={preview.unmerged}
        />
      </ScrollArea>
    {/if}
  </div>
  <section
    class="min-w-0 space-y-1.5 surface-panel p-3"
    aria-label={m.s6_remote_delete_trackers()}
  >
    <h4 class="text-xs font-medium">{m.s6_remote_delete_trackers()}</h4>
    {#if preview.trackers.length === 0}
      <p class="text-xs text-muted-foreground">
        {m.s6_remote_delete_no_trackers()}
      </p>
    {:else}
      <ul class="space-y-1 text-xs">
        {#each preview.trackers as tracker (tracker.branch)}
          <li class="break-all">
            <span class="font-mono">{tracker.branch}</span>
            {#each tracker.worktreePaths as path (path)}
              <span class="block font-mono text-muted-foreground">{path}</span>
            {/each}
          </li>
        {/each}
      </ul>
    {/if}
  </section>
  <InlineNotice tone="info">
    {m.s6_remote_delete_lease({ oid })}
    {preview.unmerged
      ? m.s6_remote_update_recovery({ oid })
      : m.s6_remote_update_no_recovery({ oid })}
  </InlineNotice>

  <GitRemoteUpdateConfirmations
    {update}
    sessions={preview.sessions}
    sessionLabel={m.s6_remote_delete_session_ack({
      count: String(preview.sessions.length),
    })}
    lossLabel={preview.unmerged
      ? m.s6_remote_delete_unmerged_ack({
          count: String(preview.unmerged.total),
        })
      : m.s6_remote_delete_unknown_ack({ oid })}
    label={m.s6_remote_delete_ack({
      remote: preview.remote,
      branch: preview.target,
    })}
  />
{/if}
