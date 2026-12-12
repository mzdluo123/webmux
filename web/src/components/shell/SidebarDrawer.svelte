<script lang="ts">
  import * as Drawer from "$lib/components/ui/drawer";
  import { m } from "$lib/paraglide/messages.js";
  import type { Route } from "../../hooks/shared/route";
  import { shellUi } from "../../hooks/shared/shell.svelte";
  import type { RelayReconnection } from "../../platform/relay-auth.svelte";
  import AppSidebar from "./AppSidebar.svelte";

  let {
    route,
    reconnection,
    onCloseAutoFocus,
  }: {
    route: Extract<
      Route,
      { name: "sessions" | "terminal" | "handoff" | "git" }
    >;
    reconnection?: RelayReconnection;
    onCloseAutoFocus: (event: Event) => void;
  } = $props();

  let sidebarDrawer = $state<HTMLElement | null>(null);
  // Start closed so vaul-svelte runs its normal false -> true open transition
  // (animating cleanly and capturing bodyStyles before the first close).
  let drawerOpen = $state(false);
  let initialized = false;

  $effect(() => {
    const target = shellUi.drawerOpen;
    if (!initialized && target) {
      const frame = requestAnimationFrame(() => {
        initialized = true;
        drawerOpen = shellUi.drawerOpen;
      });
      return () => cancelAnimationFrame(frame);
    }
    initialized = true;
    drawerOpen = target;
  });

  $effect(() => {
    if (!drawerOpen) return;
    const timer = setTimeout(() => {
      if (!sidebarDrawer?.contains(document.activeElement))
        sidebarDrawer
          ?.querySelector<HTMLButtonElement>("[data-sidebar-close]")
          ?.focus();
    });
    return () => clearTimeout(timer);
  });
</script>

<!-- noBodyStyles: the page under it keeps its scroll position and layout. -->
<Drawer.Root
  direction="left"
  noBodyStyles
  open={drawerOpen}
  onOpenChange={(next) => {
    drawerOpen = next;
    shellUi.drawerOpen = next;
  }}
>
  <Drawer.Content
    bind:ref={sidebarDrawer}
    class="w-80 max-w-[85vw] lg:hidden"
    onOpenAutoFocus={(event) => {
      const close = sidebarDrawer?.querySelector<HTMLButtonElement>(
        "[data-sidebar-close]",
      );
      if (close) {
        event.preventDefault();
        close.focus();
      }
    }}
    {onCloseAutoFocus}
  >
    <Drawer.Title class="sr-only">{m.s1_navigation()}</Drawer.Title>
    <AppSidebar
      {route}
      {reconnection}
      onclose={() => (shellUi.drawerOpen = false)}
    />
  </Drawer.Content>
</Drawer.Root>
