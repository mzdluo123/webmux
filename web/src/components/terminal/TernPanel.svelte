<script lang="ts">
  import type { Snippet } from "svelte";
  import {
    NativeSelect,
    NativeSelectOption,
  } from "$lib/components/ui/native-select";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import PickerHeader from "./picker/PickerHeader.svelte";
  import TernPicker from "./picker/TernPicker.svelte";
  import TernPreferences from "./TernPreferences.svelte";

  let {
    node,
    view,
    children,
  }: { node: TernNode; view: TernView; children: Snippet } = $props();
  const p = $derived(node.props);
  const title = $derived(label(p.title) || node.kind);

  function act(id: unknown, value?: string) {
    view.send(node, { ev: "action", act: id, ...(value ? { value } : {}) });
    view.focusTerminal();
  }
</script>

{#snippet options(action: string, data: unknown, selected: unknown)}
  {#if Array.isArray(data) && data.length}
    <NativeSelect
      class="min-w-0 max-w-full flex-1"
      disabled={!view.writable || !!p.disabled}
      aria-label={`${title} · ${action}`}
      value={label(selected)}
      onchange={(event) => act(action, event.currentTarget.value)}
    >
      {#each entries(data) as entry (entry)}
        {#if !entry.hidden}
          <NativeSelectOption
            disabled={!!entry.disabled}
            value={label(entry.id)}
            >{label(entry.label ?? entry.id)}{typeof entry.count === "number"
              ? ` (${entry.count})`
              : ""}</NativeSelectOption
          >
        {/if}
      {/each}
    </NativeSelect>
  {/if}
{/snippet}

{#if node.kind === "picker"}
  <TernPicker {node} {view} {act} {children} />
{:else}
  <div
    class="surface-panel pointer-events-auto flex max-h-[100cqh] min-h-0 flex-col overflow-hidden"
  >
    <PickerHeader
      {title}
      {p}
      {act}
      disabled={!view.writable || !!p.disabled}
      actions={[]}
    />
    <ScrollArea
      orientation="both"
      viewportClasses="overscroll-contain [&>div]:flex [&>div]:min-w-0! [&>div]:flex-col [&>div]:gap-4 [&>div]:p-3 sm:[&>div]:p-4"
    >
      {#if p.pages || p.scopes || p.tabs || p.strip || p.level}
        <div class="flex min-w-0 flex-wrap gap-2">
          {@render options("page", p.pages, p.page)}
          {@render options("scope", p.scopes, p.scope)}
          {@render options("tab", p.tabs, p.tab)}
          {@render options(
            "strip",
            fields(p.strip).items ?? p.strip,
            fields(p.strip).selected ?? p.selected,
          )}
          {@render options(
            "level",
            fields(p.level).steps,
            fields(p.level).value,
          )}
        </div>
      {/if}
      {@render children()}
      <TernPreferences {node} {view} />
    </ScrollArea>
  </div>
{/if}
