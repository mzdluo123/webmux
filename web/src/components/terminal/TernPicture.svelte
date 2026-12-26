<script lang="ts" module>
  import { SvelteMap } from "svelte/reactivity";
  class Camera {
    x = $state(0);
    y = $state(0);
    zoom = $state(1);
    users = 0;
    scale(factor: number) {
      this.zoom = Math.max(1, Math.min(16, this.zoom * factor));
      this.pan(this.x, this.y);
    }
    pan(x: number, y: number) {
      const limit = (this.zoom - 1) / 2;
      this.x = Math.min(limit, Math.max(-limit, x));
      this.y = Math.min(limit, Math.max(-limit, y));
    }
  }
  const linked = new WeakMap<object, Map<string, Camera>>();
</script>

<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import ZoomIn from "~icons/tabler/zoom-in";
  import ZoomOut from "~icons/tabler/zoom-out";
  import Expand from "~icons/tabler/maximize";
  import type { TernView } from "./tern-view";
  let {
    src,
    alt,
    view,
    link = "",
    expand,
  }: {
    src: string;
    alt: string;
    view: TernView;
    link?: string;
    expand?: () => void;
  } = $props();
  let camera = $state(new Camera());
  let dimensions = $state("");
  let failed = $state(false);
  let drag: { id: number; x: number; y: number } | undefined;
  $effect(() => {
    const scope = view.current ?? view;
    const key = link;
    if (!key) return;
    const group = linked.get(scope) ?? new SvelteMap<string, Camera>();
    linked.set(scope, group);
    const shared = group.get(key) ?? new Camera();
    shared.users++;
    group.set(key, shared);
    camera = shared;
    return () => {
      if (!--shared.users) group.delete(key);
    };
  });
  function start(event: PointerEvent & { currentTarget: HTMLElement }) {
    if (camera.zoom === 1 || event.button !== 0 || !event.isPrimary) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    drag = { id: event.pointerId, x: event.clientX, y: event.clientY };
  }
  function pan(event: PointerEvent & { currentTarget: HTMLElement }) {
    if (!drag || drag.id !== event.pointerId) return;
    const box = event.currentTarget;
    camera.pan(
      camera.x + (event.clientX - drag.x) / box.clientWidth,
      camera.y + (event.clientY - drag.y) / box.clientHeight,
    );
    drag.x = event.clientX;
    drag.y = event.clientY;
  }
</script>

<div class="flex size-full min-h-0 flex-col gap-1">
  <div class="flex min-w-0 items-center gap-1">
    <span class="mr-auto min-w-0 truncate text-xs text-muted-foreground"
      >{dimensions}</span
    >
    <Button
      variant="ghost"
      size="icon-touch-sm"
      title={m.s5_zoom_out()}
      aria-label={m.s5_zoom_out()}
      disabled={camera.zoom === 1}
      onclick={() => camera.scale(0.8)}><ZoomOut aria-hidden="true" /></Button
    >
    <Button
      variant="ghost"
      size="sm"
      title={m.s5_reset()}
      onclick={() => camera.scale(0)}>{Math.round(camera.zoom * 100)}%</Button
    >
    <Button
      variant="ghost"
      size="icon-touch-sm"
      title={m.s5_zoom_in()}
      aria-label={m.s5_zoom_in()}
      disabled={camera.zoom === 16}
      onclick={() => camera.scale(1.25)}><ZoomIn aria-hidden="true" /></Button
    >
    {#if expand}<Button
        variant="ghost"
        size="icon-touch-sm"
        title={m.s5_zoom()}
        aria-label={m.s5_zoom()}
        onclick={expand}><Expand aria-hidden="true" /></Button
      >{/if}
  </div>
  {#if failed}<p role="alert">{m.s5_image_decode_failed()}</p>
  {:else}
    <ListButton
      variant="content"
      class="min-h-0 w-full flex-1 overflow-hidden"
      aria-label={alt}
      onpointerdown={start}
      onpointermove={pan}
      onlostpointercapture={() => (drag = undefined)}
      ondblclick={() =>
        expand ? expand() : camera.scale(camera.zoom === 1 ? 2 : 0)}
      onclick={(event) => {
        if (!event.detail) camera.scale(camera.zoom === 1 ? 2 : 0);
      }}
    >
      <img
        {src}
        {alt}
        draggable="false"
        class={[
          "size-full object-contain",
          camera.zoom > 1
            ? "cursor-grab touch-none active:cursor-grabbing"
            : "cursor-zoom-in",
        ]}
        style:--picture={`translate(${camera.x * 100}%, ${camera.y * 100}%) scale(${camera.zoom})`}
        onload={({ currentTarget }) => {
          if (currentTarget instanceof HTMLImageElement)
            dimensions = `${currentTarget.naturalWidth} × ${currentTarget.naturalHeight}`;
        }}
        onerror={() => (failed = true)}
      />
    </ListButton>
  {/if}
</div>

<style>
  img {
    transform: var(--picture);
  }
</style>
