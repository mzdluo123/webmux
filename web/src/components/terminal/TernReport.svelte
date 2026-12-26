<script lang="ts">
  import type { Snippet } from "svelte";
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { gesture, type TernView } from "./tern-view";
  import TernText from "./TernText.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();
  const heading = $derived(node.props.head ?? node.props.title);
  const body = $derived(node.children[0]);
  const footer = $derived(
    body?.children.find((child) => child.props.role === "omp.actions"),
  );
  const controls = $derived(
    footer?.children.filter(
      (child) =>
        child.kind !== "spacer" && !child.props.hidden && !child.props.folded,
    ) ?? [],
  );
  const close = $derived(
    controls.find((child) => fields(child.props.actions).click === "close"),
  );
  const back = $derived(
    controls.find((child) => fields(child.props.actions).click === "back"),
  );
  const disabled = $derived(
    !view.writable ||
      !!node.props.disabled ||
      !!body?.props.hidden ||
      !!body?.props.folded ||
      !!footer?.props.hidden ||
      !!footer?.props.folded ||
      !!body?.props.disabled ||
      !!footer?.props.disabled,
  );

  // xterm handles keys while it owns focus. Handle Escape only for DOM
  // controls in this panel, using the current wire action, never a local hide.
  function shortcuts(panel: HTMLElement) {
    function keydown(event: KeyboardEvent) {
      if (
        event.key !== "Escape" ||
        event.isComposing ||
        event.defaultPrevented ||
        disabled
      )
        return;
      const action = back ?? close;
      if (!action) return;
      event.preventDefault();
      event.stopPropagation();
      if (!event.repeat) gesture(view, action);
    }
    panel.addEventListener("keydown", keydown);
    return () => panel.removeEventListener("keydown", keydown);
  }
</script>

<div
  role="dialog"
  aria-label={label(heading)}
  {@attach shortcuts}
  class={[
    "surface-popup @container mx-auto flex max-h-[100cqh] min-w-0 flex-col overflow-hidden",
    node.props.role === "omp.overlay.usage" ? "max-w-5xl" : "max-w-2xl",
  ]}
>
  <div class="flex shrink-0 items-center gap-2 border-b px-3 py-2 @lg:px-5">
    <h2
      class="min-w-0 flex-1 truncate text-base font-semibold"
      title={label(heading)}
    >
      <TernText value={heading} />
    </h2>
    {#if footer && !footer.props.hidden && !footer.props.folded}
      {#each controls as control (control)}
        {#if control !== close}
          {@render tree(control)}
        {:else}
          <Button
            variant="ghost"
            size="icon-touch-sm"
            disabled={disabled || !!control.props.disabled}
            aria-label={m.s1_close()}
            title={m.s1_close()}
            onclick={() => gesture(view, control)}
            ><IconX aria-hidden="true" /></Button
          >
        {/if}
      {/each}
    {/if}
  </div>
  <ScrollArea
    orientation="both"
    viewportClasses="overscroll-contain [&>div]:flex [&>div]:min-w-0! [&>div]:flex-col [&>div]:gap-4 [&>div]:p-3 @lg:[&>div]:p-5"
  >
    {#each node.children as child (child)}
      {#if child === body && footer}
        {#if !child.props.hidden && !child.props.folded}
          {#each child.children as section (section)}
            {#if section !== footer}
              {@render tree(section)}
            {/if}
          {/each}
        {/if}
      {:else}
        {@render tree(child)}
      {/if}
    {/each}
  </ScrollArea>
</div>
