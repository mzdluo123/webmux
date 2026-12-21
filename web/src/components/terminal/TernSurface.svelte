<script lang="ts">
  import { untrack } from "svelte";
  import type { TernTransport } from "../../hooks/terminal/tern-transport.svelte";
  import {
    TernPane,
    type TernDocument,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernElement from "./TernElement.svelte";

  let {
    transport,
    visible,
    focusTerminal,
  }: {
    transport: TernTransport;
    visible: boolean;
    focusTerminal: () => void;
  } = $props();

  const pane = $derived.by(() => {
    // A different transport is a different session, even before its first snapshot.
    void transport;
    return new TernPane();
  });
  const current = $derived(pane.current);
  let root = $state<HTMLDivElement>();
  let pageVisible = $state(!document.hidden);
  const showing = $derived(visible && pageVisible);

  $effect(() => {
    const target = pane;
    return transport.subscribe((frame) => untrack(() => target.receive(frame)));
  });

  const view: TernView = {
    get active() {
      return showing;
    },
    get writable() {
      return (
        showing && transport.writable && !!current?.listen && !current.closed
      );
    },
    get focus() {
      return current?.focus;
    },
    focusTerminal() {
      if (view.writable) focusTerminal();
    },
    send(node, event) {
      const frame = pane.frame;
      if (!frame || !view.writable || current?.nodes.get(node.id) !== node)
        return false;
      for (let n: typeof node | undefined = node; n; n = n.parent) {
        if (n.props.disabled || n.props.hidden || n.props.folded) return false;
      }
      return transport.send(frame, { sf: current.id, id: node.id, ...event });
    },
  };

  // This effect runs after DOM commit. A visible pane returns at most one
  // cumulative credit per paint; background tabs can't rely on animation frames.
  $effect(() => {
    const frame = pane.frame;
    if (!frame || !transport.writable) return;
    const target = pane;
    const ack = () => {
      for (const surface of target.surfaces.values()) {
        const s = surface.pending;
        if (
          s !== undefined &&
          transport.send(frame, { ev: "ack", sf: surface.id, s })
        ) {
          surface.pending = undefined;
        }
      }
    };
    if (!showing) {
      untrack(ack);
      return;
    }
    const animation = requestAnimationFrame(ack);
    return () => cancelAnimationFrame(animation);
  });

  $effect(() => {
    const changed = () => {
      pageVisible = !document.hidden;
    };
    document.addEventListener("visibilitychange", changed);
    return () => document.removeEventListener("visibilitychange", changed);
  });

  $effect(() => {
    if (!transport.writable || !current?.listen || current.closed) return;
    const html = document.documentElement;
    let dark = html.classList.contains("dark");
    const observer = new MutationObserver(() => {
      const next = html.classList.contains("dark");
      if (
        next !== dark &&
        pane.frame &&
        transport.send(pane.frame, { ev: "theme", dark: next })
      )
        dark = next;
    });
    observer.observe(html, { attributes: true, attributeFilter: ["class"] });
    return () => observer.disconnect();
  });

  let measured: TernDocument | undefined;
  let size = "";
  let shown: boolean | undefined;
  $effect(() => {
    const element = root;
    const surface = current;
    if (!element || !surface?.listen || surface.closed || !transport.writable) {
      measured = undefined;
      return;
    }
    const { cols, rows } = transport;
    const live = showing;
    const measure = () => {
      const frame = pane.frame;
      if (!frame) return;
      const sf = surface.id;
      if (measured !== surface) {
        measured = surface;
        size = "";
        shown = undefined;
      }
      const { clientWidth, clientHeight } = element;
      if (cols && rows && clientWidth && clientHeight) {
        const cell = { w: clientWidth / cols, h: clientHeight / rows };
        const key = `${cols}:${cell.w}:${cell.h}`;
        if (
          size !== key &&
          transport.send(frame, { ev: "resize", sf, cols, cell, visible: live })
        ) {
          size = key;
          shown = live;
        }
      }
      if (
        shown !== live &&
        transport.send(frame, { ev: "visible", sf, visible: live })
      )
        shown = live;
    };
    untrack(measure);
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  });

  // Browser scroll anchoring holds the reading position above the tail. Only
  // keep pinning the bottom when the user was already following it.
  const scrollPositions = new WeakMap<TernDocument, number>();
  function follow(scroller: HTMLElement) {
    const surface = current;
    if (!surface) return;
    const inner = scroller.firstElementChild;
    const previous = scrollPositions.get(surface);
    let pinned = previous === undefined && !surface.screen;
    if (previous !== undefined) scroller.scrollTop = previous;
    let height = scroller.clientHeight;
    let contentHeight = scroller.scrollHeight;
    const remember = () => {
      // Reflow can emit a scroll before ResizeObserver sees the new bounds.
      // Keep following across rotation, keyboard opening and dock changes.
      if (
        pinned &&
        (height !== scroller.clientHeight ||
          contentHeight !== scroller.scrollHeight)
      )
        return;
      pinned =
        scroller.scrollHeight - scroller.clientHeight - scroller.scrollTop < 8;
      if (pinned) scrollPositions.delete(surface);
      else scrollPositions.set(surface, scroller.scrollTop);
    };
    const observer = new ResizeObserver(() => {
      height = scroller.clientHeight;
      contentHeight = scroller.scrollHeight;
      if (pinned && height) scroller.scrollTop = contentHeight;
    });
    scroller.addEventListener("scroll", remember, { passive: true });
    observer.observe(scroller);
    if (inner) observer.observe(inner);
    return () => {
      scroller.removeEventListener("scroll", remember);
      observer.disconnect();
    };
  }

  $effect(() => {
    const reveal = current?.reveal;
    if (!showing || !reveal || !root) return;
    const node = root.querySelector(
      `[data-tern-id="${CSS.escape(reveal.node.id)}"]`,
    );
    node?.scrollIntoView({ block: reveal.block, inline: "nearest" });
  });
</script>

{#snippet tree(node: TernNode)}
  <TernElement {node} {view} {tree} />
{/snippet}

{#if current}
  {#key current}
    {@const main = current.nodes.get("main")}
    {@const dock = current.nodes.get("dock")}
    {@const layer = current.nodes.get("layer")}
    <div
      bind:this={root}
      data-tern-surface={current.id}
      class="absolute inset-0 z-10 flex min-w-0 flex-col overflow-hidden bg-background text-sm wrap-anywhere text-foreground"
    >
      <div
        {@attach follow}
        class="min-h-0 flex-1 overflow-auto overscroll-contain"
      >
        <div class="mx-auto w-full max-w-4xl p-3 sm:p-6">
          {#if main}{@render tree(main)}{/if}
        </div>
      </div>
      {#if dock && !current.closed}
        <div
          class="mx-auto max-h-2/3 w-full max-w-4xl shrink-0 overflow-auto overscroll-contain px-2 pb-2 sm:px-6 sm:pb-4"
        >
          {@render tree(dock)}
        </div>
      {/if}
      {#if layer?.children.length && !current.closed}
        {@const modal = layer.children.some(
          (item) =>
            !item.props.hidden &&
            (item.kind === "picker" ||
              item.kind === "prefs" ||
              item.props.modal ||
              item.props.size === "full"),
        )}
        <div
          class={[
            "absolute inset-0 z-10 flex min-h-0 items-center justify-center overflow-hidden p-2 sm:p-4",
            modal ? "bg-background/80" : "pointer-events-none",
          ]}
        >
          <div
            class="max-h-full w-full max-w-4xl overflow-auto overscroll-contain"
          >
            {@render tree(layer)}
          </div>
        </div>
      {/if}
    </div>
  {/key}
{/if}
