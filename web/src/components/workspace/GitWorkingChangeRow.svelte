<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import GitFileStatusIcon from "../shared/GitFileStatusIcon.svelte";
  import IconArrowsSplit2 from "~icons/tabler/arrows-split-2";
  import IconEye from "~icons/tabler/eye";
  import IconEyeCheck from "~icons/tabler/eye-check";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import GitChangeMoreItems from "./GitChangeMoreItems.svelte";
  import GitFileActionRow from "./GitFileActionRow.svelte";
  import IconMinus from "~icons/tabler/minus";
  import IconPlus from "~icons/tabler/plus";
  import IconTrash from "~icons/tabler/trash";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { ListButton } from "$lib/components/ui/list-button";
  import type { GitWorkingChange } from "../../contracts/git-workbench-schemas";
  import type {
    GitChangelistTools,
    GitPatchTools,
  } from "../../domains/workspace/git-change-tools";
  import type { GitFileInspectorTab } from "../../hooks/workspace/git-file-inspector-controller.svelte";

  let {
    item,
    isReviewed = false,
    isReading = false,
    isSelectedForBatch = false,
    batchSelectable = false,
    readonlyMode = false,
    stagingBusy = false,
    showGroup = false,
    patchTools,
    changelists,
    onSelect,
    onPreview,
    onToggleBatchSelect,
    onToggleReviewed,
    onStageChange,
    onUnstageChange,
    onDiscardChange,
    onOpenConflictResolver,
    onInspectFile,
  }: {
    item: GitWorkingChange;
    isReviewed?: boolean;
    isReading?: boolean;
    isSelectedForBatch?: boolean;
    batchSelectable?: boolean;
    readonlyMode?: boolean;
    stagingBusy?: boolean;
    /** Names the Git state in the row when the section does not. */
    showGroup?: boolean;
    patchTools?: GitPatchTools;
    changelists?: GitChangelistTools;
    onSelect: () => void;
    onPreview?: () => void;
    onToggleBatchSelect?: (change: GitWorkingChange) => void;
    onToggleReviewed: (change: GitWorkingChange) => void;
    onStageChange: (changeId: string) => void;
    onUnstageChange: (changeId: string) => void;
    onDiscardChange?: (change: GitWorkingChange) => void;
    onOpenConflictResolver?: (path: string) => void;
    onInspectFile?: (path: string, tab: GitFileInspectorTab) => void;
  } = $props();

  const canStage = $derived(
    item.group === "unstaged" || item.group === "untracked",
  );
  const displayPath = $derived(
    item.oldPath && item.oldPath !== item.path
      ? `${item.oldPath} → ${item.path}`
      : item.path,
  );
</script>

{#snippet moreItems()}
  <GitChangeMoreItems
    items={[item]}
    busy={stagingBusy}
    {patchTools}
    {changelists}
  />
{/snippet}

<GitFileActionRow
  kind="working"
  path={item.path}
  selected={isReading}
  {onSelect}
  {onPreview}
  onInspectFile={item.group === "untracked" ? undefined : onInspectFile}
  data-change-id={item.id}
  data-reviewed={isReviewed}
  data-group={item.group}
  data-testid={`git-change-row-${item.id}`}
>
  {#snippet before()}
    {#if batchSelectable && !readonlyMode && onToggleBatchSelect}
      <Checkbox
        checked={isSelectedForBatch}
        disabled={stagingBusy}
        aria-label={canStage
          ? m.s7_row_select_unstaged_aria({ path: item.path })
          : m.s7_row_select_staged_aria({ path: item.path })}
        onCheckedChange={() => onToggleBatchSelect(item)}
        class="shrink-0"
      />
    {/if}

    <ListButton
      variant="review-toggle"
      aria-pressed={isReviewed}
      aria-label={m.s7_mark_reviewed_path({ path: item.path })}
      title={isReviewed
        ? m.s7_reviewed_path({ path: item.path })
        : m.s7_mark_reviewed_path({ path: item.path })}
      onclick={() => onToggleReviewed(item)}
    >
      {#if isReviewed}<IconEyeCheck aria-hidden="true" />{:else}<IconEye
          aria-hidden="true"
        />{/if}
    </ListButton>
  {/snippet}

  <div class="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
    <GitFileStatusIcon status={item.status} group={item.group} />
    <span
      class="min-w-[4ch] max-w-full flex-1 truncate font-mono"
      title={displayPath}
    >
      {displayPath}
    </span>
    {#if showGroup && (item.group === "untracked" || (item.group === "staged" && !item.preStagedFromCli))}
      <Badge
        variant={item.group === "staged" ? "info" : "outline"}
        class="shrink-0"
      >
        {item.group === "staged" ? m.s7_group_staged() : m.s7_group_untracked()}
      </Badge>
    {/if}
    {#if item.preStagedFromCli}
      <Badge variant="warning" class="max-w-full">
        <span class="truncate">{m.s7_row_cli_prestaged_badge()}</span>
      </Badge>
    {/if}
  </div>

  {#snippet after()}
    {#if !readonlyMode}
      {#if item.group === "staged" || canStage}
        {@const staged = item.group === "staged"}
        {@const label = staged
          ? m.s7_row_unstage_file_aria({ path: item.path })
          : m.s7_row_stage_file_aria({ path: item.path })}
        <Button
          size="icon-sm"
          variant="ghost"
          disabled={stagingBusy}
          aria-label={label}
          title={label}
          onclick={() =>
            staged ? onUnstageChange(item.id) : onStageChange(item.id)}
        >
          {#if staged}<IconMinus aria-hidden="true" />{:else}<IconPlus
              aria-hidden="true"
            />{/if}
        </Button>
      {:else if item.group === "conflicted" && onOpenConflictResolver}
        <Button
          size="icon-sm"
          variant="ghost"
          disabled={stagingBusy}
          aria-label={m.s7_row_resolve_file_aria({ path: item.path })}
          title={m.s7_row_open_conflict_resolver()}
          onclick={() => onOpenConflictResolver(item.path)}
        >
          <IconArrowsSplit2 aria-hidden="true" />
        </Button>
      {/if}
    {/if}
  {/snippet}

  {#snippet actions()}
    {#if !readonlyMode}
      {#if item.group === "staged"}
        <DropdownMenu.Separator />
        <DropdownMenu.Item
          disabled={stagingBusy}
          onSelect={() => onUnstageChange(item.id)}
        >
          <IconMinus aria-hidden="true" />{m.s6_staging_unstage_file_btn()}
        </DropdownMenu.Item>
        {@render moreItems()}
      {:else if canStage}
        <DropdownMenu.Separator />
        <DropdownMenu.Item
          disabled={stagingBusy}
          onSelect={() => onStageChange(item.id)}
        >
          <IconPlus aria-hidden="true" />{m.s6_staging_stage_file_btn()}
        </DropdownMenu.Item>
        {@render moreItems()}
        {#if onDiscardChange}
          <DropdownMenu.Separator />
          <DropdownMenu.Item
            variant="destructive"
            disabled={stagingBusy}
            onSelect={() => onDiscardChange(item)}
          >
            <IconTrash aria-hidden="true" />{m.s7_op_kind_discard()}
          </DropdownMenu.Item>
        {/if}
      {:else if item.group === "conflicted" && onOpenConflictResolver}
        <DropdownMenu.Separator />
        <DropdownMenu.Item
          disabled={stagingBusy}
          onSelect={() => onOpenConflictResolver(item.path)}
        >
          <IconArrowsSplit2
            aria-hidden="true"
          />{m.s7_row_open_conflict_resolver()}
        </DropdownMenu.Item>
      {/if}
    {/if}
  {/snippet}
</GitFileActionRow>
