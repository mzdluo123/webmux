import {
  hostWorkspaceState,
  changeHostWorkspaceState,
} from "../settings/settings.svelte";
import {
  HomeWorktreesSchema,
  type HomeWorktrees,
} from "../../contracts/schemas";

export const homeWorktrees = {
  get value(): HomeWorktrees {
    return hostWorkspaceState.values.homeWorktrees ?? {};
  },
  save(next: HomeWorktrees) {
    changeHostWorkspaceState({
      homeWorktrees: HomeWorktreesSchema.parse(next),
    });
  },
};
