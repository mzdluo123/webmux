<script lang="ts">
  import type { Snippet } from "svelte";
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernTaskOutput from "./TernTaskOutput.svelte";
  import TernText from "./TernText.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();

  function visible(part: TernNode) {
    return !part.props.hidden && !part.props.folded;
  }
  function child(parent: TernNode | undefined, role: string) {
    return parent?.children.find((n) => n.props.role === role && visible(n));
  }
  const body = $derived(node.children.find(visible));
  const bar = $derived(child(body, "omp.jobs.bar"));
  const detail = $derived(child(body, "omp.jobs.detail"));
  const widget = $derived(child(detail, "omp.jobs.widget"));
  const run = $derived(child(detail, "omp.jobs.run"));
  const out = $derived(child(run, "omp.jobs.out"));
  const sourceRow = $derived(child(out, "omp.jobs.source"));
  const following = $derived(child(sourceRow, "omp.jobs.follow"));
  const output = $derived(child(out, "omp.jobs.output"));

  function shortcuts(panel: HTMLElement) {
    function keydown(event: KeyboardEvent) {
      if (
        event.key !== "Escape" ||
        event.isComposing ||
        event.defaultPrevented ||
        !view.writable
      )
        return;
      event.preventDefault();
      event.stopPropagation();
      if (!event.repeat) view.escape();
    }
    panel.addEventListener("keydown", keydown);
    return () => panel.removeEventListener("keydown", keydown);
  }
</script>

{#snippet contents(part: TernNode)}
  {#if part === run}
    <div class="flex min-w-0 flex-col gap-2">
      {#each part.children as section (section)}
        {#if section === out && output && sourceRow}
          {#key output}
            <TernTaskOutput
              text={label(output.props.text)}
              live={!!following}
              count={!widget}
            >
              {#snippet source()}
                {#each sourceRow.children as entry (entry)}
                  {#if entry !== following && entry.kind !== "spacer"}{@render tree(
                      entry,
                    )}{/if}
                {/each}
              {/snippet}
            </TernTaskOutput>
          {/key}
        {:else}
          {@render tree(section)}
        {/if}
      {/each}
    </div>
  {:else if part === widget}
    <div class="rounded-md bg-muted/50 px-3 py-2 text-xs tabular-nums">
      {@render tree(part)}
    </div>
  {:else if part.props.role === "omp.jobs.facts" && part.kind === "kv" && visible(part)}
    <dl class="flex flex-wrap gap-x-4 gap-y-1 text-xs">
      {#each entries(part.props.items) as item (item)}
        <div class="flex min-w-0 flex-wrap gap-x-2">
          <dt class="text-muted-foreground"><TernText value={item.k} /></dt>
          <dd class="tabular-nums"><TernText value={item.v} /></dd>
        </div>
      {/each}
    </dl>
  {:else}
    {@render tree(part)}
  {/if}
{/snippet}

<div
  role="dialog"
  aria-label={label(node.props.aria) || m.tern_tray_title()}
  {@attach shortcuts}
  class="surface-popup flex max-h-[100cqh] min-w-0 flex-col overflow-hidden"
>
  <div class="flex shrink-0 items-center gap-2 border-b px-3 py-1">
    <div class="min-w-0 flex-1">
      {#if bar}{@render tree(bar)}{:else}{m.tern_tray_title()}{/if}
    </div>
    <Button
      variant="ghost"
      size="icon-touch-sm"
      disabled={!view.writable}
      aria-label={m.s1_close()}
      title={m.s1_close()}
      onclick={() => view.escape()}><IconX aria-hidden="true" /></Button
    >
  </div>
  <ScrollArea viewportClasses="overscroll-contain">
    <div class="flex min-w-0 flex-col gap-3 p-3 sm:p-4">
      {#each node.children as container (container)}
        {#if container === body && bar}
          {#each container.children as part (part)}
            {#if part === detail}
              {#each part.children as section (section)}{@render contents(
                  section,
                )}{/each}
            {:else if part !== bar}
              {@render tree(part)}
            {/if}
          {/each}
        {:else}
          {@render tree(container)}
        {/if}
      {/each}
    </div>
  </ScrollArea>
</div>
