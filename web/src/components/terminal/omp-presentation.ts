import {
  fields,
  type TernNode,
} from "../../hooks/terminal/tern-document.svelte";

// Roles decorate standard Tern elements. Keep agent-specific layout and
// duplicate controls out of the kind dispatcher and frame model.
function hasStop(item: TernNode): boolean {
  const props = item.props;
  if (props.hidden || props.folded || props.disabled) return false;
  return (
    (props.role === "omp.working.stop" &&
      fields(props.actions).click === "interrupt") ||
    item.children.some(hasStop)
  );
}

// omp can expose the same interrupt in both the working row and composer.
// Keep the composer fallback when the working row is absent or folded.
export function duplicateStop(node: TernNode) {
  if (
    node.props.role !== "omp.composer.stop" ||
    fields(node.props.actions).click !== "interrupt"
  )
    return false;
  let root = node;
  while (root.id !== "dock" && root.parent) root = root.parent;
  return root.id === "dock" && hasStop(root);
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

export function elementClasses(node: TernNode) {
  const { props: p, kind: k } = node;
  const { role } = p;
  return [
    node.parent?.props.role === "omp.working" &&
      role !== "omp.working.label" &&
      !p.grow &&
      "shrink-0",
    node.parent?.props.role === "omp.working" &&
      k === "spinner" &&
      "flex items-center text-success",
    role === "omp.hud.status" && "flex-1",
    role === "omp.working.label" && "text-sm font-medium",
    role === "omp.usage" && "text-xs text-muted-foreground tabular-nums",
    (role === "omp.composer.send" || role === "omp.composer.stop") && "ml-auto",
    role === "omp.ask.legend" && "text-base font-semibold",
    role === "omp.autocomplete" && "order-first",
  ];
}

export function flowClasses(role: unknown) {
  return [
    role === "omp.editor" && "rounded-lg border bg-card p-3",
    role === "omp.approval" &&
      "rounded-lg border border-warning/50 bg-card p-3",
    role === "omp.approval.term" && "rounded-md bg-muted p-3",
    role === "omp.approval.bar" && "font-semibold",
    role === "omp.composer.bar" && "text-xs text-muted-foreground",
    role === "omp.user.tools" &&
      "min-h-9 justify-end pr-10 text-xs text-muted-foreground",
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

export function imageLabel(node: TernNode) {
  return node.props.role === "omp.welcome.logo"
    ? undefined
    : (node.props.alt ?? node.props.builtin);
}
