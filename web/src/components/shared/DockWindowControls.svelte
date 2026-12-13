<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import IconCheck from "~icons/tabler/check";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconLayout from "~icons/tabler/layout-columns";
  import IconRestore from "~icons/tabler/restore";
  import { Button } from "$lib/components/ui/button";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { DockEntry } from "./dock-context";

  let {
    compact,
    pickerOpen,
    openPicker,
    minimized,
    show,
    reset,
    onopen,
    panels,
    children,
  }: {
    compact: boolean;
    pickerOpen: boolean;
    openPicker: () => void;
    minimized?: readonly DockEntry[];
    show: (id: string) => void;
    reset: () => void;
    onopen?: () => void;
    panels?: {
      entries: ReadonlyMap<string, DockEntry>;
      isVisible: (id: string) => boolean;
    };
    children?: Snippet;
  } = $props();

  let openingPicker = false;
</script>

{#if compact}
  <Button
    variant="ghost"
    size="icon-touch-sm"
    aria-haspopup="dialog"
    aria-expanded={pickerOpen}
    aria-label={m.dock_window_controls()}
    title={m.dock_window_controls()}
    onclick={openPicker}
  >
    <IconLayout aria-hidden="true" />
  </Button>
{:else}
  <Menu.Root
    onOpenChange={(open) => {
      if (open) onopen?.();
    }}
  >
    <Menu.Trigger>
      {#snippet child({ props })}
        <Button
          {...props}
          variant="ghost"
          size="sm"
          data-dock-command-menu
          aria-label={m.dock_window_controls()}
          title={m.dock_window_controls()}
        >
          <IconLayout aria-hidden="true" />
          <span class="max-lg:hidden">{m.dock_window_controls()}</span>
          <IconChevronDown class="max-lg:hidden" aria-hidden="true" />
        </Button>
      {/snippet}
    </Menu.Trigger>
    <Menu.Content
      align="end"
      class="w-56"
      onCloseAutoFocus={(event) => {
        if (openingPicker) {
          openingPicker = false;
          event.preventDefault();
        }
      }}
    >
      {#if panels}
        {#if panels.entries.size > (minimized?.length ?? 0)}
          <Menu.Group>
            <Menu.GroupHeading>{m.s4_open_panel()}</Menu.GroupHeading>
            {#each panels.entries.values() as entry (entry.id)}
              {#if !minimized?.includes(entry)}
                {@const shown = panels.isVisible(entry.id)}
                <Menu.Item
                  aria-current={shown ? "true" : undefined}
                  onSelect={() => show(entry.id)}
                >
                  <span class="min-w-0 flex-1 wrap-anywhere">{entry.title}</span
                  >
                  {#if shown}<IconCheck aria-hidden="true" />{/if}
                </Menu.Item>
              {/if}
            {/each}
          </Menu.Group>
        {/if}
      {:else}
        <Menu.Item
          onSelect={() => {
            openingPicker = true;
            void tick().then(openPicker);
          }}
        >
          <IconLayout aria-hidden="true" />{m.s4_open_panel()}
        </Menu.Item>
      {/if}
      {#if minimized?.length}
        <Menu.Group>
          <Menu.GroupHeading>{m.dock_minimized_panels()}</Menu.GroupHeading>
          {#each minimized as entry (entry.id)}
            <Menu.Item onSelect={() => show(entry.id)}>
              <span class="min-w-0 wrap-anywhere">{entry.title}</span>
            </Menu.Item>
          {/each}
        </Menu.Group>
      {/if}
      <Menu.Separator />
      <Menu.Item onSelect={reset}>
        <IconRestore aria-hidden="true" />{m.dock_reset_layout()}
      </Menu.Item>
      {@render children?.()}
    </Menu.Content>
  </Menu.Root>
{/if}
