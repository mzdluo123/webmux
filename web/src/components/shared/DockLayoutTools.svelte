<script lang="ts">
  import IconCheck from "~icons/tabler/check";
  import IconLayout from "~icons/tabler/layout-grid";
  import { Button } from "$lib/components/ui/button";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { DockEntry, DockToggle } from "./dock-context";
  import { getDockToolbar } from "./DockToolbarScope.svelte";

  let {
    compact,
    entries,
    minimized,
    pickerTrigger,
    toggles,
    isVisible,
    show,
    minimize,
    openPicker,
  }: {
    compact: boolean;
    entries: ReadonlyMap<string, DockEntry>;
    minimized?: readonly DockEntry[];
    pickerTrigger: boolean;
    toggles: readonly DockToggle[];
    isVisible: (id: string) => boolean;
    show: (id: string) => void;
    minimize: (id: string) => void;
    openPicker: () => void;
  } = $props();

  const register = getDockToolbar();
  $effect(() => {
    if (pickerTrigger) return register?.(tools);
  });
</script>

{#if !register && (pickerTrigger || minimized?.length)}
  <div class="flex shrink-0 items-center overflow-x-auto border-b">
    {#if pickerTrigger}
      <Button size="sm-touch" variant="ghost" onclick={openPicker}>
        <IconLayout aria-hidden="true" />
        {m.s4_open_panel()}
      </Button>
    {/if}
    {#each minimized ?? [] as entry (entry.id)}
      <Button size="sm" variant="ghost" onclick={() => show(entry.id)}>
        {entry.title}
      </Button>
    {/each}
  </div>
{/if}

{#snippet tools()}
  {#if compact}
    <Button
      variant="ghost"
      size="icon-touch-sm"
      aria-haspopup="dialog"
      aria-label={m.dock_layout()}
      title={m.dock_layout()}
      onclick={openPicker}
    >
      <IconLayout aria-hidden="true" />
    </Button>
  {:else}
    {#if toggles.length}
      <div class="hidden shrink-0 items-center xl:flex">
        {#each toggles as { id, icon, visibleIcon } (id)}
          {@const entry = entries.get(id)}
          {#if entry}
            {@const shown = isVisible(id)}
            {@const Icon = shown ? visibleIcon : icon}
            {@const label = m.dock_toggle_visibility({ title: entry.title })}
            <Button
              variant="mode"
              size="icon-touch-sm"
              aria-label={label}
              title={label}
              aria-pressed={shown}
              onclick={() => (shown ? minimize(id) : show(id))}
            >
              <Icon aria-hidden="true" />
            </Button>
          {/if}
        {/each}
      </div>
    {/if}
    <Menu.Root>
      <Menu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="icon-touch-sm"
            aria-label={m.dock_layout()}
            title={m.dock_layout()}
          >
            <IconLayout aria-hidden="true" />
          </Button>
        {/snippet}
      </Menu.Trigger>
      <Menu.Content align="end" class="w-56">
        {#each entries.values() as entry (entry.id)}
          {@const shown = isVisible(entry.id)}
          <Menu.Item
            aria-current={shown ? "true" : undefined}
            onSelect={() => show(entry.id)}
          >
            <span class="min-w-0 flex-1">{entry.title}</span>
            {#if shown}<IconCheck aria-hidden="true" />{/if}
          </Menu.Item>
        {/each}
      </Menu.Content>
    </Menu.Root>
  {/if}
{/snippet}
