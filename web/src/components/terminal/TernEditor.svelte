<script lang="ts">
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { createTernSelection } from "../../hooks/terminal/tern-selection.svelte";
  import { hasTouchInput } from "../../platform/touch-input";
  import { m } from "$lib/paraglide/messages.js";
  import type { TernView } from "./tern-view";
  import TernText from "./TernText.svelte";
  import { ListButton } from "$lib/components/ui/list-button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import IconSearch from "~icons/tabler/search";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const picker = $derived(node.kind === "picker");
  const focused = $derived(picker || view.focus?.node === node);
  const locked = $derived(!!p.readonly || !!p.disabled);
  const disabled = $derived(!view.writable || locked);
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
  let content = $state<HTMLSpanElement>();
  const selection = createTernSelection({
    text: () => text,
    cursor: () => cursor,
    parts: () => [...(content?.querySelectorAll("[data-tern-text]") ?? [])],
    // Vim owns its own motions and selection.
    editable: () =>
      !disabled && !picker && !p.mode && view.current?.open.edit === true,
    owns: (target) =>
      focused &&
      !disabled &&
      target instanceof HTMLTextAreaElement &&
      !!content?.closest(".terminal-area")?.contains(target),
    edit: (from, to, cursor) => {
      view.send(node, {
        ev: "edit",
        from,
        to,
        text: "",
        cursor,
        len: text.length,
      });
    },
  });
  const start = $derived(selection.range?.from ?? Math.min(cursor, anchor));
  const end = $derived(selection.range?.to ?? Math.max(cursor, anchor));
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
    if (!view.writable) {
      view.claim();
      return;
    }
    if (!focused) view.send(node, { ev: "focus" });
    view.focusTerminal();
  }

  let pointer = "";
  function press(event: MouseEvent) {
    if (event.button !== 0) return;
    const mouse = pointer !== "touch" && !disabled;
    // Moving focus to the projection even briefly cancels composition.
    if (mouse || !hasTouchInput()) event.preventDefault();
    if (!mouse) return;
    focus();
    selection.press(event);
  }
  function click(event: MouseEvent) {
    // A mouse already focused and selected on press; keyboards have no detail.
    if (event.detail && pointer !== "touch" && !disabled) return;
    const place = !!event.detail && !disabled;
    focus();
    if (place) selection.tap(event);
  }
</script>

{#snippet marker()}
  {#if focused && !disabled && !selection.range}<span
      bind:this={caret}
      class="border-l-2 border-primary"
    ></span>{/if}
{/snippet}

<ScrollArea viewportClasses="max-h-48 overscroll-contain">
  <ListButton
    variant="content"
    class="pointer-events-auto relative flex w-full min-w-0"
    disabled={locked || !(view.writable || view.claimable)}
    title={view.claimable && !locked ? m.s4_claim_control() : undefined}
    aria-label={label(p.aria ?? p.placeholder ?? p.title) || node.kind}
    onpointerdown={(event) => (pointer = event.pointerType)}
    onmousedown={press}
    onclick={click}
  >
    {#if picker}
      <IconSearch
        class="pointer-events-none absolute top-3 left-3 size-4 text-muted-foreground"
        aria-hidden="true"
      />
    {/if}
    <span
      bind:this={content}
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
      ><span data-tern-text>{text.slice(0, start)}</span
      >{#if cursor === start}{@render marker()}{/if}{#if start !== end}<span
          data-tern-text
          class="bg-primary/20">{text.slice(start, end)}</span
        >{/if}{#if cursor === end && start !== end}{@render marker()}{/if}{#if (p.ghost && !selection.range) || (!text && p.placeholder)}<span
          class="text-muted-foreground"
          ><TernText value={p.ghost ?? p.placeholder} /></span
        >{/if}<span data-tern-text>{text.slice(end)}</span></span
    >
  </ListButton>
</ScrollArea>
