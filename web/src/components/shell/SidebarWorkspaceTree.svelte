<script lang="ts">
  import type {
    ArchivedSession,
    Repository,
    SessionInfo,
    Worktree,
  } from "../../contracts/schemas";
  import { featureContributions } from "../../features/registry.svelte";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import {
    getShell,
    openGitWorkbench,
    openHostSession,
  } from "../../hooks/shared/shell.svelte";

  let {
    sessions,
    records,
    showScope,
    current,
    configIcons,
    onscope,
    resuming,
    onresume,
    onarchive,
    onremove,
  }: {
    sessions: readonly SessionInfo[];
    records: readonly ArchivedSession[];
    showScope: boolean;
    current: string;
    configIcons: ReadonlyMap<string, string>;
    onscope: (
      repositoryId: string,
      worktreeId?: string,
      hostId?: string,
    ) => void;
    resuming: string;
    onresume: (record: ArchivedSession, hostId?: string) => void;
    onarchive?: (record: ArchivedSession, hostId?: string) => void;
    onremove: (record: ArchivedSession, hostId?: string) => void;
  } = $props();
  const workspace = featureContributions.entries.workspace;
  const shell = getShell();
  const setup = $derived(shell.setup.value);

  function findRepository(
    repositoryId: string,
    hostId?: string,
  ): Repository | undefined {
    if (!hostId || hostId === shell.activeHostId) {
      return shell.repositories?.list.find((r) => r.id === repositoryId);
    }
    return shell.hostSources
      .find((s) => s.host.id === hostId)
      ?.repositories.find((r) => r.id === repositoryId);
  }

  function withRepo(
    action: (repo: Repository) => void,
  ): (repositoryId: string, hostId?: string) => void {
    return (repositoryId, hostId) => {
      shell.runHostWorkspaceAction(hostId, () => {
        const repo = shell.repositories?.list.find(
          (r) => r.id === repositoryId,
        );
        if (repo) action(repo);
      });
    };
  }

  // Runs a worktree action of the tree, by the IDs its rows carry.
  function withTree(
    action: (tree: Worktree) => void,
  ): (repositoryId: string, worktreeId: string, hostId?: string) => void {
    return (repositoryId, worktreeId, hostId) => {
      shell.runHostWorkspaceAction(hostId, () => {
        const tree = shell.repositories?.list
          .find((r) => r.id === repositoryId)
          ?.worktrees.find((w) => w.id === worktreeId);
        if (tree) action(tree);
      });
    };
  }
</script>

{#if workspace && shell.repositories}<workspace.Tree
    repositories={shell.repositories.list}
    {sessions}
    hostSources={shell.hostSources.length > 1 ? shell.hostSources : undefined}
    activeHostId={shell.activeHostId}
    home={workspace.homeWorktrees.value}
    pins={workspace.worktreePins.value}
    scope={showScope ? (shell.repositories.choice ?? "all") : ""}
    worktree={showScope ? (shell.repositories.worktree ?? "") : ""}
    {current}
    canCreate={setup.gitReady && setup.registryReady}
    {configIcons}
    {onscope}
    onopen={(session, hostId) => openHostSession(hostId, session)}
    onnewworktree={(repositoryId, hostId) =>
      shell.start({ kind: "new-worktree", repositoryId }, hostId)}
    onhomeworktrees={withRepo((repo) => shell.chooseHomeWorktrees(repo))}
    onmanageworktrees={withRepo((repo) =>
      shell.repositoryDetails(repo, "worktrees"),
    )}
    onrepositorysettings={withRepo((repo) =>
      shell.openRepositorySettings(repo),
    )}
    onrepositorydetails={withRepo((repo) => shell.repositoryDetails(repo))}
    onnewsession={(repositoryId, worktreeId, hostId) => {
      const repo = findRepository(repositoryId, hostId);
      if (repo) {
        shell.start({ kind: "worktree", repositoryId, worktreeId }, hostId);
      }
    }}
    onterminal={(repositoryId, worktreeId, hostId) => {
      const repo = findRepository(repositoryId, hostId);
      if (repo) shell.quickTerminal.openAt(repo, worktreeId, hostId);
    }}
    onworktreedetails={withTree((tree) => shell.worktreeDetails(tree))}
    onremoveworktree={withTree((tree) => shell.removeWorktree(tree))}
    onswitchbranch={withTree((tree) => shell.switchBranch(tree))}
    onbranchoperation={(repositoryId, operation, hostId) =>
      shell.runHostWorkspaceAction(hostId, () =>
        shell.branchOperation(repositoryId, operation),
      )}
    onopengit={featureAvailable("workspace.git-workbench")
      ? (repositoryId, worktreeId, view, hostId) =>
          openGitWorkbench({ repositoryId, worktreeId, view }, hostId)
      : undefined}
    onrename={(session, hostId) => shell.rename(session, hostId)}
    onclose={(session, hostId) => shell.close(session, hostId)}
    {records}
    {resuming}
    {onresume}
    {onarchive}
    {onremove}
  />{/if}
