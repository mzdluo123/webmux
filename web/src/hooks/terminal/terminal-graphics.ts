import type { IBuffer, Terminal } from "@xterm/xterm";
import {
  createKittyGraphics,
  type KittyImage,
  type KittyPlacement,
  type KittyPlacementSpec,
} from "../../domains/terminal/kitty-graphics";
import { observeDevicePixelRatio } from "./terminal-dpr";
import { graphicsAnchor } from "./terminal-graphics-anchor";

export interface TerminalGraphics {
  write(data: Uint8Array, parsed: () => void): void;
  /**
   * Drops every image and pending decode. Images already on screen stay
   * until the returned release is called and xterm paints again, so a replay
   * replaces the old text and images in the same frame.
   */
  reset(): () => void;
  dispose(): void;
}

// Backing stores, including hidden-buffer placements, are limited to 32 MiB
// each and 64 MiB in total. Keep each axis within conservative browser limits.
const maxCanvasDimension = 8192;
const maxCanvasPixels = 8 * 1024 * 1024;
const maxTotalCanvasPixels = 16 * 1024 * 1024;

interface RenderedPlacement {
  canvas: HTMLCanvasElement;
  image: KittyImage;
  spec: KittyPlacementSpec;
  buffer: IBuffer;
  pixels: number;
  joined?: boolean;
  anchor?: ReturnType<typeof graphicsAnchor>;
  dismissed: () => void;
  closed: boolean;
}

// Direct Kitty renderers such as omp place one source band per terminal
// row. Only join matching neighbours; a standalone crop still letterboxes.
function adjacentSlices(a: RenderedPlacement, b: RenderedPlacement) {
  const x = a.spec;
  const y = b.spec;
  if (
    !y.rowSlice ||
    a.image !== b.image ||
    a.buffer !== b.buffer ||
    x.column !== y.column ||
    x.columns !== y.columns ||
    x.z !== y.z
  )
    return false;
  const delta = (b.anchor?.line ?? y.line) - (a.anchor?.line ?? x.line);
  return (
    (delta === 1 && x.sourceY + x.sourceHeight === y.sourceY) ||
    (delta === -1 && y.sourceY + y.sourceHeight === x.sourceY)
  );
}

export function attachTerminalGraphics(
  term: Terminal,
  reply: (text: string) => void,
): TerminalGraphics {
  let disposed = false;
  const screen = term.element?.querySelector<HTMLElement>(".xterm-screen");
  if (!screen)
    return {
      write: (data, parsed) => {
        if (!disposed)
          term.write(data, () => {
            if (!disposed) parsed();
          });
      },
      reset: () => () => {},
      dispose() {
        disposed = true;
      },
    };
  const target = screen;
  const layer = document.createElement("div");
  layer.className = "xterm-graphics-layer";
  layer.setAttribute("aria-hidden", "true");
  screen.appendChild(layer);
  let frame = 0;
  let lastDpr = 0;
  let lastCellWidth = 0;
  let lastCellHeight = 0;
  let lastViewportY = -1;
  let lastActiveBuffer: IBuffer | undefined;
  let totalCanvasPixels = 0;
  const rendered = new Set<RenderedPlacement>();
  const sixel = term.parser.registerDcsHandler({ final: "q" }, () => false);
  const inlineImage = term.parser.registerOscHandler(1337, () => false);

  // Measuring forces a synchronous layout. Output frames and every placement
  // need the cell size, so keep it until the grid, screen box or DPR changes.
  let cachedCell: { width: number; height: number } | undefined;
  function cellSize() {
    if (term.cols <= 0 || term.rows <= 0) return undefined;
    if (cachedCell) return cachedCell;
    const bounds = target.getBoundingClientRect();
    if (bounds.width <= 0 || bounds.height <= 0) return undefined;
    cachedCell = {
      width: bounds.width / term.cols,
      height: bounds.height / term.rows,
    };
    return cachedCell;
  }
  function remeasure() {
    cachedCell = undefined;
    if (rendered.size > 0 || retired.length > 0) schedule();
  }

  function cursor() {
    const buffer = term.buffer.active;
    return {
      column: Math.min(buffer.cursorX, Math.max(0, term.cols - 1)),
      line: buffer.baseY + buffer.cursorY,
    };
  }

  function viewport() {
    const buffer = term.buffer.active;
    return { top: buffer.baseY, bottom: buffer.baseY + term.rows };
  }

  function backingSize(spec: KittyPlacementSpec, previousPixels = 0) {
    const dpr = window.devicePixelRatio || 1;
    const width = Math.max(1, Math.round(spec.drawWidth * dpr));
    const height = Math.max(1, Math.round(spec.drawHeight * dpr));
    const pixels = width * height;
    if (
      !Number.isFinite(width) ||
      !Number.isFinite(height) ||
      width > maxCanvasDimension ||
      height > maxCanvasDimension ||
      pixels > maxCanvasPixels
    )
      throw new Error("graphics canvas size limit exceeded");
    if (totalCanvasPixels - previousPixels + pixels > maxTotalCanvasPixels)
      throw new Error("graphics canvas total pixel limit exceeded");
    return { width, height, pixels };
  }

  function draw(placement: RenderedPlacement) {
    const { canvas, image, spec } = placement;
    const { width, height, pixels } = backingSize(spec, placement.pixels);
    if (canvas.width !== width || canvas.height !== height) {
      // Release the old store first: changing one axis at a time must not
      // temporarily allocate the new width times the old height.
      canvas.width = 0;
      canvas.height = 0;
      canvas.width = width;
      canvas.height = height;
    }
    totalCanvasPixels += pixels - placement.pixels;
    placement.pixels = pixels;
    canvas.style.width = `${spec.drawWidth}px`;
    canvas.style.height = `${spec.drawHeight}px`;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("graphics canvas context is unavailable");
    context.clearRect(0, 0, width, height);
    context.imageSmoothingEnabled = true;
    context.drawImage(
      image.source,
      spec.sourceX,
      spec.sourceY,
      spec.sourceWidth,
      spec.sourceHeight,
      0,
      0,
      width,
      height,
    );
  }

  // DEC 2026 synchronized output: xterm keeps painting the previous screen
  // until the program ends its update (or xterm's timeout ends it). Hold the
  // image layer with it, so a redraw never shows new images against old text
  // or drops images before their text is replaced. Placements are positioned,
  // revealed and retired only while xterm paints the current buffer.
  let resetHold: "none" | "held" | "released" = "none";
  let resetToken = 0;
  const held = () => term.modes.synchronizedOutputMode || resetHold !== "none";
  const retired: HTMLCanvasElement[] = [];
  let deferred = false;
  function release(canvas: HTMLCanvasElement) {
    canvas.width = 0;
    canvas.height = 0;
    canvas.remove();
  }

  function update() {
    if (disposed) return;
    if (held()) {
      deferred = true;
      return;
    }
    deferred = false;
    for (const canvas of retired.splice(0)) release(canvas);
    if (rendered.size === 0) return;
    const cell = cellSize();
    if (!cell) return;
    const dpr = window.devicePixelRatio || 1;
    const redraw = dpr !== lastDpr;
    const resized =
      cell.width !== lastCellWidth || cell.height !== lastCellHeight;
    lastDpr = dpr;
    lastCellWidth = cell.width;
    lastCellHeight = cell.height;
    const buffer = term.buffer.active;
    const viewportY = buffer.viewportY;
    lastActiveBuffer = buffer;
    lastViewportY = viewportY;
    for (const placement of rendered) {
      if (placement.closed) continue;
      try {
        const { spec } = placement;
        const fitRow =
          placement.joined &&
          (spec.drawWidth !== spec.columns * cell.width ||
            spec.drawHeight !== cell.height);
        if (fitRow) {
          spec.drawWidth = spec.columns * cell.width;
          spec.drawHeight = cell.height;
          spec.offsetX = 0;
          spec.offsetY = 0;
        } else if (resized && !placement.joined)
          Object.assign(spec, spec.relayout(cell));
        if (redraw || resized || fitRow) draw(placement);
      } catch {
        // A later resize/DPR change has no protocol command to reject.
        // Dismiss the placement rather than retain an invalid backing store.
        remove(placement);
        continue;
      }
      const line = placement.anchor?.line ?? placement.spec.line;
      if (line + placement.spec.rows <= 0) {
        remove(placement);
        continue;
      }
      const left = placement.spec.column * cell.width + placement.spec.offsetX;
      let top = (line - viewportY) * cell.height + placement.spec.offsetY;
      if (placement.joined) {
        // Snap shared edges, not heights, at fractional device scales.
        const bottom = Math.round((line - viewportY + 1) * cell.height * dpr);
        top = Math.round(top * dpr) / dpr;
        placement.canvas.style.height = `${bottom / dpr - top}px`;
      }
      const visible =
        placement.buffer === buffer &&
        line + placement.spec.rows > viewportY &&
        line < viewportY + term.rows;
      placement.canvas.style.display = visible ? "" : "none";
      placement.canvas.style.transform = `translate(${left}px, ${top}px)`;
    }
  }

  function schedule() {
    if (disposed || frame) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      update();
    });
  }

  function remove(placement: RenderedPlacement) {
    if (placement.closed) return;
    placement.closed = true;
    rendered.delete(placement);
    placement.anchor?.dispose();
    totalCanvasPixels -= placement.pixels;
    placement.pixels = 0;
    if (held()) {
      retired.push(placement.canvas);
      deferred = true;
    } else release(placement.canvas);
    placement.dismissed();
    schedule();
  }

  const graphics = createKittyGraphics({
    cellSize,
    cursor,
    viewport,
    reply: (text) => {
      if (!disposed) reply(text);
    },
    write: (data, parsed) => {
      if (!disposed) term.write(data, parsed);
    },
    moveCursor(columns, rows) {
      if (disposed) return;
      let sequence = "";
      // IND advances and scrolls at the bottom margin without touching column.
      if (rows > 0) sequence += "\x1bD".repeat(rows);
      if (columns > 0) sequence += `\x1b[${columns}C`;
      if (!sequence) return;
      const { promise, resolve } = Promise.withResolvers<void>();
      term.write(sequence, resolve);
      return promise;
    },
    renderer: {
      place(image, spec, dismissed) {
        if (disposed) throw new Error("terminal graphics is disposed");
        backingSize(spec);
        const canvas = document.createElement("canvas");
        canvas.width = 0;
        canvas.height = 0;
        canvas.className = "xterm-graphics-image";
        canvas.style.zIndex = String(spec.z);
        // update() reveals it once positioned, never inside a held frame.
        canvas.style.display = "none";
        const placement: RenderedPlacement = {
          canvas,
          image,
          spec,
          buffer: term.buffer.active,
          pixels: 0,
          dismissed,
          closed: false,
        };
        try {
          draw(placement);
          placement.anchor = graphicsAnchor(
            placement.buffer,
            spec.line,
            () => placement.spec.rows,
            () => remove(placement),
          );
          if (spec.rowSlice) {
            for (const other of rendered) {
              if (!adjacentSlices(placement, other)) continue;
              // Keep the fit when a neighbour scrolls out or is deleted.
              placement.joined = true;
              other.joined = true;
            }
          }
          layer.appendChild(canvas);
          rendered.add(placement);
          schedule();
        } catch (error) {
          remove(placement);
          throw error;
        }
        const handle: KittyPlacement = {
          dispose: () => remove(placement),
          active: () =>
            !placement.closed && placement.buffer === term.buffer.active,
          bounds: () => ({
            column: placement.spec.column,
            line: placement.anchor?.line ?? placement.spec.line,
            columns: placement.spec.columns,
            rows: placement.spec.rows,
          }),
        };
        return handle;
      },
    },
  });

  const scroll = term.onScroll(() => {
    if (rendered.size === 0 && retired.length === 0) return;
    for (const placement of rendered) {
      if (placement.buffer === term.buffer.active) placement.anchor?.sync();
    }
    schedule();
  });
  const bufferChange = term.buffer.onBufferChange((buffer) => {
    if (disposed || (rendered.size === 0 && retired.length === 0)) return;
    for (const placement of rendered) {
      if (placement.buffer.type === "alternate" && placement.buffer !== buffer)
        remove(placement);
      else if (placement.buffer !== buffer && !held())
        placement.canvas.style.display = "none";
    }
    schedule();
  });
  const eraseDisplay = term.parser.registerCsiHandler(
    { final: "J" },
    (params) => {
      if (!disposed && typeof params[0] === "number")
        graphics.eraseDisplay(params[0]);
      return false;
    },
  );
  const resize = term.onResize(() => {
    cachedCell = undefined;
    if (rendered.size === 0 && retired.length === 0) return;
    for (const placement of rendered) placement.anchor?.resized();
    schedule();
  });
  const parsed = term.onWriteParsed(() => {
    if (rendered.size === 0 && retired.length === 0) return;
    for (const placement of rendered) placement.anchor?.sync();
    schedule();
  });
  // The frame that ends a held update: xterm has just painted the new text,
  // so apply the images in the same task instead of a frame later.
  const rendering = term.onRender(() => {
    if (resetHold === "released" && !term.modes.synchronizedOutputMode)
      resetHold = "none";
    const viewportMoved =
      rendered.size > 0 &&
      (term.buffer.active !== lastActiveBuffer ||
        term.buffer.active.viewportY !== lastViewportY);
    if ((!deferred && !viewportMoved) || held()) return;
    cancelAnimationFrame(frame);
    frame = 0;
    update();
  });
  const observer = new ResizeObserver(remeasure);
  observer.observe(screen);
  const stopDpr = observeDevicePixelRatio(remeasure);
  schedule();

  return {
    write: (data, parsedOutput) => {
      if (!disposed)
        graphics.write(data, () => {
          if (!disposed) parsedOutput();
        });
    },
    reset() {
      if (disposed) return () => {};
      const token = ++resetToken;
      resetHold = "held";
      graphics.reset();
      return () => {
        if (token === resetToken && resetHold === "held")
          resetHold = "released";
      };
    },
    dispose() {
      if (disposed) return;
      disposed = true;
      graphics.dispose();
      for (const placement of Array.from(rendered)) remove(placement);
      cancelAnimationFrame(frame);
      scroll.dispose();
      bufferChange.dispose();
      eraseDisplay.dispose();
      resize.dispose();
      parsed.dispose();
      rendering.dispose();
      sixel.dispose();
      inlineImage.dispose();
      for (const canvas of retired.splice(0)) release(canvas);
      observer.disconnect();
      stopDpr();
      layer.remove();
    },
  };
}
