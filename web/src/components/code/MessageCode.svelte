<script lang="ts">
  import { renderMessageCode } from "../../domains/code/code-markdown";
  import { setSvgSource } from "../../domains/code/markdown-svg";

  let {
    source,
    language,
    svg,
  }: { source: string; language?: string; svg?: string } = $props();
</script>

{#if svg}
  {@const frame = svg}
  <!-- Keep the last decoded frame visible while the browser loads the next. -->
  <img
    class="markdown-svg"
    alt="SVG"
    hidden
    onload={(event) => event.currentTarget.removeAttribute("hidden")}
    onerror={(event) => event.currentTarget.setAttribute("hidden", "")}
    {@attach (node) => setSvgSource(node, frame)}
  />
  <pre><code>{source}</code></pre>
{:else}
  <pre {@attach (node) => renderMessageCode(node, source, language)}><code
    ></code></pre>
{/if}

<style>
  .markdown-svg:not([hidden]) + pre {
    display: none;
  }
</style>
