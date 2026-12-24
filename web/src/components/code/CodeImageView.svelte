<script lang="ts">
  import { SvelteMap } from "svelte/reactivity";
  import { untrack } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { apiBlob } from "../../platform/api";
  import type { CodeDocument, CodeImageState } from "../../contracts/schemas";
  import {
    basename,
    formatBytes,
    imageFormat,
    rawError,
  } from "../../domains/code/code-image";
  import { Button } from "$lib/components/ui/button";
  import IconAspectRatio from "~icons/tabler/aspect-ratio";
  import CodeZoomStepButtons from "./CodeZoomStepButtons.svelte";
  let {
    source,
    document: doc,
    onerror,
    restore,
  }: {
    source: string | ((signal: AbortSignal) => Promise<Blob>);
    document: Pick<CodeDocument, "mediaType" | "path" | "size">;
    // Lets the parent react to a failed preview, e.g. SVG falls back to source.
    onerror?: (message: string) => void;
    // A captured zoom and pan, applied once the image and viewport sizes are
    // known.
    restore?: CodeImageState;
  } = $props();
  const minScale = 0.05,
    maxScale = 16,
    step = 1.25;
  let viewport = $state<HTMLDivElement>();
  let src = $state("");
  let phase = $state<"loading" | "ready" | "failed">("loading");
  let message = $state("");
  let natural = $state({ width: 0, height: 0 });
  let box = $state({ width: 0, height: 0 });
  let scale = $state(1);
  let x = $state(0);
  let y = $state(0);
  // While fitted, container resizes refit the image instead of keeping zoom.
  let fitted = $state(true);
  const intrinsic = $derived(natural.width > 0 && natural.height > 0);
  // SVG without an intrinsic size fills the viewport, preserving its ratio.
  const base = $derived(intrinsic ? natural : box);
  const clamp = (value: number) =>
    Math.min(maxScale, Math.max(minScale, value));
  // Until applied, `capture()` returns it unchanged.
  let pending = untrack(() => restore);
  // The view last seen with layout; a hidden tab reports this one.
  let known: CodeImageState = {
    fitted: true,
    scale: 1,
    centerX: 0.5,
    centerY: 0.5,
  };
  function current(): CodeImageState {
    const width = base.width * scale,
      height = base.height * scale;
    if (phase !== "ready" || box.width <= 0 || box.height <= 0 || !width)
      return known;
    return {
      fitted,
      scale,
      centerX: (box.width / 2 - x) / width,
      centerY: (box.height / 2 - y) / height,
    };
  }
  $effect(() => {
    known = current();
  });
  export function capture(): CodeImageState {
    return pending ?? current();
  }
  function applyRestore() {
    const state = pending;
    if (!state || phase !== "ready" || box.width <= 0 || box.height <= 0)
      return;
    pending = undefined;
    if (state.fitted) return fit();
    fitted = false;
    scale = clamp(state.scale);
    x = box.width / 2 - state.centerX * base.width * scale;
    y = box.height / 2 - state.centerY * base.height * scale;
    place();
  }
  $effect(() => {
    const mediaType = doc.mediaType;
    const read = source;
    const refreshing =
      mediaType === "image/svg+xml" &&
      typeof read === "string" &&
      untrack(() => phase === "ready");
    const controller = new AbortController();
    let url = "";
    untrack(() => {
      if (refreshing) return;
      src = "";
      phase = "loading";
      message = "";
      natural = { width: 0, height: 0 };
    });
    void (
      typeof read === "string"
        ? apiBlob(read, controller.signal)
        : read(controller.signal)
    )
      .then(async (blob) => {
        if (controller.signal.aborted) return;
        // An <img> renders SVG only with its media type; slicing is a view.
        url = URL.createObjectURL(
          blob.type === mediaType ? blob : blob.slice(0, blob.size, mediaType),
        );
        if (refreshing) {
          const next = new Image();
          next.src = url;
          try {
            await next.decode();
          } catch {
            if (!controller.signal.aborted) fail(m.s5_image_decode_failed());
            return;
          }
          if (controller.signal.aborted) return;
        }
        src = url;
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) fail(rawError(error, "preview"));
      });
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  });

  function fail(text: string) {
    phase = "failed";
    message = text;
    onerror?.(text);
  }
  // Keeps an image smaller than the viewport centered and a larger one
  // covering it, so panning never loses the image.
  function place() {
    const width = base.width * scale,
      height = base.height * scale;
    x =
      width <= box.width
        ? (box.width - width) / 2
        : Math.min(0, Math.max(box.width - width, x));
    y =
      height <= box.height
        ? (box.height - height) / 2
        : Math.min(0, Math.max(box.height - height, y));
  }
  function fit() {
    fitted = true;
    if (box.width <= 0 || box.height <= 0) return;
    scale = intrinsic
      ? clamp(
          Math.min(1, box.width / natural.width, box.height / natural.height),
        )
      : 1;
    place();
  }
  // Zooms keeping the image point under (px, py) fixed.
  function zoomAt(next: number, px = box.width / 2, py = box.height / 2) {
    if (phase !== "ready") return;
    const target = clamp(next);
    x = px - ((px - x) * target) / scale;
    y = py - ((py - y) * target) / scale;
    scale = target;
    fitted = false;
    place();
  }
  function pan(dx: number, dy: number) {
    if (phase !== "ready" || fitted) return;
    x += dx;
    y += dy;
    place();
  }
  function loaded(event: Event) {
    const image = event.currentTarget as HTMLImageElement;
    natural = { width: image.naturalWidth, height: image.naturalHeight };
    phase = "ready";
    fit();
    applyRestore();
  }

  // Listeners are non-passive so the browser neither scrolls, zooms the page
  // nor forwards the gesture to the terminal's touch handling.
  $effect(() => {
    const element = viewport;
    if (!element) return;
    const pointers = new SvelteMap<number, { x: number; y: number }>();
    let pinch:
      | {
          distance: number;
          scale: number;
          mid: { x: number; y: number };
          x: number;
          y: number;
        }
      | undefined;
    const local = (event: { clientX: number; clientY: number }) => {
      const rect = element.getBoundingClientRect();
      return { x: event.clientX - rect.left, y: event.clientY - rect.top };
    };
    const pair = () => {
      const [a, b] = [...pointers.values()];
      if (!a || !b) return;
      return {
        distance: Math.hypot(a.x - b.x, a.y - b.y),
        mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 },
      };
    };
    const startPinch = () => {
      const current = pointers.size >= 2 ? pair() : undefined;
      if (!current) {
        pinch = undefined;
        return;
      }
      const { distance, mid } = current;
      pinch = { distance: distance || 1, scale, mid, x, y };
    };
    const down = (event: PointerEvent) => {
      event.stopPropagation();
      if (phase !== "ready") return;
      if (event.pointerType === "mouse" && event.button !== 0) return;
      event.preventDefault();
      try {
        element.setPointerCapture(event.pointerId);
      } catch {
        /* the pointer may already be gone */
      }
      pointers.set(event.pointerId, local(event));
      startPinch();
    };
    const move = (event: PointerEvent) => {
      event.stopPropagation();
      const last = pointers.get(event.pointerId);
      if (!last) return;
      event.preventDefault();
      const point = local(event);
      pointers.set(event.pointerId, point);
      const current = pair();
      if (pinch && current) {
        const { distance, mid } = current;
        const target = clamp((pinch.scale * distance) / pinch.distance);
        x = mid.x - ((pinch.mid.x - pinch.x) * target) / pinch.scale;
        y = mid.y - ((pinch.mid.y - pinch.y) * target) / pinch.scale;
        scale = target;
        fitted = false;
        place();
      } else pan(point.x - last.x, point.y - last.y);
    };
    const up = (event: PointerEvent) => {
      event.stopPropagation();
      if (!pointers.delete(event.pointerId)) return;
      startPinch();
    };
    const wheel = (event: WheelEvent) => {
      event.preventDefault();
      event.stopPropagation();
      const unit =
        event.deltaMode === WheelEvent.DOM_DELTA_LINE
          ? 16
          : event.deltaMode === WheelEvent.DOM_DELTA_PAGE
            ? box.height
            : 1;
      // Browsers report trackpad pinches as ctrl+wheel.
      if (event.ctrlKey) {
        const point = local(event);
        zoomAt(
          scale * step ** ((-event.deltaY * unit) / 100),
          point.x,
          point.y,
        );
      } else pan(-event.deltaX * unit, -event.deltaY * unit);
    };
    const stop = (event: Event) => event.stopPropagation();
    const resize = () => {
      box = { width: element.clientWidth, height: element.clientHeight };
      if (phase !== "ready") return;
      if (pending) applyRestore();
      else if (fitted) fit();
      else place();
    };
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    untrack(resize);
    element.addEventListener("pointerdown", down);
    element.addEventListener("pointermove", move);
    element.addEventListener("pointerup", up);
    element.addEventListener("pointercancel", up);
    element.addEventListener("lostpointercapture", up);
    element.addEventListener("wheel", wheel, { passive: false });
    for (const type of ["touchstart", "touchmove", "touchend", "touchcancel"])
      element.addEventListener(type, stop);
    return () => {
      observer.disconnect();
      element.removeEventListener("pointerdown", down);
      element.removeEventListener("pointermove", move);
      element.removeEventListener("pointerup", up);
      element.removeEventListener("pointercancel", up);
      element.removeEventListener("lostpointercapture", up);
      element.removeEventListener("wheel", wheel);
      for (const type of ["touchstart", "touchmove", "touchend", "touchcancel"])
        element.removeEventListener(type, stop);
    };
  });
</script>

<div class="flex min-h-0 flex-1 flex-col">
  <div class="flex shrink-0 items-center gap-2 border-b px-2 py-1 text-xs">
    <p
      class="min-w-0 flex-1 truncate text-muted-foreground"
      aria-label={m.s5_image_info()}
    >
      {imageFormat(doc.mediaType)} · {phase === "ready"
        ? intrinsic
          ? `${natural.width} × ${natural.height}`
          : m.s5_no_intrinsic_size()
        : phase === "loading"
          ? m.s5_reading_dimensions()
          : m.s5_unknown_dimensions()} · {formatBytes(doc.size)}
    </p>
    <div class="flex shrink-0 items-center gap-1">
      <output
        class="min-w-10 text-right tabular-nums"
        aria-label={m.s5_zoom_ratio()}
        >{phase === "ready" ? `${Math.round(scale * 100)}%` : ""}</output
      >
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={m.s5_fit_to_window()}
        title={m.s5_fit_to_window()}
        aria-pressed={phase === "ready" && fitted}
        disabled={phase !== "ready"}
        onclick={fit}><IconAspectRatio aria-hidden="true" /></Button
      >
      <Button
        variant="outline"
        size="sm"
        aria-label={m.s5_actual_size_1_1()}
        title={m.s5_actual_size_1_1()}
        disabled={phase !== "ready"}
        onclick={() => zoomAt(1)}>1:1</Button
      >
      <CodeZoomStepButtons
        canZoomOut={phase === "ready" && scale > minScale}
        canZoomIn={phase === "ready" && scale < maxScale}
        onzoomout={() => zoomAt(scale / step)}
        onzoomin={() => zoomAt(scale * step)}
      />
    </div>
  </div>
  <div
    bind:this={viewport}
    class="code-image-viewport relative min-h-0 flex-1 overflow-hidden bg-muted/40 select-none"
    class:cursor-grab={phase === "ready" && !fitted}
    role="group"
    aria-label={m.s5_image_preview()}
  >
    {#if src && phase !== "failed"}<img
        {src}
        alt={basename(doc.path)}
        draggable="false"
        class="absolute top-0 left-0 h-(--image-height) w-(--image-width) max-w-none origin-top-left transform-(--image-transform) object-contain"
        class:invisible={phase !== "ready"}
        style:--image-width={`${base.width}px`}
        style:--image-height={`${base.height}px`}
        style:--image-transform={`translate(${x}px, ${y}px) scale(${scale})`}
        onload={loaded}
        onerror={() => fail(m.s5_image_decode_failed())}
      />{/if}
    {#if phase === "loading"}<p
        class="absolute inset-0 grid place-items-center text-sm text-muted-foreground"
        role="status"
      >
        {m.s5_loading_image()}
      </p>{:else if phase === "failed"}<p
        class="absolute inset-0 grid place-items-center p-4 text-center text-sm text-destructive"
        role="alert"
      >
        {message}
      </p>{/if}
  </div>
</div>

<style>
  .code-image-viewport {
    touch-action: none;
    overscroll-behavior: contain;
  }
</style>
