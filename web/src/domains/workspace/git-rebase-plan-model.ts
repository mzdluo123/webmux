import type {
  GitRebasePlanAction,
  GitRebasePlanCommit,
  GitRebasePlanStep,
} from "../../contracts/schemas";

/** One line of the plan, in the order the commits apply. */
export interface RebasePlanItem {
  commit: GitRebasePlanCommit;
  action: GitRebasePlanAction;
  /** The edited message; null keeps the suggested one. */
  message: string | null;
}

type RebasePlanProblem =
  | "no_target"
  | "blank_message"
  | "all_dropped"
  | "unchanged";

/** What one line of the plan comes to. */
interface RebasePlanLine extends RebasePlanItem {
  /** The commit this one melts into. */
  target?: GitRebasePlanCommit;
  /** Set where a new message applies: the suggested or the edited one. */
  newMessage?: string;
  problem?: RebasePlanProblem;
}

interface RebasePlanReview {
  lines: RebasePlanLine[];
  /** Commits left once the plan ran. */
  resulting: number;
  dropped: number;
  /** Why the plan cannot run, apart from problems of single lines. */
  problem?: RebasePlanProblem;
  /** A commit that is, or may be, on a remote gets a new hash. */
  rewritesPushed: boolean;
  /** Where the branch ends up when the plan changes commits of its upstream. */
  upstreamAfter?: "behind" | "diverged";
  runnable: boolean;
}

const keeps = (action: GitRebasePlanAction) =>
  action === "pick" || action === "reword";

export const melts = (action: GitRebasePlanAction) =>
  action === "squash" || action === "fixup";

export function createRebasePlan(
  commits: readonly GitRebasePlanCommit[],
): RebasePlanItem[] {
  return commits.map((commit) => ({ commit, action: "pick", message: null }));
}

export function sameRebaseRange(
  items: readonly RebasePlanItem[],
  commits: readonly GitRebasePlanCommit[],
): boolean {
  const known = new Set(items.map((item) => item.commit.hash));
  return (
    items.length === commits.length &&
    commits.every((commit) => known.has(commit.hash))
  );
}

export function moveRebaseItem(
  items: readonly RebasePlanItem[],
  hash: string,
  offset: -1 | 1,
): RebasePlanItem[] {
  const next = [...items];
  const from = next.findIndex((item) => item.commit.hash === hash);
  const to = from + offset;
  const moved = next[from];
  const other = next[to];
  if (moved && other) {
    next[from] = other;
    next[to] = moved;
  }
  return next;
}

/** Resolves groups and messages the way the server will and checks them. */
export function reviewRebasePlan(
  items: readonly RebasePlanItem[],
  commits: readonly GitRebasePlanCommit[],
  pushUnknown: boolean,
  upstreamCommits = 0,
): RebasePlanReview {
  const lines: RebasePlanLine[] = items.map((item) => ({ ...item }));
  let leader: RebasePlanLine | undefined;
  let firstChanged = lines.length;
  let leaderIndex = 0;
  const suggested = new Map<RebasePlanLine, string[]>();
  for (const [index, line] of lines.entries()) {
    if (keeps(line.action)) {
      leader = line;
      leaderIndex = index;
      if (line.action === "reword") suggested.set(line, [line.commit.message]);
      if (
        line.action === "reword" ||
        line.commit.hash !== commits[index]?.hash
      ) {
        firstChanged = Math.min(firstChanged, index);
      }
    } else if (line.action === "drop") {
      firstChanged = Math.min(firstChanged, index);
    } else if (!leader) {
      line.problem = "no_target";
    } else {
      line.target = leader.commit;
      firstChanged = Math.min(firstChanged, leaderIndex);
      if (line.action === "squash") {
        const parts = suggested.get(leader) ?? [leader.commit.message];
        suggested.set(leader, [...parts, line.commit.message]);
      }
    }
  }
  for (const [line, parts] of suggested) {
    line.newMessage = line.message ?? parts.filter(Boolean).join("\n\n");
    if (!line.newMessage.trim()) line.problem = "blank_message";
  }

  const resulting = lines.filter((line) => keeps(line.action)).length;
  const problem =
    lines.length > 0 && lines.every((line) => line.action === "drop")
      ? "all_dropped"
      : firstChanged === lines.length
        ? "unchanged"
        : undefined;
  const changed = lines.slice(firstChanged);
  const held = new Set(
    commits.slice(0, upstreamCommits).map((commit) => commit.hash),
  );
  let upstreamAfter: RebasePlanReview["upstreamAfter"];
  if (changed.some((line) => held.has(line.commit.hash)))
    upstreamAfter = changed.every((line) => line.action === "drop")
      ? "behind"
      : "diverged";
  return {
    lines,
    resulting,
    dropped: lines.filter((line) => line.action === "drop").length,
    problem,
    rewritesPushed:
      changed.length > 0 &&
      (pushUnknown || changed.some((line) => line.commit.pushed)),
    upstreamAfter,
    runnable:
      lines.length > 0 && !problem && lines.every((line) => !line.problem),
  };
}

export function rebasePlanSteps(review: RebasePlanReview): GitRebasePlanStep[] {
  return review.lines.map((line) => ({
    oid: line.commit.hash,
    action: line.action,
    ...(line.newMessage === undefined ? {} : { message: line.newMessage }),
  }));
}
