import { observeDarkTheme } from "./code-pierre";

// Decode only as an image: SVG scripts and external resources are disabled,
// and diagram IDs, styles and <use> references stay local to the image.
export function previewSvg(pre: HTMLPreElement, source: string) {
  const text = source.trim();
  if (!text.endsWith("</svg>") || /\p{Surrogate}/u.test(text)) return;
  const opening = /^(?:<\?xml\s[^?]*\?>\s*)?<svg(?=[\s>])[^>]*>/.exec(text);
  if (!opening) return;
  const svg = /\sxmlns\s*=/.test(opening[0])
    ? text
    : text.replace("<svg", '<svg xmlns="http://www.w3.org/2000/svg"');
  const image = new Image();
  image.className = "markdown-svg";
  image.alt = "SVG";
  image.onload = () => {
    pre.hidden = true;
    pre.before(image);
  };
  image.onerror = () => {
    image.remove();
    pre.hidden = false;
  };
  const stop = observeDarkTheme(() => {
    const theme = getComputedStyle(document.documentElement);
    const color = (name: string) => theme.getPropertyValue(`--${name}`);
    const defaults = `<style>:where(:root) {
      color: ${color("foreground")}; --foreground: currentColor;
      --background: ${color("background")}; --surface: ${color("card")};
      --muted: ${color("muted-foreground")}; --accent: ${color("primary")};
      --border: ${color("border")};
    } :where(text:not([fill])) { fill: currentColor }</style>`;
    const themed = svg.slice(0, -6) + defaults + "</svg>";
    image.src = `data:image/svg+xml,${encodeURIComponent(themed)}`;
  });
  return () => {
    stop();
    image.onload = image.onerror = null;
    image.remove();
    pre.hidden = false;
  };
}
