<script lang="ts">
  import IconChevronDown from "~icons/tabler/chevron-down";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import {
    entries,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const items = $derived(
    entries(node.props.items).filter((item) => !item.hidden),
  );
  const disabled = $derived(!view.writable || !!node.props.disabled);
  let trigger = $state<HTMLButtonElement | null>(null);
  let popup = $state<HTMLDivElement | null>(null);
</script>

<DropdownMenu.Root>
  <DropdownMenu.Trigger {disabled}>
    {#snippet child({ props })}
      <Button
        {...props}
        bind:ref={trigger}
        {disabled}
        variant="ghost"
        size="sm-touch"
        class="max-w-full"
        title={label(node.props.title)}
      >
        <span class="truncate">{label(node.props.text)}</span>
        <IconChevronDown aria-hidden="true" />
      </Button>
    {/snippet}
  </DropdownMenu.Trigger>
  <DropdownMenu.Content
    bind:ref={popup}
    onCloseAutoFocus={(event) => view.restoreFocus(event, trigger, popup)}
    align="start"
    class="max-w-[min(28rem,calc(100vw-1rem))]"
  >
    {#each items as item (item.id)}
      <DropdownMenu.Item
        disabled={disabled || !!item.disabled}
        aria-current={item.checked ? "true" : undefined}
        onSelect={() => view.send(node, { ev: "action", act: item.id })}
      >
        <span class="min-w-0 wrap-anywhere">{label(item.label)}</span>
        {#if item.detail}
          <span class="text-xs wrap-anywhere text-muted-foreground"
            >{label(item.detail)}</span
          >
        {/if}
      </DropdownMenu.Item>
    {/each}
  </DropdownMenu.Content>
</DropdownMenu.Root>
