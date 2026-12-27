<script lang="ts" module>
  import type { ArchivedSession, SessionInfo } from "../../contracts/schemas";
  import type { SidebarWorktreeActionProps } from "./SidebarWorktreeMenu.svelte";

  export interface WorkbenchTreeRowActionProps extends SidebarWorktreeActionProps {
    onnewworktree: (repositoryId: string, hostId?: string) => void;
    onhomeworktrees: (repositoryId: string, hostId?: string) => void;
    onmanageworktrees: (repositoryId: string, hostId?: string) => void;
    onrepositorydetails: (repositoryId: string, hostId?: string) => void;
    onrepositorysettings?: (repositoryId: string, hostId?: string) => void;
    onrename: (session: SessionInfo, hostId?: string) => void;
    onclose: (session: SessionInfo, hostId?: string) => void;
    onresume: (record: ArchivedSession, hostId?: string) => void;
    onarchive?: (record: ArchivedSession, hostId?: string) => void;
    onremove: (record: ArchivedSession, hostId?: string) => void;
  }
</script>

<script lang="ts">
  import type {
    HomeWorktrees,
    Repository,
    WorktreePins,
  } from "../../contracts/schemas";
  import { resumesOnOpen } from "../../domains/sessions/archived";
  import type { TreeNode } from "../../domains/workspace/workbench-tree";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import SidebarRepositoryMenu from "./SidebarRepositoryMenu.svelte";
  import SidebarSessionMenu from "./SidebarSessionMenu.svelte";
  import SidebarWorktreeMenu from "./SidebarWorktreeMenu.svelte";

  let {
    node,
    tabindex,
    canCreate,
    resuming,
    repositories,
    sessions,
    home,
    pins,
    hostSources,
    onnewworktree,
    onhomeworktrees,
    onmanageworktrees,
    onrepositorydetails,
    onrepositorysettings,
    onnewsession,
    onterminal,
    onworktreedetails,
    onremoveworktree,
    onswitchbranch,
    ontoggletoppin,
    onmovetoppin,
    onbranchoperation,
    onopengit,
    onrename,
    onclose,
    onresume,
    onarchive,
    onremove,
  }: {
    node: TreeNode;
    tabindex: number;
    canCreate: boolean;
    resuming: string;
    repositories: readonly Repository[];
    sessions: readonly SessionInfo[];
    home: HomeWorktrees;
    pins: WorktreePins;
    hostSources?: readonly HostSidebarSource[];
  } & WorkbenchTreeRowActionProps = $props();

  const hostSource = $derived(
    node.hostId && hostSources
      ? hostSources.find((s) => s.host.id === node.hostId)
      : undefined,
  );
</script>

{#if node.kind === "repository" && canCreate}
  {@const repoId = node.repositoryId ?? ""}
  <SidebarRepositoryMenu
    unavailable={!!node.reason}
    label={node.host ? `${node.label} · ${node.host.name}` : node.label}
    {tabindex}
    onnewworktree={() =>
      node.hostId ? onnewworktree(repoId, node.hostId) : onnewworktree(repoId)}
    onhome={() =>
      node.hostId
        ? onhomeworktrees(repoId, node.hostId)
        : onhomeworktrees(repoId)}
    onmanage={() =>
      node.hostId
        ? onmanageworktrees(repoId, node.hostId)
        : onmanageworktrees(repoId)}
    ondetails={() =>
      node.hostId
        ? onrepositorydetails(repoId, node.hostId)
        : onrepositorydetails(repoId)}
    onsettings={onrepositorysettings &&
      (() =>
        node.hostId
          ? onrepositorysettings(repoId, node.hostId)
          : onrepositorysettings(repoId))}
    ongit={onopengit &&
      (() =>
        node.hostId
          ? onopengit(repoId, undefined, undefined, node.hostId)
          : onopengit(repoId))}
  />
{:else if node.kind === "worktree" && node.repositoryId && node.worktreeId}
  <SidebarWorktreeMenu
    label={node.label}
    {tabindex}
    repositoryId={node.repositoryId}
    worktreeId={node.worktreeId}
    worktree={node.worktree}
    removable={node.removable}
    repositories={hostSource?.repositories ?? repositories}
    sessions={hostSource?.sessions ?? sessions}
    home={hostSource?.homeWorktrees ?? home}
    pins={hostSource?.worktreePins ?? pins}
    onnewsession={onnewsession &&
      ((repoId, treeId) =>
        node.hostId
          ? onnewsession(repoId, treeId, node.hostId)
          : onnewsession(repoId, treeId))}
    onterminal={onterminal &&
      ((repoId, treeId) =>
        node.hostId
          ? onterminal(repoId, treeId, node.hostId)
          : onterminal(repoId, treeId))}
    onworktreedetails={(repoId, treeId) =>
      node.hostId
        ? onworktreedetails(repoId, treeId, node.hostId)
        : onworktreedetails(repoId, treeId)}
    onswitchbranch={(repoId, treeId) =>
      node.hostId
        ? onswitchbranch(repoId, treeId, node.hostId)
        : onswitchbranch(repoId, treeId)}
    onremoveworktree={(repoId, treeId) =>
      node.hostId
        ? onremoveworktree(repoId, treeId, node.hostId)
        : onremoveworktree(repoId, treeId)}
    {ontoggletoppin}
    {onmovetoppin}
    onbranchoperation={onbranchoperation &&
      ((repoId, op) =>
        node.hostId
          ? onbranchoperation(repoId, op, node.hostId)
          : onbranchoperation(repoId, op))}
    onopengit={onopengit &&
      ((repoId, treeId, view) =>
        node.hostId
          ? onopengit(repoId, treeId, view, node.hostId)
          : onopengit(repoId, treeId, view))}
  />
{:else if node.session}
  <SidebarSessionMenu
    label={node.label}
    {tabindex}
    target={{
      kind: "live",
      session: node.session,
      onrename: (s) => (node.hostId ? onrename(s, node.hostId) : onrename(s)),
      onclose: (s) => (node.hostId ? onclose(s, node.hostId) : onclose(s)),
    }}
  />
{:else if node.record}
  {@const record = node.record}
  <SidebarSessionMenu
    label={node.label}
    {tabindex}
    disabled={!!resuming}
    target={{
      kind: "archived",
      onresume: () =>
        node.hostId ? onresume(record, node.hostId) : onresume(record),
      onarchive:
        resumesOnOpen(record) && onarchive
          ? () =>
              node.hostId ? onarchive(record, node.hostId) : onarchive(record)
          : undefined,
      onremove: () =>
        node.hostId ? onremove(record, node.hostId) : onremove(record),
    }}
  />
{/if}
