import type { Snippet } from "svelte";
import type {
  Repository,
  SessionInfo,
  Worktree,
} from "../../contracts/schemas";
import type {
  LaunchEntry,
  LaunchScope,
} from "../../domains/sessions/new-session-defaults";
import type { LaunchConfigsState } from "../../domains/settings/launch-configs";
import type { SplitDirection } from "../../domains/terminal/terminal-layout";

export interface NewSessionDialogProps {
  launchConfigs: LaunchConfigsState;
  defaultCwd: string;
  repositories?: Repository[];
  /** The contextual entry the dialog was opened from, if any. */
  entry?: LaunchEntry;
  /** Narrows the places offered; see LaunchScope. */
  scope?: LaunchScope;
  /** The home page's selected repository; read only. */
  selectedRepositoryId?: string;
  intent?: "session" | "worktree";
  split?: boolean;
  baseUrl?: string | null;
  targetHostId?: string;
  hostHeader?: Snippet;
  oncreated?: (session: SessionInfo, direction: SplitDirection) => void;
  onchange: () => void;
  onworktreecreated: (tree: Worktree) => void;
  onworktreeremoved?: (tree: Worktree) => void;
  onclose: () => void;
}
