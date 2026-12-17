import type { PageLoad } from "./$types";
export const load: PageLoad = () => ({
  target: { name: "git", repositoryId: "" },
});
