<script lang="ts">
  import IconEraser from "~icons/tabler/eraser";
  import IconPencil from "~icons/tabler/pencil";
  import IconPlus from "~icons/tabler/plus";
  import IconTrash from "~icons/tabler/trash";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitChangeListActions } from "../../domains/workspace/git-change-tools";
  import {
    isWorktreeChange,
    type GitChangeSection,
  } from "../../domains/workspace/git-changelists-model";
  import GitChangeMoreItems from "./GitChangeMoreItems.svelte";
  import GitRowActionMenu from "./GitRowActionMenu.svelte";

  let {
    section,
    title,
    busy = false,
    patchTools,
    changelists,
    onStageChange,
    onStageGroup,
    onDiscardChanges,
  }: GitChangeListActions & {
    section: GitChangeSection;
    title: string;
    busy?: boolean;
  } = $props();

  const items = $derived(section.items);
  const stageable = $derived(items.filter(isWorktreeChange));
  const list = $derived(
    changelists?.lists.find((candidate) => candidate.id === section.listId),
  );
</script>

{#if section.listId !== undefined}
  {#if list || items.length > 0}
    <GitRowActionMenu
      inline
      label={m.s7_changelist_actions_aria({ name: title })}
    >
      {#if stageable.length > 0}
        <DropdownMenu.Item
          disabled={busy}
          onSelect={() => {
            for (const item of stageable) onStageChange(item.id);
          }}
        >
          <IconPlus aria-hidden="true" />{m.s7_changelist_stage_group()}
        </DropdownMenu.Item>
      {/if}
      {#if items.length > 0}
        <GitChangeMoreItems {items} {busy} {patchTools} {changelists} />
      {/if}
      {#if list && changelists}
        {#if items.length > 0}<DropdownMenu.Separator />{/if}
        <DropdownMenu.Item
          disabled={changelists.saving}
          onSelect={() => changelists.openRename(list)}
        >
          <IconPencil aria-hidden="true" />{m.s7_changelist_rename_item()}
        </DropdownMenu.Item>
        {#if section.idlePaths.length > 0}
          <DropdownMenu.Item
            disabled={changelists.saving}
            onSelect={() => changelists.removeIdle(list.id, section.idlePaths)}
          >
            <IconEraser aria-hidden="true" />{m.s7_changelist_clear_idle({
              count: section.idlePaths.length,
            })}
          </DropdownMenu.Item>
        {/if}
        <DropdownMenu.Item
          variant="destructive"
          disabled={changelists.saving}
          onSelect={() => changelists.openDelete(list)}
        >
          <IconTrash aria-hidden="true" />{m.s7_changelist_delete_item()}
        </DropdownMenu.Item>
      {/if}
    </GitRowActionMenu>
  {/if}
{:else if items.length > 0 && onStageGroup}
  {#if section.key === "staged"}
    <Button
      size="sm"
      variant="ghost"
      disabled={busy}
      onclick={() => onStageGroup("unstage", "staged")}
    >
      {m.s7_uncommitted_unstage_all()}
    </Button>
  {:else if section.key === "unstaged" || section.key === "untracked"}
    {@const group = section.key}
    {#if onDiscardChanges}
      <Button
        size="sm"
        variant="ghost"
        disabled={busy}
        onclick={() =>
          onDiscardChanges(
            items.map((item) => item.id),
            items.map((item) => item.path),
          )}
        data-testid={`git-discard-group-${group}`}
      >
        {m.s7_uncommitted_discard_all()}
      </Button>
    {/if}
    <Button
      size="sm"
      variant="ghost"
      disabled={busy}
      onclick={() => onStageGroup("stage", group)}
    >
      {m.s7_uncommitted_stage_all()}
    </Button>
  {/if}
{/if}
