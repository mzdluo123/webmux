import {
  fields,
  label,
  type Props,
  type TernDocument,
  type TernNode,
} from "../../hooks/terminal/tern-document.svelte";
import { copyText } from "../../platform/clipboard";

export interface TernView {
  readonly blobs: ReadonlyMap<string, string>;
  readonly sessionId: string | undefined;
  readonly current: TernDocument | undefined;
  readonly active: boolean;
  readonly writable: boolean;
  readonly claimable: boolean;
  readonly focus: TernDocument["focus"] | undefined;
  /** Takes control of an observed session and moves typing here. */
  claim(): void;
  focusTerminal(): void;
  restoreFocus(
    event?: Event,
    trigger?: HTMLElement | null,
    popup?: HTMLElement | null,
  ): void;
  escape(): void;
  send(node: TernNode, event: Props): boolean;
}

export function gesture(view: TernView, node: TernNode, double = false) {
  const p = node.props;
  if (!view.writable || p.disabled) return;
  const actions = fields(p.actions);
  let action = label(double ? actions.dblclick : actions.click);
  if (!action && node.kind === "item") action = double ? "activate" : "select";
  if (!action && node.kind === "button" && !double) action = "click";
  if (!action || ["open", "zoom", "annotate"].includes(action)) return;
  if (action === "copy") {
    void copyText(label(p.text ?? p.spans));
    return;
  }
  if (action === "toggle") return fold(view, node);
  if (action === "select" || action === "activate") {
    const target =
      node.kind === "item" && node.parent?.kind === "list" ? node.parent : node;
    view.send(node, { ev: action, id: target.id, item: node.id });
  } else {
    const split = action.indexOf("=");
    view.send(
      node,
      split < 0
        ? { ev: "action", act: action }
        : {
            ev: "action",
            act: action.slice(0, split),
            value: action.slice(split + 1),
          },
    );
  }
  view.focusTerminal();
}

export function fold(view: TernView, node: TernNode) {
  const collapsed = !node.collapsed;
  const key = node.props.key;
  if (view.send(node, { ev: "toggle", collapsed, ...(key ? { key } : {}) })) {
    node.folded = collapsed;
  }
}

export function tone(value: unknown) {
  switch (value) {
    case "done":
    case "ok":
    case "ins":
    case "success":
      return "text-success";
    case "warn":
    case "warning":
    case "pending":
    case "ask":
      return "text-warning";
    case "failed":
    case "error":
    case "del":
    case "danger":
      return "text-destructive";
    case "accent":
    case "running":
      return "text-primary";
    case "info":
      return "text-info";
    case "dim":
    case "muted":
      return "text-muted-foreground";
    default:
      return "";
  }
}
