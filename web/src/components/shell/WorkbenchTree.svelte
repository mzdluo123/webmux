<script lang="ts" module>
  export {
    workbenchTree,
    type TreeNode,
  } from "../../domains/workspace/workbench-tree";
</script>

<script lang="ts">
  import { tick } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    ArchivedSession,
    HomeWorktrees,
    Repository,
    SessionInfo,
    WorktreePins,
  } from "../../contracts/schemas";
  import { worktreePins } from "../../domains/workspace/worktree-pins.svelte";
  import { rowStatus } from "../../domains/sessions/session-status";
  import { sessionUnread } from "../../domains/sessions/session-unread.svelte";
  import { resumesOnOpen } from "../../domains/sessions/archived";
  import {
    defaultNodeOpen,
    multiHostWorkbenchTree,
    readFolderMemory,
    reconcileFolderMemory,
    workbenchTree,
    type FolderMemory,
    type TreeNode,
  } from "../../domains/workspace/workbench-tree";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import IconAlertCircle from "~icons/tabler/alert-circle";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import IconFolder from "~icons/tabler/folder";
  import IconFolderOff from "~icons/tabler/folder-off";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconLayoutDashboard from "~icons/tabler/layout-dashboard";
  import IconLoader2 from "~icons/tabler/loader-2";
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import { store, stored } from "../../platform/api";
  import LaunchConfigIcon from "../settings/LaunchConfigIcon.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import RowStatus from "../shared/RowStatus.svelte";
  import MainWorktreeMark from "../workspace/MainWorktreeMark.svelte";
  import PinnedWorktreeMark from "../workspace/PinnedWorktreeMark.svelte";
  import UpstreamStatus from "../workspace/UpstreamStatus.svelte";
  import SidebarProjectAvatar from "./SidebarProjectAvatar.svelte";
  import WorkbenchTreeCounts from "./WorkbenchTreeCounts.svelte";
  import WorkbenchTreeRowMenu, {
    type WorkbenchTreeRowActionProps,
  } from "./WorkbenchTreeRowMenu.svelte";
  import {
    notableUpstream,
    treeNodeAriaLabel,
    treeNodeStateText,
    treeNodeTitle,
  } from "./workbench-tree-labels";

  // Arrow keys move between rows, with the row menu as the next tab stop.
  let {
    repositories,
    sessions,
    records,
    hostSources,
    activeHostId,
    resuming = "",
    home,
    pins = worktreePins.value,
    scope,
    worktree,
    current,
    canCreate,
    configIcons,
    onscope,
    onopen,
    onnewworktree,
    onhomeworktrees,
    onmanageworktrees,
    onrepositorydetails,
    onrepositorysettings,
    onnewsession,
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
    repositories: readonly Repository[];
    sessions: readonly SessionInfo[];
    records: readonly ArchivedSession[];
    hostSources?: readonly HostSidebarSource[];
    activeHostId?: string;
    resuming?: string;
    home: HomeWorktrees;
    pins?: WorktreePins;
    /** The home view shown ("all", "direct" or a repository ID); "" elsewhere. */
    scope: string;
    worktree: string;
    current: string;
    canCreate: boolean;
    configIcons: ReadonlyMap<string, string>;
    onscope: (scope: string, worktreeId?: string, hostId?: string) => void;
    onopen: (session: SessionInfo, hostId?: string) => void;
  } & WorkbenchTreeRowActionProps = $props();

  const multiHost = $derived(Boolean(hostSources && hostSources.length > 1));
  const fullTree = $derived.by(() => {
    if (hostSources && hostSources.length > 1) {
      return multiHostWorkbenchTree(
        hostSources.map((source) => {
          const live = source.sessions.filter((s) => s.state === "active");
          const pinnedSet = new Set(source.sessionPins);
          return {
            host: source.host,
            baseUrl: source.baseUrl,
            repositories: source.repositories,
            sessions: live.filter((s) => !pinnedSet.has(s.id)),
            home: source.homeWorktrees,
            records: source.archived.filter((r) => !pinnedSet.has(r.id)),
            pins: source.worktreePins,
          };
        }),
      );
    }
    return workbenchTree(repositories, sessions, home, records, pins);
  });
  const memoryKey = $derived(
    multiHost ? "unifiedWorkbenchTree" : "workbenchTree",
  );
  let saved = $state<FolderMemory>(
    readFolderMemory(stored("workbenchTree", "{}")),
  );
  let savedKey = "";
  $effect(() => {
    const key = memoryKey;
    if (key !== savedKey) {
      savedKey = key;
      saved = readFolderMemory(stored(key, "{}"));
    }
  });
  const effective = $derived(reconcileFolderMemory(saved, fullTree));
  $effect(() => {
    const next = effective;
    if (next !== saved) {
      saved = next;
      store(memoryKey, JSON.stringify(next));
    }
  });
  // The current session's repository and worktree open without being saved.
  const forced = $derived.by(() => {
    const find = (list: TreeNode[], path: string[]): string[] => {
      for (const node of list) {
        const sameHost =
          !node.hostId || !activeHostId || node.hostId === activeHostId;
        if (
          current &&
          sameHost &&
          (node.session?.id === current || node.record?.id === current)
        )
          return path;
        const found = find(node.children, [...path, node.key]);
        if (found.length) return found;
      }
      return [];
    };
    return new Set(find(fullTree, []));
  });
  function isOpen(node: TreeNode) {
    if (!node.children.length || node.reason) return false;
    if (forced.has(node.key)) return true;
    // Default folds reveal live and waiting-to-resume sessions.
    return effective.open[node.key] ?? defaultNodeOpen(node);
  }
  function setOpen(node: TreeNode, open: boolean) {
    saved = {
      open: { ...effective.open, [node.key]: open },
      sessions: effective.sessions,
    };
    store(memoryKey, JSON.stringify(saved));
  }
  const visible = $derived.by(() => {
    const rows: TreeNode[] = [];
    const walk = (list: TreeNode[]) => {
      for (const node of list) {
        rows.push(node);
        if (isOpen(node)) walk(node.children);
      }
    };
    walk(fullTree);
    return rows;
  });
  let focusKey = $state("all");
  const tabStop = $derived(
    visible.some((node) => node.key === focusKey)
      ? focusKey
      : (visible.find((node) => isCurrent(node))?.key ?? "all"),
  );
  let root = $state<HTMLElement>();
  async function focusRow(key: string) {
    focusKey = key;
    await tick();
    root
      ?.querySelector<HTMLElement>(`[data-tree-key="${CSS.escape(key)}"]`)
      ?.focus();
  }
  function keydown(event: KeyboardEvent, node: TreeNode) {
    const index = visible.findIndex((row) => row.key === node.key);
    let next: TreeNode | undefined;
    switch (event.key) {
      case "ArrowDown":
        next = visible[index + 1];
        break;
      case "ArrowUp":
        next = visible[index - 1];
        break;
      case "Home":
        next = visible[0];
        break;
      case "End":
        next = visible.at(-1);
        break;
      case "ArrowRight":
        if (node.children.length && !node.reason) {
          if (!isOpen(node)) setOpen(node, true);
          else next = node.children[0];
        }
        break;
      case "ArrowLeft":
        if (isOpen(node)) setOpen(node, false);
        else next = visible.find((row) => row.key === node.parent);
        break;
      default:
        return;
    }
    event.preventDefault();
    if (next) void focusRow(next.key);
  }
  function isCurrent(node: TreeNode) {
    const sameHost =
      !node.hostId || !activeHostId || node.hostId === activeHostId;
    if (node.session || node.record)
      return sameHost && (node.session?.id ?? node.record?.id) === current;
    if (current || node.kind === "missing") return false;
    if (node.kind === "all") return scope === "all";
    if (!sameHost) return false;
    if (node.kind === "worktree")
      return scope === node.repositoryId && worktree === node.worktreeId;
    if (node.kind === "direct") return scope === "direct";
    return node.kind === "repository"
      ? scope === node.repositoryId && !worktree
      : scope === node.key;
  }
  function activate(node: TreeNode) {
    focusKey = node.key;
    if (node.session) {
      if (node.hostId) onopen(node.session, node.hostId);
      else onopen(node.session);
    } else if (node.record) {
      if (node.hostId) onresume(node.record, node.hostId);
      else onresume(node.record);
    } else if (node.kind === "worktree" || node.kind === "missing") {
      if (node.hostId)
        onscope(node.repositoryId ?? "all", node.worktreeId, node.hostId);
      else onscope(node.repositoryId ?? "all", node.worktreeId);
    } else if (node.kind === "direct") {
      if (node.hostId) onscope("direct", undefined, node.hostId);
      else onscope("direct");
    } else {
      const target =
        node.kind === "repository" ? (node.repositoryId ?? "all") : node.key;
      if (node.hostId) onscope(target, undefined, node.hostId);
      else onscope(target);
    }
  }
  function nodeConfigIcons(node: TreeNode) {
    if (node.hostId && hostSources) {
      return (
        hostSources.find((s) => s.host.id === node.hostId)?.configIcons ??
        configIcons
      );
    }
    return configIcons;
  }
  function sessionIcon(
    session: SessionInfo,
    icons: ReadonlyMap<string, string>,
  ) {
    return (
      session.agent?.icon ??
      (session.configId ? icons.get(session.configId) : undefined) ??
      ""
    );
  }
</script>

{#snippet chevron(node: TreeNode, open: boolean)}
  {#if node.kind !== "session" && node.children.length && !node.reason}
    {@const label = open
      ? m.s1_collapse_node({ label: node.label })
      : m.s1_expand_node({ label: node.label })}
    <!-- Keyboard users fold with the arrow keys, so this is not a tab stop. -->
    <Button
      variant="quiet"
      size="icon-xs"
      class="size-6 shrink-0"
      data-tree-toggle
      tabindex={-1}
      aria-label={label}
      title={label}
      onclick={() => setOpen(node, !open)}
      ><IconChevronRight
        class={`transition-transform motion-reduce:transition-none ${open ? "rotate-90" : ""}`}
        aria-hidden="true"
      /></Button
    >
  {:else}<span class="size-6 shrink-0"></span>{/if}
{/snippet}

{#snippet row(node: TreeNode)}
  {@const status = node.session
    ? rowStatus(node.session)
    : node.record
      ? resumesOnOpen(node.record)
        ? "dormant"
        : "ended"
      : undefined}
  {@const stateText = treeNodeStateText(node, resuming, status)}
  {@const open = isOpen(node)}
  {@const upstream = notableUpstream(node)}
  {@const mainWorktree = node.worktree?.kind === "main"}
  {@const sessionId =
    node.session?.id ?? (status === "dormant" ? node.record?.id : undefined)}
  {@const unread = Boolean(
    node.session && sessionUnread.isVisuallyUnread(node.session),
  )}
  <li
    role="none"
    data-sidebar-session-id={sessionId}
    data-unread={unread ? "true" : undefined}
    data-layout-row={sessionId ? undefined : node.key}
    class={`flex items-center ${node.level === 3 ? "pl-8" : node.level === 2 ? "pl-4" : ""}`}
  >
    {@render chevron(node, open)}
    <div class="group/row relative min-w-0 flex-1">
      <ListButton
        variant="file-tree-overlay"
        role="treeitem"
        aria-level={node.level}
        aria-expanded={node.children.length && !node.reason ? open : undefined}
        aria-selected={isCurrent(node)}
        aria-current={isCurrent(node) ? "page" : undefined}
        aria-label={treeNodeAriaLabel(node, stateText)}
        title={treeNodeTitle(node, status)}
        tabindex={tabStop === node.key ? 0 : -1}
        data-tree-key={node.key}
        onfocus={() => (focusKey = node.key)}
        onkeydown={(event: KeyboardEvent) => keydown(event, node)}
        aria-busy={node.record ? resuming === node.record.id : undefined}
        disabled={!!resuming && !!node.record}
        onclick={() => activate(node)}
      >
        {#if node.kind === "all"}<IconLayoutDashboard aria-hidden="true" />
        {:else if node.kind === "repository"}<SidebarProjectAvatar
            name={node.label}
            repositoryId={node.repositoryId}
            baseUrl={node.baseUrl}
          />
        {:else if node.kind === "direct"}<IconFolder aria-hidden="true" />
        {:else if node.kind === "worktree" || node.kind === "missing"}<IconGitBranch
            aria-hidden="true"
          />
        {:else if node.session || node.record}
          {@const icons = nodeConfigIcons(node)}
          <span class="relative inline-flex shrink-0"
            ><LaunchConfigIcon
              icon={node.session
                ? sessionIcon(node.session, icons)
                : node.record?.configId
                  ? (icons.get(node.record.configId) ?? "")
                  : ""}
              size="xs"
            />{#if unread}<span
                class="pointer-events-none absolute -top-0.5 -right-0.5 size-2 rounded-full bg-info ring-2 ring-sidebar"
                aria-hidden="true"
              ></span>{/if}</span
          >{/if}
        {#if multiHost && node.host && (node.kind === "repository" || node.kind === "direct")}
          <HostPlatformIcon
            platform={node.host.platform}
            distro={node.host.distro}
            name={node.host.name}
            size="sm"
            class="text-muted-foreground"
            title={node.host.name}
          />
        {/if}
        <span class="flex min-w-0 flex-1 items-center gap-1 overflow-hidden">
          <span
            class={[
              "min-w-0 truncate",
              unread
                ? "font-semibold"
                : node.kind === "repository" && "font-medium",
              (node.reason || status === "ended") && "text-muted-foreground",
            ]}>{node.label}</span
          >
          {#if mainWorktree}<MainWorktreeMark />{/if}
          {#if node.pinned}<PinnedWorktreeMark />{/if}
        </span>
        {#if upstream}<span class="flex shrink-0 items-center gap-1"
            ><UpstreamStatus state={upstream} indicator /></span
          >{/if}
        {#if node.record?.released}<IconFolderOff
            class="text-muted-foreground"
            aria-hidden="true"
          />{/if}
        {#if node.reason}<IconAlertCircle
            class="text-warning"
            aria-hidden="true"
          />
        {:else if node.record && resuming === node.record.id}<span
            class="flex shrink-0 items-center gap-1 text-xs font-normal text-muted-foreground"
            ><IconLoader2
              class="size-3.5 animate-spin motion-reduce:animate-none"
              aria-hidden="true"
            />{m.s1_resuming_ellipsis()}</span
          >
        {:else if status}<RowStatus {status} />
        {:else}<WorkbenchTreeCounts
            {node}
            actioned={(node.kind === "repository" &&
              !node.reason &&
              canCreate) ||
              node.kind === "worktree"}
            reserve={!!upstream || mainWorktree || !!node.pinned}
          />{/if}
      </ListButton>
      <WorkbenchTreeRowMenu
        {node}
        tabindex={tabStop === node.key ? 0 : -1}
        {canCreate}
        {resuming}
        {repositories}
        {sessions}
        {home}
        {pins}
        {hostSources}
        {onnewworktree}
        {onhomeworktrees}
        {onmanageworktrees}
        {onrepositorydetails}
        {onrepositorysettings}
        {onnewsession}
        {onworktreedetails}
        {onremoveworktree}
        {onswitchbranch}
        {ontoggletoppin}
        {onmovetoppin}
        {onbranchoperation}
        {onopengit}
        {onrename}
        {onclose}
        {onresume}
        {onarchive}
        {onremove}
      />
    </div>
  </li>
  {#if open}
    <li role="none">
      <ul role="group" class="space-y-0.5">
        {#each node.children as child (child.key)}{@render row(child)}{/each}
      </ul>
    </li>
  {/if}
{/snippet}

<ul
  bind:this={root}
  role="tree"
  aria-label={m.s1_repositories_and_sessions()}
  class="space-y-0.5 text-sm"
>
  {#each fullTree as node (node.key)}{@render row(node)}{/each}
</ul>
