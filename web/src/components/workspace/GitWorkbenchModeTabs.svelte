<script lang="ts">
  import type { Snippet } from "svelte";
  import { SvelteMap, SvelteSet } from "svelte/reactivity";
  import { m } from "$lib/paraglide/messages.js";
  import IconArchive from "~icons/tabler/archive";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconGitCommit from "~icons/tabler/git-commit";
  import IconHistory from "~icons/tabler/history";
  import { Badge } from "$lib/components/ui/badge";
  import * as Tabs from "$lib/components/ui/tabs";
  import { cn } from "$lib/utils.js";
  import type { GitWorkbenchMode } from "../../contracts/git-workbench-schemas";
  import DockToolbarScope, {
    getDockToolbar,
    type DockTools,
  } from "../shared/DockToolbarScope.svelte";

  let {
    value,
    onValueChange,
    stashCount,
    workingChanges,
    class: className,
    log,
    commit,
    branches,
    stash,
  }: {
    value: GitWorkbenchMode;
    onValueChange: (mode: GitWorkbenchMode) => void;
    stashCount: number;
    workingChanges: readonly { path: string }[];
    class?: string;
    log: Snippet;
    commit: Snippet;
    branches: Snippet;
    stash: Snippet;
  } = $props();

  const modes = ["log", "commit", "branches", "stash"] as const;
  const labels = $derived({
    log: { label: m.s7_mode_tab_log(), icon: IconHistory },
    commit: { label: m.s7_mode_tab_commit(), icon: IconGitCommit },
    branches: { label: m.s7_mode_tab_branches(), icon: IconGitBranch },
    stash: { label: m.s7_mode_tab_stash(), icon: IconArchive },
  });
  const changeCount = $derived.by(() => {
    // A partially staged path appears in both groups.
    const paths = new SvelteSet<string>();
    for (const change of workingChanges) paths.add(change.path);
    return paths.size;
  });
  const panes = $derived({ log, commit, branches, stash });
  const toolbar = getDockToolbar();
  const toolbars = new SvelteMap<GitWorkbenchMode, DockTools>();
  const activeToolbar = $derived(toolbars.get(value));

  function registerToolbar(mode: GitWorkbenchMode, tools: DockTools) {
    toolbars.set(mode, tools);
    return () => {
      if (toolbars.get(mode) === tools) toolbars.delete(mode);
    };
  }

  $effect(() => {
    if (activeToolbar) return toolbar?.register(activeToolbar);
  });

  function selectMode(next: string) {
    if (
      next === "log" ||
      next === "commit" ||
      next === "branches" ||
      next === "stash"
    )
      onValueChange(next);
  }
</script>

<Tabs.Root
  {value}
  onValueChange={selectMode}
  orientation="horizontal"
  class={cn("min-h-0 min-w-0 flex-1", className)}
>
  <div
    class="mode-bar flex min-w-0 shrink-0 items-center border-b px-1 sm:px-2"
  >
    <div
      class="@container/modes flex h-(--control-sm) min-w-0 flex-1 max-sm:h-(--control-touch) any-pointer-coarse:h-(--control-touch)"
    >
      <Tabs.List
        variant="line"
        animated
        class="max-w-full group-data-horizontal/tabs:h-full"
        aria-label={m.s7_mode_tabs_aria()}
      >
        {#each modes as mode (mode)}
          {@const item = labels[mode]}
          {@const count =
            mode === "commit" ? changeCount : mode === "stash" ? stashCount : 0}
          <Tabs.Trigger
            class="min-w-0"
            value={mode}
            aria-label={item.label}
            title={item.label}
            data-testid={mode === "stash" ? "git-mode-tab-stash" : undefined}
          >
            <item.icon
              class="size-4 @max-[14rem]/modes:size-[16px] @min-[14rem]/modes:@max-[24rem]/modes:hidden"
              aria-hidden="true"
            />
            <span class="@max-[14rem]/modes:hidden">{item.label}</span>
            {#if count > 0}
              <Badge variant="outline" class="@max-[18rem]/modes:hidden"
                >{count}</Badge
              >
            {/if}
          </Tabs.Trigger>
        {/each}
      </Tabs.List>
    </div>
    <div class="flex shrink-0 items-center">
      {@render activeToolbar?.modes()}
    </div>
  </div>

  {#each modes as mode (mode)}
    <Tabs.Content
      value={mode}
      class="min-h-0 min-w-0 flex-1 overflow-hidden p-0"
    >
      <DockToolbarScope register={(tools) => registerToolbar(mode, tools)}>
        {@render panes[mode]()}
      </DockToolbarScope>
    </Tabs.Content>
  {/each}
</Tabs.Root>

<style>
  .mode-bar {
    --control-touch: min(2.75rem, 48px);
    --control-touch-compact: min(2.25rem, 40px);
  }
</style>
