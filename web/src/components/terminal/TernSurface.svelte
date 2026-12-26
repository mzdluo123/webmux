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
  import TernStyles from "./TernStyles.svelte";
  import TernHistory from "./TernHistory.svelte";
  import { scrollSurface } from "./tern-scroll";
  import { m } from "$lib/paraglide/messages.js";
  import { ListButton } from "$lib/components/ui/list-button";
  import TernBackground from "./TernBackground.svelte";
  import TernNavigation from "./TernNavigation.svelte";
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
  let width = $state(0);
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

  // Returning to a cached pane must not repeat an old relative scroll or
  // pull the reader back to an earlier reveal. Apply unseen commands once.
  const applied = new WeakSet<object>();
  $effect(() => {
    const op = current?.scroll;
    if (!op || applied.has(op) || !view.active || !current || !root) return;
    applied.add(op);
    scrollSurface(root, current, op);
  });

  $effect(() => {
    const reveal = current?.reveal;
    if (!reveal || applied.has(reveal) || !view.active || !root) return;
    applied.add(reveal);
    const node = root.querySelector(
      `[data-tern-id="${CSS.escape(reveal.node.id)}"]`,
    );
    node?.scrollIntoView({ block: reveal.block, inline: "nearest" });
  });
</script>

{#snippet tree(node: TernNode)}
  {#if !tray?.moved.has(node) && !(node === tray?.usage && background?.pinned())}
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
    {@const prefs =
      !current.screen && !current.flow
        ? layer?.children.find(
            (child) => child.kind === "prefs" && !child.props.hidden,
          )
        : undefined}
    <div
      bind:this={root}
      data-tern-surface={current.id}
      class={[
        "tern-surface z-10 flex min-h-0 min-w-0 flex-col overflow-hidden bg-background text-sm wrap-anywhere text-foreground",
        current.flow ? "tern-flow relative max-h-3/5" : "absolute inset-0",
        current.open.font === "sans" ? "font-sans" : "font-mono",
        prefs && "has-aside",
      ]}
    >
      <TernStyles sheets={current.sheets} {view} />
      <div
        data-tern-workspace
        bind:clientWidth={width}
        class="relative flex min-h-0 flex-1 flex-col"
      >
        <div class="flex shrink-0 items-center justify-between empty:hidden">
          {#if main && !git && !current.flow && !current.screen}
            <TernNavigation {main} {root} wide={width >= 1440} />
          {/if}
          {#if tray && (tray.tasks.size || tray.checklist)}
            <TernBackground
              bind:this={background}
              {width}
              {tray}
              {view}
              tree={trayTree}
            />
          {/if}
        </div>
        <div
          data-tern-content
          class={[
            "flex min-h-0 flex-1 flex-col",
            width >= 1440 &&
              !git &&
              !current.flow &&
              !current.screen &&
              "mx-auto w-full max-w-4xl",
            width >= 1200 && width < 1440 && background?.pinned() && "mr-72",
          ]}
        >
          <ScrollArea
            class="flex-1"
            viewportProps={{
              [createAttachmentKey()]: follow,
              "data-transcript": "",
            }}
            viewportClasses={git
              ? "overscroll-contain [&>[data-scroll-area-content]]:h-full"
              : "overscroll-contain"}
          >
            <div
              class={git
                ? "h-full [container-type:size]"
                : current.flow
                  ? "w-full p-2"
                  : "mx-auto w-full max-w-4xl p-3 sm:p-6"}
            >
              {#if current.flow}
                {#each view.history as prior (prior)}
                  <TernHistory doc={prior} {view} />
                {/each}
              {/if}
              {#if main}{@render tree(main)}{/if}
            </div>
          </ScrollArea>
          {#if dock && !current.closed && !tray?.moved.has(dock)}
            <ScrollArea
              class="mx-auto max-h-2/3 w-full max-w-4xl shrink-0"
              viewportClasses="overscroll-contain px-2 pb-2 sm:px-6 sm:pb-4"
            >
              {@render tree(dock)}
            </ScrollArea>
          {/if}
        </div>
      </div>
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
          {#if prefs}
            <ListButton
              variant="content"
              class="absolute inset-0 size-full"
              aria-label={m.s4_close()}
              title={m.s4_close()}
              disabled={!view.writable}
              onclick={() => view.send(prefs, { ev: "action", act: "close" })}
            />
          {/if}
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
  .tern-surface {
    container: tern-surface / inline-size;
  }
  :global(.terminal-page[data-cache-hidden="true"]) .tern-surface {
    content-visibility: hidden;
  }
  .tern-surface :global([data-tern-settled]) {
    content-visibility: auto;
    contain-intrinsic-block-size: auto 4rem;
  }
  .tern-surface
    :global(
      :is(
        [data-tern-kind="json"],
        [data-tern-kind="math"],
        [data-tern-kind="rows"],
        [data-tern-kind="ansi"],
        [data-tern-kind="code"],
        [data-tern-kind="diff"],
        [data-tern-kind="input"],
        [data-tern-kind="editor"]
      )
    ) {
    font-family: var(--font-mono);
  }
  @container tern-surface (min-width: 56rem) {
    .has-aside > [data-tern-workspace] {
      margin-right: 440px;
    }
    .has-aside > .tern-layer {
      left: auto;
      width: 440px;
      align-items: start;
      padding: 0;
      background: var(--background);
    }
    .has-aside > .tern-layer > :global(button) {
      display: none;
    }
  }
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
