<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type { GitWorkbenchViewState } from "../../contracts/git-workbench-schemas";
  import {
    applyShellClearFilters,
    applyShellStartCompare,
  } from "../../domains/workspace/git-shell-actions";
  import GitLogPane from "./GitLogPane.svelte";
  import type { GitLogPaneProps } from "./git-log-pane-types";

  let {
    view = $bindable(),
    readonlyMode = false,
    onBranchFilter,
    onBranchAction,
    onSetTaskBaseline,
    onRequestCheckout,
    onOpenOccupiedWorktree,
  }: {
    view: GitWorkbenchViewState;
    readonlyMode?: boolean;
    onBranchFilter: GitLogPaneProps["onBranchFilterChange"];
    onBranchAction: GitLogPaneProps["onBranchAction"];
    onSetTaskBaseline?: GitLogPaneProps["onSetTaskBaseline"];
    onRequestCheckout: GitLogPaneProps["onRequestCheckout"];
    onOpenOccupiedWorktree: GitLogPaneProps["onOpenOccupiedWorktree"];
  } = $props();
</script>

<GitLogPane
  storageKey="git.fixture.log"
  context={view.context}
  historyState={view.historyState}
  historyReason={view.historyReason}
  taskBaseline={view.taskBaseline}
  nextCursor={view.nextCursor}
  refsChanged={view.refsChanged}
  historyLoadingMore={view.historyLoadingMore}
  scope={view.scope}
  branchFilter={view.branchFilter}
  searchQuery={view.searchQuery}
  authorFilter={view.authorFilter}
  sinceFilter={view.sinceFilter}
  untilFilter={view.untilFilter}
  pathFilter={view.pathFilter}
  commits={view.commits}
  commitDetails={view.commitDetails}
  selectedCommitOid={view.selectedCommitOid}
  selectedParentByCommit={view.selectedParentByCommit}
  selectedCommitFilePath={view.selectedCommitFilePath}
  selectionNotice={view.selectionNotice}
  compareBaseMarkOid={view.compareBaseMarkOid}
  compareMode={view.compareMode}
  branches={view.branches}
  checkedOutBranch={view.context.checkedOutBranch}
  onScopeChange={(scope) => (view = { ...view, scope })}
  onBranchFilterChange={onBranchFilter}
  {onBranchAction}
  onSearchChange={(searchQuery) => (view = { ...view, searchQuery })}
  onAuthorChange={(authorFilter) => (view = { ...view, authorFilter })}
  onSinceChange={(sinceFilter) => (view = { ...view, sinceFilter })}
  onUntilChange={(untilFilter) => (view = { ...view, untilFilter })}
  onPathFilterChange={(pathFilter) => (view = { ...view, pathFilter })}
  onClearFilters={() => (view = applyShellClearFilters(view))}
  onToggleFavorite={(name) =>
    (view = {
      ...view,
      branches: view.branches.map((b) =>
        b.name === name ? { ...b, favorite: !b.favorite } : b,
      ),
    })}
  onSelectCommit={(selectedCommitOid) =>
    (view = {
      ...view,
      selectedCommitOid,
      selectedCommitFilePath: null,
      compareMode: null,
    })}
  onSelectParent={(commitOid, parentOid) =>
    (view = {
      ...view,
      selectedParentByCommit: {
        ...view.selectedParentByCommit,
        [commitOid]: parentOid,
      },
      selectedCommitFilePath: null,
    })}
  onSelectCommitFile={(selectedCommitFilePath) =>
    (view = { ...view, selectedCommitFilePath })}
  onMarkCompareBase={(compareBaseMarkOid) =>
    (view = { ...view, compareBaseMarkOid })}
  onStartCompare={(baseOid, targetOid) =>
    (view = applyShellStartCompare(view, baseOid, targetOid))}
  onSwapCompareDirection={() => {
    const cmp = view.compareMode;
    if (cmp) {
      view = {
        ...view,
        compareMode: {
          ...cmp,
          baseOid: cmp.targetOid,
          targetOid: cmp.baseOid,
        },
      };
    }
  }}
  onExitCompare={() => (view = { ...view, compareMode: null })}
  onSetTaskBaseline={!readonlyMode ? onSetTaskBaseline : undefined}
  onCreateBranchFromCommit={!readonlyMode
    ? (oid) =>
        (view = {
          ...view,
          statusBanner: m.s7_shell_create_branch_from({
            branch: oid.slice(0, 7),
          }),
        })
    : undefined}
  onCherryPickCommit={(oid) =>
    (view = {
      ...view,
      statusBanner: m.s7_shell_cherry_pick_opened({ oid: oid.slice(0, 7) }),
    })}
  onRevertCommit={(oid) =>
    (view = {
      ...view,
      statusBanner: m.s7_shell_revert_opened({ oid: oid.slice(0, 7) }),
    })}
  onCreateTagCommit={(oid, subject) =>
    (view = {
      ...view,
      statusBanner: m.s7_shell_tag_commit_opened({
        oid: oid.slice(0, 7),
        subject,
      }),
    })}
  onInspectCommitFile={(path, tab) =>
    (view = { ...view, fixtureInspector: { path, tab } })}
  {onRequestCheckout}
  {onOpenOccupiedWorktree}
/>
