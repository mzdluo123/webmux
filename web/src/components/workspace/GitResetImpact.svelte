<script lang="ts">
  import { KeyValueSummary } from "$lib/components/ui/key-value-summary";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitResetPreview } from "../../contracts/schemas";
  import BranchCommitList from "./BranchCommitList.svelte";

  // Where the branch moves, what that does to the index and the files, and
  // which commits and uncommitted changes it takes away.
  let { preview }: { preview: GitResetPreview } = $props();

  const commit = (oid: string, subject: string) =>
    `${oid.slice(0, 8)} ${subject}`.trim();

  const indexEffect = $derived.by(() => {
    const count = String(preview.stagedCount);
    switch (preview.mode) {
      case "soft":
        return preview.stagedCount > 0
          ? m.s6_reset_index_soft_staged({ count })
          : m.s6_reset_index_soft();
      case "mixed":
        return preview.stagedCount > 0
          ? m.s6_reset_index_mixed_staged({ count })
          : m.s6_reset_index_target();
      case "hard":
        return preview.stagedCount > 0
          ? m.s6_reset_index_hard_staged({ count })
          : m.s6_reset_index_target();
    }
  });
  const filesEffect = $derived(
    preview.mode !== "hard"
      ? m.s6_reset_files_kept()
      : preview.discardedTotal > 0
        ? m.s6_reset_files_discarded({ count: String(preview.discardedTotal) })
        : m.s6_reset_files_hard_clean(),
  );
  const unlisted = $derived(
    preview.discardedTotal - preview.discardedPaths.length,
  );
</script>

<KeyValueSummary
  rows={[
    ...(preview.currentBranch
      ? [{ label: m.s6_reset_branch(), value: preview.currentBranch }]
      : []),
    { label: m.s6_reset_worktree(), value: preview.worktreePath, mono: true },
    ...(preview.headOid
      ? [
          {
            label: m.s6_reset_from(),
            value: commit(preview.headOid, preview.headSubject),
          },
        ]
      : []),
    ...(preview.targetOid
      ? [
          {
            label: m.s6_reset_to(),
            value: commit(preview.targetOid, preview.targetSubject),
          },
          { label: m.s6_reset_index(), value: indexEffect },
          { label: m.s6_reset_files(), value: filesEffect },
        ]
      : []),
  ]}
/>

{#if preview.leaving.total > 0}
  <BranchCommitList title={m.s6_reset_leaving()} commits={preview.leaving} />
{/if}
{#if preview.joining.total > 0}
  <BranchCommitList title={m.s6_reset_joining()} commits={preview.joining} />
{/if}

{#if preview.discardedTotal > 0}
  <section class="min-w-0 space-y-1.5" aria-label={m.s6_reset_discarded()}>
    <h4 class="text-xs font-medium">
      {m.s6_reset_discarded()}<span
        class="ml-1 text-muted-foreground tabular-nums"
        >{m.s8_commit_count_parens({
          count: String(preview.discardedTotal),
        })}</span
      >
    </h4>
    <div class="surface-panel" data-testid="git-reset-discarded-list">
      <ScrollArea viewportClasses="max-h-28">
        <ul class="space-y-0.5 p-2 font-mono text-xs">
          {#each preview.discardedPaths as path (path)}
            <li class="break-all text-destructive">{path}</li>
          {/each}
        </ul>
      </ScrollArea>
    </div>
    {#if unlisted > 0}
      <p class="text-xs text-muted-foreground">
        {m.s6_reset_discarded_more({ count: String(unlisted) })}
      </p>
    {/if}
  </section>
{/if}
