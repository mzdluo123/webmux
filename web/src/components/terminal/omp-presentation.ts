import {
  fields,
  type TernNode,
} from "../../hooks/terminal/tern-document.svelte";

// Roles decorate standard Tern elements. Keep agent-specific layout and
// duplicate controls out of the kind dispatcher and frame model.
function dock(node: TernNode) {
  while (node.id !== "dock" && node.parent) node = node.parent;
  return node.id === "dock" ? node : undefined;
}

function findColumn(
  node: TernNode,
  matches: (role: unknown) => boolean,
): TernNode | undefined {
  if (node.kind !== "col" || node.props.hidden || node.props.folded) return;
  if (node.props.actions) {
    const actions = fields(node.props.actions);
    if (actions.click || actions.dblclick) return;
  }
  const role = node.props.role;
  if (matches(role)) return node;
  if (role === "omp.queue" || composer(role)) return;
  for (const child of node.children) {
    const found = findColumn(child, matches);
    if (found) return found;
  }
}

// The queue and composer occupy different dock slots. Bring the queue into
// the editor card only while both are visible, without moving the wire nodes.
export function attachedQueue(node: TernNode) {
  const role = node.props.role;
  if (role !== "omp.queue" && !composer(role)) return;
  const root = dock(node);
  if (!root) return;
  const editor = findColumn(root, composer);
  if (!editor || (node !== editor && role !== "omp.queue")) return;
  const queue = findColumn(root, (value) => value === "omp.queue");
  if (
    (node === editor || node === queue) &&
    queue?.children.some((item) => !item.props.hidden && !item.props.folded)
  )
    return queue;
}

function hasStop(node: TernNode, bar: boolean): boolean {
  const p = node.props;
  if (p.hidden || p.folded || p.disabled) return false;
  if (
    (bar
      ? p.role === "omp.composer.stop" &&
        node.parent?.props.role === "omp.composer.bar"
      : p.role === "omp.working.stop") &&
    fields(p.actions).click === "interrupt"
  )
    return true;
  return node.children.some((child) => hasStop(child, bar));
}

// Prefer Stop in Send's slot. A standalone Stop outside the toolbar remains
// a fallback for older surfaces; never displace a real Send or Skip action.
export function duplicateStop(node: TernNode) {
  const role = node.props.role;
  if (
    (role !== "omp.working.stop" && role !== "omp.composer.stop") ||
    fields(node.props.actions).click !== "interrupt"
  )
    return false;
  const root = dock(node);
  if (!root) return false;
  if (role === "omp.working.stop") return hasStop(root, true);
  return (
    (node.parent?.props.role !== "omp.composer.bar" || !hasStop(root, true)) &&
    hasStop(root, false)
  );
}

export function elementRole(role: unknown) {
  switch (role) {
    case "omp.working.stop":
    case "omp.composer.stop":
      return "stop";
    case "omp.turn.usage":
      return "usage";
    case "omp.compact":
      return "transcript";
    case "omp.approval.choice":
      return "approval";
    case "omp.working":
      return "working";
    case "omp.actions":
      return "actions";
    default:
      return undefined;
  }
}

export function gitApp(role: unknown) {
  return role === "omp.app.git" || role === "omp.app.git-narrow";
}

// The PTY column count and the pane's available CSS width can differ.
export function flowLayout(node: TernNode) {
  const role = node.props.role;
  if (node.id === "main" && gitApp(node.children[0]?.props.role))
    return "flex h-full";
  if (gitApp(role))
    return "grid h-full grid-rows-[minmax(0,1fr)_auto] @4xl:grid-cols-[minmax(0,1fr)_clamp(18rem,30%,25rem)] @4xl:grid-rows-1";
  switch (role) {
    case "omp.composer.bar":
      return "flex gap-1 @md:gap-2";
    case "omp.composer.model":
      return "flex gap-1";
    case "omp.app.git.main":
      return "flex h-full gap-2 p-2 @4xl:p-3";
    case "omp.app.git.side":
      return "flex gap-3 p-3";
    case "omp.app.git.where":
      return "grid grid-cols-[minmax(0,1fr)_auto_auto] gap-2";
    case "omp.context.summary":
      return "grid gap-1 @lg:grid-cols-[auto_1fr] @lg:gap-4";
    case "omp.usage.stats":
      return "surface-inset grid grid-cols-2 gap-y-4 py-3 @2xl:grid-cols-4";
    case "omp.usage.window":
      return "grid min-h-7 grid-cols-[minmax(0,1fr)_minmax(3rem,1.3fr)_auto] gap-x-3 @2xl:grid-cols-[minmax(0,1fr)_minmax(6rem,1.3fr)_5rem_7rem]";
    case "omp.usage.provider":
      return "grid gap-2 border-t py-2 @2xl:grid-cols-[minmax(0,1fr)_minmax(0,3fr)] @2xl:gap-4";
  }
}

function composer(role: unknown) {
  return (
    role === "omp.editor" ||
    (typeof role === "string" && role.startsWith("omp.editor."))
  );
}

export function elementClasses(node: TernNode) {
  const { props: p, kind: k } = node;
  const { role } = p;
  const parent = node.parent?.props.role;
  return [
    (gitApp(role) ||
      (node.id === "main" && gitApp(node.children[0]?.props.role))) &&
      "h-full min-h-0",
    role === "omp.app.git.main" && "@container min-h-0",
    role === "omp.app.git.diff" && "min-h-0 flex-1",
    role === "omp.app.git.side" &&
      "max-h-[38cqh] min-h-0 border-t bg-rail @4xl:max-h-full @4xl:border-t-0 @4xl:border-l",
    role === "omp.app.git.avatar" &&
      "grid size-8 shrink-0 place-items-center rounded-full bg-muted text-sm font-semibold",
    role === "omp.app.git.where" && "grow basis-64",
    role === "omp.app.git.path" && "truncate text-xs @lg:text-sm",
    role === "omp.app.git.stat" && "text-xs tabular-nums",
    role === "omp.app.git.author" && "text-xs",
    role === "omp.app.git.tools" && "min-w-0 @max-xl:w-full",
    role === "omp.context.room" && "@lg:text-right",
    role === "omp.usage.stat" &&
      "px-3 even:border-l @2xl:not-first:border-l @2xl:px-4",
    role === "omp.usage.stat.value" &&
      "text-xl font-semibold tracking-tight tabular-nums",
    (role === "omp.usage.stat.label" ||
      role === "omp.usage.stat.sub" ||
      role === "omp.usage.provider.meta" ||
      role === "omp.usage.section.meta" ||
      role === "omp.usage.activity.foot" ||
      role === "omp.context.room") &&
      "text-xs text-muted-foreground",
    (role === "omp.usage.section.title" ||
      role === "omp.usage.provider.name") &&
      "font-semibold",
    role === "omp.usage.reset" &&
      "col-span-full text-xs text-muted-foreground @2xl:col-span-1",
    role === "omp.usage.amount" && "col-span-2",
    role === "omp.usage.pct" && "text-right text-xs tabular-nums",
    role === "omp.context.used" && "text-base tabular-nums",
    parent === "omp.usage.head" &&
      k === "row" &&
      "text-xs text-muted-foreground @max-lg:order-last @max-lg:w-full",
    k === "spacer" && !!p.grow && "grow",
    k === "chart" && p.kind === "spark" && "min-w-0 flex-1",
    k === "text" &&
      !role &&
      node.parent?.parent?.props.role === "omp.context" &&
      "mt-2 text-xs text-muted-foreground",
    node.parent?.props.role === "omp.working" &&
      role !== "omp.working.label" &&
      !p.grow &&
      "shrink-0",
    node.parent?.props.role === "omp.working" &&
      k === "spinner" &&
      "flex items-center text-success",
    composer(role) &&
      node.children.some(
        (child) =>
          child.props.role === "omp.composer.context" &&
          !child.props.hidden &&
          !child.props.folded,
      ) &&
      "pt-8",
    role === "omp.composer.context" &&
      "absolute inset-x-5 -top-8 h-9 text-xs text-muted-foreground tabular-nums hover:text-foreground focus-within:text-foreground",
    role === "omp.composer.extras" && "@container min-w-0",
    role === "omp.composer.fact" && "truncate",
    role === "omp.composer.usage" && "shrink-0 tabular-nums",
    // Reserve room for the timer and label before the checklist wraps.
    role === "omp.hud.status" && "grow basis-64",
    role === "omp.working.label" && "line-clamp-1 font-medium text-foreground",
    role === "omp.queue.edit" && "ml-auto shrink-0",
    role === "omp.composer.stop" && "shrink-0",
    role === "omp.usage" && "text-xs text-muted-foreground tabular-nums",
    (role === "omp.composer.send" || role === "omp.composer.stop") && "ml-auto",
    role === "omp.ask.legend" && "text-base font-semibold",
    role === "omp.autocomplete" && "order-first",
  ];
}

export function flowClasses(role: unknown) {
  return [
    composer(role) &&
      "relative @container rounded-lg border bg-card px-2 pt-3 pb-2 sm:px-3",
    role === "omp.composer.line" && "px-2",
    role === "omp.queue.item" && "items-center text-muted-foreground",
    // Match the editor's first line even when the draft wraps.
    role === "omp.composer.mode" && "min-h-6",
    role === "omp.composer.model" &&
      "min-h-(--control-sm) items-center rounded-full border px-2.5 font-medium text-foreground hover:bg-hover any-pointer-coarse:min-h-(--control-touch-compact)",
    role === "omp.approval" &&
      "rounded-lg border border-warning/50 bg-card p-3",
    role === "omp.approval.term" && "rounded-md bg-muted p-3",
    role === "omp.approval.bar" && "font-semibold",
    role === "omp.composer.bar" && "text-xs text-muted-foreground",
    role === "omp.user.tools" &&
      "justify-end text-xs text-muted-foreground tabular-nums",
    role === "omp.usage.body" && "tabular-nums",
    role === "omp.app.git.head" && "border-t pt-3",
    role === "omp.welcome.tip" && "border-t pt-3 text-sm",
    role === "omp.ask.card" && "rounded-lg border bg-card p-4",
    (role === "omp.working" || role === "omp.run.foot") &&
      "text-xs text-muted-foreground",
    role === "omp.run.foot" && "mt-1 tabular-nums",
    role === "omp.run" && "gap-y-1",
  ];
}

export function textClasses(role: unknown) {
  return [
    role === "omp.welcome.wordmark" && "text-2xl font-semibold tracking-tight",
    role === "omp.picker.title" && "text-base font-semibold",
    (role === "omp.welcome.tip-text" || role === "omp.welcome.version") &&
      "text-muted-foreground",
    (role === "omp.approval.shell" || role === "omp.approval.ps1") &&
      "font-mono",
  ];
}
