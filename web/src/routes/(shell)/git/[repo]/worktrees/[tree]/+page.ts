import type { PageLoad } from "./$types";
export const load: PageLoad = ({ params }) => ({
  target: { name: "git", repositoryId: params.repo, worktreeId: params.tree },
});
