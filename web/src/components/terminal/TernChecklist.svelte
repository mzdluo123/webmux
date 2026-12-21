<script lang="ts">
  import {
    entries,
    label,
    type Props,
  } from "../../hooks/terminal/tern-document.svelte";
  import { tone } from "./tern-view";
  import TernText from "./TernText.svelte";
  import TernIcon from "./TernIcon.svelte";
  let { phases, items }: { phases: Props[]; items: unknown } = $props();
</script>

{#snippet tasks(value: unknown)}
  {#each entries(value) as item (item)}
    <div class="flex items-start gap-2 text-sm">
      <span class={tone(item.status ?? item.state)}
        ><TernIcon
          name={item.done || item.status === "done" ? "check" : "circle"}
        /></span
      >
      <span class="min-w-0 grow">
        <span
          class={[
            item.status === "active" && "font-medium",
            (item.status === "done" || item.status === "dropped") &&
              "text-muted-foreground line-through",
          ]}
          ><TernText
            value={item.text ?? item.label ?? item.title ?? item.content}
          /></span
        >
        {#if item.note}<span
            class={[
              "block text-xs",
              item.status === "blocked"
                ? "text-warning"
                : "text-muted-foreground",
            ]}><TernText value={item.note} /></span
          >{/if}
      </span>
      <span class="text-xs text-muted-foreground"
        >{label(item.status ?? item.state)}</span
      >
    </div>
  {/each}
{/snippet}

{#each phases as phase (phase)}
  {@const rows = entries(phase.items)}
  {@const done = rows.filter(
    (row) => row.status === "done" || row.status === "dropped",
  ).length}
  <details
    open={phase.collapsed === undefined
      ? done !== rows.length
      : !phase.collapsed}
  >
    <summary
      class="cursor-pointer rounded-sm px-1 font-semibold hover:bg-hover hover:text-primary focus-visible:ring-1 focus-visible:ring-ring"
      ><TernText value={phase.title} />
      <span class="font-mono text-xs text-muted-foreground"
        >{done}/{rows.length}</span
      ></summary
    >
    {@render tasks(rows)}
  </details>
{/each}
{@render tasks(items)}
