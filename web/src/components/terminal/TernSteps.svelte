<script lang="ts">
  import type { Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { groupSteps } from "./omp-work";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";

  let { node, tree }: { node: TernNode; tree: Snippet<[TernNode]> } = $props();

  const groups = $derived(groupSteps(node));
</script>

{#each groups as group (group.first)}
  {#if group.steps.length > 1}
    {@const last = group.steps[group.steps.length - 1]}
    {@const summary = label(
      last?.props.intent ??
        last?.props.target ??
        last?.props.title ??
        last?.props.name,
    )}
    {@const answered = group.answered}
    <details open={!answered} class="group/steps min-w-0">
      <summary
        class="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-sm px-2 text-xs text-muted-foreground hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring any-pointer-coarse:min-h-11"
      >
        <IconChevronRight
          class="size-4 shrink-0 group-open/steps:rotate-90"
          aria-hidden="true"
        />
        {#if group.steps.some((step) => step.props.status === "running")}
          <span class="shrink-0 text-primary">{m.s3_row_status_working()}</span>
        {/if}
        <span class="shrink-0 tabular-nums"
          >{m.s3_tool_group_steps({ count: String(group.steps.length) })}</span
        >
        {#if summary}<span
            class="truncate group-open/steps:hidden"
            title={summary}>{summary}</span
          >{/if}
      </summary>
      <div class="ml-4 flex min-w-0 flex-col gap-1 border-l pl-2">
        {#each group.steps as child (child)}{@render tree(child)}{/each}
      </div>
    </details>
  {:else}
    {@render tree(group.first)}
  {/if}
{/each}
