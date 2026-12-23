<script lang="ts">
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import {
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import PickerMark from "./PickerMark.svelte";
  import TernText from "../TernText.svelte";
  import TernIcon from "../TernIcon.svelte";

  let {
    items,
    value,
    name,
    disabled,
    change,
    rail = false,
    filters = false,
  }: {
    items: Props[];
    value: unknown;
    name: string;
    disabled: boolean;
    change: (next: string) => void;
    rail?: boolean;
    filters?: boolean;
  } = $props();
  let scroller = $state<HTMLElement | null>(null);
  const selected = $derived(label(value));
  $effect(() => {
    if (selected && scroller)
      scroller
        .querySelector('[aria-checked="true"]')
        ?.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
</script>

<div
  data-picker-rail={rail || undefined}
  class={rail
    ? "@container/rail min-h-0 min-w-0 shrink-0 border-b @3xl:w-20 @3xl:border-r @3xl:border-b-0"
    : "min-w-0 shrink-0"}
>
  <ScrollArea
    bind:viewportRef={scroller}
    orientation="both"
    class="h-full"
    viewportClasses="overscroll-contain [&>div]:min-w-0!"
  >
    <SegmentedControl
      aria-label={name}
      {disabled}
      size={filters ? "navigation" : "form"}
      wrap
      bind:value={() => selected, change}
      class={rail
        ? "h-auto min-w-full @max-3xs/rail:w-full @max-3xs/rail:flex-col"
        : "h-auto min-w-full"}
    >
      {#each items as item (item)}
        {@const text = label(item.label ?? item.id)}
        {#if !item.hidden}
          <SegmentedControlItem
            value={label(item.id)}
            aria-label={text}
            title={label(item.disabled) || label(item.title) || text}
            class={rail
              ? "h-auto min-h-10 @max-3xs/rail:w-full @max-3xs/rail:flex-col"
              : "h-auto min-h-8 any-pointer-coarse:min-h-10"}
            disabled={!!item.disabled}
          >
            {#if rail}
              <PickerMark {item} />
            {:else if item.icon && !filters}
              <TernIcon name={label(item.icon)} />
            {/if}
            <span
              class={[
                "flex items-center gap-1",
                rail &&
                  "@max-3xs/rail:w-full @max-3xs/rail:flex-col @max-3xs/rail:gap-0",
              ]}
            >
              <span
                class={rail
                  ? "max-w-32 truncate @max-3xs/rail:max-w-full"
                  : undefined}><TernText value={item.label ?? item.id} /></span
              >
              {#if typeof item.count === "number"}<span
                  class="text-xs text-muted-foreground tabular-nums"
                  >{item.count}</span
                >{/if}
            </span>
            {#if item.on}<span title={m.s3_tern_picker_current()}
                ><TernIcon name="check" /></span
              >{/if}
          </SegmentedControlItem>
        {/if}
      {/each}
    </SegmentedControl>
  </ScrollArea>
</div>
