import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { WebglAddon } from "@xterm/addon-webgl";
import {
  TERMINAL_WEB_LINK_REGEX,
  parseTerminalExternalLink,
} from "../../domains/terminal/terminal-link";
import { observeDevicePixelRatio } from "./terminal-dpr";
import { holdRepaintsDuringSync } from "./terminal-sync";
import { observeTerminalCursor } from "./terminal-cursor";
import {
  loadTerminalFont,
  onTerminalFontLoad,
  terminalFontFamilyAlt,
  terminalFontFamilyCss,
  terminalLineHeight,
} from "../../platform/fonts";
import "@xterm/xterm/css/xterm.css";
import "../../fonts-terminal.css";

// Read the same theme tokens used by the shadcn surfaces, including live theme changes.
function terminalTheme() {
  const css = getComputedStyle(document.documentElement);
  return {
    background: css.getPropertyValue("--terminal-background").trim(),
    foreground: css.getPropertyValue("--terminal-foreground").trim(),
    cursor: css.getPropertyValue("--terminal-blue").trim(),
    selectionBackground: css.getPropertyValue("--terminal-selection").trim(),
    black: css.getPropertyValue("--terminal-black").trim(),
    red: css.getPropertyValue("--terminal-red").trim(),
    green: css.getPropertyValue("--terminal-green").trim(),
    yellow: css.getPropertyValue("--terminal-yellow").trim(),
    blue: css.getPropertyValue("--terminal-blue").trim(),
    magenta: css.getPropertyValue("--terminal-magenta").trim(),
    cyan: css.getPropertyValue("--terminal-cyan").trim(),
    white: css.getPropertyValue("--terminal-white").trim(),
  };
}

export interface TerminalRendererEvents {
  // The host may need a new grid: its box, DPR or measured font changed.
  layout: () => void;
  // An http(s) hyperlink (OSC 8 or plain-text URL) in terminal output was activated.
  openLink?: (url: string) => void;
}

export interface TerminalRenderer {
  readonly term: Terminal;
  // Fits the grid to the host's current box.
  fit(): void;
  // Switches between foreground WebGL rendering and background GPU release.
  setActive(active: boolean): void;
  // Releases observers now and the terminal after its pending frames.
  dispose(): void;
}

/** Waits for layout visibility (when deferred) and terminal font load before mounting xterm. */
export function mountTerminalWhenReady(
  parent: HTMLElement,
  defer: boolean,
  fontSize: () => number,
  mount: () => () => void,
): () => void {
  let disposed = false;
  let release = () => {};
  const start = () =>
    void loadTerminalFont(fontSize()).then(() => {
      if (!disposed) release = mount();
    });
  let observer: ResizeObserver | undefined;
  if (!defer || (parent.clientWidth > 0 && parent.clientHeight > 0)) {
    start();
  } else {
    observer = new ResizeObserver(() => {
      if (parent.clientWidth > 0 && parent.clientHeight > 0) {
        observer?.disconnect();
        observer = undefined;
        start();
      }
    });
    observer.observe(parent);
  }
  return () => {
    disposed = true;
    observer?.disconnect();
    release();
  };
}

// Opens xterm in `parent` with WebGL rendering, falling back to xterm's DOM
// renderer when WebGL is unavailable, loses its context or cannot measure the
// host consistently, and follows theme, size, DPR and font changes.
export function createTerminalRenderer(
  parent: HTMLElement,
  fontSize: number,
  events: TerminalRendererEvents,
): TerminalRenderer {
  let disposed = false;
  const activateLink = (event: MouseEvent, text: string) => {
    if (disposed || event.button !== 0 || term.hasSelection()) return;
    const href = parseTerminalExternalLink(text);
    if (href) events.openLink?.(href);
  };
  const term = new Terminal({
    fontSize,
    fontFamily: terminalFontFamilyCss,
    fontWeight: 400,
    fontWeightBold: 700,
    lineHeight: terminalLineHeight,
    scrollback: 10000,
    cursorBlink: true,
    minimumContrastRatio: 4.5,
    allowProposedApi: true,
    macOptionIsMeta: true,
    theme: terminalTheme(),
    linkHandler: {
      activate: activateLink,
    },
  });
  const cursor = observeTerminalCursor(term);
  const fitAddon = new FitAddon();
  term.loadAddon(fitAddon);
  const webLinksAddon = new WebLinksAddon(activateLink, {
    urlRegex: TERMINAL_WEB_LINK_REGEX,
  });
  term.loadAddon(webLinksAddon);
  term.open(parent);
  const releaseSync = holdRepaintsDuringSync(term);
  const WEBGL_RELEASE_GRACE_MS = 8_000;
  let webgl: WebglAddon | undefined;
  let canvas: HTMLCanvasElement | undefined;
  let webglDisabled = false;
  let active = true;
  let releaseWebglTimer: number | undefined;
  const disposeWebgl = (permanent: boolean) => {
    clearTimeout(releaseWebglTimer);
    releaseWebglTimer = undefined;
    if (permanent) webglDisabled = true;
    if (!webgl) return;
    const addon = webgl;
    webgl = undefined;
    canvas?.removeEventListener("webglcontextlost", useDomRenderer);
    const gl = canvas?.getContext("webgl2");
    canvas = undefined;
    addon.dispose();
    // Removing the canvas leaves its context live until GC. Repeated cache
    // switches can exhaust the browser's context limit before then.
    if (gl && !gl.isContextLost()) {
      gl.getExtension("WEBGL_lose_context")?.loseContext();
    }
    if (!disposed) term.refresh(0, term.rows - 1);
  };
  const useDomRenderer = () => disposeWebgl(true);
  const attachWebgl = () => {
    if (disposed || webglDisabled || webgl) return;
    try {
      webgl = new WebglAddon();
      term.loadAddon(webgl);
      webgl.onContextLoss(useDomRenderer);
      // Fall back immediately instead of showing a blank canvas while the
      // addon waits for context restoration. The link overlay uses 2D.
      canvas =
        parent.querySelector<HTMLCanvasElement>(
          ".xterm-screen > canvas:not(.xterm-link-layer)",
        ) ?? undefined;
      canvas?.addEventListener("webglcontextlost", useDomRenderer);
    } catch {
      useDomRenderer();
      // xterm's built-in DOM renderer remains available without WebGL.
    }
  };
  attachWebgl();
  const theme = () => {
    if (disposed) return;
    term.options.theme = terminalTheme();
  };
  const colors = new MutationObserver(theme);
  colors.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["class"],
  });
  let timer: number | undefined;
  const observer = new ResizeObserver(([entry]) => {
    if (disposed || !active) return;
    if (webgl) {
      const pixels = entry?.devicePixelContentBoxSize?.[0];
      const css = entry?.contentRect;
      const dpr = window.devicePixelRatio || 1;
      // Chromium emulation can report physical pixels at the host DPR while
      // xterm renders at the emulated DPR. The WebGL addon then shrinks its
      // backing canvas without updating its render dimensions. DOM rendering
      // avoids that incompatible measurement; allow normal pixel rounding.
      if (
        css &&
        pixels &&
        css.width > 0 &&
        css.height > 0 &&
        pixels.inlineSize > 0 &&
        pixels.blockSize > 0 &&
        (Math.abs(pixels.inlineSize - css.width * dpr) > 1 ||
          Math.abs(pixels.blockSize - css.height * dpr) > 1)
      ) {
        useDomRenderer();
      }
    }
    clearTimeout(timer);
    timer = window.setTimeout(() => events.layout(), 100);
  });
  const observeSize = () => {
    try {
      observer.observe(parent, { box: "device-pixel-content-box" });
    } catch {
      observer.observe(parent);
    }
  };
  const stopDpr = observeDevicePixelRatio(() => {
    // Re-observe physical dimensions rather than comparing with stale pixels.
    observer.unobserve(parent);
    observeSize();
  });
  observeSize();
  let remeasureFrame = 0;
  const stopFontLoads = onTerminalFontLoad(() => {
    cancelAnimationFrame(remeasureFrame);
    remeasureFrame = requestAnimationFrame(() => {
      if (disposed) return;
      // Later unicode-range slices must be rasterized into the cell grid
      // that was measured from the Latin face.
      webgl?.clearTextureAtlas();
      const current = term.options.fontFamily;
      term.options.fontFamily =
        current === terminalFontFamilyCss
          ? terminalFontFamilyAlt
          : terminalFontFamilyCss;
      term.options.fontFamily = current ?? terminalFontFamilyCss;
      events.layout();
      // Rasterizing the late glyphs can add an atlas page during that redraw,
      // and WebGL shows it only from a later frame. A terminal without focus
      // (no cursor blink, as on touch devices) may never draw one.
      remeasureFrame = requestAnimationFrame(() => {
        if (!disposed) term.refresh(0, term.rows - 1);
      });
    });
  });

  return {
    term,
    fit() {
      if (!disposed) fitAddon.fit();
    },
    setActive(nextActive: boolean) {
      if (disposed || active === nextActive) return;
      active = nextActive;
      term.options.cursorBlink = nextActive;
      clearTimeout(releaseWebglTimer);
      releaseWebglTimer = undefined;
      if (nextActive) {
        attachWebgl();
        term.refresh(0, term.rows - 1);
      } else if (webgl) {
        releaseWebglTimer = window.setTimeout(() => {
          releaseWebglTimer = undefined;
          if (!disposed && !active) disposeWebgl(false);
        }, WEBGL_RELEASE_GRACE_MS);
      }
    },
    dispose() {
      disposed = true;
      clearTimeout(releaseWebglTimer);
      releaseWebglTimer = undefined;
      cursor.dispose();
      cancelAnimationFrame(remeasureFrame);
      stopFontLoads();
      clearTimeout(timer);
      observer.disconnect();
      stopDpr();
      colors.disconnect();
      // Viewport.reset() queues syncScrollArea for the next frame, and that
      // frame reads RenderService.dimensions. Disposing in this turn removes
      // the renderer first, so the callback throws after a restore or theme
      // change. Let that frame, and the scroll refresh it may schedule, run
      // before the terminal is disposed.
      requestAnimationFrame(() => {
        requestAnimationFrame(() => {
          // Older WebGL addons recreate the DOM renderer on dispose, so
          // release the addon while the terminal's services still exist.
          disposeWebgl(false);
          releaseSync();
          term.dispose();
        });
      });
    },
  };
}
