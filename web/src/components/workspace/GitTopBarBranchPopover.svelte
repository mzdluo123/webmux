<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { onMount } from "svelte";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconCloud from "~icons/tabler/cloud";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconPlus from "~icons/tabler/plus";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import * as Popover from "$lib/components/ui/popover";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import type {
    GitBranchItem,
    GitWorktreeContext,
  } from "../../contracts/git-workbench-schemas";
  import { groupAndSortGitBranches } from "../../domains/workspace/git-branches-model";
  import { recentGitBranches } from "../../domains/workspace/git-recent-branches";
  import ListSearchInput from "../shared/ListSearchInput.svelte";

  let {
    context,
    branches,
    onBranchAction,
    onCreateBranchFromHead,
  }: {
    context: GitWorktreeContext;
    branches: readonly GitBranchItem[];
    onCreateBranchFromHead?: () => void;
    onBranchAction: (
      kind: "checkout" | "open-occupied-worktree" | "create-branch-from",
      branch: GitBranchItem,
    ) => void;
  } = $props();

  let open = $state(false);
  let query = $state("");
  let picked = false;
  let recent = $state.raw<string[]>([]);
  const label = $derived(context.checkedOutBranch ?? m.s7_detached_head());

  // The switcher keys this picker by target and checked-out branch.
  onMount(() => {
    recent = recentGitBranches(
      context.repositoryId,
      context.headState === "branch" ? context.checkedOutBranch : null,
    );
  });

  const currentBranch = $derived(
    branches.find(
      (branch) =>
        branch.kind === "local" && branch.name === context.checkedOutBranch,
    ),
  );
  const grouped = $derived(
    groupAndSortGitBranches(branches, context.checkedOutBranch, query),
  );
  const local = $derived.by(() => {
    const previous: GitBranchItem[] = [];
    const other: GitBranchItem[] = [];
    for (const branch of grouped.local) {
      if (branch.favorite) continue;
      const index = recent.indexOf(branch.name);
      if (index < 0) other.push(branch);
      else previous[index] = branch;
    }
    return { recent: previous.filter(Boolean), other };
  });
  const groups = $derived(
    [
      {
        key: "current",
        title: m.s7_branch_group_current(),
        rows: grouped.current,
      },
      {
        key: "favorites",
        title: m.s7_branch_group_favorites(),
        rows: grouped.favorites,
      },
      {
        key: "recent",
        title: m.s7_branch_group_recent(),
        rows: local.recent,
      },
      {
        key: "local",
        title: m.s7_branch_group_local(),
        rows: local.other,
      },
      {
        key: "remote",
        title: m.s7_branch_group_remote(),
        rows: grouped.remote.filter((branch) => !branch.favorite),
      },
    ].filter((group) => group.rows.length > 0),
  );
</script>

<Popover.Root
  bind:open
  onOpenChange={(next) => {
    if (next) {
      picked = false;
      query = "";
    }
  }}
>
  <Popover.Trigger>
    {#snippet child({ props })}
      <Button
        {...props}
        size="sm"
        variant="ghost"
        class="min-w-0 shrink"
        aria-label={`${m.s7_topbar_branch_quick_select()} ${label}`}
        title={`${m.s7_topbar_branch_quick_select()} ${label}`}
      >
        <IconGitBranch data-icon="inline-start" aria-hidden="true" />
        <span class="max-w-48 truncate">{label}</span>
        <IconChevronDown
          class="text-muted-foreground max-sm:hidden"
          data-icon="inline-end"
          aria-hidden="true"
        />
      </Button>
    {/snippet}
  </Popover.Trigger>
  <Popover.Content
    align="start"
    role="dialog"
    class="max-h-(--bits-popover-content-available-height) w-80 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
    aria-label={m.s7_topbar_branch_quick_select()}
    onCloseAutoFocus={(event) => {
      if (picked) event.preventDefault();
    }}
  >
    <ListSearchInput
      bind:value={query}
      placeholder={m.s7_topbar_branch_search_placeholder()}
      label={m.s7_topbar_branch_search_aria()}
    />
    <ScrollArea class="m-2 min-h-0" viewportClasses="max-h-80">
      {#if context.headState !== "unborn" && (currentBranch || (context.headOid && onCreateBranchFromHead))}
        <ListButton
          variant="compact-row"
          onclick={() => {
            picked = true;
            open = false;
            if (currentBranch) {
              onBranchAction("create-branch-from", currentBranch);
            } else {
              onCreateBranchFromHead?.();
            }
          }}
        >
          <IconPlus class="size-3.5 shrink-0" aria-hidden="true" />
          {m.s6_commit_new_branch_from_head()}
        </ListButton>
      {/if}
      {#if groups.length === 0}
        <p class="px-2 py-2 text-xs text-muted-foreground">
          {query.trim()
            ? m.s7_topbar_no_matching_branch()
            : m.s7_topbar_no_branches()}
        </p>
      {:else}
        <div class="space-y-2 pr-0.5">
          {#each groups as group (group.key)}
            <div role="group" aria-label={group.title}>
              <p class="px-2 py-1 text-xs font-semibold text-muted-foreground">
                {group.title}
              </p>
              {#each group.rows as branch (`${branch.kind}:${branch.name}`)}
                {@const current = group.key === "current"}
                <ListButton
                  variant="compact-row"
                  aria-current={current || undefined}
                  disabled={current}
                  onclick={() => {
                    picked = true;
                    open = false;
                    onBranchAction(
                      branch.occupiedBy ? "open-occupied-worktree" : "checkout",
                      branch,
                    );
                  }}
                >
                  {#if branch.kind === "local"}
                    <IconGitBranch
                      class="size-3.5 shrink-0 text-muted-foreground"
                      aria-hidden="true"
                    />
                  {:else}
                    <IconCloud
                      class="size-3.5 shrink-0 text-muted-foreground"
                      aria-hidden="true"
                    />
                  {/if}
                  <span class="min-w-0 flex-1 truncate" title={branch.name}
                    >{branch.name}</span
                  >
                  {#if branch.occupiedBy && !current}
                    <Badge variant="warning" class="shrink-0"
                      >{m.s6_branch_occupied_compact()}</Badge
                    >
                  {/if}
                </ListButton>
              {/each}
            </div>
          {/each}
        </div>
      {/if}
    </ScrollArea>
  </Popover.Content>
</Popover.Root>
