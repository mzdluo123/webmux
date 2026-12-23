<script lang="ts">
  import type { Snippet } from "svelte";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import { groupSteps } from "./omp-work";
  import TernWorkRun from "./TernWorkRun.svelte";

  let {
    node,
    tree,
    view,
  }: { node: TernNode; tree: Snippet<[TernNode]>; view: TernView } = $props();
  const groups = $derived(groupSteps(node));
</script>

{#each groups as group (group.first)}
  {#if group.steps.length}
    <TernWorkRun {group} {tree} {view} />
  {:else if group.answer}
    <div class="flex min-w-0 flex-col gap-1">
      {#each group.answer as child (child)}{@render tree(child)}{/each}
    </div>
  {:else}
    {@render tree(group.first)}
  {/if}
{/each}
