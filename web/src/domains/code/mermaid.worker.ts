import { renderMermaidSVG } from "beautiful-mermaid";

self.onmessage = ({ data }: MessageEvent<string>) => {
  try {
    const svg = renderMermaidSVG(data, {
      bg: "var(--background)",
      fg: "var(--foreground)",
      accent: "var(--accent)",
      transparent: true,
    });
    // Use system fonts in the isolated image.
    self.postMessage(svg.replace(/@import url\([^)]*\);/g, ""));
  } catch {
    self.postMessage(null);
  }
};
