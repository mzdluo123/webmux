<script lang="ts">
  import type { Snippet } from "svelte";
  import GitOperationsPopover from "../../src/components/workspace/GitOperationsPopover.svelte";
  import GitWorkbenchTopBar from "../../src/components/workspace/GitWorkbenchTopBar.svelte";
  import type {
    GitBranchItem,
    GitOperation,
    GitWorktreeContext,
  } from "../../src/contracts/git-workbench-schemas";
  import type {
    Repository,
    SessionInfo,
    Worktree,
  } from "../../src/contracts/schemas";

  let {
    repositories,
    repository,
    worktreeId,
    worktree,
    context,
    branches = [],
    operations = [],
    returnSession,
    onSelectRepository,
    onSelectWorktree,
    onBranchAction,
    onUpdate,
    onPush,
  }: {
    repositories: readonly Repository[];
    repository: Repository | undefined;
    worktreeId?: string;
    worktree: Worktree | undefined;
    context: GitWorktreeContext;
    branches?: readonly GitBranchItem[];
    operations?: readonly GitOperation[];
    returnSession?: SessionInfo;
    onSelectRepository: (repositoryId: string) => void;
    onSelectWorktree: (worktreeId?: string) => void;
    onBranchAction: (
      kind: "checkout" | "open-occupied-worktree",
      branch: GitBranchItem,
    ) => void;
    onUpdate: () => void;
    onPush: () => void;
  } = $props();
</script>

<div class="git-workbench bg-background text-foreground">
  {#snippet operationLedger(actions: Snippet<[() => void]>)}
    <GitOperationsPopover
      worktreePath={context.worktreePath}
      {operations}
      {actions}
    />
  {/snippet}

  <GitWorkbenchTopBar
    operations={operationLedger}
    targets={{
      repositories,
      repository,
      worktreeId,
      worktree,
      canAddRepository: true,
      onSelectRepository,
      onSelectWorktree,
      onAddRepository: () => {},
      onNewWorktree: () => {},
      onManageWorktrees: () => {},
    }}
    {context}
    {branches}
    returnSessionId={returnSession?.id}
    {returnSession}
    sessionsReady={true}
    {onBranchAction}
    onFetch={() => {}}
    {onUpdate}
    {onPush}
    onReturnSession={() => {}}
    onReturnWorkbench={() => {}}
  />
</div>
