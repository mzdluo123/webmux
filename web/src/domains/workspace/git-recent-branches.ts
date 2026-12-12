import { z } from "zod";
import { store, stored } from "../../platform/storage";

const STORAGE_KEY = "gitWorkbenchRecentBranches";
const MAX_REPOSITORIES = 32;
const MAX_BRANCHES = 6;
const RecentBranchesSchema = z.record(
  z.string(),
  z.array(z.string()).max(MAX_BRANCHES),
);

function readHistory(): Record<string, string[]> {
  const raw = stored(STORAGE_KEY);
  if (!raw) return {};
  try {
    return RecentBranchesSchema.safeParse(JSON.parse(raw)).data ?? {};
  } catch {
    return {};
  }
}

/** Record the observed HEAD, never a preview that the user might cancel. */
export function recentGitBranches(
  repositoryId: string,
  checkedOutBranch: string | null,
): string[] {
  if (!repositoryId) return [];
  const history = readHistory();
  const previous = Object.hasOwn(history, repositoryId)
    ? history[repositoryId]!
    : [];
  if (!checkedOutBranch || previous[0] === checkedOutBranch) return previous;

  const next = [
    checkedOutBranch,
    ...previous.filter((b) => b !== checkedOutBranch),
  ];
  if (next.length > MAX_BRANCHES) next.pop();
  delete history[repositoryId];
  const entries = Object.entries(history).slice(1 - MAX_REPOSITORIES);
  entries.push([repositoryId, next]);
  store(STORAGE_KEY, JSON.stringify(Object.fromEntries(entries)));
  return next;
}
