import { observeDarkTheme } from "./code-pierre";

// Stop at the last complete child. Never guess the rest of an attribute,
// entity or path, and close open groups only in the image copy.
function svgPrefix(text: string) {
  const tags =
    /<!--[\s\S]*?-->|<\?xml\s[^?]*\?>|<(\/?)([\w:.-]+)(?=[\s/>])(?:[^"'<>]|"[^"]*"|'[^']*')*>/gy;
  const stack: string[] = [];
  let end = 0;
  let depth = 0;
  let offset = 0;
  while ((offset = text.indexOf("<", offset)) !== -1) {
    tags.lastIndex = offset;
    const tag = tags.exec(text);
    if (!tag) break;
    offset = tags.lastIndex;
    const name = tag[2];
    if (!name) continue;
    if (tag[1]) {
      if (stack.pop() !== name || !stack.length) return;
    } else if (!tag[0].endsWith("/>")) {
      stack.push(name);
      continue;
    }
    end = offset;
    depth = stack.length;
  }
  if (!depth) return;
  let prefix = text.slice(0, end);
  while (depth) prefix += `</${stack[--depth]}>`;
  return prefix;
}

export function svgPreview(source: string, streaming = false) {
  let text = source.trim();
  if (!text.endsWith("</svg>")) {
    if (!streaming || !/^(?:<\?xml\s[^?]*\?>\s*)?<svg[\s>]/.test(text)) return;
    text = svgPrefix(text) ?? "";
  }
  if (!text || /\p{Surrogate}/u.test(text)) return;
  const opening = /^(?:<\?xml\s[^?]*\?>\s*)?<svg(?=[\s>])[^>]*>/.exec(text);
  if (!opening) return;
  return /\sxmlns\s*=/.test(opening[0])
    ? text
    : text.replace("<svg", '<svg xmlns="http://www.w3.org/2000/svg"');
}

// Decode only as an image: SVG scripts and external resources are disabled,
// and diagram IDs, styles and <use> references stay local to the image.
export function setSvgSource(image: HTMLImageElement, svg: string) {
  return observeDarkTheme(() => {
    const theme = getComputedStyle(document.documentElement);
    const color = (name: string) => theme.getPropertyValue(`--${name}`);
    const defaults = `<style>:where(:root) {
      --foreground: ${color("foreground")}; color: var(--foreground); --fg: currentColor;
      --background: ${color("background")}; --surface: ${color("card")};
      --muted: ${color("muted-foreground")}; --accent: ${color("primary")};
      --border: ${color("border")}; --success: ${color("success")};
      --warning: ${color("warning")}; --error: ${color("destructive")};
      --c1: ${color("info")}; --c2: var(--success); --c3: var(--warning);
      --c4: ${color("terminal-magenta")}; --c5: ${color("terminal-cyan")};
      --c6: var(--error);
    } :where(text:not([fill])) { fill: currentColor }</style>`;
    const themed = svg.slice(0, -6) + defaults + "</svg>";
    image.src = `data:image/svg+xml,${encodeURIComponent(themed)}`;
  });
}

function previewSvg(pre: HTMLPreElement, source: string, alt = "SVG") {
  const svg = svgPreview(source);
  if (!svg) return;
  const image = new Image();
  image.className = "markdown-svg";
  image.alt = alt;
  const container = alt === "Mermaid" ? document.createElement("div") : image;
  if (container !== image) {
    container.className = "markdown-mermaid";
    container.append(image);
  }
  image.onload = () => {
    pre.hidden = true;
    pre.before(container);
  };
  image.onerror = () => {
    container.remove();
    pre.hidden = false;
  };
  const stop = setSvgSource(image, svg);
  return () => {
    stop();
    image.onload = image.onerror = null;
    container.remove();
    pre.hidden = false;
  };
}

// Keep layout work off the UI thread and discard stale streaming results.
export function previewDiagram(
  pre: HTMLPreElement,
  source: string,
  language?: string,
) {
  const text = source.trim();
  const mermaid = language?.toLowerCase() === "mermaid";
  if (!mermaid) {
    if (language) return previewSvg(pre, source);
    const flow = /^(?:flowchart|graph)[ \t]+(?:TD|TB|BT|RL|LR)\s*[\n;]/i;
    if (!/^sequenceDiagram\s*\n/i.test(text) && !flow.test(text))
      return previewSvg(pre, source);
  }
  if (text.length > 32768 || !/[\n;]\s*\S/.test(text)) return;
  if (/^sequenceDiagram\b/i.test(text) && !/->|-[x)]/.test(text)) return;

  let cleanup: (() => void) | undefined;
  const observer = new IntersectionObserver((entries) => {
    if (!entries.some((entry) => entry.isIntersecting)) return;
    observer.disconnect();
    const worker = new Worker(new URL("./mermaid.worker.ts", import.meta.url), {
      type: "module",
    });
    const timeout = setTimeout(stop, 5000);
    function stop() {
      clearTimeout(timeout);
      worker.terminate();
    }
    cleanup = stop;
    worker.onerror = stop;
    worker.onmessage = ({ data }: MessageEvent<string | null>) => {
      stop();
      if (data) cleanup = previewSvg(pre, data, "Mermaid");
    };
    worker.postMessage(text);
  });
  observer.observe(pre);
  return () => {
    observer.disconnect();
    cleanup?.();
  };
}
