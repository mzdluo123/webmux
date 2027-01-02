import { describe, expect, test } from "vite-plus/test";
import type { GitRebasePlanCommit } from "../src/contracts/schemas";
import {
  createRebasePlan,
  moveRebaseItem,
  rebasePlanSteps,
  reviewRebasePlan,
  sameRebaseRange,
  type RebasePlanItem,
} from "../src/domains/workspace/git-rebase-plan-model";

const commit = (hash: string, pushed = false): GitRebasePlanCommit => ({
  hash,
  subject: hash,
  message: `${hash}\n\nbody of ${hash}`,
  authorName: "Demo",
  authorEmail: "demo@example.invalid",
  authoredAt: "2026-11-19T00:00:00Z",
  pushed,
  empty: false,
  signed: false,
  messageLossy: false,
});
const commits = [commit("a", true), commit("b"), commit("c"), commit("d")];

function plan(
  ...lines: [string, RebasePlanItem["action"], string?][]
): RebasePlanItem[] {
  return lines.map(([hash, action, message]) => ({
    commit: commits.find((item) => item.hash === hash)!,
    action,
    message: message ?? null,
  }));
}
const review = (items: RebasePlanItem[], pushUnknown = false) =>
  reviewRebasePlan(items, commits, pushUnknown);

describe("interactive rebase plan", () => {
  test("a fresh plan changes nothing and cannot run", () => {
    expect(review(createRebasePlan(commits))).toMatchObject({
      problem: "unchanged",
      runnable: false,
      rewritesPushed: false,
      resulting: 4,
    });
  });

  test("suggests the combined message without the fixup's and follows a move", () => {
    const items = plan(
      ["a", "pick"],
      ["b", "squash"],
      ["c", "fixup"],
      ["d", "pick"],
    );
    expect(rebasePlanSteps(review(items))).toEqual([
      { oid: "a", action: "pick", message: "a\n\nbody of a\n\nb\n\nbody of b" },
      { oid: "b", action: "squash" },
      { oid: "c", action: "fixup" },
      { oid: "d", action: "pick" },
    ]);
    const moved = moveRebaseItem(moveRebaseItem(items, "d", -1), "d", -1);
    expect(rebasePlanSteps(review(moved))).toEqual([
      { oid: "a", action: "pick" },
      { oid: "d", action: "pick", message: "d\n\nbody of d\n\nb\n\nbody of b" },
      { oid: "b", action: "squash" },
      { oid: "c", action: "fixup" },
    ]);
  });

  test("an edited message stays, and is sent only where the plan uses it", () => {
    const reworded = plan(
      ["a", "pick"],
      ["b", "reword", "mine"],
      ["c", "pick"],
      ["d", "pick"],
    );
    expect(rebasePlanSteps(review(reworded))[1]).toEqual({
      oid: "b",
      action: "reword",
      message: "mine",
    });
    const dropped = reworded.map((item) =>
      item.commit.hash === "b" ? { ...item, action: "drop" as const } : item,
    );
    expect(rebasePlanSteps(review(dropped))[1]).toEqual({
      oid: "b",
      action: "drop",
    });
  });

  test("names what keeps a plan from running", () => {
    const orphan = review(
      plan(["a", "drop"], ["b", "fixup"], ["c", "pick"], ["d", "pick"]),
    );
    expect(orphan.lines[1]?.problem).toBe("no_target");
    expect(orphan.runnable).toBe(false);
    const blank = review(
      plan(["a", "reword", " \n"], ["b", "pick"], ["c", "pick"], ["d", "pick"]),
    );
    expect(blank.lines[0]?.problem).toBe("blank_message");
    expect(blank.runnable).toBe(false);
    const dropped = review(
      plan(["a", "drop"], ["b", "drop"], ["c", "drop"], ["d", "drop"]),
    );
    expect(dropped).toMatchObject({ problem: "all_dropped", runnable: false });
  });

  test("asks about pushed commits only when one of them is rewritten", () => {
    const later = plan(
      ["a", "pick"],
      ["c", "pick"],
      ["b", "pick"],
      ["d", "pick"],
    );
    expect(review(later)).toMatchObject({
      runnable: true,
      rewritesPushed: false,
    });
    expect(review(later, true).rewritesPushed).toBe(true);
    const melted = plan(
      ["a", "pick"],
      ["b", "fixup"],
      ["c", "pick"],
      ["d", "pick"],
    );
    expect(review(melted).rewritesPushed).toBe(true);
  });

  test("tells a branch that falls behind its upstream from one that diverges", () => {
    const after = (
      upstreamCommits: number,
      ...lines: Parameters<typeof plan>
    ) =>
      reviewRebasePlan(plan(...lines), commits, false, upstreamCommits)
        .upstreamAfter;
    const dropNewest: Parameters<typeof plan> = [
      ["a", "pick"],
      ["b", "pick"],
      ["c", "drop"],
      ["d", "drop"],
    ];
    expect(after(4, ...dropNewest)).toBe("behind");
    expect(after(3, ...dropNewest)).toBe("behind");
    expect(after(2, ...dropNewest)).toBeUndefined();
    expect(after(0, ...dropNewest)).toBeUndefined();
    const dropEarlier: Parameters<typeof plan> = [
      ["a", "pick"],
      ["b", "drop"],
      ["c", "pick"],
      ["d", "drop"],
    ];
    expect(after(2, ...dropEarlier)).toBe("diverged");
    expect(
      after(4, ["a", "pick"], ["b", "pick"], ["d", "drop"], ["c", "fixup"]),
    ).toBe("diverged");
    expect(
      after(4, ["a", "pick"], ["b", "pick"], ["c", "pick"], ["d", "reword"]),
    ).toBe("diverged");
  });

  test("keeps edits only for the same set of commits", () => {
    const items = createRebasePlan(commits);
    expect(sameRebaseRange(items, [...commits].reverse())).toBe(true);
    expect(sameRebaseRange(items, commits.slice(1))).toBe(false);
    expect(sameRebaseRange(items, [...commits.slice(1), commit("e")])).toBe(
      false,
    );
  });
});
