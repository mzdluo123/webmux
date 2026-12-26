import {
  fields,
  type TernNode,
} from "../../hooks/terminal/tern-document.svelte";

export function workRole(role: unknown) {
  switch (role) {
    case "omp.user":
      return "user";
    case "omp.welcome":
      return "welcome";
    case "omp.thinking":
    case "omp.thinking.live":
      return "thinking";
    default:
      return undefined;
  }
}

export function hasUserTools(node: TernNode) {
  return node.children.some((child) => child.props.role === "omp.user.tools");
}

// Approval previews show the proposed command only. During execution the
// surrounding run can supply its own ANSI output and live clock.
export function shellContext(node: TernNode) {
  const parent = node.parent;
  return {
    approval: parent?.props.role === "omp.approval.cmd",
    output: parent?.children.some(
      (s) =>
        !s.props.hidden &&
        !s.props.folded &&
        (s.props.role === "omp.tool.bash.output" ||
          s.props.role === "omp.jobs.out"),
    ),
    time: parent?.children.some(
      (s) =>
        s.props.role === "omp.run.foot" &&
        s.children.some((child) => child.kind === "elapsed"),
    ),
  };
}

// A nested run can already provide the command, status and clock. Suppress
// only those fields represented in the visible preview.
export function runDetails(node: TernNode) {
  const run = node.children.find(
    (child) => child.props.role === "omp.run" && !child.props.hidden,
  );
  const foot = run?.children.find(
    (child) => child.props.role === "omp.run.foot" && !child.props.hidden,
  );
  const shell = (run ?? node).children.find(
    (child) => child.kind === "shell" && !child.props.hidden,
  );
  const elapsed =
    shell && fields(fields(shell.props.presentation).timeline).elapsedNs;
  return {
    command: !!(run || shell),
    state: foot?.children.some(
      (child) => child.props.role === "omp.run.state" && !child.props.hidden,
    ),
    time:
      foot?.children.some(
        (child) => child.kind === "elapsed" && !child.props.hidden,
      ) ||
      (typeof elapsed === "number" && elapsed > 0),
  };
}

type Step = {
  node: TernNode;
  thoughts: TernNode[];
  notes: TernNode[];
  took: number;
  added: number;
  removed: number;
};

type Group = {
  first: TernNode;
  steps: Step[];
  working: boolean;
  took: number;
  added: number;
  removed: number;
  answer?: TernNode[];
  shots: TernNode[];
};

function part(node: TernNode) {
  const { chatPart, role } = node.props;
  if (chatPart != null) return chatPart;
  if (role === "omp.assistant") return "reply";
  if (workRole(role) === "thinking") return "thought";
  if (role === "omp.tool.spotlight") return "note";
  if (typeof role === "string" && role.startsWith("omp.notice."))
    return "notice";
  return undefined;
}

function diff(node: TernNode, step: Step) {
  if (Array.isArray(node.props.meta)) {
    for (const entry of node.props.meta) {
      if (typeof entry !== "string") continue;
      for (const match of entry.matchAll(/(?:^|\s)([+−-])(\d+)(?=\s|$)/g)) {
        if (match[1] === "+") step.added += Number(match[2]);
        else step.removed += Number(match[2]);
      }
    }
  }
  for (const child of node.children) diff(child, step);
}

// Work folding is local to the transcript. It never changes the host's
// disclosure state or sends a toggle for a tool preview.
export function groupSteps(node: TernNode) {
  const result: Group[] = [];
  let run: Group | undefined;
  function start(first: TernNode): Group {
    const group = {
      first,
      steps: [],
      working: false,
      took: 0,
      added: 0,
      removed: 0,
      shots: [],
    };
    result.push(group);
    return group;
  }
  for (const child of node.children) {
    if (child.props.hidden || child.props.folded) continue;
    const { role, status, at } = child.props;
    const kind = part(child);
    const reply = kind === "reply" && !child.props.interrupted;
    const parts = reply
      ? child.children.filter((p) => !p.props.hidden && !p.props.folded)
      : [];
    if (reply && !parts.length) continue;
    if (child.kind === "toast") {
      start(child);
      continue;
    }
    if (run && reply && parts.every((p) => p.props.role === "omp.reads")) {
      run.shots.push(...parts);
      continue;
    }
    const last = run?.steps.at(-1);
    if (last && (kind === "note" || kind === "notice")) {
      last.notes.push(child);
      continue;
    }
    const tool =
      child.kind === "tool" ||
      (child.kind === "card" &&
        typeof role === "string" &&
        role.startsWith("omp.tool.")) ||
      (child.kind === "col" && role === "omp.tool.read");
    let count = 0;
    for (const p of parts) {
      if (part(p) !== "thought") break;
      count++;
    }
    const answer = reply && count < parts.length;
    const streaming =
      answer &&
      (child.props.stream === true ||
        parts.some((p) => p.props.stream === true));
    if (
      run &&
      answer &&
      typeof at === "number" &&
      typeof run.first.props.at === "number"
    )
      run.took = Math.max(run.took, at - run.first.props.at);
    const split = answer && count > 0 && !!run;
    if ((tool && status !== "ask") || (count && !answer) || split) {
      run ??= start(child);
      const thoughts = parts.slice(0, count);
      let took = 0;
      if (tool && typeof child.props.took === "number") took = child.props.took;
      for (const thought of thoughts) {
        if (typeof thought.props.took === "number") took += thought.props.took;
      }
      const step: Step = {
        node: child,
        thoughts,
        notes: [],
        took,
        added: 0,
        removed: 0,
      };
      if (tool) diff(child, step);
      if (last?.thoughts.length && count) {
        last.thoughts.push(...thoughts);
        last.took += took;
      } else run.steps.push(step);
      run.added += step.added;
      run.removed += step.removed;
      run.took =
        !answer &&
        typeof at === "number" &&
        typeof run.first.props.at === "number"
          ? Math.max(run.took, at - run.first.props.at + took)
          : run.took + took;
      run.working =
        status !== "cancelled" && status !== "error" && status !== "failed";
      if (!answer) continue;
    }
    if (run) {
      run.working = run.working && streaming;
      run = undefined;
    }
    const block = start(child);
    if (split) block.answer = parts.slice(count);
  }
  return result;
}
