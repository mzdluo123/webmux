import { renderMermaidSVG } from "beautiful-mermaid";

// ELK must use its in-process adapter inside this dedicated layout worker.
// beautiful-mermaid deletes and restores globalThis.self to select it, but
// browsers inherit a read-only self accessor. Mark this realm as a host for
// ELK's typeof document check and let the library restore self locally.
Object.defineProperties(globalThis, {
  document: { value: null },
  self: { value: globalThis, writable: true },
});

self.onmessage = ({ data }: MessageEvent<string>) => {
  try {
    const svg = renderMermaidSVG(data, {
      bg: "var(--background)",
      fg: "var(--foreground)",
      accent: "var(--accent)",
      transparent: true,
      padding: 12,
      nodeSpacing: 16,
      layerSpacing: 28,
    });
    // Use system fonts in the isolated image.
    self.postMessage(svg.replace(/@import url\([^)]*\);/g, ""));
  } catch {
    self.postMessage(null);
  }
};
