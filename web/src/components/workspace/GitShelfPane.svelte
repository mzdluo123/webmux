<script lang="ts">
  import { MediaQuery } from "svelte/reactivity";
  import IconBoxSeam from "~icons/tabler/box-seam";
  import IconDownload from "~icons/tabler/download";
  import IconFileImport from "~icons/tabler/file-import";
  import IconPackageExport from "~icons/tabler/package-export";
  import IconRefresh from "~icons/tabler/refresh";
  import IconTrash from "~icons/tabler/trash";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as Empty from "$lib/components/ui/empty";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { ListButton } from "$lib/components/ui/list-button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { dockGroup, dockSplit } from "$lib/dock-layout";
  import { locale } from "$lib/locale";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitShelfDetail, GitShelfEntry } from "../../contracts/schemas";
  import type { GitCommitFile } from "../../contracts/git-workbench-schemas";
  import { patchFileDiffs } from "../../domains/workspace/git-patch-model";
  import DockPanel from "../shared/DockPanel.svelte";
  import DockWorkspace from "../shared/DockWorkspace.svelte";
  import GitLogDiffPanel from "./GitLogDiffPanel.svelte";
  import GitPanelToolbar from "./GitPanelToolbar.svelte";
  import GitPatchFileSummary from "./GitPatchFileSummary.svelte";

  let {
    storageKey = "git.shelf",
    entries = [],
    selectedId = null,
    detail = null,
    loadingList = false,
    loadingDetail = false,
    listError = "",
    full = false,
    exporting = false,
    onRefresh,
    onSelect,
    onImport,
    onApply,
    onExport,
    onDelete,
  }: {
    storageKey?: string;
    entries?: readonly GitShelfEntry[];
    selectedId?: string | null;
    detail?: GitShelfDetail | null;
    loadingList?: boolean;
    loadingDetail?: boolean;
    listError?: string;
    full?: boolean;
    exporting?: boolean;
    onRefresh?: () => void;
    onSelect?: (id: string) => void;
    /** Missing without a writable worktree. */
    onImport?: () => void;
    onApply?: (entry: GitShelfEntry) => void;
    onExport?: (entry: GitShelfEntry) => void;
    onDelete?: (entry: GitShelfEntry) => void;
  } = $props();

  const desktop = new MediaQuery("(min-width: 1024px)");
  const initial = dockSplit(
    "horizontal",
    dockGroup("list"),
    dockSplit("vertical", dockGroup("detail"), dockGroup("diff"), 0.42),
    0.36,
  );
  let dock = $state<ReturnType<typeof DockWorkspace>>();
  let mobilePanel = $state("list");
  let openedId = $state<string | null>(null);
  let chosen = $state<{ entryId: string; path: string } | null>(null);

  const entry = $derived(
    entries.find((item) => item.id === selectedId) ?? entries[0] ?? null,
  );
  const current = $derived(
    entry && detail?.entry.id === entry.id ? detail : null,
  );
  const file = $derived(
    current?.files.find(
      (item) => chosen?.entryId === entry?.id && item.path === chosen?.path,
    ) ??
      current?.files[0] ??
      null,
  );
  const diffs = $derived(
    patchFileDiffs(current?.patchText ?? "", current?.entry.patchSha256 ?? ""),
  );
  const panelFile = $derived<GitCommitFile | null>(
    file && {
      oldPath: file.path,
      newPath: file.path,
      status: file.status === "A" || file.status === "D" ? file.status : "M",
      binary: file.binary,
      additions: file.additions,
      deletions: file.deletions,
      hunks: [],
    },
  );
  const timeFormat = $derived(
    new Intl.DateTimeFormat(locale.current, {
      dateStyle: "medium",
      timeStyle: "short",
    }),
  );

  // Taking an entry back or deleting it leaves nothing to show on a phone.
  $effect(() => {
    if (openedId && !entries.some((item) => item.id === openedId)) {
      openedId = null;
      show("list");
    }
  });

  function show(panel: "list" | "detail" | "diff") {
    if (!desktop.current) dock?.show(panel);
  }
</script>

{#snippet changeTotals(item: GitShelfEntry)}
  <span>{m.s7_file_count_badge({ count: item.fileCount })}</span>
  <span class="font-mono text-success tabular-nums">+{item.additions}</span>
  <span class="font-mono text-destructive tabular-nums">−{item.deletions}</span>
{/snippet}

{#snippet listSection()}
  <section
    class="flex h-full min-h-0 min-w-0 flex-col bg-background"
    data-testid="git-shelf-list"
  >
    <GitPanelToolbar>
      <span class="min-w-0 flex-1 truncate text-xs font-semibold">
        {m.s7_shelf_list_heading({ count: entries.length })}
      </span>
      <div class="flex shrink-0 items-center gap-1">
        {#if onImport}
          <Button size="sm" variant="outline" onclick={onImport}>
            <IconFileImport aria-hidden="true" />
            {m.s7_patch_import_btn()}
          </Button>
        {/if}
        {#if onRefresh}
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={m.s7_shelf_refresh_aria()}
            title={m.s7_shelf_refresh_aria()}
            disabled={loadingList}
            onclick={onRefresh}
          >
            <IconRefresh aria-hidden="true" />
          </Button>
        {/if}
      </div>
    </GitPanelToolbar>
    {#if listError || full}
      <div class="space-y-2 border-b p-2.5">
        {#if listError}
          <InlineNotice tone="danger">{listError}</InlineNotice>
        {/if}
        {#if full}
          <InlineNotice tone="warning">{m.s7_shelf_full()}</InlineNotice>
        {/if}
      </div>
    {/if}
    <ScrollArea class="min-h-8 flex-1">
      <div class="space-y-1 p-2">
        {#if entries.length === 0 && loadingList}
          <p class="p-3 text-xs text-muted-foreground" role="status">
            {m.s7_shelf_loading()}
          </p>
        {:else if entries.length === 0 && !listError}
          <Empty.Root variant="outline">
            <Empty.Header>
              <Empty.Media variant="icon">
                <IconBoxSeam aria-hidden="true" />
              </Empty.Media>
              <Empty.Title>{m.s7_shelf_empty_title()}</Empty.Title>
              <Empty.Description>{m.s7_shelf_empty_desc()}</Empty.Description>
            </Empty.Header>
          </Empty.Root>
        {/if}
        {#each entries as item (item.id)}
          <ListButton
            variant="compact-row"
            aria-selected={entry?.id === item.id}
            data-shelf-row={item.name}
            onclick={() => {
              openedId = item.id;
              onSelect?.(item.id);
              show("detail");
            }}
          >
            <div class="flex min-w-0 flex-1 flex-col gap-1">
              <div class="flex min-w-0 items-center gap-1.5">
                <span
                  class="min-w-0 flex-1 truncate font-medium text-foreground"
                  title={item.name}>{item.name}</span
                >
                {#if item.state === "pending"}
                  <Badge variant="warning" class="shrink-0">
                    {m.s7_shelf_pending_badge()}
                  </Badge>
                {/if}
              </div>
              <div
                class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 text-muted-foreground"
              >
                {@render changeTotals(item)}
                {#if item.branch}
                  <span class="max-w-full truncate font-mono"
                    >{item.branch}</span
                  >
                {/if}
                <time datetime={item.createdAt}>
                  {timeFormat.format(new Date(item.createdAt))}
                </time>
              </div>
            </div>
          </ListButton>
        {/each}
      </div>
    </ScrollArea>
  </section>
{/snippet}

{#snippet detailSection(item: GitShelfEntry)}
  <div class="flex h-full min-h-0 min-w-0 flex-col bg-background">
    <div class="space-y-2 border-b px-3 py-2 text-xs">
      <h3 class="font-semibold wrap-anywhere text-foreground">{item.name}</h3>
      <p class="font-mono break-all text-muted-foreground">
        {item.worktreePath}{item.headOid
          ? ` · ${item.headOid.slice(0, 7)}`
          : ""}
      </p>
      {#if item.state === "pending"}
        <InlineNotice tone="warning">{m.s7_shelf_pending_note()}</InlineNotice>
      {/if}
      <div class="flex min-w-0 flex-wrap items-center gap-1.5">
        {#if onApply}
          <Button size="sm" onclick={() => onApply(item)}>
            <IconPackageExport aria-hidden="true" />
            {m.s7_shelf_apply_btn()}
          </Button>
        {/if}
        {#if onExport}
          <Button
            size="sm"
            variant="outline"
            disabled={exporting}
            onclick={() => onExport(item)}
          >
            <IconDownload aria-hidden="true" />
            {m.s7_patch_export_btn()}
          </Button>
        {/if}
        {#if onDelete}
          <Button
            size="sm"
            variant="destructive-outline"
            onclick={() => onDelete(item)}
          >
            <IconTrash aria-hidden="true" />
            {m.s7_shelf_delete_btn()}
          </Button>
        {/if}
      </div>
    </div>
    <ScrollArea class="min-h-8 flex-1">
      <div class="space-y-0.5 p-2">
        {#if !current}
          <p class="p-2.5 text-xs text-muted-foreground" role="status">
            {loadingDetail ? m.s7_shelf_loading() : m.s7_shelf_select_prompt()}
          </p>
        {:else}
          {#each current.files as item (item.path)}
            <ListButton
              variant="compact-row"
              aria-selected={file?.path === item.path}
              data-shelf-file={item.path}
              onclick={() => {
                chosen = { entryId: current.entry.id, path: item.path };
                show("diff");
              }}
            >
              <GitPatchFileSummary file={item} />
            </ListButton>
          {/each}
        {/if}
      </div>
    </ScrollArea>
  </div>
{/snippet}

{#snippet nothingSelected()}
  <div
    class="flex h-full items-center justify-center px-6 py-8 text-center text-xs text-muted-foreground"
  >
    {m.s7_shelf_select_prompt()}
  </div>
{/snippet}

<div
  class="flex h-full min-h-0 min-w-0 flex-1 flex-col bg-background"
  data-testid="git-shelf-pane"
>
  <DockWorkspace
    {initial}
    {storageKey}
    edgeRails={desktop.current}
    compact={!desktop.current}
    bind:mobilePanel
    bind:this={dock}
  >
    <DockPanel id="list" title={m.s7_mode_tab_shelf()}>
      {@render listSection()}
    </DockPanel>
    <DockPanel id="detail" title={m.s7_shelf_detail_panel()}>
      {#if entry}
        {@render detailSection(entry)}
      {:else}
        {@render nothingSelected()}
      {/if}
    </DockPanel>
    <DockPanel id="diff" title={m.s6_log_diff_preview_placeholder()}>
      {#if current?.patchTooLarge}
        <div class="p-4">
          <InlineNotice tone="info">{m.s7_shelf_patch_too_large()}</InlineNotice
          >
        </div>
      {:else if entry && file}
        <GitLogDiffPanel
          fallbackFile={panelFile}
          fallbackDiff={diffs.get(file.path)}
          fallbackLeftLabel={m.s7_shelf_diff_before()}
          fallbackRightLabel={entry.name}
          presentation={desktop.current ? "docked" : "mobile"}
        />
      {:else}
        {@render nothingSelected()}
      {/if}
    </DockPanel>
  </DockWorkspace>
</div>
