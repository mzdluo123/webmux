<script lang="ts">
  import type { Snippet } from "svelte";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import { ListButton } from "$lib/components/ui/list-button";
  import * as Popover from "$lib/components/ui/popover";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import TernText from "./TernText.svelte";
  import type { TernView } from "./tern-view";

  let {
    node,
    tree,
    view,
  }: { node: TernNode; tree: Snippet<[TernNode]>; view: TernView } = $props();
  let trigger = $state<HTMLButtonElement | null>(null);
  let popup = $state<HTMLDivElement | null>(null);
  const details = $derived(label(node.props.title));
  const summary = $derived(node.children.at(-1));
</script>

<div
  class="flex min-w-0 flex-wrap items-center gap-1 font-mono text-xs text-muted-foreground tabular-nums"
>
  {#each node.children as part (part)}
    {#if details && part === summary && part.kind === "text" && !part.props.actions && !part.props.hidden && !part.props.folded}
      <Popover.Root>
        <Popover.Trigger>
          {#snippet child({ props })}
            <ListButton
              {...props}
              bind:ref={trigger}
              variant="row"
              class="flex min-h-9 min-w-0 max-w-full items-center sm:min-h-7"
            >
              <span class="min-w-0 wrap-anywhere"
                ><TernText value={part.props.spans ?? part.props.text} /></span
              >
              <IconChevronDown class="size-3.5 shrink-0" aria-hidden="true" />
            </ListButton>
          {/snippet}
        </Popover.Trigger>
        <Popover.Content
          bind:ref={popup}
          onCloseAutoFocus={(event) => view.restoreFocus(event, trigger, popup)}
          align="start"
          class="flex max-h-(--bits-popover-content-available-height) max-w-[calc(100vw-1rem)] flex-col"
        >
          <ScrollArea
            viewportClasses="overscroll-contain [&>div]:flex [&>div]:flex-col [&>div]:gap-2.5"
          >
            <Popover.Title>{m.s3_usage_dialog_title()}</Popover.Title>
            <Popover.Description class="whitespace-pre-wrap wrap-anywhere"
              >{details}</Popover.Description
            >
          </ScrollArea>
        </Popover.Content>
      </Popover.Root>
    {:else}
      {@render tree(part)}
    {/if}
  {/each}
</div>
