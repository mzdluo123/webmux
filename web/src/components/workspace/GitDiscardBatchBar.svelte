<script lang="ts">
  import IconBoxSeam from "~icons/tabler/box-seam";
  import IconPlus from "~icons/tabler/plus";
  import IconTrash from "~icons/tabler/trash";
  import IconX from "~icons/tabler/x";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitWorkingChange } from "../../contracts/git-workbench-schemas";
  import type {
    GitChangelistTools,
    GitPatchTools,
  } from "../../domains/workspace/git-change-tools";
  import { isWorktreeChange } from "../../domains/workspace/git-changelists-model";
  import GitChangeMoreItems from "./GitChangeMoreItems.svelte";
  import GitPanelToolbar from "./GitPanelToolbar.svelte";
  import GitRowActionMenu from "./GitRowActionMenu.svelte";

  let {
    selectedItems,
    busy = false,
    onStageChange,
    onDiscardChanges,
    patchTools,
    changelists,
    onClearSelection,
  }: {
    selectedItems: readonly GitWorkingChange[];
    busy?: boolean;
    onStageChange: (id: string) => void;
    onDiscardChanges: (ids: string[], paths: string[]) => void;
    patchTools?: GitPatchTools;
    changelists?: GitChangelistTools;
    onClearSelection: () => void;
  } = $props();

  // Staged rows can only be exported or moved to a changelist.
  const hasStaged = $derived(!selectedItems.every(isWorktreeChange));
  const blockedTitle = $derived(
    hasStaged ? m.s7_batch_contains_staged() : undefined,
  );
</script>

{#if selectedItems.length > 0}
  <div
    class="shrink-0 text-xs"
    role="region"
    aria-label={m.s6_discard_batch_region_aria()}
    data-testid="git-discard-batch-bar"
  >
    <GitPanelToolbar edge="bottom">
      <div class="flex min-w-0 items-center gap-1.5">
        <Badge variant="info">
          {m.s6_discard_batch_selected_count({
            count: String(selectedItems.length),
          })}
        </Badge>
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          onclick={onClearSelection}
        >
          <IconX aria-hidden="true" />
          {m.s6_discard_batch_clear()}
        </Button>
        {#if patchTools || changelists}
          <GitRowActionMenu inline label={m.s7_batch_more_aria()}>
            <GitChangeMoreItems
              items={selectedItems}
              {busy}
              shelve={false}
              {patchTools}
              {changelists}
              onDone={onClearSelection}
            />
          </GitRowActionMenu>
        {/if}
      </div>

      <div class="flex min-w-0 flex-wrap items-center gap-1">
        <Button
          size="sm"
          variant="outline"
          disabled={busy || hasStaged}
          title={blockedTitle}
          onclick={() => {
            for (const item of selectedItems) onStageChange(item.id);
            onClearSelection();
          }}
          data-testid="git-batch-stage-btn"
        >
          <IconPlus aria-hidden="true" />
          {m.s6_discard_batch_stage({ count: String(selectedItems.length) })}
        </Button>
        {#if patchTools}
          <Button
            size="sm"
            variant="outline"
            disabled={busy || hasStaged}
            title={blockedTitle}
            onclick={() => {
              patchTools.shelveFiles(selectedItems.map((item) => item.id));
              onClearSelection();
            }}
            data-testid="git-batch-shelve-btn"
          >
            <IconBoxSeam aria-hidden="true" />
            {m.s7_shelf_shelve_count({ count: selectedItems.length })}
          </Button>
        {/if}
        <Button
          size="sm"
          variant="destructive-outline"
          disabled={busy || hasStaged}
          title={blockedTitle}
          onclick={() => {
            onDiscardChanges(
              selectedItems.map((item) => item.id),
              selectedItems.map((item) => item.path),
            );
            onClearSelection();
          }}
          data-testid="git-batch-discard-btn"
        >
          <IconTrash aria-hidden="true" />
          {m.s6_discard_batch_discard({ count: String(selectedItems.length) })}
        </Button>
      </div>
    </GitPanelToolbar>
  </div>
{/if}
