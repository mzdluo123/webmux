<script lang="ts">
  import { tick, untrack } from "svelte";
  import { SvelteMap } from "svelte/reactivity";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { Textarea } from "$lib/components/ui/textarea";
  import IconX from "~icons/tabler/x";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import CodeMarkdownPreview from "../code/CodeMarkdownPreview.svelte";
  import TernHighlights from "./TernHighlights.svelte";
  import {
    cardGaps,
    documentRuns,
    sourceRange,
    quoteRange,
    replaceDocument,
    formatMarkdown,
  } from "./tern-doc";
  import type { TernView } from "./tern-view";

  type Anchor = { quote: string; at: number };
  type Card = Anchor & { id: string; note: string };
  type Box = { id: string; x: number; y: number; w: number; h: number };
  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const writable = $derived(view.writable && !p.disabled);
  const editable = $derived(writable && !!p.edit);
  const commentable = $derived(writable && !!p.comment);
  const title = $derived(label(p.label ?? p.aria) || m.tern_document());
  const source = $derived(label(p.text));
  let text = $derived(source);
  let editing = $state(false);
  let root = $state<HTMLDivElement>();
  let content = $state<HTMLDivElement>();
  let margin = $state<HTMLElement>();
  let editor = $state<HTMLTextAreaElement | null>(null);
  let note = $state<HTMLTextAreaElement | null>(null);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let dirty = false;
  let active = $state<string>();
  let draft = $state<Card>();
  let pending = $state<Card[]>([]);
  let bubble = $state<Anchor & { x: number; y: number }>();
  let boxes = $state.raw<Box[]>([]);
  let gaps = $state.raw<number[]>([]);
  const comments = $derived.by(() => {
    const byId = new SvelteMap<string, Card>();
    for (const item of entries(p.comments)) {
      if (
        typeof item.id !== "string" ||
        !item.id ||
        typeof item.quote !== "string" ||
        !item.quote
      )
        continue;
      const at =
        typeof item.at === "number" &&
        Number.isSafeInteger(item.at) &&
        item.at >= 0 &&
        text.startsWith(item.quote, item.at)
          ? item.at
          : text.indexOf(item.quote);
      byId.set(item.id, {
        id: item.id,
        quote: item.quote,
        at,
        note: label(item.note),
      });
    }
    return [...byId.values()];
  });
  const cards = $derived.by(() => {
    const items = [...comments, ...pending];
    if (draft && !draft.id) items.push(draft);
    return items.sort((a, b) => a.at - b.at);
  });
  $effect(() => {
    const left = pending.filter(
      (item) =>
        !comments.some((c) => c.quote === item.quote && c.at === item.at),
    );
    if (left.length !== pending.length) pending = left;
  });

  function flush() {
    clearTimeout(timer);
    if (dirty && view.send(node, { ev: "change", text })) dirty = false;
  }
  function finish() {
    if (!editing) return;
    flush();
    editing = false;
    view.send(node, { ev: "editing", on: false });
  }
  function change(event: Event & { currentTarget: HTMLTextAreaElement }) {
    text = event.currentTarget.value;
    dirty = true;
    clearTimeout(timer);
    if (!(event instanceof InputEvent && event.isComposing))
      timer = setTimeout(flush, 300);
  }
  $effect.pre(() => {
    const current = source;
    untrack(() => {
      if (editor && current !== editor.value) {
        clearTimeout(timer);
        dirty = false;
        replaceDocument(editor, current);
      }
    });
  });
  $effect(() => {
    if (!editable) untrack(finish);
    if (!commentable) {
      draft = undefined;
      bubble = undefined;
    }
    return () => clearTimeout(timer);
  });
  $effect(() => {
    if (!editing && !draft) return;
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !root?.contains(event.target)) {
        finish();
        draft = undefined;
      }
    };
    document.addEventListener("pointerdown", outside, true);
    return () => document.removeEventListener("pointerdown", outside, true);
  });
  $effect(() => {
    const target = content;
    if (!target || !editable || editing) return;
    const edit = (event: MouseEvent) => {
      if (event.target instanceof Element && event.target.closest("button,a"))
        return;
      const point = document.caretPositionFromPoint(
        event.clientX,
        event.clientY,
      );
      let at = 0;
      if (point && target.contains(point.offsetNode)) {
        const range = new Range();
        range.setStart(point.offsetNode, point.offset);
        at = sourceRange(documentRuns(target, text), range)?.at ?? 0;
      }
      if (!view.send(node, { ev: "editing", on: true })) return;
      document.getSelection()?.removeAllRanges();
      editing = true;
      void tick().then(() => {
        editor?.focus({ preventScroll: true });
        editor?.setSelectionRange(at, at);
      });
    };
    target.addEventListener("dblclick", edit);
    return () => target.removeEventListener("dblclick", edit);
  });

  const jump = $derived(fields(p.jump).n);
  $effect(() => {
    const target = content;
    if (!target || jump === undefined || editing) return;
    const index = untrack(() => fields(p.jump).heading);
    if (typeof index !== "number" || !Number.isInteger(index) || index < 0)
      return;
    const frame = requestAnimationFrame(() =>
      target
        .querySelectorAll("h1,h2,h3,h4,h5,h6")
        [index]?.scrollIntoView({ block: "start" }),
    );
    return () => cancelAnimationFrame(frame);
  });

  function selection() {
    const selected = document.getSelection();
    if (!content || !root || !selected?.rangeCount) return;
    const range = selected.getRangeAt(0);
    const bounds = root.getBoundingClientRect();
    if (
      editor &&
      editor === document.activeElement &&
      editor.selectionStart !== editor.selectionEnd
    ) {
      const at = editor.selectionStart;
      const y =
        editor.getBoundingClientRect().top -
        bounds.top +
        (text.slice(0, at).split("\n").length - 1) *
          parseFloat(getComputedStyle(editor).lineHeight);
      bubble = { at, quote: text.slice(at, editor.selectionEnd), x: 0, y };
    } else if (
      !range.collapsed &&
      content.contains(range.commonAncestorContainer)
    ) {
      const offsets = sourceRange(documentRuns(content, text), range);
      const rect = range.getBoundingClientRect();
      if (offsets)
        bubble = {
          at: offsets.at,
          quote: text.slice(offsets.at, offsets.end),
          x: rect.left - bounds.left,
          y: rect.top - bounds.top,
        };
    }
  }
  $effect(() => {
    if (!commentable || draft) return;
    let timeout: ReturnType<typeof setTimeout>;
    const changed = () => {
      clearTimeout(timeout);
      bubble = undefined;
      timeout = setTimeout(selection, 300);
    };
    document.addEventListener("selectionchange", changed);
    return () => {
      clearTimeout(timeout);
      document.removeEventListener("selectionchange", changed);
    };
  });

  function write(card: Card) {
    active = card.id;
    draft = { ...card };
    bubble = undefined;
    void tick().then(() => note?.focus());
  }
  function save() {
    if (!draft?.note.trim()) return;
    flush();
    const { id, at, quote, note } = draft;
    if (
      view.send(node, {
        ev: "comment",
        note,
        ...(id ? { comment: id } : { at, quote }),
      })
    ) {
      if (!id) pending.push({ id, at, quote, note });
      draft = undefined;
    }
  }

  // Place margin cards against the first painted line. ResizeObserver keeps
  // highlights and collision spacing in sync with reflow and code loading.
  $effect(() => {
    const target = content;
    const sidebar = margin;
    const wrapper = root;
    const sorted = cards;
    const selected = active;
    const markdown = text;
    if (!target || !sidebar || !wrapper || !sorted.length || editing) {
      boxes = [];
      gaps = [];
      return;
    }
    const layout = () => {
      const bounds = wrapper.getBoundingClientRect();
      const runs = documentRuns(target, markdown);
      const rects: Box[] = [];
      const top: number[] = [];
      const heights: number[] = [];
      for (const [index, card] of sorted.entries()) {
        const range =
          card.at < 0
            ? undefined
            : quoteRange(runs, card.at, card.quote.length);
        top.push(
          (range?.getBoundingClientRect().top ?? bounds.top) - bounds.top,
        );
        heights.push(
          sidebar.children[index]?.getBoundingClientRect().height ?? 0,
        );
        if (range)
          for (const rect of range.getClientRects()) {
            rects.push({
              id: card.id,
              x: rect.left - bounds.left,
              y: rect.top - bounds.top,
              w: rect.width,
              h: rect.height,
            });
          }
      }
      const index = sorted.findIndex((c) => c.id === selected);
      gaps = cardGaps(top, heights, index);
      boxes = rects;
    };
    const observer = new ResizeObserver(layout);
    observer.observe(target);
    for (const child of sidebar.children) observer.observe(child);
    return () => observer.disconnect();
  });
  $effect(() => {
    const target = content;
    if (!target || !boxes.length) return;
    const hit = (event: MouseEvent) => {
      const bounds = root?.getBoundingClientRect();
      if (!bounds) return;
      const x = event.clientX - bounds.left;
      const y = event.clientY - bounds.top;
      active = boxes.find(
        (b) => x >= b.x && x <= b.x + b.w && y >= b.y && y <= b.y + b.h,
      )?.id;
    };
    target.addEventListener("click", hit);
    return () => target.removeEventListener("click", hit);
  });
</script>

<div
  bind:this={root}
  class="sf-doc-scroll relative grid min-w-0 gap-3"
  data-tern-class={editing ? "editing" : undefined}
  class:margin={!!cards.length}
>
  <div
    data-tern-doc="text"
    class="min-w-0 select-text"
    role="document"
    aria-label={title}
    bind:this={content}
  >
    {#if editing}
      <Textarea
        bind:ref={editor}
        variant="bare"
        mono
        aria-label={title}
        value={text}
        oninput={change}
        data-tv-native-keys
        onkeydown={(event) => {
          event.stopPropagation();
          if (event.isComposing) return;
          if (event.key === "Escape") {
            event.preventDefault();
            finish();
            view.focusTerminal();
          } else if (editor) formatMarkdown(editor, event);
        }}
      />
    {:else}
      <CodeMarkdownPreview variant="message" {text} active={view.active} />
    {/if}
  </div>
  {#if bubble}
    <div
      class="sf-doc-sel absolute z-10"
      style:--x={`${bubble.x}px`}
      style:--y={`${bubble.y}px`}
    >
      <Button
        size="sm"
        variant="outline"
        raised
        onmousedown={(event) => event.preventDefault()}
        onclick={() => {
          if (bubble)
            write({ id: "", note: "", quote: bubble.quote, at: bubble.at });
        }}>{m.tern_comment()}</Button
      >
    </div>
  {/if}
  {#if cards.length}
    <TernHighlights {boxes} {active} />
    <aside
      bind:this={margin}
      data-tern-doc="margin"
      class="flex min-w-0 flex-col gap-2"
      aria-label={m.tern_comments()}
    >
      {#each cards as card, index (card)}
        {@const composing =
          draft && (draft === card || (card.id && draft.id === card.id))}
        <div
          class="sf-doc-card group flex min-w-0 flex-col gap-1 border-l-2 pl-2"
          class:active={card.id === active}
          class:orphan={card.at < 0}
          data-tern-class={composing ? "draft" : undefined}
          class:pending={!card.id && !composing}
          style:--offset={`${gaps[index] ?? 0}px`}
          data-id={card.id}
        >
          <div class="flex items-start gap-1">
            <div
              class="min-w-0 flex-1 truncate text-xs text-muted-foreground"
              title={card.quote}
            >
              {card.quote}
            </div>
            {#if commentable && card.id && !composing}
              <Button
                size="icon-xs"
                variant="ghost"
                title={m.tern_delete_comment()}
                aria-label={m.tern_delete_comment()}
                onclick={() =>
                  view.send(node, { ev: "uncomment", comment: card.id })}
                ><IconX aria-hidden="true" /></Button
              >
            {/if}
          </div>
          {#if draft && composing}
            <Textarea
              bind:ref={note}
              bind:value={draft.note}
              aria-label={m.tern_comment()}
              data-tv-native-keys
              onkeydown={(event) => {
                event.stopPropagation();
                if (event.isComposing) return;
                if (event.key === "Escape") {
                  event.preventDefault();
                  draft = undefined;
                }
                if (event.key === "Enter" && !event.shiftKey) {
                  event.preventDefault();
                  save();
                }
              }}
            />
            <div class="flex flex-wrap justify-end gap-1">
              <Button
                variant="ghost"
                size="sm"
                onclick={() => (draft = undefined)}>{m.s2_cancel()}</Button
              >
              <Button size="sm" disabled={!draft.note.trim()} onclick={save}
                >{m.s2_save()}</Button
              >
            </div>
          {:else if card.id && commentable}
            <Button
              variant="ghost"
              size="sm"
              wrap
              class="w-full justify-start"
              onclick={() => write(card)}
              ><span data-tern-doc="note" class="text-left whitespace-pre-wrap"
                >{card.note}</span
              ></Button
            >
          {:else}
            <div data-tern-doc="note" class="whitespace-pre-wrap">
              {card.note}
            </div>
          {/if}
        </div>
      {/each}
    </aside>
  {/if}
</div>

<style>
  .sf-doc-scroll {
    grid-template-columns: minmax(0, 1fr);
  }
  .sf-doc-sel {
    left: clamp(0px, var(--x), 100% - 7rem);
    top: max(0px, var(--y) - 2.25rem);
  }
  .sf-doc-card.active {
    border-color: var(--warning);
  }
  .sf-doc-card.orphan,
  .sf-doc-card.pending {
    opacity: 0.6;
  }
  @media (min-width: 40rem) {
    .sf-doc-scroll.margin {
      grid-template-columns: minmax(0, 1fr) min(15rem, 36%);
    }
    .sf-doc-card {
      margin-top: var(--offset);
    }
  }
</style>
