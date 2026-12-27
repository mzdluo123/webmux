import { m } from "$lib/paraglide/messages.js";
import {
  api,
  APIError,
  hostApi,
  parseArgs,
  store,
  stored,
} from "../../platform/api";
import {
  visibleLaunchConfigs,
  type LaunchConfigsState,
} from "../settings/launch-configs";
import type { WorktreePreset } from "./worktree-preset";
import {
  buildCreateSessionRequest,
  type ChosenLaunchConfig,
  type SessionBuildFields,
} from "./new-session-request";
import {
  CreateSessionFailureSchema,
  CreateSessionRequestSchema,
  CreateSessionResultSchema,
  CreateWorktreeRequestSchema,
  NoContentSchema,
  WorktreeSchema,
  type Repository,
  type SessionInfo,
  type SessionView,
  type Worktree,
} from "../../contracts/schemas";

/** The contextual entry the new-session dialog was opened from, if any. */
export type LaunchEntry =
  | {
      kind: "worktree";
      repositoryId: string;
      worktreeId: string;
      prompt?: string;
    }
  | { kind: "repository"; repositoryId: string }
  | { kind: "new-worktree"; repositoryId: string; preset?: WorktreePreset }
  | { kind: "directory"; cwd: string; workspace: SessionInfo["workspace"] };

// Where a new session may start: inside one repository or one worktree.
export type LaunchScope = { repositoryId: string; worktreeId?: string };
// A worktree target with an empty `worktreeId` keeps the repository unset.
export type TargetKind = "directory" | "worktree" | "new-worktree";
export type InitialTarget = {
  kind: TargetKind;
  cwd: string;
  repositoryId: string;
  worktreeId: string;
};

export function selectableWorktree(tree: Worktree) {
  return tree.available && tree.kind !== "bare";
}

/** The main worktree when usable, else another usable one. */
export function defaultWorktree({ worktrees }: Repository) {
  const usable = worktrees.filter(selectableWorktree);
  return usable.find((tree) => tree.kind === "main") ?? usable[0];
}

export function worktreeLabel(tree: Worktree) {
  const ref =
    tree.branch || tree.head?.slice(0, 12) || m.s3_worktree_no_commits();
  return tree.kind === "main" ? m.s3_worktree_main_label({ ref }) : ref;
}

/**
 * The scope of a new session started from the home page: a contextual entry
 * names its own repository or worktree; otherwise the repository (and
 * worktree) the home view is narrowed to. Directory entries, "all" and
 * "direct" views have none.
 */
export function resolveLaunchScope(input: {
  entry?: LaunchEntry;
  home: boolean;
  choice: string | null;
  worktreeId: string | null;
  repositories: readonly Repository[];
}): LaunchScope | undefined {
  const { entry } = input;
  if (entry?.kind === "worktree")
    return { repositoryId: entry.repositoryId, worktreeId: entry.worktreeId };
  if (entry?.kind === "new-worktree" || entry?.kind === "repository")
    return { repositoryId: entry.repositoryId };
  if (entry || !input.home) return undefined;
  const repository = input.repositories.find((r) => r.id === input.choice);
  if (!repository) return undefined;
  const tree = repository.worktrees.find((w) => w.id === input.worktreeId);
  return tree
    ? { repositoryId: repository.id, worktreeId: tree.id }
    : { repositoryId: repository.id };
}

/**
 * Initial location by precedence: an explicit contextual entry, then the home
 * page's selected repository (its available main worktree, else another
 * available non-bare tree, else unset), then the latest recent directory,
 * then the service default.
 */
export function resolveInitialTarget(input: {
  workspaceAvailable?: boolean;
  entry?: LaunchEntry;
  scope?: LaunchScope;
  selectedRepositoryId?: string;
  repositories: readonly Repository[];
  recent: readonly string[];
  defaultCwd: string;
}): InitialTarget {
  const fallbackCwd = input.recent[0] || input.defaultCwd;
  const { entry, scope } = input;
  if (input.workspaceAvailable === false)
    return {
      kind: "directory",
      cwd: entry?.kind === "directory" ? entry.cwd || fallbackCwd : fallbackCwd,
      repositoryId: "",
      worktreeId: "",
    };
  if (scope?.worktreeId) {
    const tree = input.repositories
      .find((repo) => repo.id === scope.repositoryId)
      ?.worktrees.find((item) => item.id === scope.worktreeId);
    return {
      kind: tree && selectableWorktree(tree) ? "worktree" : "new-worktree",
      cwd: fallbackCwd,
      repositoryId: scope.repositoryId,
      worktreeId: tree && selectableWorktree(tree) ? tree.id : "",
    };
  }
  if (entry?.kind === "directory")
    return {
      kind: "directory",
      cwd: entry.cwd || fallbackCwd,
      repositoryId: entry.workspace?.repositoryId ?? "",
      worktreeId: "",
    };
  if (entry && entry.kind !== "repository")
    return {
      kind: entry.kind,
      cwd: fallbackCwd,
      repositoryId: entry.repositoryId,
      worktreeId: entry.kind === "worktree" ? entry.worktreeId : "",
    };
  const repositoryId =
    entry?.repositoryId ?? scope?.repositoryId ?? input.selectedRepositoryId;
  const repository = input.repositories.find(
    (repo) => repo.id === repositoryId,
  );
  if (!repository)
    return {
      kind: "directory",
      cwd: fallbackCwd,
      repositoryId: "",
      worktreeId: "",
    };
  return {
    kind: "worktree",
    cwd: fallbackCwd,
    repositoryId: repository.id,
    worktreeId: defaultWorktree(repository)?.id ?? "",
  };
}

export type LaunchSource = "config" | "custom" | "unset";
export type InitialLaunch = { source: LaunchSource; configId: string };

/**
 * Initial command from the remembered `lastLaunch` (`config:<ID>` or
 * `custom`). A remembered config that no longer exists is never replaced by
 * another one; without a memory the first config is used, else a custom
 * command. Returns null while the remembered or default config is loading.
 */
export function resolveInitialLaunch(
  lastLaunch: string,
  launchConfigs: LaunchConfigsState,
  enabled = true,
): InitialLaunch | null {
  if (lastLaunch === "custom") return { source: "custom", configId: "" };
  const remembered =
    lastLaunch.startsWith("config:") && lastLaunch.length > 7
      ? lastLaunch.slice(7)
      : "";
  if (!enabled)
    return { source: remembered ? "unset" : "custom", configId: "" };
  if (
    launchConfigs.status === "loading" ||
    (launchConfigs.status === "ready" &&
      launchConfigs.agentToolsLoading &&
      launchConfigs.configs.length > 0)
  )
    return null;
  const configs = visibleLaunchConfigs(launchConfigs);
  if (remembered)
    return configs.some((config) => config.id === remembered)
      ? { source: "config", configId: remembered }
      : { source: "unset", configId: "" };
  const first = configs[0]?.id;
  return first
    ? { source: "config", configId: first }
    : { source: "custom", configId: "" };
}

/** The last path segment, used as a short directory name. */
export function directoryName(path: string) {
  return path.replace(/\/+$/, "").split("/").pop() || "/";
}

// Enhanced configurations start in chat until this configuration has been
// launched explicitly. Do not inherit or change ordinary ACP preferences.
export function ternStartSideKey(id: string) {
  return "ternStartSide:" + id;
}

// The view a config starts on, as stored; values before the view names
// were "acp" and "tui".
export function initialSessionView(
  configId: string,
  ternChat = false,
): SessionView {
  const value = ternChat
    ? stored(ternStartSideKey(configId)) || "chat"
    : stored("hybridStartSide:" + configId) || stored("hybridStartSide");
  return value === "chat" || value === "acp" ? "chat" : "terminal";
}

export function buildNewSessionSummary(input: {
  treeTargetMissing: boolean;
  targetReady: boolean;
  treeOnly: boolean;
  kind: TargetKind;
  locationText: string;
  commandReady: boolean;
  source: LaunchSource;
  chosenConfig: ChosenLaunchConfig | undefined;
  command: string;
}): string {
  if (input.treeTargetMissing) return m.s3_summary_tree_target_missing();
  if (!input.targetReady)
    return input.kind === "new-worktree"
      ? m.s3_summary_fill_new_worktree()
      : m.s3_summary_select_location();
  if (input.treeOnly)
    return m.s3_summary_will_create({ location: input.locationText });
  if (!input.commandReady)
    return input.source === "custom"
      ? m.s3_summary_enter_executable()
      : m.s3_summary_select_launch();
  const launch =
    input.source === "config"
      ? (input.chosenConfig?.name ?? "")
      : input.command.trim() || m.s3_default_shell();
  return m.s3_summary_will_run({ location: input.locationText, launch });
}

export async function submitNewSessionRequest(
  input: SessionBuildFields & {
    onlyTree: boolean;
    source: LaunchSource;
    command: string;
    makeDirectory: boolean;
    recent: readonly string[];
    adoptTree: (tree: Worktree) => void;
    baseUrl?: string | null;
  },
): Promise<{ kind: "tree" } | { kind: "session"; session: SessionInfo }> {
  // Paint the pending state before a fast local response can immediately
  // start loading and mounting the terminal in the same interaction.
  await new Promise<void>((resolve) =>
    requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
  );
  const custom = input.source === "custom";
  const explicit = custom && !input.onlyTree && input.command.trim() !== "";
  const cmd = explicit ? parseArgs(input.command) : undefined;
  if (explicit && (!cmd?.length || !cmd[0]))
    throw new Error(m.s3_summary_enter_executable());
  // Only a worktree: create it on its own. With a session, the create
  // request makes the worktree first.
  if (input.kind === "new-worktree" && input.onlyTree) {
    const worktreeBody = {
      path: input.newPath,
      mode: input.branchMode,
      branch: input.branch,
      ...(input.branchMode === "new" ? { base: input.base } : {}),
    };
    const tree = input.baseUrl
      ? await hostApi(
          input.baseUrl,
          `/repositories/${input.repositoryId}/worktrees`,
          WorktreeSchema,
          "POST",
          worktreeBody,
          undefined,
          { bodySchema: CreateWorktreeRequestSchema, ignoreAuthEvent: true },
        )
      : await api(
          `/repositories/${input.repositoryId}/worktrees`,
          WorktreeSchema,
          "POST",
          worktreeBody,
          undefined,
          CreateWorktreeRequestSchema,
        );
    input.adoptTree(tree);
    return { kind: "tree" };
  }
  const payload = buildCreateSessionRequest({ ...input, cmd });
  if (input.makeDirectory) {
    if (input.baseUrl) {
      await hostApi(
        input.baseUrl,
        "/fs/mkdir",
        NoContentSchema,
        "POST",
        { path: input.cwd },
        undefined,
        { ignoreAuthEvent: true },
      );
    } else {
      await api("/fs/mkdir", NoContentSchema, "POST", { path: input.cwd });
    }
  }
  let result;
  try {
    result = input.baseUrl
      ? await hostApi(
          input.baseUrl,
          "/sessions",
          CreateSessionResultSchema,
          "POST",
          payload,
          undefined,
          { bodySchema: CreateSessionRequestSchema, ignoreAuthEvent: true },
        )
      : await api(
          "/sessions",
          CreateSessionResultSchema,
          "POST",
          payload,
          undefined,
          CreateSessionRequestSchema,
        );
  } catch (err) {
    // A worktree the request made stays; a retry starts the session in
    // it instead of making another.
    const failure =
      err instanceof APIError
        ? CreateSessionFailureSchema.safeParse(err.body)
        : undefined;
    if (failure?.success && failure.data.worktree)
      input.adoptTree(failure.data.worktree);
    throw err;
  }
  if (result.worktree) input.adoptTree(result.worktree);
  const session = result.session;
  const recent = [
    session.cwd,
    ...input.recent.filter((p) => p !== session.cwd),
  ].slice(0, 10);
  store("recentDirs", JSON.stringify(recent));
  store(
    "lastLaunch",
    input.chosenConfig ? `config:${input.chosenConfig.id}` : "custom",
  );
  if (input.chosenConfig?.ternChat) {
    store(ternStartSideKey(input.chosenConfig.id), input.startSide);
  } else if (input.chosenConfig?.chat) {
    store("hybridStartSide", input.startSide);
    store("hybridStartSide:" + input.chosenConfig.id, input.startSide);
  }
  if (custom) store("customCommand", input.command);
  return { kind: "session", session };
}

export function isCommandReady(
  source: LaunchSource,
  chosenConfig: ChosenLaunchConfig | undefined,
  command: string,
): boolean {
  if (source === "config") return !!chosenConfig;
  if (source !== "custom") return false;
  if (!command.trim()) return true;
  try {
    const argv = parseArgs(command);
    return !!argv.length && !!argv[0];
  } catch {
    return false;
  }
}

export function resolveFallbackAfterWorktreeRemoved(
  repositories: readonly Repository[],
  kind: TargetKind,
  worktreeId: string,
  removedTree: Worktree,
  scope?: LaunchScope,
): { kind: TargetKind; worktreeId: string } {
  if (kind !== "worktree" || worktreeId !== removedTree.id)
    return { kind, worktreeId };
  if (scope?.worktreeId) return { kind: "worktree", worktreeId: "" };
  const main = repositories
    .find((r) => r.id === removedTree.repositoryId)
    ?.worktrees.find((w) => w.kind === "main");
  return main
    ? { kind: "worktree", worktreeId: main.id }
    : scope
      ? { kind: "worktree", worktreeId: "" }
      : { kind: "directory", worktreeId };
}

export function formatLocationSummaryText(
  kind: TargetKind,
  cwd: string,
  repository: Repository | undefined,
  worktree: Worktree | undefined,
  branch: string,
): string {
  if (kind === "directory") return cwd.trim();
  if (kind === "worktree")
    return worktree
      ? `${repository?.name ?? ""} · ${worktreeLabel(worktree)}`
      : "";
  return m.s3_location_new_worktree({
    repo: repository?.name ?? "",
    branch,
  });
}

export function resolveInstructionRepository(
  kind: TargetKind,
  cwd: string,
  entryDirectory: { cwd: string; workspace: SessionInfo["workspace"] } | null,
  repositories: readonly Repository[],
  repository: Repository | undefined,
): Repository | undefined {
  if (kind !== "directory") return repository;
  const id =
    entryDirectory?.workspace && cwd === entryDirectory.cwd
      ? entryDirectory.workspace.repositoryId
      : "";
  return repositories.find((r) => r.id === id);
}

export function validateNewSessionSubmit(
  onlyTree: boolean,
  kind: TargetKind,
  commandReady: boolean,
): string | null {
  if (onlyTree && kind !== "new-worktree") return m.s3_validate_tree_target();
  if (!onlyTree && !commandReady) return m.s3_validate_launch_command();
  return null;
}

export function isLocationTargetReady(
  treeTargetMissing: boolean,
  kind: TargetKind,
  cwd: string,
  worktree: Worktree | undefined,
  repository: Repository | undefined,
  worktreeReady: boolean,
): boolean {
  if (treeTargetMissing) return false;
  if (kind === "directory") return !!cwd.trim();
  if (kind === "worktree") return !!worktree && selectableWorktree(worktree);
  return !!repository && worktreeReady;
}

export function formatSubmitButtonLabel(
  busy: boolean,
  treeOnly: boolean,
  split: boolean,
): string {
  if (busy) return treeOnly ? m.s3_submit_creating() : m.s3_submit_starting();
  if (treeOnly) return m.s3_submit_create_worktree();
  return split ? m.s3_submit_create_and_split() : m.s3_submit_create_and_open();
}

export function resolvePreferredStartBranch(
  fieldsRepository: Repository | undefined,
  scopeWorktreeId: string | undefined,
): string | undefined {
  return (
    fieldsRepository?.worktrees.find((t) => t.id === scopeWorktreeId)?.branch ??
    undefined
  );
}

export function resolveEntryPreset(
  entry: LaunchEntry | undefined,
  repositoryId: string,
): WorktreePreset | undefined {
  return entry?.kind === "new-worktree" && entry.repositoryId === repositoryId
    ? entry.preset
    : undefined;
}
