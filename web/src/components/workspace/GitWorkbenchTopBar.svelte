<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type { ComponentProps, Snippet } from "svelte";
  import IconArrowLeft from "~icons/tabler/arrow-left";
  import GitSyncActions from "./GitSyncActions.svelte";
  import { Badge, type BadgeVariant } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import type {
    GitBranchItem,
    GitWorktreeContext,
  } from "../../contracts/git-workbench-schemas";
  import type { SessionInfo } from "../../contracts/schemas";
  import SidebarButton from "../shell/SidebarButton.svelte";
  import { Separator } from "$lib/components/ui/separator";
  import { getDockToolbar } from "../shared/DockToolbarScope.svelte";
  import GitWorkbenchTargetSwitchers from "./GitWorkbenchTargetSwitchers.svelte";

  type TargetProps = ComponentProps<typeof GitWorkbenchTargetSwitchers>;

  let {
    operations,
    targets,
    context,
    branches = [],
    fetching = false,
    returnSessionId,
    returnSession,
    returnSessionArchived = false,
    sessionsReady = false,
    onBranchAction,
    onFetch,
    onUpdate,
    onPush,
    onIntegrate,
    onShowCommits,
    onStash,
    onCreateTag,
    onReturnSession,
    onReturnWorkbench,
  }: {
    operations?: Snippet;
    onIntegrate?: ComponentProps<typeof GitSyncActions>["onIntegrate"];
    onShowCommits?: ComponentProps<typeof GitSyncActions>["onShowCommits"];
    onStash?: () => void;
    onCreateTag?: () => void;
    targets?: TargetProps["targets"];
    context: GitWorktreeContext;
    branches?: readonly GitBranchItem[];
    fetching?: boolean;
    returnSessionId?: string;
    returnSession?: SessionInfo;
    returnSessionArchived?: boolean;
    sessionsReady?: boolean;
    onBranchAction?: TargetProps["onBranchAction"];
    onFetch: () => void;
    onUpdate: () => void;
    onPush: () => void;
    onReturnSession?: (sessionId: string) => void;
    onReturnWorkbench?: () => void;
  } = $props();

  const toolbar = getDockToolbar();
  const repository = $derived(targets?.repository);
  const worktree = $derived(targets?.worktree);
  const hasTarget = $derived(
    Boolean(targets ? targets.worktreeId : context.worktreePath),
  );
  const repoAvailable = $derived(
    targets ? repository?.availability === "available" : true,
  );
  const worktreeUsable = $derived(
    targets
      ? Boolean(
          worktree?.available &&
          !worktree.prunable &&
          !worktree.locked &&
          worktree.kind !== "bare",
        )
      : context.headState !== "readonly" && context.worktreeKind !== "bare",
  );
  const syncDisabledReason = $derived(
    !repoAvailable
      ? m.s7_topbar_repo_unavailable()
      : !hasTarget
        ? m.s7_topbar_sync_select_wt()
        : !worktreeUsable
          ? m.s7_topbar_sync_wt_unusable()
          : context.headState !== "branch" || !context.checkedOutBranch
            ? m.s7_topbar_sync_detached_unborn()
            : undefined,
  );
  const targetStatus = $derived.by(
    (): { label: string; variant: BadgeVariant } | undefined => {
      if (targets && !repository) return;
      if (!repoAvailable)
        return {
          label: m.s7_topbar_repo_unavailable(),
          variant: "destructive",
        };
      if (!hasTarget || (context.headState === "readonly" && !targets)) {
        return { label: m.s7_topbar_readonly_repo_badge(), variant: "warning" };
      }
      if (targets && (!worktree?.available || worktree.prunable)) {
        return {
          label: m.s7_topbar_wt_unavailable_badge(),
          variant: "destructive",
        };
      }
      if (worktree?.locked)
        return { label: m.s7_topbar_wt_locked_badge(), variant: "warning" };
      if ((worktree?.kind ?? context.worktreeKind) === "bare") {
        return { label: m.s7_wt_bare_badge(), variant: "warning" };
      }
      if (context.headState === "detached")
        return { label: m.s7_detached_head(), variant: "warning" };
      if (context.headState === "unborn") {
        return {
          label: m.s7_unborn_head_branch({
            branch: context.checkedOutBranch ?? "main",
          }),
          variant: "info",
        };
      }
    },
  );
  const returnLabel = $derived(
    returnSession ? m.s7_delivery_return_session() : m.s7_switch_to_sessions(),
  );
  const returnSessionNotice = $derived.by(() => {
    if (!returnSessionId) return "";
    if (returnSession) {
      return returnSession.status === "exited"
        ? m.s7_topbar_session_exited_notice()
        : "";
    }
    if (!sessionsReady) return "";
    return returnSessionArchived
      ? m.s7_topbar_session_archived_notice()
      : m.s7_topbar_session_closed_notice();
  });
</script>

<header
  class="app-header min-w-0 shrink-0 border-b bg-card px-1 sm:px-2"
  data-testid="git-workbench-topbar"
>
  <div class="flex min-w-0 items-center gap-0.5 py-1 sm:gap-1">
    {#if onReturnWorkbench}
      <SidebarButton class="sm:hidden" size="icon-sm" />
      <Button
        variant="ghost"
        size="sm"
        aria-label={returnLabel}
        title={returnSession
          ? m.s7_topbar_return_session_title({
              title: returnSession.title || returnSession.id,
            })
          : returnLabel}
        onclick={() => {
          if (returnSession) onReturnSession?.(returnSession.id);
          else onReturnWorkbench?.();
        }}
      >
        <IconArrowLeft data-icon="inline-start" aria-hidden="true" />
        <span class="max-sm:hidden">{m.s1_sessions()}</span>
      </Button>
    {/if}

    <GitWorkbenchTargetSwitchers
      {targets}
      {context}
      {branches}
      onBranchAction={repoAvailable && hasTarget && worktreeUsable
        ? onBranchAction
        : undefined}
    />

    <GitSyncActions
      {context}
      {repoAvailable}
      {fetching}
      {syncDisabledReason}
      {operations}
      {onFetch}
      {onUpdate}
      {onPush}
      {onIntegrate}
      {onShowCommits}
      {onStash}
      {onCreateTag}
    />
    {#if toolbar?.current?.header}
      <Separator
        orientation="vertical"
        class="mx-0.5 h-4 data-vertical:self-center"
      />
      {@render toolbar.current.header()}
    {/if}
  </div>

  {#if targetStatus || returnSessionNotice}
    <div class="flex flex-wrap items-center gap-2 pb-1">
      {#if targetStatus}
        <Badge variant={targetStatus.variant} class="max-w-full">
          <span class="min-w-0 whitespace-normal wrap-anywhere"
            >{targetStatus.label}</span
          >
        </Badge>
      {/if}
      {#if returnSessionNotice}
        <p
          class="text-xs text-warning"
          role="status"
          data-testid="git-return-session-notice"
        >
          {returnSessionNotice}
        </p>
      {/if}
    </div>
  {/if}
</header>

<style>
  @media (max-width: 639px) {
    header {
      --control-sm: min(2rem, 32px);
      --control-touch-compact: min(2.25rem, 40px);
      --control-touch: min(2.75rem, 44px);
    }
  }
</style>
