<script lang="ts">
  import { tick } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { KeyValueSummary } from "$lib/components/ui/key-value-summary";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitRebasePlanController } from "../../hooks/workspace/git-rebase-plan-controller.svelte";
  import GitAcknowledgement from "./GitAcknowledgement.svelte";
  import GitDialogFooter from "./GitDialogFooter.svelte";
  import GitOperationSessionAck from "./GitOperationSessionAck.svelte";
  import GitRebasePlanRow from "./GitRebasePlanRow.svelte";
  import GitRecoveryDetails from "./GitRecoveryDetails.svelte";
  import GitReviewBody from "./GitReviewBody.svelte";
  import PreviewIssues from "./PreviewIssues.svelte";

  let { plan }: { plan: GitRebasePlanController } = $props();

  let listEl = $state<HTMLOListElement | null>(null);
  let moved = $state("");
  const review = $derived(plan.review);
  const editable = $derived(
    plan.preview !== null && plan.preview.blockers.length === 0,
  );
  const summary = $derived.by(() => {
    if (review.problem === "all_dropped")
      return m.s6_plan_problem_all_dropped();
    if (review.problem === "unchanged") return m.s6_plan_problem_unchanged();
    const counts = {
      before: String(review.lines.length),
      after: String(review.resulting),
    };
    return review.dropped > 0
      ? m.s6_plan_summary_dropped({
          ...counts,
          dropped: String(review.dropped),
        })
      : m.s6_plan_summary(counts);
  });

  const consequence = $derived.by(() => {
    const upstream = plan.preview?.upstream?.name ?? "";
    if (review.upstreamAfter === "behind")
      return m.s6_plan_upstream_behind({ upstream });
    if (review.upstreamAfter === "diverged")
      return m.s6_plan_upstream_diverged({ upstream });
    return "";
  });
  const pushedAck = $derived.by(() => {
    if (review.upstreamAfter === "behind") return m.s6_reset_pushed_ack();
    if (review.upstreamAfter === "diverged") return m.s6_plan_pushed_ack();
    return m.s6_plan_pushed_ack_kept();
  });

  // The buttons travel with their row, so repeated presses keep moving the
  // same commit.
  async function move(hash: string, offset: -1 | 1) {
    plan.move(hash, offset);
    const position =
      plan.review.lines.findIndex((line) => line.commit.hash === hash) + 1;
    moved = m.s6_plan_moved({
      short: hash.slice(0, 7),
      position: String(position),
    });
    await tick();
    const row = listEl?.querySelector(`[data-plan-commit="${hash}"]`);
    const buttons = [
      ...(row?.querySelectorAll<HTMLButtonElement>("[data-plan-move]") ?? []),
    ];
    (
      buttons.find(
        (button) =>
          button.dataset.planMove === String(offset) && !button.disabled,
      ) ?? buttons.find((button) => !button.disabled)
    )?.focus();
  }
</script>

<ResponsiveDialog
  title={m.s6_plan_title()}
  description={m.s6_plan_desc()}
  drawerFullScreen
  pinDrawerHeader
  truncateDrawerTitle
  busy={plan.dialog.submitting}
  class="sm:max-w-[min(760px,calc(100vw-2rem))]"
  onclose={() => plan.close()}
>
  <GitReviewBody
    testId="git-rebase-plan-dialog"
    resetScrollOn={plan.dialog.error || plan.result?.operationId}
  >
    {#if plan.dialog.error}
      <InlineNotice tone="danger">
        {plan.dialog.error}
        {#snippet actions()}
          <Button
            size="sm"
            variant="outline"
            disabled={plan.dialog.loading || plan.dialog.submitting}
            onclick={() => void plan.refreshPreview()}
          >
            {m.s6_reset_refresh()}
          </Button>
        {/snippet}
      </InlineNotice>
    {/if}

    {#if plan.result}
      <InlineNotice
        tone={plan.result.outcome === "completed" ? "success" : "warning"}
      >
        {plan.result.summary}
      </InlineNotice>
      {#if plan.result.recoveryCommand && plan.result.recoveryRef && plan.result.recoveryExpiresAt}
        <GitRecoveryDetails
          recoveryRef={plan.result.recoveryRef}
          expiresAt={plan.result.recoveryExpiresAt}
          command={plan.result.recoveryCommand}
          testId="git-rebase-plan-recovery-cmd"
        />
      {/if}
    {:else if plan.preview}
      <PreviewIssues
        blockers={plan.preview.blockers}
        warnings={plan.preview.warnings}
      />
      <KeyValueSummary
        rows={[
          ...(plan.preview.currentBranch
            ? [
                {
                  label: m.s6_reset_branch(),
                  value: plan.preview.currentBranch,
                },
              ]
            : []),
          {
            label: m.s6_reset_worktree(),
            value: plan.preview.worktreePath,
            mono: true,
          },
          ...(plan.preview.baseOid
            ? [
                {
                  label: m.s6_plan_base(),
                  value:
                    `${plan.preview.baseOid.slice(0, 7)} ${plan.preview.baseSubject}`.trim(),
                },
              ]
            : []),
        ]}
      />
      {#if editable}
        {#if plan.replaced}
          <InlineNotice tone="warning">{m.s6_plan_replaced()}</InlineNotice>
        {/if}
        <section class="space-y-1.5" aria-label={m.s6_plan_list_title()}>
          <h4 class="text-sm font-medium">{m.s6_plan_list_title()}</h4>
          <p class="text-xs text-muted-foreground">{m.s6_plan_list_hint()}</p>
          <ol
            bind:this={listEl}
            class="divide-y surface-panel"
            data-testid="git-rebase-plan-list"
          >
            {#each review.lines as line, index (line.commit.hash)}
              <GitRebasePlanRow
                {line}
                position={index + 1}
                total={review.lines.length}
                disabled={plan.dialog.submitting}
                onMove={(offset) => void move(line.commit.hash, offset)}
                onAction={(action) => plan.setAction(line.commit.hash, action)}
                onMessage={(message) =>
                  plan.setMessage(line.commit.hash, message)}
              />
            {/each}
          </ol>
          <p class="sr-only" role="status">{moved}</p>
          <p class="text-sm" data-testid="git-rebase-plan-summary">{summary}</p>
        </section>
        <InlineNotice tone="info">{plan.preview.recoveryHint}</InlineNotice>
        <GitOperationSessionAck
          sessions={plan.preview.sessions}
          acknowledgeSessions={plan.acknowledged.sessions}
          disabled={plan.dialog.submitting}
          acknowledgementLabel={m.s6_plan_session_ack({
            count: String(plan.preview.sessions.length),
          })}
          onAcknowledgeSessionsChange={(checked) =>
            plan.acknowledge("sessions", checked)}
        />
        {#if review.rewritesPushed}
          {#if consequence}
            <InlineNotice tone="warning">{consequence}</InlineNotice>
          {/if}
          <GitAcknowledgement
            checked={plan.acknowledged.pushed}
            label={pushedAck}
            disabled={plan.dialog.submitting}
            testId="git-rebase-plan-ack-pushed"
            onChange={(checked) => plan.acknowledge("pushed", checked)}
          />
        {/if}
      {/if}
    {:else if plan.dialog.loading}
      <p class="py-4 text-xs text-muted-foreground" role="status">
        {m.s6_plan_loading()}
      </p>
    {/if}
  </GitReviewBody>

  {#snippet footer()}
    {#if plan.result}
      <div class="flex justify-end pt-1">
        <Button onclick={() => plan.close()}>{m.s6_close()}</Button>
      </div>
    {:else}
      <GitDialogFooter
        submitting={plan.dialog.submitting}
        canConfirm={plan.canConfirm}
        wrap
        confirmLabel={m.s6_plan_confirm()}
        submittingLabel={m.s6_executing_ellipsis()}
        confirmTestId="git-rebase-plan-confirm-btn"
        onConfirm={() => void plan.confirm()}
        onClose={() => plan.close()}
      />
    {/if}
  {/snippet}
</ResponsiveDialog>
