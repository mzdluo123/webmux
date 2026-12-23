<script lang="ts">
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { hasTouchInput } from "../../platform/touch-input";
  import type { TernView } from "./tern-view";
  import TernText from "./TernText.svelte";
  import { ListButton } from "$lib/components/ui/list-button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import IconSearch from "~icons/tabler/search";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const picker = $derived(node.kind === "picker");
  const focused = $derived(picker || view.focus?.node === node);
  const disabled = $derived(!view.writable || !!p.readonly || !!p.disabled);
  const text = $derived(label(picker ? p.query : p.text));
  const cursor = $derived(
    typeof p.cursor === "number"
      ? Math.max(0, Math.min(text.length, p.cursor))
      : text.length,
  );
  const anchor = $derived(
    typeof p.anchor === "number"
      ? Math.max(0, Math.min(text.length, p.anchor))
      : cursor,
  );
  const start = $derived(Math.min(cursor, anchor));
  const end = $derived(Math.max(cursor, anchor));
  let caret = $state<HTMLSpanElement>();
  $effect(() => {
    if (!caret || !focused || !view.active) return;
    void cursor;
    void text;
    caret.scrollIntoView({ block: "nearest", inline: "nearest" });
  });

  // Follow the program's focus when an editor returns after a task or a
  // switch, not on every keystroke, cursor move or streaming update.
  $effect(() => {
    if (!focused || disabled) return;
    // A new focus command can target the already-selected editor.
    void view.focus;
    view.restoreFocus();
  });

  // This is only a projection. The single xterm textarea still owns composition,
  // paste and keyboard input, including Return and shortcuts while a picker is up.
  function focus() {
    if (!focused) view.send(node, { ev: "focus" });
    view.focusTerminal();
  }
</script>

{#snippet marker()}
  {#if focused && !disabled}<span
      bind:this={caret}
      class="border-l-2 border-primary"
    ></span>{/if}
{/snippet}

<ScrollArea viewportClasses="max-h-48 overscroll-contain">
  <ListButton
    variant="content"
    class="pointer-events-auto relative flex w-full min-w-0"
    {disabled}
    aria-label={label(p.aria ?? p.placeholder ?? p.title) || node.kind}
    onmousedown={(event) => {
      // Moving focus to the projection even briefly cancels composition.
      if (event.button === 0 && !hasTouchInput()) event.preventDefault();
    }}
    onclick={focus}
  >
    {#if picker}
      <IconSearch
        class="pointer-events-none absolute top-3 left-3 size-4 text-muted-foreground"
        aria-hidden="true"
      />
    {/if}
    <span
      class={[
        "block min-w-0 flex-1 cursor-text text-base leading-6 wrap-anywhere whitespace-pre-wrap sm:text-sm",
        node.kind === "editor"
          ? node.parent?.props.role === "omp.composer.line"
            ? "min-h-8"
            : "min-h-12"
          : picker
            ? "surface-inset py-2 pr-3 pl-9"
            : "surface-inset px-3 py-2",
      ]}
      >{text.slice(
        0,
        start,
      )}{#if cursor === start}{@render marker()}{/if}{#if start !== end}<span
          class="bg-primary/20">{text.slice(start, end)}</span
        >{/if}{#if cursor === end && start !== end}{@render marker()}{/if}{#if p.ghost || (!text && p.placeholder)}<span
          class="text-muted-foreground"
          ><TernText value={p.ghost ?? p.placeholder} /></span
        >{/if}{text.slice(end)}</span
    >
  </ListButton>
</ScrollArea>
