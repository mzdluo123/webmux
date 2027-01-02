<script lang="ts">
  import type { GitPrecedingCommit } from "../../contracts/git-workbench-schemas";
  import type { createGitWorkbenchController } from "../../hooks/workspace/git-workbench-controller.svelte";
  import { m } from "$lib/paraglide/messages.js";
  import LazyDialog from "../shared/LazyDialog.svelte";

  let {
    controller,
    repositoryId,
    worktreeId,
    onCreateBranchFromHead,
    onPush,
    onFetchRemote,
    onFastForwardBranch,
  }: {
    controller: ReturnType<typeof createGitWorkbenchController>;
    repositoryId: string;
    worktreeId?: string;
    onCreateBranchFromHead: () => void;
    onPush: (branch?: string, preceding?: GitPrecedingCommit | null) => void;
    onFetchRemote: () => void;
    onFastForwardBranch: (branch: string) => void;
  } = $props();

  const remoteBranches = $derived(
    controller.view.branches.filter((b) => b.kind === "remote"),
  );
  const dialogLabel = $derived(m.s7_git_workbench());
</script>

{#if controller.view.commitPreview}
  {@const model = controller.view.commitPreview}
  <LazyDialog
    load={() => import("./GitCommitPreviewDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.closeCommitPreview()}
  >
    {#snippet children(page)}<page.default
        {model}
        commitMessage={controller.view.commitMessage}
        {repositoryId}
        {worktreeId}
        submitting={controller.staging.commitSubmitting}
        uncertainBlocked={controller.operations.hasUncertainUnresolved ||
          controller.view.lastCommitOutcome?.status === "uncertain"}
        acknowledgePushedAmend={controller.commitOptions.acknowledgePushedAmend}
        onAcknowledgePushedAmendChange={(checked) =>
          controller.commitOptions.setAcknowledgePushedAmend(checked)}
        onConfirm={() =>
          void controller.confirmCommit((branch, preceding) =>
            onPush(branch, preceding),
          )}
        onRefreshPreview={() => void controller.refreshCommitPreview()}
        {onCreateBranchFromHead}
        onClose={() => controller.closeCommitPreview()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.push.open}
  <LazyDialog
    load={() => import("./GitPushDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.push.closeDialog()}
  >
    {#snippet children(page)}<page.default
        push={controller.push}
        {onFetchRemote}
        {onFastForwardBranch}
        onMergeRemoteBranch={(remoteRef) =>
          void controller.divergence.openMergePreview("remote", remoteRef)}
        onRebaseOntoRemoteBranch={(remoteRef) =>
          void controller.divergence.openRebasePreview("remote", remoteRef)}
        onForcePush={worktreeId
          ? (branch) => {
              controller.push.closeDialog();
              void controller.remoteUpdate.openForcePush(branch);
            }
          : undefined}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.divergence.previewOpen}
  <LazyDialog
    load={() => import("./GitDivergencePreviewDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.divergence.closePreview()}
  >
    {#snippet children(page)}<page.default
        kind={controller.divergence.previewKind}
        preview={controller.divergence.preview}
        loading={controller.divergence.loadingPreview}
        submitting={controller.divergence.submitting}
        dialogError={controller.divergence.dialogError}
        acknowledgeSessions={controller.divergence.acknowledgeSessions}
        onAcknowledgeSessionsChange={(checked) =>
          controller.divergence.setAcknowledgeSessions(checked)}
        onConfirm={() => void controller.divergence.confirmDivergence()}
        onClose={() => controller.divergence.closePreview()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.divergence.abortOpen}
  <LazyDialog
    load={() => import("./GitAbortOperationDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.divergence.closeAbortPreview()}
  >
    {#snippet children(page)}<page.default
        abortPreview={controller.divergence.abortPreview}
        fetching={controller.divergence.loadingPreview}
        busy={controller.divergence.submitting}
        errorMessage={controller.divergence.dialogError}
        acknowledged={controller.divergence.acknowledgeSessions}
        onAcknowledgeChange={(checked) =>
          controller.divergence.setAcknowledgeSessions(checked)}
        onConfirmAbort={() => void controller.divergence.confirmAbort()}
        onDismiss={() => controller.divergence.closeAbortPreview()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.reset.kind}
  <LazyDialog
    load={() => import("./GitResetDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.reset.close()}
  >
    {#snippet children(page)}<page.default
        reset={controller.reset}
        onOpenCommit={() => {
          controller.reset.close();
          controller.setMode("commit");
        }}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.rebasePlan.open}
  <LazyDialog
    load={() => import("./GitRebasePlanDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.rebasePlan.close()}
  >
    {#snippet children(page)}<page.default
        plan={controller.rebasePlan}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.remoteUpdate.kind}
  <LazyDialog
    load={() => import("./GitRemoteUpdateDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.remoteUpdate.close()}
  >
    {#snippet children(page)}<page.default
        update={controller.remoteUpdate}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.stash.dialogs.createOpen}
  <LazyDialog
    load={() => import("./GitStashCreateDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.stash.dialogs.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        message={controller.stash.dialogs.createMessage}
        includeUntracked={controller.stash.dialogs.createIncludeUntracked}
        keepIndex={controller.stash.dialogs.createKeepIndex}
        preview={controller.stash.dialogs.createPreview}
        loading={controller.stash.dialogs.loadingPreview}
        submitting={controller.stash.dialogs.submitting}
        acknowledgeSessions={controller.stash.dialogs.acknowledgeSessions}
        dialogError={controller.stash.dialogs.dialogError}
        onMessageChange={(val) =>
          controller.stash.dialogs.setCreateMessage(val)}
        onIncludeUntrackedChange={(checked) =>
          controller.stash.dialogs.setCreateIncludeUntracked(checked)}
        onKeepIndexChange={(checked) =>
          controller.stash.dialogs.setCreateKeepIndex(checked)}
        onAcknowledgeSessionsChange={(checked) =>
          controller.stash.dialogs.setAcknowledgeSessions(checked)}
        onConfirm={() => void controller.stash.dialogs.confirmCreate()}
        onClose={() => controller.stash.dialogs.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.stash.dialogs.applyOpen}
  <LazyDialog
    load={() => import("./GitStashApplyDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.stash.dialogs.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        mode={controller.stash.dialogs.applyMode}
        reinstateIndex={controller.stash.dialogs.applyReinstateIndex}
        target={controller.stash.dialogs.applyTarget}
        preview={controller.stash.dialogs.applyPreview}
        loading={controller.stash.dialogs.loadingPreview}
        submitting={controller.stash.dialogs.submitting}
        acknowledgeSessions={controller.stash.dialogs.acknowledgeSessions}
        dialogError={controller.stash.dialogs.dialogError}
        onModeChange={(mode) => controller.stash.dialogs.setApplyMode(mode)}
        onReinstateIndexChange={(checked) =>
          controller.stash.dialogs.setApplyReinstateIndex(checked)}
        onAcknowledgeSessionsChange={(checked) =>
          controller.stash.dialogs.setAcknowledgeSessions(checked)}
        onConfirm={() => void controller.stash.dialogs.confirmApply()}
        onClose={() => controller.stash.dialogs.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.stash.dialogs.dropOpen}
  <LazyDialog
    load={() => import("./GitStashDropDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.stash.dialogs.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        target={controller.stash.dialogs.dropTarget}
        preview={controller.stash.dialogs.dropPreview}
        loading={controller.stash.dialogs.loadingPreview}
        submitting={controller.stash.dialogs.submitting}
        dialogError={controller.stash.dialogs.dialogError}
        onConfirm={() => void controller.stash.dialogs.confirmDrop()}
        onClose={() => controller.stash.dialogs.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.refsManage.renameOpen}
  <LazyDialog
    load={() => import("./GitBranchRenameDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.refsManage.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        oldName={controller.refsManage.renameOldName}
        newName={controller.refsManage.renameNewName}
        preview={controller.refsManage.renamePreview}
        loading={controller.refsManage.loadingPreview}
        submitting={controller.refsManage.submitting}
        acknowledgeSessions={controller.refsManage.renameAckSessions}
        dialogError={controller.refsManage.dialogError}
        onNewNameChange={(val) => controller.refsManage.setRenameNewName(val)}
        onAcknowledgeSessionsChange={(checked) =>
          controller.refsManage.setRenameAckSessions(checked)}
        onConfirm={() => void controller.refsManage.confirmRename()}
        onClose={() => controller.refsManage.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.refsManage.upstreamOpen}
  <LazyDialog
    load={() => import("./GitBranchUpstreamDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.refsManage.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        branchName={controller.refsManage.upstreamBranch}
        currentUpstream={controller.refsManage.upstreamCurrent}
        selection={controller.refsManage.upstreamSelection}
        {remoteBranches}
        submitting={controller.refsManage.submitting}
        dialogError={controller.refsManage.dialogError}
        onSelectionChange={(val) =>
          controller.refsManage.setUpstreamSelection(val)}
        onConfirmSet={() =>
          void controller.refsManage.confirmSetUpstream(false)}
        onConfirmUnset={() =>
          void controller.refsManage.confirmSetUpstream(true)}
        onClose={() => controller.refsManage.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.refsManage.tagCreateOpen}
  <LazyDialog
    load={() => import("./GitTagCreateDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.refsManage.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        targetOid={controller.refsManage.tagTargetOid}
        targetLabel={controller.refsManage.tagTargetLabel}
        tagName={controller.refsManage.tagName}
        tagKind={controller.refsManage.tagKind}
        tagMessage={controller.refsManage.tagMessage}
        submitting={controller.refsManage.submitting}
        dialogError={controller.refsManage.dialogError}
        onTagNameChange={(val) => controller.refsManage.setTagName(val)}
        onTagKindChange={(val) => controller.refsManage.setTagKind(val)}
        onTagMessageChange={(val) => controller.refsManage.setTagMessage(val)}
        onConfirm={() => void controller.refsManage.confirmCreateTag()}
        onClose={() => controller.refsManage.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.refsManage.tagDeleteOpen && controller.refsManage.tagDeleteTarget}
  {@const target = controller.refsManage.tagDeleteTarget}
  <LazyDialog
    load={() => import("./GitTagDeleteDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.refsManage.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        {target}
        submitting={controller.refsManage.submitting}
        dialogError={controller.refsManage.dialogError}
        onConfirm={() => void controller.refsManage.confirmDeleteTag()}
        onClose={() => controller.refsManage.closeDialogs()}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.refsManage.remotes.editOpen || controller.refsManage.remotes.removeTarget}
  <LazyDialog
    load={() => import("./GitRemotesDialogs.svelte")}
    label={dialogLabel}
    onclose={() => controller.refsManage.remotes.closeDialogs()}
  >
    {#snippet children(page)}<page.default
        remotes={controller.refsManage.remotes}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.fileInspector.open}
  <LazyDialog
    load={() => import("./GitFileInspectorDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.fileInspector.close()}
  >
    {#snippet children(page)}<page.default
        inspector={controller.fileInspector}
        hasWorktree={Boolean(worktreeId)}
        onJumpToCommit={(oid) => controller.inspectCommitInLog(oid)}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.shelf.dialog.state.mode}
  <LazyDialog
    load={() => import("./GitPatchDialog.svelte")}
    label={dialogLabel}
    onclose={controller.shelf.dialog.close}
  >
    {#snippet children(page)}<page.default
        dialog={controller.shelf.dialog}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.shelf.deleteTarget}
  {@const entry = controller.shelf.deleteTarget}
  <LazyDialog
    load={() => import("./GitShelfDeleteDialog.svelte")}
    label={dialogLabel}
    onclose={controller.shelf.closeDelete}
  >
    {#snippet children(page)}<page.default
        {entry}
        submitting={controller.shelf.deleting}
        dialogError={controller.shelf.deleteError}
        onConfirm={() => void controller.shelf.confirmDelete()}
        onClose={controller.shelf.closeDelete}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.changelists.dialog}
  {@const changelist = controller.changelists.dialog}
  <LazyDialog
    load={() => import("./GitChangelistDialog.svelte")}
    label={dialogLabel}
    onclose={controller.changelists.closeDialog}
  >
    {#snippet children(page)}<page.default
        kind={changelist.kind}
        name={changelist.name}
        lists={controller.changelists.tools.lists}
        submitting={controller.changelists.saving}
        dialogError={controller.changelists.dialogError}
        onNameChange={controller.changelists.setDialogName}
        onMove={(listId) => void controller.changelists.moveTo(listId)}
        onNewList={controller.changelists.nameNewList}
        onConfirm={() => void controller.changelists.confirmDialog()}
        onClose={controller.changelists.closeDialog}
      />{/snippet}
  </LazyDialog>
{/if}

{#if controller.discard.open}
  <LazyDialog
    load={() => import("./GitDiscardPreviewDialog.svelte")}
    label={dialogLabel}
    onclose={() => controller.discard.closeDialog()}
  >
    {#snippet children(page)}<page.default
        preview={controller.discard.preview}
        loading={controller.discard.loadingPreview}
        submitting={controller.discard.submitting}
        staleRejected={controller.discard.staleRejected}
        acknowledgeSessions={controller.discard.acknowledgeSessions}
        dialogError={controller.discard.dialogError}
        onRefreshAfterStale={() =>
          void controller.discard.refreshPreviewAfterStale()}
        onAcknowledgeSessionsChange={(checked) =>
          controller.discard.setAcknowledgeSessions(checked)}
        onConfirm={() => void controller.discard.confirmDiscard()}
        onClose={() => controller.discard.closeDialog()}
      />{/snippet}
  </LazyDialog>
{/if}
