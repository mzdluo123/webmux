<script lang="ts">
  import type { Snippet } from "svelte";
  import IconFileSearch from "~icons/tabler/file-search";
  import IconGitCompare from "~icons/tabler/git-compare";
  import IconHistory from "~icons/tabler/history";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitFileInspectorTab } from "../../hooks/workspace/git-file-inspector-controller.svelte";
  import GitRowActionMenu from "./GitRowActionMenu.svelte";

  let {
    kind,
    path,
    selected,
    onSelect,
    onPreview,
    onInspectFile,
    before,
    children,
    after,
    actions,
    ...attributes
  }: {
    kind: "working" | "task" | "commit";
    path: string;
    selected: boolean;
    onSelect: () => void;
    onPreview?: () => void;
    onInspectFile?: (path: string, tab: GitFileInspectorTab) => void;
    before?: Snippet;
    children: Snippet;
    after?: Snippet;
    actions?: Snippet;
    [key: `data-${string}`]: string | boolean;
  } = $props();

  let open = $state(false);

  function openMenu(event: MouseEvent | KeyboardEvent) {
    event.preventDefault();
    open = true;
  }

  function viewDiff() {
    onSelect();
    onPreview?.();
  }
</script>

<div
  {...attributes}
  class="group/row relative flex min-w-0 flex-wrap items-center gap-1 rounded-sm pr-7 max-sm:pr-(--control-touch-compact) any-pointer-coarse:pr-(--control-touch-compact)"
  oncontextmenu={openMenu}
  onkeydown={(event) => {
    if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10"))
      openMenu(event);
  }}
>
  {@render before?.()}
  <div class="min-w-0 grow basis-24">
    <ListButton
      variant="compact-row"
      role="option"
      data-working-change-row={kind === "working" ? "true" : undefined}
      data-task-file-row={kind === "task" ? "true" : undefined}
      data-commit-file-row={kind === "commit" ? "true" : undefined}
      aria-selected={selected}
      onclick={(event: MouseEvent) => {
        // A double click already selected and loaded the file on its first click.
        if (event.detail > 1) return;
        if (event.detail === 0 || kind === "commit") viewDiff();
        else onSelect();
      }}
      ondblclick={() => {
        if (!selected) onSelect();
        onPreview?.();
      }}
    >
      {@render children()}
    </ListButton>
  </div>
  {@render after?.()}
  <GitRowActionMenu label={m.s7_row_file_actions_aria({ path })} bind:open>
    <DropdownMenu.Item onSelect={viewDiff}>
      <IconGitCompare aria-hidden="true" />{m.s5_view_diff()}
    </DropdownMenu.Item>
    {#if onInspectFile}
      <DropdownMenu.Item onSelect={() => onInspectFile(path, "history")}>
        <IconHistory aria-hidden="true" />{m.s5_file_history_follow()}
      </DropdownMenu.Item>
      <DropdownMenu.Item onSelect={() => onInspectFile(path, "blame")}>
        <IconFileSearch aria-hidden="true" />{m.s5_line_blame()}
      </DropdownMenu.Item>
    {/if}
    {@render actions?.()}
  </GitRowActionMenu>
</div>
