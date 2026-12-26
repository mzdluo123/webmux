<script lang="ts">
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { ternDiff, type DiffRow } from "../../domains/terminal/tern-diff";
  import {
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";

  let { node }: { node: TernNode } = $props();
  const split = $derived(node.props.mode === "split");
  const text = $derived(label(node.props.text));
  const rows = $derived(ternDiff(text, split));
  const request = $derived(node.props.scroll);
  const unwrapped = $derived(node.props.wrap === false);
  let viewport = $state<HTMLElement | null>(null);

  $effect(() => {
    if (!viewport) return;
    switch (fields(request).by) {
      case "start":
        viewport.scrollTop = 0;
        break;
      case "end":
        viewport.scrollTop = viewport.scrollHeight;
        break;
      case "line-up":
        viewport.scrollBy(
          0,
          -parseFloat(getComputedStyle(viewport).lineHeight),
        );
        break;
      case "line-down":
        viewport.scrollBy(0, parseFloat(getComputedStyle(viewport).lineHeight));
        break;
      case "page-up":
        viewport.scrollBy(0, -viewport.clientHeight);
        break;
      case "page-down":
        viewport.scrollBy(0, viewport.clientHeight);
        break;
    }
  });
</script>

{#snippet cell(row: DiffRow, old: boolean)}
  {@const line = old ? row.before : row.after}
  <div
    class={[
      "flex min-h-5 min-w-0 pr-3",
      !line
        ? "bg-muted/50"
        : row.changed && (old ? "bg-destructive/10" : "bg-success/10"),
    ]}
  >
    {#if line}
      <span
        aria-hidden="true"
        class="min-w-[5ch] shrink-0 px-1 text-right text-muted-foreground tabular-nums select-none"
      >
        {#if split}{line.number}{:else}<span class="inline-block min-w-[4ch]"
            >{row.before?.number ?? ""}</span
          ><span class="inline-block min-w-[4ch]"
            >{row.after?.number ?? ""}</span
          >{/if}
      </span>
      <span
        class={[
          "w-4 shrink-0 select-none",
          old ? "text-destructive" : "text-success",
        ]}>{row.changed ? (old ? "−" : "+") : ""}</span
      >
      <span class="min-w-0">{line.text}</span>
    {/if}
  </div>
{/snippet}

{#snippet header(text: string)}
  <div class="bg-muted px-3 py-1 text-muted-foreground">{text}</div>
{/snippet}

<div
  class="h-full overflow-hidden rounded-lg border bg-background font-mono text-xs leading-5"
>
  <ScrollArea
    bind:viewportRef={viewport}
    orientation={unwrapped && !split ? "both" : "vertical"}
    class="h-full"
    viewportClasses="overscroll-contain"
  >
    {#if split && unwrapped}
      <!-- One vertical viewport, independent horizontal scroll for long lines. -->
      <div class="grid grid-cols-2 divide-x whitespace-pre">
        {#each [true, false] as old (old)}
          <ScrollArea orientation="horizontal">
            <div class="w-max min-w-full">
              {#each rows as row, i (i)}
                {#if row.header}{@render header(
                    row.header,
                  )}{:else}{@render cell(row, old)}{/if}
              {/each}
            </div>
          </ScrollArea>
        {/each}
      </div>
    {:else}
      <div
        class={unwrapped
          ? "w-max min-w-full whitespace-pre"
          : "whitespace-pre-wrap wrap-anywhere"}
      >
        {#each rows as row, i (i)}
          {#if row.header}
            {@render header(row.header)}
          {:else if split}
            <div class="grid grid-cols-2 divide-x">
              {@render cell(row, true)}
              {@render cell(row, false)}
            </div>
          {:else}
            {@render cell(row, !row.after)}
          {/if}
        {/each}
      </div>
    {/if}
  </ScrollArea>
</div>
