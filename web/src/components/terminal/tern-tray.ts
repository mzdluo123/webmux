import {
  entries,
  fields,
  label,
  type TernDocument,
  type TernNode,
} from "../../hooks/terminal/tern-document.svelte";

export interface TrayRow {
  key: string;
  kind: "job" | "agent" | "done";
  status: "running" | "queued" | "failed" | "done" | "stopped";
  name: string;
  summary: string;
  time?: TernNode;
  count: number;
  canOpen: boolean;
  canStop: boolean;
  canRetry: boolean;
}

type Target = { node: TernNode; act: string; value?: string };
export interface TrayTask extends TrayRow {
  source: TernNode;
  open?: Target;
  stop?: Target;
  retry?: Target;
}

function visible(node: TernNode) {
  return !node.props.hidden && !node.props.folded;
}

function child(parent: TernNode | undefined, role: string) {
  return parent?.children.find(
    (node) => node.props.role === role && visible(node),
  );
}

function text(node?: TernNode): string {
  if (!node) return "";
  return (
    label(node.props.text ?? node.props.spans) ||
    node.children.filter(visible).map(text).filter(Boolean).join(" ")
  );
}

function enabled(node: TernNode) {
  for (let n: TernNode | undefined = node; n; n = n.parent) {
    if (n.props.disabled || n.props.readonly || !visible(n)) return false;
  }
  return true;
}

function button(
  acts: TernNode | undefined,
  act: string,
  value: string,
): Target | undefined {
  const node = acts?.children.find(
    (n) =>
      n.kind === "button" &&
      fields(n.props.actions).click === `${act}=${value}` &&
      enabled(n),
  );
  if (node) return { node, act, value };
}

function task(source: TernNode, tray?: TernNode): TrayTask | undefined {
  const { role, status, ref, item } = source.props;
  const hud = role === "omp.hud.job";
  const receipt = role === "omp.fleet.receipt";
  if (
    typeof ref !== "string" ||
    !ref ||
    (status !== "failed" &&
      status !== "done" &&
      status !== "running" &&
      status !== "queued" &&
      status !== "stopped")
  )
    return;
  const prefix = hud
    ? "omp.hud.job"
    : receipt
      ? "omp.fleet.receipt"
      : "omp.tray";
  const acts = child(source, `${prefix}.acts`);
  const head = hud ? source : child(source, `${prefix}.head`);
  const thread = button(acts, "tray.thread", ref);
  const kind =
    hud ||
    (receipt &&
      acts?.children.some(
        (n) => fields(n.props.actions).click === `tray.thread=${ref}`,
      ))
      ? "job"
      : receipt
        ? "agent"
        : item;
  if (kind !== "agent" && kind !== "job" && kind !== "done") return;
  const active = status === "running" || status === "queued";
  // Job cards open the live jobs sheet; the thread action only reveals
  // the originating tool. A finished receipt may only offer that thread.
  let open =
    tray && kind === "job"
      ? undefined
      : (thread ?? button(acts, "tray.open", ref));
  let stop: Target | undefined;
  const retry =
    status === "failed" ? button(acts, "tray.retry", ref) : undefined;
  if (tray && enabled(source)) {
    if (kind !== "done" || source.props.look !== false)
      open ??= {
        node: tray,
        act: kind === "done" ? "tray.peek" : "tray.open",
        value: ref,
      };
    if (active && kind !== "done")
      stop = { node: tray, act: "tray.stop", value: ref };
  } else if (hud) {
    const actions = fields(source.props.actions);
    if (actions.click !== `jobs.open=${ref}`) return;
    if (enabled(source)) {
      open = { node: source, act: "jobs.open", value: ref };
      if (
        active &&
        entries(actions.menu).some(
          (a) => a.id === `jobs.cancel=${ref}` && !a.disabled && !a.hidden,
        )
      )
        stop = { node: source, act: "jobs.cancel", value: ref };
    }
  }
  const summary = hud
    ? child(source, "omp.hud.job.tail")
    : receipt
      ? child(source, "omp.fleet.receipt.line")
      : (child(source, "omp.tray.why") ??
        child(source, "omp.tray.doing") ??
        child(source, "omp.tray.glance") ??
        child(source, "omp.tray.out"));
  return {
    key: `${kind}:${ref}`,
    kind,
    status,
    source,
    name: text(child(head, `${prefix}.name`)) || ref,
    summary: text(summary),
    time: child(head, receipt ? "omp.fleet.receipt.meta" : `${prefix}.time`),
    count:
      kind === "done" && typeof source.props.count === "number"
        ? source.props.count
        : 1,
    open,
    stop,
    retry,
    canOpen: !!open,
    canStop: !!stop,
    canRetry: !!retry,
  };
}

// Project only the documented containers. In particular, a minimized console
// can also be an omp.hud.job; its own show/kill controls stay in the dock.
export function projectTray(surface: TernDocument) {
  const tasks = new Map<string, TrayTask>();
  const moved = new Set<TernNode>();
  let peek: TernNode | undefined;
  let checklist: TernNode | undefined;
  let context: TernNode | undefined;
  let usage: TernNode | undefined;
  function visit(node: TernNode, dock: boolean) {
    if (!visible(node)) return;
    const role = node.props.role;
    if (!dock && role === "omp.fleet.receipt") {
      const row = task(node);
      if (row) {
        tasks.set(row.key, row);
        moved.add(node);
      }
      return;
    }
    // Only project native dock widgets, never checklists in the transcript.
    if (dock && role === "omp.hud.activity") {
      const plan = child(node, "omp.hud.todo");
      if (plan?.kind === "checklist" && !checklist) {
        checklist = plan;
        moved.add(plan);
      }
    }
    if (dock && role === "omp.composer.context" && node.kind === "meter")
      context = node;
    if (dock && role === "omp.composer.usage" && label(node.props.text))
      usage = node;
    if (dock && (role === "omp.tray" || role === "omp.hud.jobs")) {
      for (const part of node.children) {
        if (!visible(part)) continue;
        if (part.props.role === "omp.tray.peek") {
          peek = part;
          moved.add(part);
          continue;
        }
        if (
          part.props.role === "omp.hud.job.more" &&
          fields(part.props.actions).click === "jobs.open"
        ) {
          const key = `more:${part.id}`;
          tasks.set(key, {
            key,
            source: part,
            status: "running",
            kind: "job",
            name: text(part),
            summary: "",
            count: 0,
            canStop: false,
            canRetry: false,
            canOpen: enabled(part),
            open: { node: part, act: "jobs.open" },
          });
          moved.add(part);
          continue;
        }
        if (
          part.props.role !== "omp.tray.card" &&
          part.props.role !== "omp.hud.job"
        )
          continue;
        const row = task(part, role === "omp.tray" ? node : undefined);
        if (!row) continue;
        tasks.set(row.key, row);
        moved.add(part);
      }
    } else if (
      node.id === "main" ||
      node.id === "dock" ||
      role === "omp.activity" ||
      role === "omp.status-block" ||
      role === "omp.compact" ||
      (dock && (node.kind === "col" || role === "omp.composer.bar"))
    ) {
      for (const part of node.children) visit(part, dock);
    } else return;
    if (
      node.children.some((part) => moved.has(part)) &&
      node.children.every((part) => !visible(part) || moved.has(part))
    )
      moved.add(node);
  }
  const main = surface.nodes.get("main");
  const dock = surface.nodes.get("dock");
  if (main) visit(main, false);
  if (dock && !surface.closed) visit(dock, true);
  return { tasks, moved, peek, checklist, context, usage };
}
