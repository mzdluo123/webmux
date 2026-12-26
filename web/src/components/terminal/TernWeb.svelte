<script lang="ts">
  import { tick } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { pageSize } from "../../domains/terminal/tern-media";
  import type { TernView } from "./tern-view";
  import type { Props } from "../../hooks/terminal/tern-document.svelte";
  import World from "~icons/tabler/world";
  import X from "~icons/tabler/x";
  let {
    href,
    title,
    view,
    p,
  }: { href: string; title: string; view: TernView; p: Props } = $props();
  const supported = "credentialless" in HTMLIFrameElement.prototype;
  const height = $derived(pageSize(p.h, true));
  const width = $derived(
    pageSize(p.w) || (height ? `calc(${height} * 1.6)` : "100%"),
  );
  let loaded = $state(false);
  let focused = $state(false);
  let frame = $state<HTMLIFrameElement>();
  let container: HTMLDivElement;
  function navigate(element: HTMLIFrameElement) {
    // Apply isolation before initiating even the first navigation.
    element.setAttribute("credentialless", "");
    element.src = href;
  }
  async function activate() {
    loaded = focused = true;
    await tick();
    frame?.focus();
  }
  function leave() {
    focused = false;
    view.focusTerminal();
  }
  $effect(() => {
    if (!loaded) return;
    if (!focused) {
      const timer = setTimeout(() => (loaded = false), 30000);
      return () => clearTimeout(timer);
    }
    function outside(event: Event) {
      if (!event.composedPath().includes(container)) focused = false;
    }
    function escape(event: KeyboardEvent) {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      leave();
    }
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("focusin", outside, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("focusin", outside, true);
      document.removeEventListener("keydown", escape, true);
    };
  });
</script>

<div
  bind:this={container}
  class="w-(--page-width) max-w-full"
  style:--page-width={width}
>
  <div class="flex items-center gap-2 text-xs">
    <World class="size-4 shrink-0" aria-hidden="true" />
    <span class="min-w-0 flex-1 wrap-anywhere"
      >{title} · {new URL(href).host}</span
    >
    {#if focused}<Button
        variant="ghost"
        size="icon-touch-sm"
        title={m.s1_close()}
        aria-label={m.s1_close()}
        onclick={leave}><X aria-hidden="true" /></Button
      >{/if}
    <Button
      variant="link"
      size="sm"
      {href}
      target="_blank"
      rel="noopener noreferrer">{m.s1_kbd_open()}</Button
    >
  </div>
  {#if supported}
    <div
      class={[
        "relative grid aspect-16/10 h-(--page-height) max-h-[60vh] w-full place-items-center overflow-hidden rounded-md border",
        focused && "ring-1 ring-primary",
      ]}
      style:--page-height={height ?? "auto"}
    >
      {#if loaded}
        <!-- Opaque origin, ephemeral credentials and storage, no parent navigation,
             popups, downloads, forms, or access to device capabilities. -->
        <iframe
          bind:this={frame}
          use:navigate
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
          allow="camera 'none'; microphone 'none'; geolocation 'none'; clipboard-read 'none'; clipboard-write 'none'; fullscreen 'none'"
          {title}
          class={[
            "absolute inset-0 size-full",
            !focused && "pointer-events-none",
          ]}
          inert={!focused}
        ></iframe>
      {/if}
      {#if !focused}<Button
          variant="outline"
          class="relative"
          onclick={activate}>{m.s5_preview()}</Button
        >{/if}
    </div>
  {/if}
</div>
