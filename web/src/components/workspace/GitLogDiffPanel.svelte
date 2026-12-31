<script lang="ts">
  import IconArrowLeft from "~icons/tabler/arrow-left";
  import type { FileDiffMetadata } from "@pierre/diffs";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import GitFileStatusIcon from "../shared/GitFileStatusIcon.svelte";
  import type { GitCommitFile } from "../../contracts/git-workbench-schemas";
  import type { GitDiffPanelReader } from "../../hooks/workspace/git-log-diff.svelte";
  import { createOfflineHunkDiffState } from "../../hooks/workspace/git-offline-diff.svelte";
  import CodeDiffReader from "../code/CodeDiffReader.svelte";
  import GitLogDiffFallbackView from "./GitLogDiffFallbackView.svelte";

  let {
    logDiff,
    fallbackFile = null,
    fallbackDiff,
    fallbackLeftLabel = "",
    fallbackRightLabel = "",
    backLabel: rawBackLabel,
    presentation = "docked",
    onBack,
  }: {
    logDiff?: GitDiffPanelReader;
    fallbackFile?: GitCommitFile | null;
    /** An already parsed diff of fallbackFile, for example from a patch. */
    fallbackDiff?: FileDiffMetadata;
    fallbackLeftLabel?: string;
    fallbackRightLabel?: string;
    backLabel?: string;
    presentation?: "docked" | "mobile";
    onBack?: () => void;
  } = $props();

  const backLabel = $derived(rawBackLabel ?? m.s6_back_to_commit_detail());

  let readerRef = $state<ReturnType<typeof CodeDiffReader>>();
  const offline = createOfflineHunkDiffState();

  export function hasOpenReaderPanel(): boolean {
    return readerRef?.hasOpenPanel() ?? false;
  }

  const fallbackPath = $derived(
    fallbackFile?.newPath || fallbackFile?.oldPath || "",
  );
  $effect(() => {
    const file = fallbackFile;
    return offline.load({
      disabled: Boolean(logDiff || fallbackDiff),
      hasTarget: Boolean(file),
      binary: Boolean(file?.binary),
      binaryReason: m.s6_binary_no_text_diff(),
      emptyReason: m.s6_log_diff_mode_rename_only(),
      snapshotKey: `fixture:${fallbackLeftLabel}:${fallbackRightLabel}:${fallbackPath}`,
      path: fallbackPath,
      oldPath: file?.oldPath ?? "",
      status: file?.status ?? "M",
      hunks: file?.hunks ?? [],
    });
  });

  const phase = $derived(
    logDiff
      ? logDiff.state.phase
      : fallbackDiff
        ? "ready"
        : offline.state.phase,
  );
  const activeFileDiff = $derived(
    logDiff ? logDiff.state.fileDiff : (fallbackDiff ?? offline.state.fileDiff),
  );
  const activeReason = $derived(
    logDiff ? logDiff.state.reason : offline.state.reason,
  );
  const leftEndpoint = $derived(
    logDiff ? logDiff.state.leftLabel : fallbackLeftLabel,
  );
  const rightEndpoint = $derived(
    logDiff ? logDiff.state.rightLabel : fallbackRightLabel,
  );
  const filePath = $derived(logDiff ? logDiff.state.path : fallbackPath);
  const oldFilePath = $derived(
    logDiff ? logDiff.state.oldPath : (fallbackFile?.oldPath ?? ""),
  );
  const fileStatus = $derived(
    logDiff ? logDiff.state.status : (fallbackFile?.status ?? ""),
  );
  const range = $derived(
    leftEndpoint || rightEndpoint
      ? `${leftEndpoint || m.s6_empty_tree()} → ${rightEndpoint}`
      : "",
  );
  const pathTitle = $derived(
    oldFilePath && oldFilePath !== filePath
      ? `${oldFilePath} → ${filePath}`
      : filePath,
  );
  const effectiveDiffStyle = $derived(
    presentation === "mobile" ? "unified" : "split",
  );
</script>

{#snippet fileIdentitySummary()}
  <div class="flex min-w-0 items-center gap-2 font-mono text-xs">
    {#if range}
      <span
        class="max-w-1/2 shrink-0 truncate text-muted-foreground"
        title={range}>{range}</span
      >
    {/if}
    {#if fileStatus}
      <GitFileStatusIcon status={fileStatus} />
    {/if}
    {#if pathTitle}
      <span class="min-w-0 truncate font-medium" title={pathTitle}
        >{pathTitle}</span
      >
    {/if}
  </div>
{/snippet}

<section
  class="flex h-full min-h-0 min-w-0 flex-col bg-background"
  aria-label={m.s6_log_diff_section_aria()}
  data-testid="git-log-diff-panel"
  data-diff-presentation={presentation}
>
  {#if presentation === "mobile" && onBack}
    <div class="flex min-w-0 items-center px-2.5 pt-1">
      <Button size="sm" variant="ghost" onclick={onBack}>
        <IconArrowLeft aria-hidden="true" />
        {backLabel}
      </Button>
    </div>
  {/if}

  <div class="code-panel flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
    {#if phase === "ready" && activeFileDiff && filePath}
      {#key activeFileDiff.cacheKey ?? `${leftEndpoint}:${rightEndpoint}:${filePath}`}
        <CodeDiffReader
          bind:this={readerRef}
          fileDiff={activeFileDiff}
          identity={fileIdentitySummary}
          side={fileStatus === "D" ||
          (activeFileDiff.additionLines.length === 0 &&
            activeFileDiff.deletionLines.length > 0)
            ? "old"
            : "new"}
          expired={false}
          draftEnabled={false}
          preferredDiffStyle={effectiveDiffStyle}
          onselect={() => {}}
        />
      {/key}
    {:else}
      {#if range || pathTitle}
        <header class="min-w-0 border-b px-2.5 py-2">
          {@render fileIdentitySummary()}
        </header>
      {/if}
      <GitLogDiffFallbackView
        phase={!filePath && phase !== "loading"
          ? "idle"
          : phase === "ready"
            ? "idle"
            : phase}
        reason={activeReason}
        {logDiff}
      />
    {/if}
  </div>
</section>
