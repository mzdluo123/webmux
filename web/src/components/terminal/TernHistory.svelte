<script lang="ts">
  import type {
    TernDocument,
    TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernElement from "./TernElement.svelte";
  import TernStyles from "./TernStyles.svelte";

  let { doc, view }: { doc: TernDocument; view: TernView } = $props();
  const archived = $derived({
    ...view,
    current: doc,
    focus: null,
    writable: false,
    claimable: false,
    active: false,
  });
  const main = $derived(doc.nodes.get("main"));
</script>

{#snippet tree(node: TernNode)}
  <TernElement {node} view={archived} {tree} />
{/snippet}

{#if main}
  <div
    data-tern-surface={doc.id}
    class={doc.open.font === "sans" ? "font-sans" : "font-mono"}
  >
    <TernStyles sheets={doc.sheets} view={archived} />
    {@render tree(main)}
  </div>
{/if}
