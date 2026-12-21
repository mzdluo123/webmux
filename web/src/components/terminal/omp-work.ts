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
      (s) => s.props.role === "omp.tool.bash.output",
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

type Group = { first: TernNode; steps: TernNode[]; answered: boolean };

// Only group adjacent work. A reply, approval, error or any other transcript
// content ends the run; never tuck an outstanding decision into a disclosure.
function step(child: TernNode) {
  if (child.kind === "tool")
    return (
      child.props.status !== "ask" &&
      child.props.status !== "error" &&
      child.props.status !== "failed"
    );
  if (child.props.role === "omp.tool.read" && child.kind === "col") return true;
  return (
    child.props.role === "omp.assistant" &&
    !child.props.interrupted &&
    child.children.length > 0 &&
    child.children.every((part) => workRole(part.props.role) === "thinking")
  );
}

export function groupSteps(node: TernNode) {
  const result: Group[] = [];
  let run: Group | undefined;
  for (const child of node.children) {
    if (child.props.hidden || child.props.folded) continue;
    const assistant =
      child.props.role === "omp.assistant" && !child.props.interrupted;
    if (assistant && !child.children.length) continue;
    if (!step(child)) {
      if (run)
        run.answered =
          assistant && child.children.some((part) => part.kind === "md");
      run = undefined;
      result.push({ first: child, steps: [], answered: false });
    } else if (run) {
      run.steps.push(child);
    } else {
      run = { first: child, steps: [child], answered: false };
      result.push(run);
    }
  }
  return result;
}
