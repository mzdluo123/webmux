<script lang="ts">
  import { tick } from "svelte";
  import IconArrowsMaximize from "~icons/tabler/arrows-maximize";
  import IconArrowsMinimize from "~icons/tabler/arrows-minimize";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconLayout from "~icons/tabler/layout-columns";
  import IconX from "~icons/tabler/x";
  import IconMinus from "~icons/tabler/minus";
  import { Button } from "$lib/components/ui/button";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { dockEdges, type DockEdge, type DockRail } from "$lib/dock-layout";
  import { m } from "$lib/paraglide/messages.js";
  import { bottomToolbar } from "../../hooks/terminal/bottom-toolbar-preference.svelte";
  import { keyboardSizeHold } from "../../hooks/terminal/keyboard-size-hold-preference.svelte";
  import type DockWorkspace from "../shared/DockWorkspace.svelte";

  let {
    dock,
    closePane,
    openPanels,
  }: {
    dock: DockWorkspace | undefined;
    closePane: (id: string) => void;
    openPanels: () => void;
  } = $props();
  let target = $state("");
  let skipCloseFocus = false;
  const pane = $derived(dock?.commandPanel(target));
  const rails = ["left", "right", "bottom"] as const;
  const railLabel = {
    left: () => m.dock_minimize_left(),
    right: () => m.dock_minimize_right(),
    bottom: () => m.dock_minimize_bottom(),
  };
  const edgeLabel = {
    left: () => m.dock_left(),
    right: () => m.dock_right(),
    top: () => m.dock_top(),
    bottom: () => m.dock_bottom(),
    center: () => m.dock_center(),
  };

  function toggle() {
    if (!dock || !pane) return;
    dock.toggleZoom(target);
  }

  function minimize(rail?: DockRail) {
    if (dock && pane) dock.minimize(target, rail);
  }

  function move(destination: string, edge: DockEdge) {
    if (dock && pane?.targets.some(({ id }) => id === destination))
      dock.move(target, destination, edge);
  }
</script>

<Menu.Root
  onOpenChange={(open) => {
    if (open) target = dock?.commandTarget() ?? "";
  }}
>
  <Menu.Trigger>
    {#snippet child({ props })}
      <Button
        {...props}
        variant="ghost"
        size="sm"
        class="max-sm:hidden"
        data-dock-command-menu
        aria-label={m.s4_window_controls()}
        title={m.s4_window_controls()}
      >
        <IconLayout class="size-4" aria-hidden="true" />
        {m.s4_window_controls()}
        <IconChevronDown aria-hidden="true" />
      </Button>
    {/snippet}
  </Menu.Trigger>
  <Menu.Content
    align="end"
    class="w-56"
    onCloseAutoFocus={(event) => {
      if (skipCloseFocus) {
        event.preventDefault();
        skipCloseFocus = false;
      }
    }}
  >
    <Menu.Item
      onSelect={() => {
        skipCloseFocus = true;
        void tick().then(openPanels);
      }}
    >
      <IconLayout aria-hidden="true" />
      {m.s4_open_panel()}
    </Menu.Item>
    <Menu.Separator />
    {#if pane}
      {@const title = pane.panel.title}
      <Menu.Group>
        <Menu.GroupHeading class="wrap-anywhere">{title}</Menu.GroupHeading>
        <Menu.Item onSelect={toggle}>
          {#if pane.zoomed}
            <IconArrowsMinimize aria-hidden="true" />
            <span class="min-w-0 wrap-anywhere"
              >{m.dock_restore({ title })}</span
            >
          {:else}
            <IconArrowsMaximize aria-hidden="true" />
            <span class="min-w-0 wrap-anywhere"
              >{m.dock_maximize({ title })}</span
            >
          {/if}
        </Menu.Item>
        <Menu.Item onSelect={() => minimize()}>
          <IconMinus aria-hidden="true" />
          <span class="min-w-0 wrap-anywhere">{m.dock_minimize({ title })}</span
          >
        </Menu.Item>
        <Menu.Sub>
          <Menu.SubTrigger>{m.dock_minimize_to_rail()}</Menu.SubTrigger>
          <Menu.SubContent collisionPadding={8}>
            {#each rails as rail (rail)}
              <Menu.Item onSelect={() => minimize(rail)}
                >{railLabel[rail]()}</Menu.Item
              >
            {/each}
          </Menu.SubContent>
        </Menu.Sub>
        {#if pane.targets.length}
          <Menu.Sub>
            <Menu.SubTrigger>{m.dock_move_or_merge()}</Menu.SubTrigger>
            <Menu.SubContent collisionPadding={8} class="max-w-64">
              {#each pane.targets as destination (destination.id)}
                <Menu.Sub>
                  <Menu.SubTrigger>
                    <span class="min-w-0 wrap-anywhere"
                      >{destination.title}</span
                    >
                  </Menu.SubTrigger>
                  <Menu.SubContent collisionPadding={8}>
                    {#each dockEdges as edge (edge)}
                      <Menu.Item onSelect={() => move(destination.id, edge)}
                        >{edgeLabel[edge]()}</Menu.Item
                      >
                    {/each}
                  </Menu.SubContent>
                </Menu.Sub>
              {/each}
            </Menu.SubContent>
          </Menu.Sub>
        {/if}
        <Menu.Item
          onSelect={() =>
            pane?.panel.onclose ? pane.panel.onclose() : closePane(target)}
        >
          <IconX aria-hidden="true" />{m.dock_close_pane()}
        </Menu.Item>
      </Menu.Group>
    {:else}
      <Menu.Item disabled>{m.dock_close_pane()}</Menu.Item>
      <Menu.Item disabled>{m.dock_no_active_panel()}</Menu.Item>
    {/if}
    <Menu.Separator />
    <Menu.Group>
      <Menu.GroupHeading>{m.s4_menu_group_display()}</Menu.GroupHeading>
      <Menu.CheckboxItem
        checked={keyboardSizeHold.enabled}
        onCheckedChange={(value) => (keyboardSizeHold.enabled = value === true)}
      >
        {m.s4_hold_size_on_keyboard()}
      </Menu.CheckboxItem>
      <Menu.CheckboxItem
        checked={bottomToolbar.shown}
        onCheckedChange={(value) => bottomToolbar.set(value === true)}
      >
        {m.s4_force_soft_keys()}
      </Menu.CheckboxItem>
    </Menu.Group>
  </Menu.Content>
</Menu.Root>
