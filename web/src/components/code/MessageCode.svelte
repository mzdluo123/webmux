<script lang="ts">
  import { renderMessageCode } from "../../domains/code/code-markdown";
  import { setSvgSource } from "../../domains/code/markdown-svg";

  let {
    source,
    language,
    svg,
  }: { source: string; language?: string; svg?: string } = $props();
  let failed = $state<string>();
</script>

{#if svg}
  {@const frame = svg}
  {#if failed === frame}
    <pre><code>{source}</code></pre>
  {:else}
    <img
      class="markdown-svg"
      alt="SVG"
      onerror={() => (failed = frame)}
      {@attach (node) => setSvgSource(node, frame)}
    />
  {/if}
{:else}
  <pre {@attach (node) => renderMessageCode(node, source, language)}><code
    ></code></pre>
{/if}

<style>
  img.markdown-svg {
    max-width: calc(100% - var(--control-touch));
  }
</style>
