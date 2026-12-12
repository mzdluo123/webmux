<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type { Route } from "../../hooks/shared/route";
  import { shellUi } from "../../hooks/shared/shell.svelte";
  import type { RelayReconnection } from "../../platform/relay-auth.svelte";
  import LazyModule from "../shared/LazyModule.svelte";

  const loadSidebarDrawer = () => import("./SidebarDrawer.svelte");

  let {
    route,
    reconnection,
  }: {
    route: Extract<
      Route,
      { name: "sessions" | "terminal" | "handoff" | "git" }
    >;
    reconnection?: RelayReconnection;
  } = $props();

  let mounted = $state(false);
  let drawerOpener: HTMLElement | null = null;

  // Capture the opener synchronously when drawerOpen flips true so focus
  // returns to the button even on the first lazy load of the drawer.
  $effect(() => {
    if (!shellUi.drawerOpen) return;
    drawerOpener =
      document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null;
    mounted = true;
  });

  function restoreDrawerFocus(event: Event) {
    if (shellUi.drawerOpen) return;
    if (drawerOpener?.isConnected) {
      event.preventDefault();
      drawerOpener.focus();
    }
  }
</script>

{#if mounted}
  <LazyModule
    load={loadSidebarDrawer}
    label={m.s1_navigation()}
    floating
    onclose={() => {
      shellUi.drawerOpen = false;
      mounted = false;
    }}
  >
    {#snippet children(page)}<page.default
        {route}
        {reconnection}
        onCloseAutoFocus={restoreDrawerFocus}
      />{/snippet}
  </LazyModule>
{/if}
