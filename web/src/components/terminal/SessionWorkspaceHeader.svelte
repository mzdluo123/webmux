<script lang="ts">
  import SidebarButton from "../shell/SidebarButton.svelte";
  import IconArrowLeft from "~icons/tabler/arrow-left";
  import IconLayout from "~icons/tabler/layout-columns";
  import IconMaximize from "~icons/tabler/maximize";
  import IconMinimize from "~icons/tabler/minimize";
  import { Separator } from "$lib/components/ui/separator";
  import { m } from "$lib/paraglide/messages.js";
  import SessionPaneMenu from "./SessionPaneMenu.svelte";
  import type DockWorkspace from "../shared/DockWorkspace.svelte";
  import { Button } from "$lib/components/ui/button";
  import { navigate } from "../../platform/api";
  import { useFullscreen } from "../../hooks/shared/fullscreen.svelte";

  let {
    dock,
    closePane,
    pickerOpen,
    openPanels,
    onerror,
  }: {
    dock: DockWorkspace | undefined;
    closePane: (id: string) => void;
    pickerOpen: boolean;
    openPanels: () => void;
    onerror: (message: string) => void;
  } = $props();
  const pane = $derived(dock?.activeCommands());
  const fullscreen = useFullscreen((message) => onerror(message));
</script>

<header
  class="app-header flex h-(--app-header-height) items-center border-b bg-card sm:gap-2 sm:px-2"
>
  <!-- Phones open the sidebar drawer here (a home-screen app has no back
       button); wider screens return to the current mode's home. -->
  <SidebarButton size="icon-touch-sm" class="sm:hidden" />
  <Button
    class="max-sm:hidden"
    variant="ghost"
    size="icon-sm"
    aria-label={m.s4_back_to_session_list()}
    title={m.s4_back_to_session_list()}
    onclick={() => navigate("/")}
  >
    <IconArrowLeft class="size-4" aria-hidden="true" />
  </Button>
  <Separator
    orientation="vertical"
    class="mx-0.5 h-4 data-vertical:self-center max-sm:hidden"
  />
  {#if pane?.commands}
    <div
      class="flex min-w-0 flex-1 items-center"
      data-dock-session-commands={pane.id}
    >
      {#key pane.id}{@render pane.commands()}{/key}
    </div>
  {:else}
    <div class="flex-1"></div>
  {/if}
  <Separator
    orientation="vertical"
    class="mx-0.5 h-4 data-vertical:self-center"
  />
  <Button
    variant="ghost"
    size="icon-touch-sm"
    class="sm:hidden"
    aria-label={m.s4_window_controls()}
    title={m.s4_window_controls()}
    aria-expanded={pickerOpen}
    aria-haspopup="dialog"
    onclick={openPanels}
  >
    <IconLayout aria-hidden="true" />
  </Button>
  <SessionPaneMenu {dock} {closePane} {openPanels} />
  {#if fullscreen.offered}<Button
      variant="ghost"
      size="icon-sm"
      class="max-sm:hidden"
      aria-label={fullscreen.active
        ? m.s4_exit_fullscreen()
        : m.s4_enter_fullscreen()}
      title={fullscreen.active
        ? m.s4_exit_fullscreen()
        : m.s4_enter_fullscreen()}
      aria-pressed={fullscreen.active}
      aria-busy={fullscreen.busy}
      disabled={fullscreen.busy}
      onclick={() => {
        void fullscreen.toggle();
      }}
    >
      {#if fullscreen.active}<IconMinimize class="size-4" aria-hidden="true" />
      {:else}<IconMaximize class="size-4" aria-hidden="true" />{/if}
    </Button>{/if}
</header>

<style>
  @media (max-width: 639px) {
    .app-header {
      --control-touch: min(2.75rem, 44px);
      gap: 0;
      padding-inline: 0;
    }
  }
</style>
