<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import type { DockEntry, DockToggle } from "./dock-context";
  import { getDockToolbar } from "./DockToolbarScope.svelte";
  import DockWindowControls from "./DockWindowControls.svelte";

  let {
    compact,
    entries,
    minimized,
    pickerTrigger,
    showPicker,
    toggles,
    isVisible,
    show,
    minimize,
    openPicker,
    reset,
  }: {
    compact: boolean;
    entries: ReadonlyMap<string, DockEntry>;
    minimized?: readonly DockEntry[];
    pickerTrigger: boolean;
    showPicker: boolean;
    toggles: readonly DockToggle[];
    isVisible: (id: string) => boolean;
    show: (id: string) => void;
    minimize: (id: string) => void;
    openPicker: () => void;
    reset: () => void;
  } = $props();

  const toolbar = getDockToolbar();
  $effect(() => {
    if (pickerTrigger)
      return toolbar?.register({
        header: compact ? undefined : controls,
        modes,
      });
  });
</script>

{#if pickerTrigger && !toolbar}
  {@render controls()}
{/if}

{#snippet controls()}
  <DockWindowControls
    {compact}
    {openPicker}
    pickerOpen={showPicker}
    {minimized}
    {show}
    {reset}
    panels={{ entries, isVisible }}
  />
{/snippet}

{#snippet modes()}
  {#if compact}
    {@render controls()}
  {:else if toggles.length}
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
{/snippet}
