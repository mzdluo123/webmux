import { SvelteMap } from "svelte/reactivity";
interface Node {
  id: string;
  kind: string;
  props: Record<string, unknown>;
  parent?: Node | undefined;
  children: readonly Node[];
}

function closest(node: Node | undefined, tag: string) {
  while (node && (node.kind !== "el" || node.props.tag !== tag))
    node = node.parent;
  return node;
}

export function control(node: Node) {
  const { tag, type } = node.props;
  return node.kind === "el" &&
    tag === "input" &&
    (type === "checkbox" || type === "radio")
    ? type
    : undefined;
}

export function firstControl(node: Node): Node | undefined {
  if (control(node)) return node;
  if (node.props.hidden || node.props.folded) return;
  for (const child of node.children) {
    const first = firstControl(child);
    if (first) return first;
  }
}

const labels = new WeakMap<Node, string>();
let serial = 0;
export function labelId(node: Node) {
  const owner = closest(node, "label");
  if (!owner) return;
  let id = labels.get(owner);
  if (!id) labels.set(owner, (id = `tern-label-${++serial}`));
  return id;
}

// A patch to an unrelated field must not reset an optimistic flip. The
// program takes control back only when its last drawn checked bit changes.
class Flip {
  original: boolean;
  checked = $state(false);
  constructor(checked: boolean) {
    this.original = this.checked = checked;
  }
}
const flips = new WeakMap<Node, Record<string, Flip>>();
function state(node: Node) {
  const parent = node.parent ?? node;
  let children = flips.get(parent);
  if (!children) flips.set(parent, (children = {}));
  const key =
    typeof node.props.key === "string"
      ? `key:${node.props.key}`
      : `id:${node.id}`;
  return (children[key] ??= new Flip(node.props.checked === true));
}

export function isChecked(node: Node) {
  const flip = state(node);
  return flip.original === (node.props.checked === true)
    ? flip.checked
    : node.props.checked === true;
}

function group(node: Node, nodes: Iterable<Node>, reset: boolean) {
  if (node.props.type !== "radio" || !node.props.name) return;
  const form = closest(node, "form");
  for (const sibling of nodes) {
    if (
      sibling === node ||
      control(sibling) !== "radio" ||
      sibling.props.name !== node.props.name ||
      closest(sibling, "form") !== form
    )
      continue;
    const other = state(sibling);
    other.original = sibling.props.checked === true;
    other.checked = reset && other.original;
  }
}

export function syncControl(node: Node, nodes: Iterable<Node>) {
  const flip = state(node);
  const checked = node.props.checked === true;
  if (flip.original === checked) return;
  flip.original = flip.checked = checked;
  if (checked) group(node, nodes, true);
}

function value(node: Node) {
  return typeof node.props.value === "string" ? node.props.value : "on";
}

export function toggleControl(node: Node, nodes: Iterable<Node>) {
  if (node.props.disabled || (control(node) === "radio" && isChecked(node)))
    return;
  const flip = state(node);
  flip.checked = !isChecked(node);
  group(node, nodes, false);
  const name = node.props.name;
  return {
    ev: "change",
    checked: flip.checked,
    value: value(node),
    ...(typeof name === "string" && name ? { name } : {}),
  };
}

export function formValues(node: Node) {
  const form = closest(node, "form");
  if (!form) return {};
  const groups = new SvelteMap<string, Node[]>();
  function collect(parent: Node) {
    for (const child of parent.children) {
      const { name, disabled, tag } = child.props;
      if (child.kind === "el" && (tag === "form" || tag === "hr")) continue;
      if (control(child)) {
        if (typeof name !== "string" || !name || disabled) continue;
        const group = groups.get(name);
        if (group) group.push(child);
        else groups.set(name, [child]);
      } else collect(child);
    }
  }
  collect(form);
  const values: Record<string, string | string[] | boolean | null> =
    Object.create(null);
  for (const [name, members] of groups) {
    if (members.some((item) => item.props.type === "radio")) {
      const selected = members.find(
        (item) => item.props.type === "radio" && isChecked(item),
      );
      values[name] = selected ? value(selected) : null;
    } else
      values[name] =
        members.length === 1
          ? isChecked(members[0]!)
          : members.filter(isChecked).map(value);
  }
  return { values };
}
