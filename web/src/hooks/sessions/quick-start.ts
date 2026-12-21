import { m } from "$lib/paraglide/messages.js";
import type { z } from "zod";
import {
  remoteBranchBases,
  suggestWorktreeBranch,
} from "../../domains/workspace/branch-name";
import { sortRepositoryWorktrees } from "../../domains/workspace/worktree-pins";
import { store } from "../../platform/storage";
import { recentDirs } from "../../platform/api";
import {
  selectableWorktree,
  ternStartSideKey,
} from "../../domains/sessions/new-session-defaults";
import { configValues, sendQuickStart } from "./quick-start-request";
import { sessionProfile } from "../../domains/sessions/session-runtime";
import {
  quickStartMemory,
  type QuickStartTargetMode,
} from "./quick-start-storage";
import {
  BranchesSchema,
  type ChatAttachment,
  type ChatConfig,
  type ChatPermissionMode,
  type CreateSessionFailure,
  type LaunchConfigSummary,
  type Repository,
  type SessionView,
  type Worktree,
  type WorktreePins,
} from "../../contracts/schemas";

export {
  QUICK_START_DIRECT,
  quickStartMemory,
  saveQuickStartDraftFromPage,
  type QuickStartTargetMode,
} from "./quick-start-storage";

/**
 * The remembered item when it is still offered and usable, else the first
 * usable one; undefined when none is.
 */
export function pickDefault<T extends { id: string }>(
  items: readonly T[],
  remembered: string | undefined,
  usable: (item: T) => boolean,
): T | undefined {
  const kept = items.find((item) => item.id === remembered);
  return kept && usable(kept) ? kept : items.find(usable);
}

export const failedStep: Record<CreateSessionFailure["step"], string> = {
  get precheck() {
    return m.s3_qs_fail_precheck();
  },
  get worktree() {
    return m.s3_qs_fail_worktree();
  },
  get session() {
    return m.s3_qs_fail_session();
  },
  get config() {
    return m.s3_qs_fail_config();
  },
  get prompt() {
    return m.s3_qs_fail_prompt();
  },
};

export type QuickStartBranches = z.infer<typeof BranchesSchema>;

export function quickStartCopy(
  direct: boolean,
  targetMode: QuickStartTargetMode,
  chat: boolean,
) {
  if (direct) {
    return {
      subtitle: chat
        ? m.s1_quick_start_sub_direct_chat()
        : m.s1_quick_start_sub_direct_terminal(),
      placeholder: m.s1_quick_start_placeholder_direct(),
    };
  }
  if (targetMode === "existing") {
    return {
      subtitle: chat
        ? m.s1_quick_start_sub_existing_chat()
        : m.s1_quick_start_sub_existing_terminal(),
      placeholder: m.s1_quick_start_placeholder_existing(),
    };
  }
  return {
    subtitle: chat
      ? m.s1_quick_start_sub_new_chat()
      : m.s1_quick_start_sub_new_terminal(),
    placeholder: m.s1_quick_start_placeholder_new(),
  };
}

export function resolveQuickStartBranches(
  branchData: QuickStartBranches | undefined,
  repositoryId: string | undefined,
  baseChoice: { repositoryId: string; name: string } | undefined,
) {
  if (!branchData) {
    return {
      localBranches: [] as { name: string; head: string }[],
      remoteBranches: [] as { name: string; head: string }[],
      baseName: "",
      base: "",
    };
  }
  const localBranches = branchData.branches.map(({ name, head }) => ({
    name,
    head,
  }));
  const main = branchData.defaultBranch ?? "HEAD";
  if (
    branchData.defaultBase &&
    !localBranches.some((branch) => branch.name === main)
  )
    localBranches.unshift({ name: main, head: branchData.defaultBase });
  const remoteBranches = remoteBranchBases(
    branchData.bases,
    localBranches.map((branch) => branch.name),
  ).map(({ name, head }) => ({ name, head }));
  const baseBranches = [...localBranches, ...remoteBranches];
  const baseName =
    baseChoice?.repositoryId === repositoryId &&
    baseBranches.some((branch) => branch.name === baseChoice?.name)
      ? (baseChoice?.name ?? "")
      : branchData.defaultBase
        ? (branchData.defaultBranch ?? "HEAD")
        : "";
  const base = !baseName
    ? ""
    : baseName === "HEAD"
      ? "HEAD"
      : branchData.branches.some((branch) => branch.name === baseName)
        ? `refs/heads/${baseName}`
        : remoteBranches.some((branch) => branch.name === baseName)
          ? `refs/remotes/${baseName}`
          : (branchData.defaultBase ?? "");
  return { localBranches, remoteBranches, baseName, base };
}

export function resolveQuickStartWorktree(
  repository: Repository | undefined,
  worktreeChoice: { repositoryId: string; worktreeId: string } | undefined,
  pins: WorktreePins = {},
) {
  const worktrees = repository
    ? sortRepositoryWorktrees(repository.worktrees, pins, repository.id)
    : [];
  const defaultWorktree =
    worktrees.find(
      (item) => item.kind === "main" && selectableWorktree(item),
    ) ?? worktrees.find(selectableWorktree);
  let selectedWorktree = defaultWorktree;
  if (worktreeChoice?.repositoryId === repository?.id) {
    const kept = worktrees.find(
      (item) =>
        item.id === worktreeChoice?.worktreeId && selectableWorktree(item),
    );
    if (kept) selectedWorktree = kept;
  }
  return { worktrees, defaultWorktree, selectedWorktree };
}

type QuickStartAgent = Pick<LaunchConfigSummary, "id" | "ternChat">;

export function quickStartSideKey(agent?: QuickStartAgent) {
  return agent?.ternChat ? ternStartSideKey(agent.id) : "quickStartSide";
}

export async function executeQuickStart(params: {
  repository?: Repository;
  cwd?: string;
  agent: QuickStartAgent;
  startSide: SessionView;
  text: string;
  useInstruction: boolean;
  attachments: ChatAttachment[];
  options: readonly ChatConfig[];
  permissionMode: ChatPermissionMode;
  targetMode: QuickStartTargetMode;
  selectedWorktree: Worktree | undefined;
  branchData: QuickStartBranches | undefined;
  base: string;
  commitAttachments: (items: ChatAttachment[]) => void;
  restoreAttachments: (items: ChatAttachment[]) => void;
  onSuccess: (sessionId: string) => void | Promise<void>;
}): Promise<CreateSessionFailure | undefined> {
  const {
    repository,
    cwd,
    agent,
    startSide,
    text,
    useInstruction,
    attachments,
    options,
    permissionMode,
    targetMode,
    selectedWorktree,
    branchData,
    base,
    commitAttachments,
    restoreAttachments,
    onSuccess,
  } = params;
  const agentId = agent.id;
  const sharedRequest = {
    configId: agentId,
    view: startSide,
    prompt: text,
    useInitInstruction:
      targetMode !== "direct" &&
      !!repository?.initInstruction &&
      useInstruction,
    // The server fills {{dir}} and {{webmux}} in the message once the
    // session exists, as the quick command menu inserts them.
    expandPrompt: true,
    ...(attachments.length ? { attachments } : {}),
    // Both enhanced views use the native TUI, not the ACP connector.
    ...(sessionProfile(agent, startSide).transport === "acp"
      ? {
          agentConfig: configValues(options),
          permissionMode,
        }
      : {}),
  };

  if (targetMode === "direct") {
    const targetCwd = (cwd ?? "").trim();
    const outcome = await sendQuickStart({
      cwd: targetCwd,
      ...sharedRequest,
    });
    if (outcome.ok) {
      commitAttachments(attachments);
      store(quickStartSideKey(agent), startSide);
      const nextRecent = [
        targetCwd,
        ...recentDirs().filter((dir) => dir !== targetCwd),
      ].slice(0, 10);
      store("recentDirs", JSON.stringify(nextRecent));
      quickStartMemory.rememberChoice({
        targetMode: "direct",
        cwd: targetCwd,
        configId: agentId,
      });
      quickStartMemory.clearDraft();
      await onSuccess(outcome.sessionId);
      return undefined;
    }
    if (outcome.failure.step === "prompt") commitAttachments(attachments);
    else restoreAttachments(attachments);
    return outcome.failure;
  }

  if (!repository) return undefined;

  if (targetMode === "existing" && selectedWorktree) {
    const outcome = await sendQuickStart({
      workspace: {
        repositoryId: repository.id,
        worktreeId: selectedWorktree.id,
      },
      ...sharedRequest,
    });
    if (outcome.ok) {
      commitAttachments(attachments);
      store(quickStartSideKey(agent), startSide);
      quickStartMemory.rememberChoice({
        repositoryId: repository.id,
        configId: agentId,
        targetMode: "existing",
        worktreeChoice: {
          repositoryId: repository.id,
          worktreeId: selectedWorktree.id,
        },
      });
      quickStartMemory.clearDraft();
      await onSuccess(outcome.sessionId);
      return undefined;
    }
    if (outcome.failure.step === "prompt") commitAttachments(attachments);
    else restoreAttachments(attachments);
    return outcome.failure;
  }

  const data = branchData!;
  const taken = data.branches.map((branch) => branch.name);
  const paths = repository.worktrees.map((tree) => tree.path);
  let avoid: string | undefined;
  // A branch or directory that appeared since the list was read is a
  // conflict; draw another name and send again under a new request ID.
  let lastFailure: CreateSessionFailure | undefined;
  for (let attempt = 0; attempt < 3; attempt++) {
    const branch = suggestWorktreeBranch({
      branchNames: taken,
      worktreePaths: paths,
      avoid,
    });
    const outcome = await sendQuickStart({
      newWorktree: {
        repositoryId: repository.id,
        mode: "new",
        latestUpstream: true,
        base,
        branch,
      },
      ...sharedRequest,
    });
    if (outcome.ok) {
      commitAttachments(attachments);
      store(quickStartSideKey(agent), startSide);
      quickStartMemory.rememberChoice({
        repositoryId: repository.id,
        configId: agentId,
      });
      quickStartMemory.clearDraft();
      await onSuccess(outcome.sessionId);
      return undefined;
    }
    if (
      outcome.failure.step !== "worktree" ||
      outcome.failure.reason !== "conflict"
    ) {
      // Before the first prompt the files are still staged and can go
      // again; from then on they belong to the created session.
      if (outcome.failure.step === "prompt") commitAttachments(attachments);
      else restoreAttachments(attachments);
      return outcome.failure;
    }
    taken.push(branch);
    avoid = branch;
    lastFailure = outcome.failure;
  }
  restoreAttachments(attachments);
  return lastFailure;
}
