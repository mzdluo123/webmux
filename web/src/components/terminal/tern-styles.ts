// A TSP sheet is terminal output, not a trusted web stylesheet. Build empty
// rules and set individual declarations through CSSOM. Never install the
// source text (even temporarily) or concatenate it into an HTML style tag.
const properties = new Set(
  `
  display box-sizing position top right bottom left inset z-index float clear
  width height min-width max-width min-height max-height aspect-ratio overflow overflow-x overflow-y
  visibility contain content-visibility flex flex-direction flex-flow flex-wrap flex-grow flex-shrink flex-basis order
  align-items align-content align-self justify-content justify-items justify-self place-items place-content place-self
  gap row-gap column-gap grid grid-template grid-template-areas grid-template-columns grid-template-rows
  grid-column grid-row grid-area grid-auto-columns grid-auto-rows grid-auto-flow grid-column-start grid-column-end grid-row-start grid-row-end
  color color-scheme opacity background background-color background-image background-position background-size background-repeat background-origin background-clip
  object-fit object-position image-rendering border border-radius border-style border-width border-color border-collapse border-spacing
  outline outline-offset outline-width outline-style outline-color box-shadow transform transform-origin transform-box transform-style
  translate rotate scale perspective perspective-origin filter backdrop-filter clip-path mask mask-image mask-position mask-size mask-repeat
  font font-family font-size font-weight font-style font-stretch font-variation-settings font-optical-sizing font-variant-caps font-variant-numeric
  line-height letter-spacing word-spacing writing-mode direction text-align text-decoration text-decoration-line text-decoration-style text-decoration-color
  text-decoration-skip-ink text-shadow text-overflow text-indent text-transform text-wrap white-space overflow-wrap word-break vertical-align
  list-style list-style-position list-style-type list-style-image content cursor pointer-events user-select caret-color accent-color
  transition transition-property transition-timing-function transition-duration transition-delay
  animation animation-name animation-duration animation-timing-function animation-delay animation-iteration-count animation-direction animation-fill-mode animation-play-state
  table-layout caption-side empty-cells tab-size resize scrollbar-width scrollbar-color scroll-behavior scroll-margin scroll-padding
  -webkit-line-clamp -webkit-text-stroke -webkit-text-stroke-width -webkit-text-stroke-color -webkit-user-select
`
    .trim()
    .split(/\s+/),
);
for (const side of [
  "",
  "-top",
  "-right",
  "-bottom",
  "-left",
  "-inline",
  "-block",
  "-inline-start",
  "-inline-end",
  "-block-start",
  "-block-end",
]) {
  properties.add(`padding${side}`);
  properties.add(`margin${side}`);
  for (const part of ["", "-style", "-width", "-color"])
    properties.add(`border${side}${part}`);
}
for (const corner of ["top-left", "top-right", "bottom-left", "bottom-right"])
  properties.add(`border-${corner}-radius`);

const functions = new Set(
  `var calc min max clamp rgb rgba hsl hsla oklab oklch color-mix light-dark
  linear-gradient repeating-linear-gradient radial-gradient repeating-radial-gradient conic-gradient repeating-conic-gradient
  matrix matrix3d translate translatex translatey translatez translate3d scale scalex scaley scalez scale3d rotate rotatex rotatey rotatez rotate3d
  skew skewx skewy perspective blur brightness contrast grayscale invert opacity saturate sepia hue-rotate drop-shadow
  inset circle ellipse polygon repeat minmax fit-content cubic-bezier steps linear`.split(
    /\s+/,
  ),
);
const pseudos = new Set(
  `hover active focus focus-visible focus-within first-child last-child only-child first-of-type last-of-type
  nth-child nth-last-child nth-of-type nth-last-of-type root empty not is where has before after marker placeholder selection spelling-error -webkit-scrollbar`.split(
    /\s+/,
  ),
);

// Host utilities (e.g. .fixed), and application data attributes, must never
// become active merely because a program chose that spelling for an el.
export function attribute(name: string) {
  return name.startsWith("data-") &&
    !/^data-(?:id|role|tone|mark|href|scope|chat-part|composer-part|live)$/.test(
      name,
    )
    ? `data-tern-attr-${name.slice(5)}`
    : name;
}

function selectors(source: string, scope: string, nested: boolean) {
  // Restrict the alphabet before splitting: no escapes, CSS comments,
  // namespace selectors, quotes containing comma/parentheses or hidden '&'.
  if (
    !/^[\w.*#:[\]()=~|^$+>,'" &\t\r\n-]+$/.test(source) ||
    source.includes("||") ||
    /["']/.test(source.replace(/"[\w. -]*"|'[\w. -]*'/g, ""))
  )
    return;
  let depth = 0;
  let start = 0;
  let result = "";
  for (let i = 0; i <= source.length; ++i) {
    const c = source[i];
    if (c === "(") depth++;
    if (c === ")" && --depth < 0) return;
    if (i !== source.length && (depth || c !== ",")) continue;
    let part = source.slice(start, i).trim();
    start = i + 1;
    if (
      !part ||
      (!nested && /^[>+]/.test(part)) ||
      part.slice(nested ? 1 : 0).includes("&")
    )
      return;
    if (nested && !part.startsWith("&")) part = `& ${part}`;
    let valid = true;
    const mapped = part.replace(
      /\[([^\][]*)\]|(::?)([\w-]+)|\.([\w-]+)/g,
      (
        all: string,
        attr: string,
        colon: string,
        pseudo: string,
        name: string,
      ) => {
        if (attr !== undefined) {
          if (
            !/^[\w-]+(?:\s*[~|^$*]?=\s*(?:"[\w. -]*"|'[\w. -]*'|[\w-]+)(?:\s+[is])?)?$/.test(
              attr,
            )
          )
            valid = false;
          return `[${attr.replace(/^[\w-]+/, attribute)}]`;
        }
        if (colon) {
          if (pseudo === "checked" || pseudo === "disabled")
            return `[${pseudo}]`;
          if (!pseudos.has(pseudo)) valid = false;
          return all;
        }
        if (name === "sf") return "[data-tern-kind]";
        if (name === "sf-act") return "[data-tern-action]";
        if (/^sf-doc-(text|hls|margin|note)$/.test(name))
          return `[data-tern-doc="${name.slice(7)}"]`;
        if (/^sf-[a-z]+$/.test(name))
          return `[data-tern-kind="${name.slice(3)}"]`;
        return name.startsWith("sf-") ? all : `[data-tern-class~="${name}"]`;
      },
    );
    if (!valid || /[~](?!=)/.test(part)) return;
    result += `${result ? "," : ""}${nested ? "" : scope}${mapped}`;
  }
  if (!depth) return result;
}

function declaration(
  style: CSSStyleDeclaration,
  source: string,
  animations: Map<string, string>,
) {
  const colon = source.indexOf(":");
  const name = source.slice(0, colon).trim();
  const custom = /^--[\w-]+$/.test(name);
  if (colon < 1 || (!custom && !properties.has(name)))
    return "unknown property";
  const raw = source.slice(colon + 1).trim();
  const bare = raw.replace(/!\s*important$/i, "").trim();
  const value = bare.replace(/[\t\n\r]/g, " ");
  // Disallow escapes even in variables, and permit only functions which
  // cannot load a resource. Namespace variables on both sides of var().
  if (
    !value ||
    /[\\{};@!]/.test(value) ||
    (/[^\x20-\x7e]/.test(value) && name !== "content")
  )
    return "unsupported value";
  for (const match of value.matchAll(/(?<![\w-])([\w-]+)\(/g)) {
    if (!functions.has(match[1]!.toLowerCase()))
      return `unsupported function ${match[1]}`;
  }
  if (
    name === "position" &&
    !/^(static|relative|absolute|sticky|initial|unset)$/i.test(value)
  )
    return "unsupported position";
  if (name === "content" && !/^(?:none|normal|"[^"]*"|'[^']*')$/.test(value))
    return "unsupported content";
  let safe = value.replace(/--([\w-]+)/g, "--tsp-$1");
  if (name === "animation" || name === "animation-name") {
    safe = safe.replace(/[\w-]+/g, (token) => animations.get(token) ?? token);
  }
  const property = custom ? `--tsp-${name.slice(2)}` : name;
  if (!CSS.supports(property, safe)) return "invalid value";
  style.setProperty(property, safe, raw === bare ? "" : "important");
  return;
}

type Rules = CSSStyleSheet | CSSGroupingRule | CSSStyleRule;

export function surfaceSheet(css: string, scope: string, sheetId: number) {
  const sheet = new CSSStyleSheet();
  const root = `[data-tern-styles="${CSS.escape(scope)}"]`;
  const prefix = `:where(${root} [data-tern-region]:not(${root} [data-tern-surface] *)) `;
  const animations = new Map<string, string>();
  for (const match of css.matchAll(/@(?:-webkit-)?keyframes\s+([\w-]+)/g)) {
    animations.set(match[1]!, `tern-${scope}-${sheetId}-${animations.size}`);
  }
  const errors: string[] = [];
  let line = 1;
  let lineStart = 0;
  let offset = 0;
  function error(at: number, message: string) {
    if (errors.length >= 32) return;
    for (; offset < at; offset++)
      if (css[offset] === "\n") {
        line++;
        lineStart = offset + 1;
      }
    errors.push(`${line}:${at - lineStart + 1}: ${message}`);
  }
  function rule(parent: Rules, header: string, at: number, nested: boolean) {
    let selector: string | undefined;
    if (header.startsWith("@")) {
      if (/^@font-face\s*$/.test(header)) return;
      const frames = /^@(?:-webkit-)?keyframes\s+([\w-]+)$/.exec(header);
      if (frames && !nested && animations.has(frames[1]!))
        selector = `@keyframes ${animations.get(frames[1]!)}`;
      else if (
        /^@media\s+(?:(?:only|screen|all|and)\s+)*\((?:max-(?:width|height):\s*[\d.]+px|prefers-(?:reduced-motion|contrast|color-scheme):\s*(?:reduce|more|no-preference|light|dark))\)(?:\s+and\s+\([\w: .-]+\))*$/.test(
          header,
        )
      )
        selector = header;
      else if (!nested && /^@layer(?:\s+[\w.-]+)?$/.test(header))
        selector =
          header === "@layer"
            ? header
            : `@layer tern-${scope}.${header.slice(6).trim()}`;
      else {
        error(at, "unsupported at-rule");
        return;
      }
    } else selector = selectors(header, prefix, nested);
    if (!selector) {
      error(at, "unsupported selector");
      return;
    }
    try {
      const index = parent.insertRule(`${selector}{}`, parent.cssRules.length);
      return parent.cssRules[index];
    } catch (e) {
      if (!(e instanceof DOMException)) throw e;
      error(at, "invalid rule");
      return;
    }
  }
  type Block = {
    rules?: Rules;
    style?: CSSStyleDeclaration;
    frames?: CSSKeyframesRule;
    nested?: boolean;
  };
  const stack: Block[] = [{ rules: sheet }];
  let start = 0;
  let skip = 0;
  // Comments are whitespace, not token glue. Leave offsets intact for diagnostics.
  const input = css.replace(/\/\*[\s\S]*?(?:\*\/|$)/g, (comment) =>
    " ".repeat(comment.length),
  );
  for (const token of input.matchAll(/"[^"\n]*"|'[^'\n]*'|[{};]/g)) {
    if (token[0].length > 1) continue;
    const delimiter = token[0];
    const raw = input.slice(start, token.index);
    const source = raw.trim();
    const at = start + raw.length - raw.trimStart().length;
    start = token.index + 1;
    if (skip) {
      if (delimiter === "{") skip++;
      else if (delimiter === "}") skip--;
      continue;
    }
    const parent = stack[stack.length - 1]!;
    if (delimiter === "{") {
      let child: Block | undefined;
      if (stack.length > 32) error(at, "nesting limit exceeded");
      else if (
        parent.frames &&
        /^(?:(?:from|to|[\d.]+%)\s*,\s*)*(?:from|to|[\d.]+%)$/.test(source)
      ) {
        const frames = parent.frames;
        const before = frames.cssRules.length;
        frames.appendRule(`${source}{}`);
        const frame = frames.cssRules[before];
        if (frame instanceof CSSKeyframeRule) child = { style: frame.style };
        else error(at, "invalid keyframe");
      } else if (parent.rules) {
        const result = rule(parent.rules, source, at, !!parent.nested);
        if (result instanceof CSSStyleRule)
          child = { rules: result, style: result.style, nested: true };
        else if (result instanceof CSSKeyframesRule) child = { frames: result };
        else if (result instanceof CSSGroupingRule)
          child = { rules: result, nested: !!parent.nested };
      } else error(at, "unexpected rule");
      if (child) stack.push(child);
      else skip++;
    } else {
      if (source) {
        const issue = parent.style
          ? declaration(parent.style, source, animations)
          : source.startsWith("@")
            ? "unsupported at-rule"
            : "unexpected declaration";
        if (issue) error(at, issue);
      }
      if (delimiter === "}") {
        if (stack.length > 1) stack.pop();
        else error(at, "unexpected }");
      }
    }
  }
  if (skip || stack.length > 1 || input.slice(start).trim())
    error(start, "incomplete rule");
  return { sheet, msg: errors.join("; ") };
}
