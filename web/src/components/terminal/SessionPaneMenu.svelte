<script lang="ts">
  import IconArrowsMaximize from "~icons/tabler/arrows-maximize";
  import IconMinus from "~icons/tabler/minus";
  import IconX from "~icons/tabler/x";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import { bottomToolbar } from "../../hooks/terminal/bottom-toolbar-preference.svelte";
  import { keyboardSizeHold } from "../../hooks/terminal/keyboard-size-hold-preference.svelte";
  import DockWindowControls from "../shared/DockWindowControls.svelte";
  import type DockWorkspace from "../shared/DockWorkspace.svelte";

  let {
    dock,
    closePane,
    pickerOpen,
    openPanels,
  }: {
    dock: DockWorkspace | undefined;
    closePane: (id: string) => void;
    pickerOpen: boolean;
    openPanels: () => void;
  } = $props();
  let target = $state("");
  const pane = $derived(dock?.commandPanel(target));
</script>

<DockWindowControls
  compact={dock?.isCompact() ?? false}
  {pickerOpen}
  openPicker={openPanels}
  minimized={dock?.minimizedPanels()}
  show={(id) => dock?.show(id)}
  reset={() => dock?.reset()}
  onopen={() => (target = dock?.commandTarget() ?? "")}
>
  {#if pane?.commands && !pane.onclose}
    {@const title = pane.title}
    <Menu.Separator />
    <Menu.Group>
      <Menu.GroupHeading class="wrap-anywhere">{title}</Menu.GroupHeading>
      {#if pane.titleHidden}
        <Menu.Item onSelect={() => dock?.toggleZoom(target)}>
          <IconArrowsMaximize aria-hidden="true" />
          <span class="min-w-0 wrap-anywhere">{m.dock_maximize({ title })}</span
          >
        </Menu.Item>
        <Menu.Item onSelect={() => dock?.minimize(target)}>
          <IconMinus aria-hidden="true" />
          <span class="min-w-0 wrap-anywhere">{m.dock_minimize({ title })}</span
          >
        </Menu.Item>
        <Menu.Sub>
          <Menu.SubTrigger>{m.dock_minimize_to_rail()}</Menu.SubTrigger>
          <Menu.SubContent collisionPadding={8}>
            <Menu.Item onSelect={() => dock?.minimize(target, "left")}
              >{m.dock_minimize_left()}</Menu.Item
            >
            <Menu.Item onSelect={() => dock?.minimize(target, "right")}
              >{m.dock_minimize_right()}</Menu.Item
            >
            <Menu.Item onSelect={() => dock?.minimize(target, "bottom")}
              >{m.dock_minimize_bottom()}</Menu.Item
            >
          </Menu.SubContent>
        </Menu.Sub>
      {/if}
      <Menu.Item onSelect={() => closePane(target)}>
        <IconX aria-hidden="true" />{m.dock_close_pane()}
      </Menu.Item>
    </Menu.Group>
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
</DockWindowControls>
