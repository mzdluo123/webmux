<script lang="ts">
  import { createAttachmentKey } from "svelte/attachments";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import type { TernTransport } from "../../hooks/terminal/tern-transport.svelte";
  import type {
    TernDocument,
    TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { createTernSurface } from "../../hooks/terminal/tern-surface.svelte";
  import TernElement from "./TernElement.svelte";
  import TernBackground from "./TernBackground.svelte";
  import { projectTray } from "./tern-tray";
  import { gitApp } from "./omp-presentation";

  let {
    transport,
    visible,
    active = true,
    focusTerminal,
    escape,
  }: {
    transport: TernTransport;
    visible: boolean;
    active?: boolean;
    focusTerminal: () => void;
    escape: () => void;
  } = $props();

  let root = $state<HTMLDivElement>();
  const view = createTernSurface({
    transport: () => transport,
    visible: () => visible,
    active: () => active,
    escape: () => escape(),
    root: () => root,
    focusTerminal: () => focusTerminal(),
  });
  const current = $derived(view.current);
  const tray = $derived(current && projectTray(current));
  let background = $state<TernBackground>();
  export function taskHistory() {
    return background?.history();
  }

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
    if (!view.active || !reveal || !root) return;
    const node = root.querySelector(
      `[data-tern-id="${CSS.escape(reveal.node.id)}"]`,
    );
    node?.scrollIntoView({ block: reveal.block, inline: "nearest" });
  });
</script>

{#snippet tree(node: TernNode)}
  {#if !tray?.moved.has(node)}
    <TernElement {node} {view} {tree} />
  {/if}
{/snippet}

{#snippet trayTree(node: TernNode)}
  <TernElement {node} {view} {tree} />
{/snippet}

{#if current}
  {#key current}
    {@const main = current.nodes.get("main")}
    {@const dock = current.nodes.get("dock")}
    {@const layer = current.nodes.get("layer")}
    {@const git = gitApp(main?.children[0]?.props.role)}
    <div
      bind:this={root}
      data-tern-surface={current.id}
      class="absolute inset-0 z-10 flex min-w-0 flex-col overflow-hidden bg-background text-sm wrap-anywhere text-foreground"
    >
      <ScrollArea
        class="flex-1"
        viewportProps={{ [createAttachmentKey()]: follow }}
        viewportClasses={git
          ? "overscroll-contain [&>[data-scroll-area-content]]:h-full"
          : "overscroll-contain"}
      >
        <div
          class={git
            ? "h-full [container-type:size]"
            : "mx-auto w-full max-w-4xl p-3 sm:p-6"}
        >
          {#if main}{@render tree(main)}{/if}
        </div>
      </ScrollArea>
      {#if tray && (tray.tasks.size || (dock && !current.closed && !tray.moved.has(dock)))}
        <ScrollArea
          class="mx-auto max-h-2/3 w-full max-w-4xl shrink-0"
          viewportClasses="overscroll-contain px-2 pb-2 sm:px-6 sm:pb-4"
        >
          {#if tray.tasks.size}
            <TernBackground
              bind:this={background}
              tasks={tray.tasks}
              peek={tray.peek}
              {view}
              tree={trayTree}
            />
          {/if}
          {#if dock && !current.closed}{@render tree(dock)}{/if}
        </ScrollArea>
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
            "tern-layer absolute inset-0 z-10 flex min-h-0 items-center justify-center overflow-hidden p-2 sm:p-4",
            layer.children.some(
              (item) => item.kind === "picker" && !item.props.hidden,
            ) && "has-picker",
            modal ? "bg-background/80" : "pointer-events-none",
          ]}
        >
          <ScrollArea
            class="max-h-full w-full max-w-4xl has-[[data-tern-kind=chart]]:max-w-6xl @max-3xl:has-[[data-tern-kind=picker]]:self-end"
            viewportClasses="overscroll-contain"
          >
            {@render tree(layer)}
          </ScrollArea>
        </div>
      {/if}
    </div>
  {/key}
{/if}

<style>
  .tern-layer {
    container-type: size;
  }
  .has-picker {
    container-name: tern-layer;
  }
  @container tern-layer (width < 48rem) {
    .has-picker > :global([data-slot="scroll-area"]) {
      align-self: flex-end;
    }
  }
</style>
