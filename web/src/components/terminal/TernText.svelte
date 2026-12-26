<script lang="ts">
  import { entries, label } from "../../hooks/terminal/tern-document.svelte";
  import { tone } from "./tern-view";
  import TernIcon from "./TernIcon.svelte";

  let { value }: { value: unknown } = $props();
</script>

{#if Array.isArray(value)}
  {#each entries(value) as part (part)}
    {@const styles = label(part.s ?? part.style).split(" ")}
    <span
      class={[
        styles.map(tone),
        styles.includes("strong") && "font-semibold",
        styles.includes("em") && "italic",
        styles.includes("mono") && "font-mono",
        styles.includes("strike") && "line-through",
        styles.includes("mark") && "font-semibold text-primary underline",
        styles.includes("fn") && "text-info",
        styles.includes("str") && "text-success",
      ]}
      >{#if part.icon}<TernIcon name={label(part.icon)} />{/if}{label(
        part.t ?? part.text,
      )}</span
    >
  {/each}
{:else}
  {label(value)}
{/if}
