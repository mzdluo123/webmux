<script lang="ts">
  import type { Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";

  let { node, tree }: { node: TernNode; tree: Snippet<[TernNode]> } = $props();

  type Group = { first: TernNode; steps: TernNode[]; answered: boolean };

  // Only group adjacent work. A reply, approval, error or any other transcript
  // content ends the run; never tuck an outstanding decision into a disclosure.
  function step(child: TernNode) {
    if (child.kind === "tool")
      return (
        child.props.status !== "ask" &&
        child.props.status !== "error" &&
        child.props.status !== "failed"
      );
    if (child.props.role === "omp.tool.read" && child.kind === "col")
      return true;
    return (
      child.props.role === "omp.assistant" &&
      !child.props.interrupted &&
      child.children.length > 0 &&
      child.children.every(
        (part) =>
          part.props.role === "omp.thinking" ||
          part.props.role === "omp.thinking.live",
      )
    );
  }

  const groups = $derived.by(() => {
    const result: Group[] = [];
    let run: Group | undefined;
    for (const child of node.children) {
      if (child.props.hidden || child.props.folded) continue;
      const assistant =
        child.props.role === "omp.assistant" && !child.props.interrupted;
      if (assistant && !child.children.length) continue;
      if (!step(child)) {
        if (run)
          run.answered =
            assistant && child.children.some((part) => part.kind === "md");
        run = undefined;
        result.push({ first: child, steps: [], answered: false });
      } else if (run) {
        run.steps.push(child);
      } else {
        run = { first: child, steps: [child], answered: false };
        result.push(run);
      }
    }
    return result;
  });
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
