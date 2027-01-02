<script lang="ts">
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    GitBranchItem,
    GitWorktreeContext,
  } from "../../contracts/git-workbench-schemas";
  import {
    resolveGitBranchActions,
    resolveGitBranchUpstream,
    type GitSharedBranchActionKind,
  } from "../../domains/workspace/git-branches-model";
  import { InlineNotice } from "$lib/components/ui/inline-notice";

  let {
    activeBranch,
    context,
    branchFilter = null,
    onRouteOp,
  }: {
    activeBranch: GitBranchItem | null;
    context: GitWorktreeContext;
    branchFilter?: string | null;
    onRouteOp: (kind: GitSharedBranchActionKind, item: GitBranchItem) => void;
  } = $props();

  const activeUpstream = $derived(
    activeBranch ? resolveGitBranchUpstream(activeBranch) : null,
  );
  const activeActions = $derived(
    activeBranch
      ? resolveGitBranchActions({
          item: activeBranch,
          context,
          branchFilter,
        })
      : [],
  );
</script>

{#if !activeBranch}
  <p class="text-xs text-muted-foreground">
    {m.s6_branch_detail_empty()}
  </p>
{:else}
  {@const checkout = activeActions.find((a) => a.kind === "checkout")}
  {@const create = activeActions.find((a) => a.kind === "create-branch-from")}
  {@const worktree = activeActions.find((a) => a.kind === "open-new-worktree")}
  {@const compare = activeActions.find((a) => a.kind === "compare-head")}
  {@const push = activeActions.find((a) => a.kind === "push")}
  {@const update = activeActions.find((a) => a.kind === "fast-forward")}
  {@const remove = activeActions.find(
    (a) => (a.kind === "delete" || a.kind === "delete-tag") && !a.disabled,
  )}
  <div class="space-y-3" data-testid="git-branch-detail-card">
    <div>
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <h3 class="font-mono text-sm font-semibold break-all text-foreground">
          {activeBranch.name}
        </h3>
        <Badge variant="outline">
          {#if activeBranch.kind === "tag"}
            {activeBranch.tagKind === "annotated"
              ? m.s6_tag_annotated()
              : m.s6_tag_lightweight()}
          {:else if activeBranch.kind === "local"}
            {m.s6_branch_kind_local()}
          {:else}
            {m.s6_branch_kind_remote_ref()}
          {/if}
        </Badge>
        {#if activeBranch.kind === "tag" && activeBranch.tagSigned}
          <Badge variant="info">{m.s6_tag_signed()}</Badge>
        {/if}
      </div>
      <p class="mt-1 text-xs wrap-anywhere text-muted-foreground">
        {m.s6_branch_points_to_commit({
          shortHead: activeBranch.shortHead,
          subject: activeBranch.subject,
        })}
      </p>
    </div>

    {#if activeBranch.kind === "tag"}
      <div class="space-y-1.5 surface-panel p-2.5 text-xs">
        <p class="font-mono break-all text-muted-foreground">
          {m.s6_tag_target_commit_oid({ oid: activeBranch.head })}
        </p>
        {#if activeBranch.tagOid}
          <p class="font-mono break-all text-muted-foreground">
            {m.s6_tag_object_oid({ oid: activeBranch.tagOid })}
          </p>
        {/if}
        {#if activeBranch.taggerName}
          <p class="wrap-anywhere text-muted-foreground">
            {m.s6_tag_tagger_label({ name: activeBranch.taggerName })}
            {#if activeBranch.taggerEmail}
              &lt;{activeBranch.taggerEmail}&gt;
            {/if}
            {#if activeBranch.taggedAt}
              · {activeBranch.taggedAt}
            {/if}
          </p>
        {/if}
        {#if activeBranch.tagMessage}
          <p class="pt-1 whitespace-pre-wrap wrap-anywhere text-foreground">
            {activeBranch.tagMessage}
          </p>
        {/if}
      </div>
    {:else if activeBranch.kind === "local" && activeUpstream}
      <div class="surface-panel p-2.5 text-xs">
        <p class="wrap-anywhere">{activeUpstream.detailText}</p>
      </div>
    {/if}

    {#if activeBranch.occupiedBy}
      <InlineNotice tone="warning">
        {m.s6_branch_occupied_notice_before()}
        <span class="font-mono break-all"
          >{activeBranch.occupiedBy.worktreePath}</span
        >
        {m.s6_branch_occupied_notice_after({
          count: activeBranch.occupiedBy.activeSessions,
        })}
      </InlineNotice>
    {/if}

    <div class="flex flex-wrap items-center gap-2">
      {#if activeBranch.occupiedBy}
        <Button
          size="sm"
          wrap
          onclick={() => onRouteOp("open-occupied-worktree", activeBranch)}
        >
          {m.s6_branch_open_occupied_worktree()}
        </Button>
      {:else if checkout}
        <Button
          size="sm"
          wrap
          onclick={() => onRouteOp(checkout.kind, activeBranch)}
        >
          {activeBranch.kind === "remote"
            ? m.s6_branch_checkout_and_track()
            : m.s6_branch_checkout_current_worktree()}
        </Button>
      {/if}
      {#if create}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp(create.kind, activeBranch)}
        >
          {create.label}
        </Button>
      {/if}
      {#if worktree}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp(worktree.kind, activeBranch)}
        >
          {worktree.label}
        </Button>
      {/if}
      {#if compare}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp(compare.kind, activeBranch)}
        >
          {compare.label}
        </Button>
      {/if}
      <Button
        size="sm"
        wrap
        variant="outline"
        onclick={() => onRouteOp("filter-log", activeBranch)}
      >
        {m.s6_branch_view_in_log()}
      </Button>
    </div>

    <div class="flex flex-wrap items-center gap-2 border-t pt-3">
      {#if update}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp(update.kind, activeBranch)}
        >
          {update.label}
        </Button>
      {/if}
      {#if push && activeBranch.name === context.checkedOutBranch}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp(push.kind, activeBranch)}
        >
          {push.label}
        </Button>
      {/if}
      {#if activeBranch.kind === "local"}
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp("rename-branch", activeBranch)}
          data-testid="git-branch-detail-rename-btn"
        >
          {m.s6_branch_rename_action()}
        </Button>
        <Button
          size="sm"
          wrap
          variant="outline"
          onclick={() => onRouteOp("set-upstream", activeBranch)}
          data-testid="git-branch-detail-upstream-btn"
        >
          {m.s6_branch_set_upstream_action()}
        </Button>
      {/if}
      <Button
        size="sm"
        wrap
        variant="outline"
        onclick={() => onRouteOp("create-tag", activeBranch)}
        data-testid="git-branch-detail-create-tag-btn"
      >
        {m.s6_create_tag_ellipsis()}
      </Button>
      {#if remove}
        <Button
          size="sm"
          wrap
          variant="destructive"
          onclick={() => onRouteOp(remove.kind, activeBranch)}
          data-testid={remove.kind === "delete-tag"
            ? "git-branch-detail-delete-tag-btn"
            : undefined}
        >
          {remove.label}
        </Button>
      {/if}
    </div>
  </div>
{/if}
