<script lang="ts">
  import { SvelteSet } from "svelte/reactivity";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import { ListButton } from "$lib/components/ui/list-button";
  import { jsonRows, type JsonRow } from "./tern-json";

  let { value, open }: { value: unknown; open: number } = $props();
  const rows = $derived(jsonRows(value));
  const flipped = new SvelteSet<string>();
</script>

{#snippet line(row: JsonRow)}
  {#if row.key !== undefined}
    <span
      class="inline-block min-w-(--key-width) shrink-0 text-right text-info"
      style:--key-width={`${row.indexWidth ?? 0}ch`}>{row.key || '""'}</span
    ><span class="mr-1 text-muted-foreground">:</span>
  {/if}
  <span
    class={[
      "min-w-0 whitespace-pre-wrap wrap-anywhere",
      row.kind === "string" && "text-success",
      row.kind === "number" && "text-primary",
      row.kind === "boolean" && "text-warning",
      row.kind === "object" && "text-muted-foreground",
    ]}>{row.text}</span
  >
{/snippet}

{#snippet level(items: JsonRow[], depth: number, parent: string)}
  {#each items as row (row.key)}
    {#if row.children}
      {@const id = `${parent}/${row.key?.replaceAll("~", "~0").replaceAll("/", "~1")}`}
      {@const expanded = (!row.range && depth < open) !== flipped.has(id)}
      <ListButton
        variant="row"
        class="flex w-full items-baseline"
        aria-expanded={expanded}
        onclick={(event) => {
          event.stopPropagation();
          if (!flipped.delete(id)) flipped.add(id);
        }}
      >
        <IconChevronRight
          aria-hidden="true"
          class={["size-3 shrink-0", expanded && "rotate-90"]}
        />
        {@render line(row)}
      </ListButton>
      {#if expanded}
        <div class="ml-4 border-l pl-1">
          {@render level(row.children(), depth + (row.range ? 0 : 1), id)}
        </div>
      {/if}
    {:else}
      <div class="flex items-baseline py-0.5 pl-6">{@render line(row)}</div>
    {/if}
  {/each}
{/snippet}

<div class="min-w-0 font-mono text-xs">{@render level(rows, 0, "")}</div>
