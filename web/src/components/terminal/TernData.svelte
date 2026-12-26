<script lang="ts">
  import type { Snippet } from "svelte";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernDataTable from "./TernDataTable.svelte";
  import TernDataTree from "./TernDataTree.svelte";
  import TernJson from "./TernJson.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();
  const p = $derived(node.props);
  const group = $derived(
    p.variant === "toolbar" || p.variant === "split" ? p.variant : "joined",
  );
  const source = $derived(label(p.text));
</script>

{#if node.kind === "table"}
  <TernDataTable {node} {view} />
{:else if node.kind === "tree"}
  <TernDataTree {node} {view} />
{:else if node.kind === "json"}
  <TernJson
    value={p.value ?? null}
    open={typeof p.open === "number" ? p.open : 0}
  />
{:else if node.kind === "buttons"}
  <div
    role="group"
    aria-label={label(p.aria ?? p.label) || undefined}
    data-variant={group}
    data-size={p.size === "sm" ? "sm" : "md"}
    class={[
      "inline-flex max-w-full min-w-0 items-center self-start overflow-x-auto rounded-md",
      group === "toolbar" ? "gap-1 bg-muted p-1" : "divide-x border",
    ]}
  >
    {#each node.children as child (child)}
      {@render tree(child)}
    {/each}
  </div>
{:else if node.kind === "math"}
  <div class="min-w-0 overflow-x-auto">
    {#await import("./tern-math")}
      <code>{source}</code>
    {:then math}
      <div
        data-display={p.display === true}
        data-tex={source}
        {@attach (element) => math.typeset(element, source, p.display === true)}
      ></div>
    {:catch error}
      <code title={String(error)}>{source}</code>
    {/await}
  </div>
{/if}
