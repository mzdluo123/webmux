import { Marked, type Token, type TokensList } from "marked";
import { m } from "$lib/paraglide/messages.js";
import type { CodeMarkdownState } from "../../contracts/schemas";
import {
  resolveMarkdownReference,
  targetFailure,
  trimAutolinkUrl,
  type MarkdownImage,
  type MarkdownWorkspace,
} from "./markdown-link";
import {
  sanitizeDocumentFragment,
  sanitizeMessageHtml,
} from "./code-markdown-sanitize";
import { previewDiagram, svgPreview } from "./markdown-svg";
import { createSlugger, headingIdPrefix } from "./markdown-slug";

export type MarkdownHeading = { level: number; text: string; slug: string };

const escapeHtml = (value: string) =>
  value.replace(
    /[&<>"']/g,
    (char) =>
      ({
        "&": "&amp;",
        "<": "&lt;",
        ">": "&gt;",
        '"': "&quot;",
        "'": "&#39;",
      })[char]!,
  );
const imageText = (label: string, address: string) =>
  label && address
    ? m.s5_markdown_image_labeled({ label, address })
    : m.s5_markdown_image_plain({ target: label || address });

const createParser = (streaming: boolean) =>
  new Marked({
    gfm: true,
    extensions: [
      {
        name: "standaloneSvg",
        level: "block",
        tokenizer(src) {
          // Keep diagrams together across blank lines inside the SVG.
          const raw = /^ {0,3}<svg(?=[\s>])[\s\S]*?<\/svg>[ \t]*(?:\n|$)/.exec(
            src,
          );
          if (!raw) {
            if (
              streaming &&
              /^ {0,3}<svg[\s>]/.test(src) &&
              !src.includes("</svg>")
            )
              return { type: "code", raw: src, text: src.trim(), lang: "svg" };
            return;
          }
          return {
            type: "code",
            raw: raw[0],
            text: raw[0].trim(),
            lang: "svg",
          };
        },
      },
    ],
    tokenizer: {
      url(src) {
        const cap = this.rules.inline.url.exec(src);
        if (!cap) return undefined;
        if (!cap[1]) return false;
        const trimmed = trimAutolinkUrl(cap[0], cap[1]);
        if (!trimmed) return undefined;
        const href = cap[1] === "www." ? `http://${trimmed}` : trimmed;
        return {
          type: "link",
          raw: trimmed,
          text: trimmed,
          href,
          autolink: true,
          tokens: [{ type: "text", raw: trimmed, text: trimmed }],
        };
      },
    },
  });

const markdownParser = createParser(false);
const streamingParser = createParser(true);
const messageRenderer = new markdownParser.Renderer();
// Chat never fetches referenced images.
messageRenderer.image = ({ href, text }) =>
  `<span class="markdown-image">${escapeHtml(imageText(text, href))}</span>`;

export type MarkdownBlock =
  | { kind: "html"; html: string }
  | { kind: "code"; code: string; language?: string; svg?: string };

const MAX_TOKEN_HTML_CACHE = 256;
const tokenHtmlCache = new Map<string, string>();

function renderCachedRunHtml(
  run: Token[],
  links: TokensList["links"],
  codeLinks: boolean,
  cacheable: boolean,
): string {
  if (!cacheable) {
    const list = Object.assign(run, { links }) as TokensList;
    return sanitizeMessageHtml(
      markdownParser.parser(list, { renderer: messageRenderer }),
      codeLinks,
    );
  }
  const raw = run.length === 1 ? run[0]!.raw : run.map((t) => t.raw).join("");
  const key = `${codeLinks ? "1" : "0"}\0${raw}`;
  const cached = tokenHtmlCache.get(key);
  if (cached !== undefined) {
    tokenHtmlCache.delete(key);
    tokenHtmlCache.set(key, cached);
    return cached;
  }
  const list = Object.assign(run, { links }) as TokensList;
  const html = sanitizeMessageHtml(
    markdownParser.parser(list, { renderer: messageRenderer }),
    codeLinks,
  );
  if (tokenHtmlCache.size >= MAX_TOKEN_HTML_CACHE) {
    const oldest = tokenHtmlCache.keys().next().value;
    if (oldest !== undefined) tokenHtmlCache.delete(oldest);
  }
  tokenHtmlCache.set(key, html);
  return html;
}

// Prose between fenced code blocks is rendered (and sanitized) as before;
// code blocks retain their original text for copying.
// When no reference-link definitions exist, each prose token prior to any raw
// HTML token in a prose run is sanitized and cached independently so streaming
// appends only re-parse and update the trailing block, even when an earlier
// prose segment contains raw HTML.
export function renderMessageBlocks(
  source: string,
  codeLinks: boolean,
  streaming = false,
): MarkdownBlock[] {
  const tokens = (streaming ? streamingParser : markdownParser).lexer(source);
  const noLinkDefs = Object.keys(tokens.links).length === 0;
  const out: MarkdownBlock[] = [];
  let run: Token[] = [];
  let runHasHtml = false;
  const flush = () => {
    if (!run.length) return;
    if (noLinkDefs && !runHasHtml) {
      for (const token of run) {
        if (token.type === "space") continue;
        const html = renderCachedRunHtml(
          [token],
          tokens.links,
          codeLinks,
          true,
        );
        if (html) out.push({ kind: "html", html });
      }
      run = [];
      return;
    }
    if (noLinkDefs) {
      let idx = 0;
      while (idx < run.length && run[idx]!.type !== "html") {
        const token = run[idx]!;
        if (token.type !== "space") {
          const html = renderCachedRunHtml(
            [token],
            tokens.links,
            codeLinks,
            true,
          );
          if (html) out.push({ kind: "html", html });
        }
        idx++;
      }
      const tail = idx > 0 ? run.slice(idx) : run;
      if (tail.length) {
        const html = renderCachedRunHtml(tail, tokens.links, codeLinks, true);
        if (html) out.push({ kind: "html", html });
      }
      run = [];
      runHasHtml = false;
      return;
    }
    out.push({
      kind: "html",
      html: renderCachedRunHtml(run, tokens.links, codeLinks, false),
    });
    run = [];
    runHasHtml = false;
  };
  for (const token of tokens) {
    if (token.type !== "code") {
      if (token.type === "html") runHasHtml = true;
      run.push(token);
      continue;
    }
    flush();
    const language = token.lang?.split(/\s+/)[0];
    const partial =
      streaming &&
      token === tokens.at(-1) &&
      (!language || language.toLowerCase() === "svg") &&
      !/\n {0,3}(?:`{3,}|~{3,})[ \t]*\n*$/.test(token.raw);
    // A closing fence may arrive one character at a time after </svg>.
    const frame = partial
      ? token.text.replace(/(<\/svg>)[ \t]*\n {0,3}(?:`{1,2}|~{1,2})$/, "$1")
      : token.text;
    const svg =
      language?.toLowerCase() === "mermaid"
        ? undefined
        : svgPreview(frame, partial);
    out.push({ kind: "code", code: token.text, language, svg });
  }
  flush();
  return out;
}

// A relative image waiting in its placeholder until it is near the viewport.
export type MarkdownPicture = {
  element: HTMLElement;
  address: string;
  alt: string;
  path: string;
  width: string;
  height: string;
};

function placeholder(image: Element) {
  const span = image.ownerDocument.createElement("span");
  span.className = "markdown-image";
  const alt = image.getAttribute("alt") ?? "";
  const address =
    image.getAttribute("data-md-src") ??
    image.getAttribute("data-md-external") ??
    "";
  span.textContent = imageText(alt, address);
  image.replaceWith(span);
  return { span, alt, address };
}

export function renderMessageCode(
  pre: HTMLPreElement,
  source: string,
  language?: string,
) {
  const code = pre.querySelector("code")!;
  code.textContent = source;
  return enhanceCodeBlock(pre, code, source, language);
}

function enhanceCodeBlock(
  pre: HTMLPreElement,
  code: Element | null,
  source: string,
  language?: string,
) {
  const diagram = previewDiagram(pre, source, language);
  if (diagram || !code || !language) return diagram;

  const plain = code.textContent;
  let active = true;
  void Promise.all([import("./code-language"), import("./code-highlight")])
    .then(async ([{ loadFenceLanguage }, { highlightInto }]) => {
      const support = await loadFenceLanguage(language);
      if (active && support) highlightInto(code, plain, support);
    })
    // Failed grammar loads leave the original text intact.
    .catch(() => undefined);
  return () => {
    active = false;
  };
}

export function renderMarkdownDocument(
  element: HTMLElement,
  source: string,
  base: string,
) {
  const fragment =
    sanitizeDocumentFragment(markdownParser.parse(source, { async: false })) ??
    element.ownerDocument.createDocumentFragment();
  const found: MarkdownPicture[] = [];
  for (const image of fragment.querySelectorAll("img")) {
    const relative = image.getAttribute("data-md-src");
    const { span, alt, address } = placeholder(image);
    if (relative === null) continue;
    const reference = resolveMarkdownReference(base, relative);
    if (reference.kind !== "path") {
      span.textContent = m.s5_markdown_image_error_with_address({
        reason:
          reference.kind === "outside"
            ? m.s5_markdown_image_outside()
            : m.s5_markdown_image_invalid(),
        address,
      });
      continue;
    }
    found.push({
      element: span,
      address,
      alt,
      path: reference.path,
      width: image.getAttribute("width") ?? "",
      height: image.getAttribute("height") ?? "",
    });
  }
  const slug = createSlugger();
  const outline: MarkdownHeading[] = [];
  for (const heading of fragment.querySelectorAll("h1, h2, h3, h4, h5, h6")) {
    const label = heading.textContent ?? "";
    const id = slug(label);
    heading.id = headingIdPrefix + id;
    outline.push({
      level: Number(heading.tagName[1]),
      text: label,
      slug: id,
    });
  }
  element.replaceChildren(fragment);
  const cleanups: (() => void)[] = [];
  for (const pre of element.querySelectorAll("pre")) {
    const code = pre.querySelector(":scope > code");
    const language = /(?:^|\s)language-(\S+)/.exec(code?.className ?? "")?.[1];
    const cleanup = enhanceCodeBlock(pre, code, pre.textContent, language);
    if (cleanup) cleanups.push(cleanup);
  }
  return {
    outline,
    pictures: found,
    cleanup() {
      for (const dispose of cleanups) dispose();
    },
  };
}

const maxImages = 50;
const parallelImages = 2;

export function observeMarkdownPictures(
  list: MarkdownPicture[],
  scroller: HTMLElement,
  source: MarkdownWorkspace,
  onRetryableChange: (retryable: boolean) => void,
) {
  const controller = new AbortController();
  const urls: string[] = [];
  const queue: MarkdownPicture[] = [];
  const busy: MarkdownPicture[] = [];
  let running = 0;
  const pump = () => {
    while (running < parallelImages && queue.length) {
      const picture = queue.shift()!;
      running++;
      void load(picture).finally(() => {
        running--;
        if (!controller.signal.aborted) pump();
      });
    }
  };
  const fail = (picture: MarkdownPicture, reason: string) => {
    picture.element.textContent = m.s5_markdown_image_error_with_address({
      reason,
      address: picture.address,
    });
  };
  const load = async (picture: MarkdownPicture) => {
    picture.element.setAttribute("aria-busy", "true");
    let result: MarkdownImage;
    try {
      result = await source.image(picture.path, controller.signal);
    } catch (error) {
      result = { ok: false, reason: targetFailure("image", error) };
    }
    if (controller.signal.aborted) return;
    picture.element.removeAttribute("aria-busy");
    if (!result.ok) {
      fail(picture, result.reason);
      if (result.retry) {
        busy.push(picture);
        onRetryableChange(true);
      }
      return;
    }
    const url = URL.createObjectURL(result.blob);
    urls.push(url);
    const image = picture.element.ownerDocument.createElement("img");
    image.alt = picture.alt;
    for (const name of ["width", "height"] as const)
      if (/^\d+$/.test(picture[name])) image.setAttribute(name, picture[name]);
    image.src = url;
    picture.element.replaceChildren(image);
    picture.element.dataset.mdOpen = result.path;
    picture.element.setAttribute("role", "link");
    picture.element.setAttribute("tabindex", "0");
    picture.element.title = m.s5_open_in_code_panel({ path: result.path });
  };
  const pictureByElement = new Map<Element, MarkdownPicture>();
  for (const picture of list) pictureByElement.set(picture.element, picture);
  const observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        observer.unobserve(entry.target);
        const picture = pictureByElement.get(entry.target);
        if (picture) queue.push(picture);
      }
      pump();
    },
    { root: scroller, rootMargin: "100% 0px" },
  );
  list.forEach((picture, index) => {
    if (index < maxImages) observer.observe(picture.element);
    else fail(picture, m.s5_too_many_images_skipped());
  });
  return {
    retry: () => {
      onRetryableChange(false);
      queue.push(...busy.splice(0));
      pump();
    },
    cleanup: () => {
      controller.abort();
      observer.disconnect();
      for (const url of urls) URL.revokeObjectURL(url);
      onRetryableChange(false);
      for (const picture of list) {
        picture.element.removeAttribute("aria-busy");
        picture.element.removeAttribute("data-md-open");
        picture.element.removeAttribute("role");
        picture.element.removeAttribute("tabindex");
        picture.element.removeAttribute("title");
        picture.element.textContent = imageText(picture.alt, picture.address);
      }
    },
  };
}

export function measureMarkdownPosition(
  region: HTMLElement | undefined,
  content: HTMLElement | undefined,
  fallback: CodeMarkdownState,
): CodeMarkdownState {
  if (!region || !content || region.clientHeight === 0) return fallback;
  const top = region.getBoundingClientRect().top;
  let last: Element | undefined;
  for (const heading of content.querySelectorAll("h1, h2, h3, h4, h5, h6")) {
    if (heading.getBoundingClientRect().top > top + 1) break;
    last = heading;
  }
  const range = region.scrollHeight - region.clientHeight;
  return last
    ? {
        heading: last.id.slice(headingIdPrefix.length),
        offset: top - last.getBoundingClientRect().top,
      }
    : {
        heading: "",
        offset: range > 0 ? Math.min(1, region.scrollTop / range) : 0,
      };
}

export function placeMarkdownPosition(
  region: HTMLElement | undefined,
  content: HTMLElement | undefined,
  state: CodeMarkdownState,
) {
  if (!region || !content) return;
  if (!state.heading) {
    region.scrollTop =
      state.offset * (region.scrollHeight - region.clientHeight);
    return;
  }
  const heading = content.querySelector(
    `#${CSS.escape(headingIdPrefix + state.heading)}`,
  );
  if (heading)
    region.scrollTop +=
      heading.getBoundingClientRect().top -
      region.getBoundingClientRect().top +
      state.offset;
}
