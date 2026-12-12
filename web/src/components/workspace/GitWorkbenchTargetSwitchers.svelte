<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconArrowsSplit2 from "~icons/tabler/arrows-split-2";
  import IconFolder from "~icons/tabler/folder";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconPlus from "~icons/tabler/plus";
  import IconSettings from "~icons/tabler/settings";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import type {
    GitBranchItem,
    GitWorktreeContext,
  } from "../../contracts/git-workbench-schemas";
  import type { Repository, Worktree } from "../../contracts/schemas";
  import { worktreeTitle } from "../../domains/workspace/home-worktrees";
  import {
    isWorktreePinned,
    sortRepositoryWorktrees,
  } from "../../domains/workspace/worktree-pins";
  import { worktreePins } from "../../domains/workspace/worktree-pins.svelte";
  import GitTopBarBranchPopover from "./GitTopBarBranchPopover.svelte";
  import PinnedWorktreeMark from "./PinnedWorktreeMark.svelte";

  const READONLY_WORKTREE = "__readonly__";

  let {
    targets,
    context,
    branches,
    onBranchAction,
  }: {
    targets?: {
      repositories: readonly Repository[];
      repository: Repository | undefined;
      worktreeId?: string;
      worktree: Worktree | undefined;
      canAddRepository: boolean;
      onSelectRepository: (repositoryId: string) => void;
      onSelectWorktree: (worktreeId?: string) => void;
      onAddRepository: () => void;
      onNewWorktree: () => void;
      onManageWorktrees: () => void;
    };
    context: GitWorktreeContext;
    branches: readonly GitBranchItem[];
    onBranchAction?: (
      kind: "checkout" | "open-occupied-worktree",
      branch: GitBranchItem,
    ) => void;
  } = $props();

  let worktreeTrigger = $state<HTMLButtonElement | null>(null);
  let branchPickerOpen = $state(false);

  const repository = $derived(targets?.repository);
  const worktree = $derived(targets?.worktree);

  const repoAvailable = $derived(repository?.availability === "available");
  const repositoryButtonLabel = $derived(
    repository?.name ??
      (targets?.repositories.length === 0
        ? m.s7_switcher_no_repo()
        : m.s7_switcher_select_repo()),
  );
  const worktreeButtonLabel = $derived(
    !targets
      ? (context.checkedOutBranch ?? m.s7_detached_head())
      : !targets.worktreeId
        ? m.s7_readonly_repo_no_wt()
        : worktree
          ? worktreeTitle(worktree)
          : m.s7_switcher_wt_missing_label(),
  );
</script>

<div
  class="flex min-w-0 items-center gap-0.5 max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]"
>
  {#if targets}
    <DropdownMenu.Root>
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            size="sm"
            variant="ghost"
            class="min-w-0 shrink"
            aria-label={m.s7_switcher_switch_repo_aria()}
            title={repository
              ? `${repository.name}\n${repository.anchorPath}`
              : repositoryButtonLabel}
          >
            <IconFolder
              class="max-sm:hidden"
              data-icon="inline-start"
              aria-hidden="true"
            />
            <span class="max-w-44 truncate">
              {repositoryButtonLabel}
            </span>
            <IconChevronDown
              class="text-muted-foreground max-sm:hidden"
              data-icon="inline-end"
              aria-hidden="true"
            />
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content
        align="start"
        class="w-64 max-w-[calc(100vw-1rem)]"
        data-testid="git-repository-switcher-popover"
      >
        <DropdownMenu.Label
          >{m.s7_switcher_registered_repos()}</DropdownMenu.Label
        >
        {#if targets.repositories.length === 0}
          <DropdownMenu.Item disabled
            >{m.s7_switcher_no_registered_repos()}</DropdownMenu.Item
          >
        {:else}
          <DropdownMenu.RadioGroup
            value={repository?.id ?? ""}
            onValueChange={(id) => {
              if (id) targets?.onSelectRepository(id);
            }}
          >
            {#each targets.repositories as repo (repo.id)}
              <DropdownMenu.RadioItem
                value={repo.id}
                title={repo.anchorPath}
                closeOnSelect
              >
                <span class="min-w-0 flex-1 truncate">{repo.name}</span>
                {#if repo.availability !== "available"}
                  <Badge variant="destructive">{m.s7_unavailable_badge()}</Badge
                  >
                {/if}
              </DropdownMenu.RadioItem>
            {/each}
          </DropdownMenu.RadioGroup>
        {/if}
        {#if targets.canAddRepository}
          <DropdownMenu.Separator />
          <DropdownMenu.Item onSelect={targets.onAddRepository}>
            <IconPlus aria-hidden="true" />
            <span>{m.s7_register_existing_repo_btn()}</span>
          </DropdownMenu.Item>
        {/if}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
  {:else}
    <div class="flex min-w-0 items-center gap-1.5 px-2 text-xs font-medium">
      <IconFolder class="size-3.5 shrink-0 max-sm:hidden" aria-hidden="true" />
      <span class="max-w-44 truncate" title={context.repositoryName}>
        {context.repositoryName}
      </span>
    </div>
  {/if}

  {#if repository || (!targets && onBranchAction)}
    <span class="shrink-0 text-xs text-muted-foreground" aria-hidden="true"
      >/</span
    >
    <DropdownMenu.Root
      onOpenChange={(open) => {
        if (open) branchPickerOpen = false;
      }}
    >
      <DropdownMenu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            bind:ref={worktreeTrigger}
            size="sm"
            variant="ghost"
            class="min-w-0 shrink"
            aria-label={m.s7_switcher_switch_wt_aria()}
            title={worktree
              ? `${worktreeButtonLabel}\n${worktree.path}`
              : worktreeButtonLabel}
          >
            <IconGitBranch
              class="max-sm:hidden"
              data-icon="inline-start"
              aria-hidden="true"
            />
            <span class="max-w-44 truncate">
              {worktreeButtonLabel}
            </span>
            <IconChevronDown
              class="text-muted-foreground max-sm:hidden"
              data-icon="inline-end"
              aria-hidden="true"
            />
          </Button>
        {/snippet}
      </DropdownMenu.Trigger>
      <DropdownMenu.Content
        align="start"
        class="w-72 max-w-[calc(100vw-1rem)]"
        data-testid="git-worktree-switcher-popover"
        onCloseAutoFocus={(event) => {
          if (branchPickerOpen) event.preventDefault();
        }}
      >
        {#if targets && repository}
          <DropdownMenu.Label
            >{m.s7_switcher_target_wt_heading()}</DropdownMenu.Label
          >
          <DropdownMenu.RadioGroup
            value={targets.worktreeId ?? READONLY_WORKTREE}
            onValueChange={(value) =>
              targets?.onSelectWorktree(
                value === READONLY_WORKTREE ? undefined : value,
              )}
          >
            <DropdownMenu.RadioItem value={READONLY_WORKTREE} closeOnSelect>
              <span class="min-w-0 flex-1 truncate"
                >{m.s7_switcher_readonly_view_item()}</span
              >
              <Badge variant="outline">{m.s7_readonly_badge()}</Badge>
            </DropdownMenu.RadioItem>
            {#each sortRepositoryWorktrees(repository.worktrees, worktreePins.value, repository.id) as wt (wt.id)}
              <DropdownMenu.RadioItem
                value={wt.id}
                title={wt.path}
                closeOnSelect
              >
                <span class="min-w-0 flex-1 truncate">{worktreeTitle(wt)}</span>
                {#if isWorktreePinned(worktreePins.value, repository.id, wt.id)}
                  <PinnedWorktreeMark srLabel />
                {/if}
                {#if !wt.available || wt.prunable}
                  <Badge variant="destructive">{m.s7_wt_missing_badge()}</Badge>
                {:else if wt.kind === "bare"}
                  <Badge variant="warning">{m.s7_wt_bare_badge()}</Badge>
                {:else if wt.locked}
                  <Badge variant="warning">{m.s7_wt_locked_badge()}</Badge>
                {:else if wt.kind === "main"}
                  <Badge variant="outline">{m.s7_wt_main_badge()}</Badge>
                {/if}
              </DropdownMenu.RadioItem>
            {/each}
          </DropdownMenu.RadioGroup>
        {/if}
        {#if onBranchAction}
          {#if targets}<DropdownMenu.Separator />{/if}
          <DropdownMenu.Group>
            <DropdownMenu.Item
              aria-haspopup="dialog"
              onSelect={() => (branchPickerOpen = true)}
            >
              <IconArrowsSplit2 aria-hidden="true" />
              <span>{m.s7_topbar_branch_quick_select()}</span>
            </DropdownMenu.Item>
          </DropdownMenu.Group>
        {/if}
        {#if targets}
          <DropdownMenu.Separator />
          {#if repoAvailable}
            <DropdownMenu.Item onSelect={targets.onNewWorktree}>
              <IconPlus aria-hidden="true" />
              <span>{m.s7_new_worktree_btn()}</span>
            </DropdownMenu.Item>
          {/if}
          <DropdownMenu.Item onSelect={targets.onManageWorktrees}>
            <IconSettings aria-hidden="true" />
            <span>{m.s7_manage_worktrees_btn()}</span>
          </DropdownMenu.Item>
        {/if}
      </DropdownMenu.Content>
    </DropdownMenu.Root>
    {#if onBranchAction}
      <GitTopBarBranchPopover
        bind:open={branchPickerOpen}
        anchor={worktreeTrigger}
        {branches}
        checkedOutBranch={context.checkedOutBranch}
        {onBranchAction}
      />
    {/if}
  {/if}
</div>
