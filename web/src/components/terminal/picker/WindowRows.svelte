<script lang="ts">
  import { untrack, type Snippet } from "svelte";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { Skeleton } from "$lib/components/ui/skeleton";
  import {
    pickerTrack,
    samePickerList,
    type PickerWindow,
  } from "../../../domains/terminal/tern-picker";
  import type { Props } from "../../../hooks/terminal/tern-document.svelte";

  let {
    slice,
    index,
    active,
    disabled,
    selected,
    showFacts,
    choice,
    request,
  }: {
    slice: PickerWindow;
    index: Map<string, Props>;
    active: boolean;
    disabled: boolean;
    selected: string;
    showFacts: boolean;
    choice: Snippet<[Props]>;
    request: (from: number, to: number) => boolean;
  } = $props();

  let viewport = $state<HTMLElement | null>(null);
  let height = $state(0);
  let top = $state(0);
  // One navigation row, plus the optional secondary lines. Reserve the
  // same space for unloaded rows so replacing them doesn't move the list.
  const first = $derived(index.get(slice.order[0] ?? ""));
  const row = $derived(
    44 +
      (first?.detail ? 18 : 0) +
      (first?.badges || first?.chips ? 20 : 0) +
      (typeof first?.disabled === "string" ? 18 : 0) +
      (showFacts && first ? 22 : 0),
  );
  const track = $derived(pickerTrack(slice.size, row, height));
  const span = $derived(track.span(top));
  const start = $derived(span.from);
  const end = $derived(span.to);
  const mounted = $derived(
    Array.from({ length: end - start }, (_, i) => start + i),
  );

  $effect(() => {
    const element = viewport;
    if (!element) return;
    const observer = new ResizeObserver(() => {
      height = element.clientHeight;
    });
    observer.observe(element);
    return () => observer.disconnect();
  });

  let previous: PickerWindow | undefined;
  let selection: string | undefined;
  let pendingSelection = false;
  let requested: { from: number; to: number } | undefined;
  let previousRow = 0;
  $effect(() => {
    if (!viewport || !height || !active) return;
    const same =
      previous && (previous === slice || samePickerList(previous, slice));
    if (!same || selection !== selected) pendingSelection = !!selected;
    if (!same) requested = undefined;
    previous = slice;
    selection = selected;
    let position = viewport.scrollTop;
    if (!same) position = 0;
    else if (previousRow !== row) {
      const before = pickerTrack(slice.size, previousRow, height);
      position *= track.track / before.track;
    }
    previousRow = row;
    if (pendingSelection) {
      const offset = slice.order.indexOf(selected);
      if (offset >= 0) {
        position = track.reveal(slice.at + offset, position);
        pendingSelection = false;
      }
    }
    if (position !== viewport.scrollTop) viewport.scrollTop = position;
    top = viewport.scrollTop;
  });

  $effect(() => {
    if (!active || disabled || !height) {
      requested = undefined;
      return;
    }
    const { from, to } = span;
    if (from >= slice.at && to <= slice.at + slice.order.length) {
      requested = undefined;
      return;
    }
    if (requested?.from === from && requested.to === to) return;
    if (untrack(() => request(from, to))) requested = { from, to };
  });
</script>

<ScrollArea
  bind:viewportRef={viewport}
  class="flex-1"
  viewportClasses="overscroll-contain [overflow-anchor:none] [&>div]:min-w-0!"
  onscroll={(event) => {
    top = event.currentTarget.scrollTop;
  }}
>
  <div
    class="relative h-(--track) overflow-hidden"
    style:--track={`${track.track}px`}
    style:--row={`${row}px`}
  >
    <div
      class="absolute inset-x-0 top-(--offset)"
      style:--offset={`${span.offset}px`}
    >
      {#each mounted as position (position)}
        {@const id = slice.order[position - slice.at]}
        {@const item = id && index.get(id)}
        <div class="flex h-(--row) min-w-0 items-center overflow-hidden">
          {#if item}
            {@render choice(item)}
          {:else}
            <div aria-hidden="true" class="w-full px-3">
              <Skeleton class="h-3 w-2/3" />
            </div>
          {/if}
        </div>
      {/each}
    </div>
  </div>
</ScrollArea>
