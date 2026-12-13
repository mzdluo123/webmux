<script lang="ts">
  import type { Component, Snippet } from "svelte";
  import IconArrowsMaximize from "~icons/tabler/arrows-maximize";
  import IconArrowsMinimize from "~icons/tabler/arrows-minimize";
  import IconBack from "~icons/tabler/arrow-left";
  import IconDots from "~icons/tabler/dots-vertical";
  import IconGrip from "~icons/tabler/grip-vertical";
  import IconMinus from "~icons/tabler/minus";
  import { Button } from "$lib/components/ui/button";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import { dockEdges, type DockEdge } from "$lib/dock-layout";
  import DockStackTabs from "./DockStackTabs.svelte";
  import { getDock } from "./dock-context";

  let {
    id,
    title,
    hideCompactTitle = false,
    onactivate,
    children,
    header,
    titleContent,
    commands,
    icon,
    tabLabel,
    tooltip,
    onclose,
  }: {
    id: string;
    title: string;
    hideCompactTitle?: boolean;
    onactivate?: () => void;
    children: Snippet<[boolean]>;
    header?: Snippet;
    // Decorate the pane identity inside its flexible title slot.
    titleContent?: Snippet<[Snippet, boolean]>;
    commands?: Snippet;
    icon?: Component;
    tabLabel?: string;
    tooltip?: string;
    onclose?: () => void;
  } = $props();

  const dock = getDock();
  const rect = $derived(dock.rect(id));
  const tabs = $derived(dock.tabs(id));
  const compact = $derived(dock.compact());
  const showTitle = $derived(!onclose && (commands ? !compact : !header));
  const zoomed = $derived(dock.zoomed(id));
  const edgeRails = $derived(dock.edgeRails());
  const canMove = $derived(!compact && !zoomed);
  const targets = $derived(canMove ? dock.targets(id) : undefined);
  const showTabs = $derived(
    (!compact && tabs.length > 1) || (!!onclose && !!tabs.length),
  );
  const showDockActions = $derived(!compact && (edgeRails || targets?.length));
  const headerHint = $derived(
    compact
      ? undefined
      : zoomed
        ? m.dock_header_restore_hint()
        : m.dock_header_hint(),
  );
  const showMinimize = $derived(!(compact && edgeRails));
  const showTitleSpace = $derived(!compact || showTitle || !header);
  // Desktop single-session views and phone session views lift their title,
  // status and session actions into SessionWorkspaceHeader; keep per-pane
  // title bars for file/code panels or desktop splits, tabs and zoom.
  const hideSingleTitle = $derived(
    !!commands &&
      !onclose &&
      (compact
        ? true
        : !showTabs && !zoomed && !dock.hasMultipleVisiblePanels()),
  );
  const zoomLabel = $derived(
    zoomed ? m.dock_restore({ title }) : m.dock_maximize({ title }),
  );
  const menuLabel = $derived(m.dock_actions({ title }));
  $effect(() =>
    dock.register({
      id,
      commands,
      onactivate,
      onclose,
      get titleHidden() {
        return hideSingleTitle;
      },
      get icon() {
        return icon;
      },
      get tabLabel() {
        return tabLabel;
      },
      get tooltip() {
        return tooltip;
      },
      get title() {
        return title;
      },
    }),
  );

  // Native dragstart targets the draggable ancestor, not the pressed control.
  let pressedControl = false;
  function isControl(target: EventTarget | null) {
    return (
      target instanceof Element &&
      !!target.closest(
        'button, input, textarea, select, a, [contenteditable], [role="button"], [role="tab"], [role="textbox"]',
      )
    );
  }

  function edgeLabel(edge: DockEdge): string {
    switch (edge) {
      case "left":
        return m.dock_left();
      case "right":
        return m.dock_right();
      case "top":
        return m.dock_top();
      case "bottom":
        return m.dock_bottom();
      case "center":
        return m.dock_center();
    }
  }
</script>

{#snippet titleLabel()}
  {#if !showTabs}
    {#if showTitle}<span
        class="truncate"
        title={headerHint ? `${title} · ${headerHint}` : title}>{title}</span
      >{/if}
  {/if}
{/snippet}

<div class="dock-source">
  <section
    use:dock.mount
    class="dock-panel"
    data-dock-panel={id}
    data-dock-active={dock.active(id) || undefined}
    data-dock-multiple={dock.hasMultipleVisiblePanels() || undefined}
    aria-label={title}
    hidden={!rect}
    inert={!rect}
    style:--dock-x={rect ? `${rect.x * 100}%` : undefined}
    style:--dock-y={rect ? `${rect.y * 100}%` : undefined}
    style:--dock-w={rect ? `${rect.width * 100}%` : undefined}
    style:--dock-h={rect ? `${rect.height * 100}%` : undefined}
    onpointerdowncapture={() => {
      dock.select(id);
      onactivate?.();
    }}
    onfocusin={() => {
      dock.select(id);
      onactivate?.();
    }}
  >
    {#if !hideSingleTitle && !(hideCompactTitle && compact && !dock.canGoBack())}
      <div
        class="dock-title"
        data-compact-dock-title={compact || undefined}
        data-session-dock-title={(compact && commands && !onclose) || undefined}
        role="presentation"
        draggable={canMove}
        title={headerHint}
        onpointerdowncapture={(event) =>
          (pressedControl = isControl(event.target))}
        ondblclick={(event) => {
          if (!compact && !isControl(event.target)) dock.toggleZoom(id);
        }}
        ondragstart={(event) => {
          if (!canMove || pressedControl || !event.dataTransfer) {
            event.preventDefault();
            return;
          }
          event.dataTransfer.effectAllowed = "move";
          event.dataTransfer.setData("text/plain", title);
          dock.drag(id);
        }}
        ondragend={() => dock.drag(undefined)}
      >
        {#if compact && dock.canGoBack() && !(edgeRails && commands)}
          <Button
            size="icon-touch-sm"
            variant="ghost"
            aria-label={m.s8_back()}
            title={m.s8_back()}
            onclick={dock.back}><IconBack aria-hidden="true" /></Button
          >
        {/if}
        {#if canMove}
          <span class="dock-grip" aria-hidden="true"><IconGrip /></span>
        {/if}
        {#if showTabs}
          <DockStackTabs {id} {tabs} {canMove} {headerHint} show={dock.show} />
        {/if}
        {@render header?.()}
        {#if showTitleSpace}
          <div
            class="dock-title-space"
            class:with-header={!!header && !showTitle}
          >
            {#if titleContent}
              {@render titleContent(titleLabel, compact)}
            {:else}
              {@render titleLabel()}
            {/if}
          </div>
        {/if}
        {#if showMinimize}
          <div class="flex shrink-0" class:rail-minimize={edgeRails}>
            <Button
              variant="ghost"
              size={compact ? "icon-touch-sm" : "icon-sm"}
              aria-label={m.dock_minimize({ title })}
              title={m.dock_minimize({ title })}
              onclick={() => dock.minimize(id)}
              ><IconMinus aria-hidden="true" /></Button
            >
          </div>
        {/if}
        {#if !compact}
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={zoomLabel}
            title={zoomLabel}
            onclick={() => dock.toggleZoom(id)}
          >
            {#if zoomed}<IconArrowsMinimize aria-hidden="true" />
            {:else}<IconArrowsMaximize aria-hidden="true" />{/if}
          </Button>
        {/if}
        {#if showDockActions}
          <Menu.Root>
            <Menu.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  data-dock-actions
                  variant="ghost"
                  size="icon-sm"
                  aria-label={menuLabel}
                  title={menuLabel}
                >
                  <IconDots aria-hidden="true" />
                </Button>
              {/snippet}
            </Menu.Trigger>
            <Menu.Content align="end" class="w-56">
              <Menu.Label>{title}</Menu.Label>
              {#if edgeRails}
                <Menu.Item onSelect={() => dock.minimize(id, "left")}
                  >{m.dock_minimize_left()}</Menu.Item
                >
                <Menu.Item onSelect={() => dock.minimize(id, "right")}
                  >{m.dock_minimize_right()}</Menu.Item
                >
                <Menu.Item onSelect={() => dock.minimize(id, "bottom")}
                  >{m.dock_minimize_bottom()}</Menu.Item
                >
                {#if targets?.length}<Menu.Separator />{/if}
              {/if}
              {#each targets as target (target.id)}
                <Menu.Sub>
                  <Menu.SubTrigger>{target.title}</Menu.SubTrigger>
                  <Menu.SubContent>
                    {#each dockEdges as edge (edge)}
                      <Menu.Item onSelect={() => dock.move(id, target.id, edge)}
                        >{edgeLabel(edge)}</Menu.Item
                      >
                    {/each}
                  </Menu.SubContent>
                </Menu.Sub>
              {/each}
            </Menu.Content>
          </Menu.Root>
        {/if}
      </div>
    {/if}
    <div
      id={`dock-content-${id}`}
      role={showTabs ? "tabpanel" : undefined}
      aria-label={showTabs ? title : undefined}
      data-dock-body
      class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
    >
      {@render children(!!rect)}
    </div>
  </section>
</div>

<style>
  .dock-source {
    display: none;
  }

  .dock-panel {
    --dock-touch-height: var(--control-touch);
    display: flex;
    isolation: isolate;
    flex-direction: column;
    overflow: hidden;
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--background);
  }

  .dock-panel[data-dock-active][data-dock-multiple]::after {
    content: "";
    position: absolute;
    inset: 0;
    z-index: 10;
    pointer-events: none;
    border: 2px solid var(--primary);
  }

  .dock-panel[hidden] {
    display: none;
  }

  .dock-title {
    display: flex;
    align-items: center;
    block-size: calc(var(--control-sm) + 1px);
    flex: none;
    min-inline-size: 0;
    border-block-end: 1px solid var(--border);
  }

  .dock-title:not([data-compact-dock-title]) {
    container: dock-title / inline-size;
    background: color-mix(in srgb, var(--muted) 65%, var(--background));
    user-select: none;
  }

  .dock-grip {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 1.5rem;
    color: var(--muted-foreground);
  }

  .dock-title[draggable="false"]:not([data-compact-dock-title]) {
    padding-inline-start: 0.5rem;
  }

  @media (hover: hover) {
    .dock-title:not([data-compact-dock-title]):hover {
      background: var(--muted);
    }
  }

  .dock-title:hover .dock-grip {
    color: var(--foreground);
  }

  .dock-title:not([data-compact-dock-title]) .dock-title-space {
    font-size: 0.875rem;
    font-weight: 500;
    padding-inline-start: 0;
    overflow: hidden;
  }

  @media (any-pointer: coarse), (max-width: 639px) {
    .dock-title {
      /* Include the 1px bottom border so 44px touch buttons do not clip by 0.5px. */
      block-size: calc(var(--dock-touch-height) + 1px);
    }
  }

  .dock-title-space {
    display: flex;
    align-items: center;
    align-self: stretch;
    flex: 1 1 2rem;
    min-inline-size: 1rem;
    padding-inline: 0.5rem;
    user-select: none;
    font-size: 0.75rem;
  }

  .dock-title-space.with-header {
    flex: 0 0 1rem;
    padding: 0;
  }
  @media (any-pointer: coarse) {
    @container dock-title (width < 16rem) {
      .rail-minimize {
        display: none;
      }
      .dock-title-space.with-header {
        flex-basis: 0;
        min-inline-size: 0;
      }
    }
    @container dock-title (width < 10rem) {
      .dock-grip {
        inline-size: 1rem;
      }
    }
  }
  @container dock-title (width < 10rem) {
    /* Keep zoom in reach; the menu still offers all three rail directions. */
    .rail-minimize {
      display: none;
    }
    .dock-title-space,
    .dock-title-space.with-header {
      min-inline-size: 0;
      flex-basis: 0;
      padding: 0;
    }
  }

  .dock-title[data-compact-dock-title] {
    padding-inline-end: 0.25rem;
  }
  .dock-title[data-session-dock-title] {
    /* Keep icon targets usable when text zoom doubles rem lengths. */
    --control-sm: min(2rem, 32px);
    --control-touch: min(2.75rem, 44px);
    --control-touch-compact: min(2.25rem, 36px);
    padding-inline: 0.25rem;
  }
  .dock-title[draggable="true"] {
    cursor: grab;
  }
  .dock-title[draggable="true"]:active {
    cursor: grabbing;
  }
</style>
