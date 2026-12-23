<script lang="ts">
  import { onDestroy } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import Pen from "~icons/tabler/pencil";
  import Highlight from "~icons/tabler/highlight";
  import Arrow from "~icons/tabler/arrow-up-right";
  import Box from "~icons/tabler/square";
  import Ellipse from "~icons/tabler/circle";
  import NumberIcon from "~icons/tabler/number";
  import TextIcon from "~icons/tabler/letter-t";
  import Redact from "~icons/tabler/eye-off";
  import Crop from "~icons/tabler/crop";
  import Undo from "~icons/tabler/arrow-back-up";
  import {
    imagePoint,
    paintMark,
    rectangle,
    type Mark,
  } from "../../domains/terminal/tern-annotation";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";

  let {
    node,
    view,
    image,
    close,
  }: {
    node: TernNode;
    view: TernView;
    image: HTMLImageElement;
    close: () => void;
  } = $props();
  const tools = [
    ["pen", Pen, () => m.s4_tern_pen()],
    ["highlight", Highlight, () => m.s4_tern_highlight()],
    ["arrow", Arrow, () => m.s4_tern_arrow()],
    ["box", Box, () => m.s4_tern_box()],
    ["ellipse", Ellipse, () => m.s4_tern_ellipse()],
    ["number", NumberIcon, () => m.s4_tern_number()],
    ["text", TextIcon, () => m.s4_tern_text()],
    ["redact", Redact, () => m.s4_tern_redact()],
    ["crop", Crop, () => m.s4_tern_crop()],
  ] as const;
  let tool = $state<Mark["tool"]>("pen");
  let text = $state("");
  let error = $state("");
  let count = $state(0);
  const history: Mark[] = [];
  let active: Mark | undefined;
  let canvas: HTMLCanvasElement;
  let source: HTMLCanvasElement;
  let frame = 0;
  let crop = { x: 0, y: 0, w: 0, h: 0 };

  function init(element: HTMLCanvasElement) {
    canvas = element;
    source = document.createElement("canvas");
    source.width = image.naturalWidth;
    source.height = image.naturalHeight;
    source.getContext("2d")!.drawImage(image, 0, 0);
    redraw();
  }
  function redraw() {
    frame = 0;
    crop = { x: 0, y: 0, w: source.width, h: source.height };
    for (let index = history.length - 1; index >= 0; index--) {
      const mark = history[index]!;
      if (mark.tool === "crop") {
        crop = rectangle(mark);
        break;
      }
    }
    if (canvas.width !== crop.w) canvas.width = crop.w;
    if (canvas.height !== crop.h) canvas.height = crop.h;
    const ctx = canvas.getContext("2d")!;
    ctx.setTransform(1, 0, 0, 1, -crop.x, -crop.y);
    ctx.clearRect(crop.x, crop.y, crop.w, crop.h);
    ctx.drawImage(source, 0, 0);
    const style = getComputedStyle(canvas);
    const ink = style.getPropertyValue("--destructive"),
      paper = style.getPropertyValue("--background");
    const width = Math.max(
      1,
      Math.round(Math.max(source.width, source.height) / 240),
    );
    for (const mark of history)
      if (mark.tool !== "crop") paintMark(ctx, mark, ink, paper, width);
    if (active) paintMark(ctx, active, ink, paper, width);
  }
  function refresh() {
    if (!frame) frame = requestAnimationFrame(redraw);
  }
  onDestroy(() => cancelAnimationFrame(frame));
  function start(event: PointerEvent) {
    if (
      active ||
      event.button !== 0 ||
      !event.isPrimary ||
      (tool === "text" && !text)
    )
      return;
    canvas.setPointerCapture(event.pointerId);
    const start = imagePoint(event, canvas.getBoundingClientRect(), crop);
    active = {
      tool,
      start,
      end: start,
      points: [],
      text:
        tool === "number"
          ? String(history.filter((mark) => mark.tool === "number").length + 1)
          : text,
    };
    refresh();
  }
  function move(event: PointerEvent) {
    if (!active || !canvas.hasPointerCapture(event.pointerId)) return;
    active.end = imagePoint(event, canvas.getBoundingClientRect(), crop);
    if (tool === "pen" || tool === "highlight") active.points.push(active.end);
    refresh();
  }
  function finish(event: PointerEvent) {
    if (!active || !canvas.hasPointerCapture(event.pointerId)) return;
    move(event);
    const box = rectangle(active);
    if (active.tool !== "crop" || (box.w && box.h)) history.push(active);
    count = history.length;
    cancelStroke();
  }
  function cancelStroke() {
    if (!active) return;
    active = undefined;
    refresh();
  }
  function undo() {
    history.pop();
    count = history.length;
    refresh();
  }
  function done() {
    if (!view.writable || active) return;
    if (frame) {
      cancelAnimationFrame(frame);
      redraw();
    }
    const limit = 880 * 1024;
    for (const quality of [1, 0.9, 0.72, 0.5, 0.3]) {
      const mime = quality === 1 ? "image/png" : "image/jpeg";
      const url = canvas.toDataURL(mime, quality);
      const data = url.slice(url.indexOf(",") + 1);
      if (!data || data.length > limit) continue;
      if (
        view.send(node, {
          ev: "change",
          value: { mime, data, w: canvas.width, h: canvas.height },
        })
      )
        close();
      else error = m.s4_terminal_input_send_error();
      return;
    }
    error = m.s4_tern_crop_smaller();
  }
  function shortcut(event: KeyboardEvent) {
    if (!(event.metaKey || event.ctrlKey)) return;
    if (event.key === "Enter") done();
    else if (event.key === "z" && !(event.target instanceof HTMLInputElement))
      undo();
    else return;
    event.preventDefault();
    event.stopPropagation();
  }
</script>

<svelte:window onkeydowncapture={shortcut} />
<ResponsiveDialog
  title={m.s4_tern_annotate()}
  description={image.alt}
  onclose={close}
  class="sm:max-w-5xl"
  drawerFullScreen
>
  <div class="flex flex-wrap gap-1">
    {#each tools as [id, Icon, name] (id)}
      <Button
        variant="ghost"
        size="icon-touch"
        aria-label={name()}
        title={name()}
        aria-pressed={id === tool}
        onclick={() => (tool = id)}><Icon aria-hidden="true" /></Button
      >
    {/each}
    <Button
      variant="ghost"
      size="icon-touch"
      aria-label={m.s4_tern_undo()}
      title={m.s4_tern_undo()}
      onclick={undo}
      disabled={!count}><Undo aria-hidden="true" /></Button
    >
  </div>
  {#if tool === "text"}<Input
      aria-label={m.s4_tern_text()}
      placeholder={m.s4_tern_text()}
      bind:value={text}
    />{/if}
  <canvas
    use:init
    data-vaul-no-drag
    aria-label={image.alt}
    class="mx-auto max-h-[55dvh] max-w-full cursor-crosshair touch-none"
    onpointerdown={start}
    onpointermove={move}
    onpointerup={finish}
    onlostpointercapture={cancelStroke}
  ></canvas>
  {#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="outline" onclick={close}>{m.s1_cancel()}</Button><Button
        disabled={!view.writable}
        onclick={done}>{m.s1_done()}</Button
      >
    </div>
  {/snippet}
</ResponsiveDialog>
