import { render } from "katex";
import "katex/dist/katex.min.css";

// Use KaTeX's DOM builder rather than parsing terminal output as HTML.
export function typeset(
  element: HTMLElement,
  source: string,
  displayMode: boolean,
) {
  const tex = displayMode
    ? source
        .split(/\r?\n/)
        .filter((line) => line.trim())
        .join("\n")
    : source.replace(/\r?\n/g, " ");
  try {
    render(tex, element, {
      displayMode,
      trust: false,
      maxSize: 100,
      maxExpand: 1000,
      strict: "ignore",
    });
  } catch (error) {
    const code = document.createElement("code");
    code.className = "math-err";
    code.title = error instanceof Error ? error.message : String(error);
    code.textContent = source;
    element.replaceChildren(code);
  }
}
