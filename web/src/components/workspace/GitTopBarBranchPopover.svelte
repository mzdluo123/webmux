<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import IconCloud from "~icons/tabler/cloud";
  import IconGitBranch from "~icons/tabler/git-branch";
  import { Badge } from "$lib/components/ui/badge";
  import { ListButton } from "$lib/components/ui/list-button";
  import * as Popover from "$lib/components/ui/popover";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import type { GitBranchItem } from "../../contracts/git-workbench-schemas";
  import { groupAndSortGitBranches } from "../../domains/workspace/git-branches-model";
  import ListSearchInput from "../shared/ListSearchInput.svelte";

  let {
    open = $bindable(false),
    anchor,
    branches,
    checkedOutBranch,
    onBranchAction,
  }: {
    open: boolean;
    anchor: HTMLButtonElement | null;
    branches: readonly GitBranchItem[];
    checkedOutBranch: string | null;
    onBranchAction: (
      kind: "checkout" | "open-occupied-worktree",
      branch: GitBranchItem,
    ) => void;
  } = $props();

  let query = $state("");
  let picked = false;
  const grouped = $derived(
    groupAndSortGitBranches(branches, checkedOutBranch, query),
  );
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
        key: "local",
        title: m.s7_branch_group_local(),
        rows: grouped.local.filter((branch) => !branch.favorite),
      },
      {
        key: "remote",
        title: m.s7_branch_group_remote(),
        rows: grouped.remote.filter((branch) => !branch.favorite),
      },
    ].filter((group) => group.rows.length > 0),
  );
</script>

<Popover.Root bind:open>
  <Popover.Content
    customAnchor={anchor}
    align="start"
    role="dialog"
    class="max-h-(--bits-popover-content-available-height) w-80 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
    aria-label={m.s7_topbar_branch_quick_select()}
    onOpenAutoFocus={() => {
      picked = false;
      query = "";
    }}
    onCloseAutoFocus={(event) => {
      event.preventDefault();
      if (!picked && anchor?.getAttribute("aria-expanded") !== "true") {
        anchor?.focus();
      }
    }}
  >
    <ListSearchInput
      bind:value={query}
      placeholder={m.s7_topbar_branch_search_placeholder()}
      label={m.s7_topbar_branch_search_aria()}
    />
    <ScrollArea class="m-2 min-h-0" viewportClasses="max-h-80">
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
