import { SvelteMap } from "svelte/reactivity";
import { mergePickerCatalog } from "../../domains/terminal/tern-picker";
import type { TernFrame } from "./tern-transport.svelte";

export type Props = Record<string, unknown>;
const kinds = new Set([
  "col",
  "row",
  "text",
  "rows",
  "ansi",
  "md",
  "code",
  "diff",
  "card",
  "section",
  "rule",
  "spacer",
  "badge",
  "kbd",
  "icon",
  "spinner",
  "shimmer",
  "elapsed",
  "rate",
  "progress",
  "list",
  "item",
  "tabs",
  "menu",
  "editor",
  "input",
  "button",
  "status",
  "seg",
  "overlay",
  "toast",
  "picker",
  "chart",
  "tool",
  "checklist",
  "agent",
  "effort",
  "image",
  "meter",
  "shell",
  "kv",
  "prefs",
  "math",
  "media",
  "web",
  "attachment",
  "table",
  "tree",
  "json",
  "buttons",
  "doc",
  "el",
]);

export function record(value: unknown): value is Props {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function fields(value: unknown): Props {
  return record(value) ? value : {};
}

export function entries(value: unknown): Props[] {
  return Array.isArray(value) ? value.filter(record) : [];
}

export function label(value: unknown): string {
  if (typeof value === "string") return value;
  if (typeof value === "number") return String(value);
  return entries(value)
    .map((span) => (typeof span.t === "string" ? span.t : ""))
    .join("");
}

function boundary(text: string, offset: number) {
  return (
    Number.isSafeInteger(offset) &&
    offset >= 0 &&
    offset <= text.length &&
    !(
      offset > 0 &&
      /[\uD800-\uDBFF]/.test(text.charAt(offset - 1)) &&
      /[\uDC00-\uDFFF]/.test(text.charAt(offset))
    )
  );
}

// Instances, not wire ids, are the keys: a delete/add pair may reuse an id
// for an unrelated button. Keep props shallow; set replaces whole fields.
export class TernNode {
  readonly id: string;
  readonly kind: string;
  props = $state.raw<Props>({});
  children = $state<TernNode[]>([]);
  parent: TernNode | undefined;
  ageBase = $state(performance.now());
  folded = $state<boolean>();
  settled = $state(false);

  wake() {
    this.settled = false;
    for (let node = this.parent; node; node = node.parent) node.settled = false;
  }

  constructor(id: string, kind: string, props: Props, parent?: TernNode) {
    this.id = id;
    this.kind = kind;
    if (kind === "picker" && (props.itemsAdd || props.itemsDel)) {
      props = { ...props };
      mergePickerCatalog(props);
    }
    this.props = props;
    this.parent = parent;
  }

  patch(props: Props) {
    const next = { ...this.props, ...props };
    for (const field of Object.keys(props)) {
      if (props[field] === null) delete next[field];
    }
    if (
      Object.hasOwn(props, "age") ||
      (this.kind === "agent" && typeof fields(props.stats).age === "number")
    )
      this.ageBase = performance.now();
    if (Object.hasOwn(props, "collapsed")) this.folded = undefined;
    if (this.kind === "picker") mergePickerCatalog(next);
    this.props = next;
  }

  get collapsed() {
    return this.folded ?? this.props.collapsed === true;
  }
}

function depth(node: TernNode, excluded?: TernNode) {
  let n: TernNode | undefined = node;
  let count = 0;
  while (n) {
    if (n === excluded) return Infinity;
    n = n.parent;
    count++;
  }
  return count;
}

function fits(node: TernNode, level: number): boolean {
  return level <= 64 && node.children.every((child) => fits(child, level + 1));
}

export class TernDocument {
  readonly id: string;
  readonly screen: boolean;
  readonly flow: boolean;
  readonly open: Props;
  readonly sheets = new SvelteMap<string, string>();
  scroll = $state.raw<{ node: TernNode; direction: string }>();
  readonly listen: boolean;
  readonly nodes = new SvelteMap<string, TernNode>();
  // A new focus operation can target the same editor after a task. Retain
  // its identity independently of later scroll-only reveals.
  focus = $state.raw<{ node: TernNode } | null>(null);
  reveal = $state.raw<{ node: TernNode; block: ScrollLogicalPosition }>();
  suspended = $state(false);
  closed = $state(false);
  pending: number | undefined;

  constructor(id: string, open: Props) {
    this.id = id;
    this.screen = open.mode === "screen";
    this.open = open;
    this.flow = open.mode === "flow";
    this.listen = open.listen !== false;
    this.nodes.set(id, new TernNode(id, "col", {}));
  }

  private remove(node: TernNode) {
    for (const child of node.children) this.remove(child);
    if (this.focus?.node === node) this.focus = null;
    if (this.reveal?.node === node) this.reveal = undefined;
    if (this.scroll?.node === node) this.scroll = undefined;
    this.nodes.delete(node.id);
  }

  private add(
    value: unknown,
    parent: TernNode,
    level: number,
  ): TernNode | undefined {
    if (!record(value) || level > 64 || this.nodes.size >= 200_000) return;
    const { id, k, p, c } = value;
    if (
      typeof id !== "string" ||
      !id ||
      this.nodes.has(id) ||
      typeof k !== "string" ||
      !kinds.has(k)
    )
      return;
    if ((p != null && !record(p)) || (c != null && !Array.isArray(c))) return;
    const node = new TernNode(id, k, fields(p), parent);
    this.nodes.set(id, node);
    if (Array.isArray(c)) {
      for (const raw of c) {
        const child = this.add(raw, node, level + 1);
        if (!child) {
          this.remove(node);
          return;
        }
        node.children.push(child);
      }
    }
    return node;
  }

  private apply(op: unknown) {
    if (!Array.isArray(op)) return;
    const [verb, id, a, b, c] = op as unknown[];
    if (verb === "resume" || verb === "suspend") {
      this.suspended = verb === "suspend";
      return;
    }
    if (verb === "focus" && id === null) {
      this.focus = null;
      return;
    }
    if (typeof id !== "string") return;
    const node = this.nodes.get(id);
    if (verb === "move" || verb === "add") {
      const parent = typeof a === "string" && this.nodes.get(a);
      if (
        !parent ||
        (parent.id === this.id && !["main", "dock", "layer"].includes(id))
      )
        return;
      const before =
        b === null
          ? parent.children.length
          : parent.children.findIndex((item) => item.id === b);
      if (before < 0 || id === b) return;
      parent.wake();
      if (verb === "add") {
        if (!record(c) || c.id !== id) return;
        const child = this.add(c, parent, depth(parent));
        if (child) parent.children.splice(before, 0, child);
      } else if (node?.parent && fits(node, depth(parent, node))) {
        node.wake();
        const old = node.parent.children;
        const index = old.indexOf(node);
        old.splice(index, 1);
        parent.children.splice(
          old === parent.children && index < before ? before - 1 : before,
          0,
          node,
        );
        node.parent = parent;
      }
      return;
    }
    if (!node) return;
    if (verb === "settle") {
      node.settled = true;
      return;
    }
    node.wake();
    switch (verb) {
      case "scroll":
        if (typeof a === "string") this.scroll = { node, direction: a };
        break;
      case "del":
        if (node.parent) {
          const list = node.parent.children;
          list.splice(list.indexOf(node), 1);
          this.remove(node);
        }
        break;
      case "set":
        if (record(a)) node.patch(a);
        break;
      case "text":
        if (typeof b === "string" && (a === "append" || a === "replace")) {
          node.patch({ text: a === "append" ? label(node.props.text) + b : b });
        }
        break;
      case "splice": {
        const text = label(node.props.text);
        if (
          typeof a === "number" &&
          typeof b === "number" &&
          b >= 0 &&
          typeof c === "string" &&
          boundary(text, a) &&
          boundary(text, a + b)
        ) {
          node.patch({ text: text.slice(0, a) + c + text.slice(a + b) });
        }
        break;
      }
      case "focus":
        this.reveal = { node, block: "nearest" };
        this.focus = this.reveal;
        break;
      case "reveal":
        this.reveal = {
          node,
          block: a === "start" || a === "end" ? a : "nearest",
        };
        break;
    }
  }

  close() {
    this.closed = true;
    this.suspended = false;
    this.pending = undefined;
    this.focus = null;
    this.reveal = undefined;
    this.scroll = undefined;
    for (const id of ["dock", "layer"]) this.apply(["del", id]);
  }

  update(body: Props) {
    if (
      this.closed ||
      !Array.isArray(body.ops) ||
      typeof body.s !== "number" ||
      !Number.isSafeInteger(body.s)
    )
      return;
    for (const op of body.ops) this.apply(op);
    if (this.listen && !body.acked) this.pending = body.s;
  }
}

export class TernPane {
  readonly surfaces = new SvelteMap<string, TernDocument>();
  readonly blobs = new SvelteMap<string, string>();
  history = $state.raw<TernDocument[]>([]);
  frame = $state.raw<TernFrame>();

  get current() {
    let inline: TernDocument | undefined;
    let flow: TernDocument | undefined;
    for (const surface of this.surfaces.values()) {
      if (surface.suspended) continue;
      if (surface.screen) return surface;
      if (surface.flow) flow = surface;
      else inline = surface;
    }
    if (inline && !inline.closed) return inline;
    if (flow && !flow.closed) return flow;
    return inline ?? flow;
  }

  receive(frame: TernFrame) {
    if (frame.kind === "snapshot" || !frame.messages.length) {
      this.surfaces.clear();
      this.history = [];
      this.blobs.clear();
    }
    for (const { verb, body } of frame.messages) {
      if (verb === "clear") {
        this.history = [];
        continue;
      }
      if (verb === "b") {
        if (body.data === null) this.blobs.delete(body.id);
        else this.blobs.set(body.id, body.data);
        continue;
      }
      if (verb === "s") {
        const sheets = this.surfaces.get(body.sf)?.sheets;
        if (body.css) sheets?.set(body.name, body.css);
        else sheets?.delete(body.name);
        continue;
      }
      const id = verb === "f" ? body.sf : body.id;
      if (!id || typeof id !== "string") continue;
      const surface = this.surfaces.get(id);
      if (verb === "o") {
        const next = new TernDocument(id, body);
        for (const previous of this.surfaces.values()) {
          if (previous.flow && next.flow) {
            previous.close();
            this.history = [...this.history, previous].slice(
              -(body.history ?? 32),
            );
          } else if (
            previous.flow !== next.flow ||
            (next.screen && !previous.screen)
          )
            continue;
          this.surfaces.delete(previous.id);
        }
        this.surfaces.set(id, next);
      } else if (verb === "x" && surface) {
        if (surface.screen || body.keep === false) this.surfaces.delete(id);
        else surface.close();
      } else if (verb === "f") surface?.update(body);
    }
    this.frame = frame;
  }
}
