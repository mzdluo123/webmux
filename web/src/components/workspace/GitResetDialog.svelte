<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Label } from "$lib/components/ui/label";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitResetController } from "../../hooks/workspace/git-reset-controller.svelte";
  import GitDialogFooter from "./GitDialogFooter.svelte";
  import GitOperationSessionAck from "./GitOperationSessionAck.svelte";
  import GitResetChoiceList from "./GitResetChoiceList.svelte";
  import GitResetImpact from "./GitResetImpact.svelte";
  import GitResetOutcome from "./GitResetOutcome.svelte";
  import GitReviewBody from "./GitReviewBody.svelte";
  import GitUndoDraftChoice from "./GitUndoDraftChoice.svelte";
  import PreviewIssues from "./PreviewIssues.svelte";

  let {
    reset,
    onOpenCommit,
  }: {
    reset: GitResetController;
    onOpenCommit: () => void;
  } = $props();

  const undo = $derived(reset.kind === "undo_commit");
  const hard = $derived(reset.preview?.mode === "hard");
  const modes = $derived([
    {
      value: "soft" as const,
      title: m.s6_reset_mode_soft(),
      description: m.s6_reset_mode_soft_desc(),
    },
    {
      value: "mixed" as const,
      title: m.s6_reset_mode_mixed(),
      description: m.s6_reset_mode_mixed_desc(),
    },
    {
      value: "hard" as const,
      title: m.s6_reset_mode_hard(),
      description: m.s6_reset_mode_hard_desc(),
    },
  ]);
</script>

{#snippet acknowledgement(what: "pushed" | "hard", label: string)}
  <div class="surface-panel p-3">
    <Label class="items-start">
      <Checkbox
        checked={reset.acknowledged[what]}
        onCheckedChange={(checked) => reset.acknowledge(what, Boolean(checked))}
        disabled={reset.submitting}
        class="mt-0.5"
        data-testid={`git-reset-ack-${what}`}
      />
      <span class="text-sm leading-snug">{label}</span>
    </Label>
  </div>
{/snippet}

<ResponsiveDialog
  title={undo ? m.s6_undo_dialog_title() : m.s6_reset_dialog_title()}
  description={undo ? m.s6_undo_dialog_desc() : m.s6_reset_dialog_desc()}
  drawerFullScreen
  pinDrawerHeader
  truncateDrawerTitle
  busy={reset.submitting}
  class="sm:max-w-[min(680px,calc(100vw-2rem))]"
  onclose={() => reset.close()}
>
  <GitReviewBody
    testId="git-reset-dialog"
    resetScrollOn={reset.dialogError || reset.result?.operationId}
  >
    {#if reset.dialogError}
      <InlineNotice tone="danger">
        {reset.dialogError}
        {#snippet actions()}
          <Button
            size="sm"
            variant="outline"
            disabled={reset.loading || reset.submitting}
            onclick={() => void reset.refreshPreview()}
            data-testid="git-reset-refresh-btn"
          >
            {m.s6_reset_refresh()}
          </Button>
        {/snippet}
      </InlineNotice>
    {/if}

    {#if reset.result}
      <GitResetOutcome result={reset.result} />
    {:else}
      {#if !undo}
        <GitResetChoiceList
          label={m.s6_reset_mode_label()}
          value={reset.mode}
          choices={modes}
          disabled={reset.submitting}
          onChange={(next) => reset.setMode(next)}
        />
      {/if}

      {#if reset.preview}
        <PreviewIssues
          blockers={reset.preview.blockers}
          warnings={reset.preview.warnings}
        />
        <GitResetImpact preview={reset.preview} />
        {#if reset.preview.blockers.length === 0}
          {#if reset.preview.draft?.state === "conflict"}
            <GitUndoDraftChoice
              draft={reset.preview.draft}
              value={reset.draftAction}
              disabled={reset.submitting}
              onChange={(next) => reset.setDraftAction(next)}
            />
          {/if}
          <InlineNotice tone="info">{reset.preview.recoveryHint}</InlineNotice>
          <GitOperationSessionAck
            sessions={reset.preview.sessions}
            acknowledgeSessions={reset.acknowledged.sessions}
            disabled={reset.submitting}
            acknowledgementLabel={m.s6_reset_session_ack({
              count: String(reset.preview.sessions.length),
            })}
            onAcknowledgeSessionsChange={(checked) =>
              reset.acknowledge("sessions", checked)}
          />
          {#if reset.pushedRisk}
            {@render acknowledgement("pushed", m.s6_reset_pushed_ack())}
          {/if}
          {#if hard}
            {@render acknowledgement("hard", m.s6_reset_hard_ack())}
          {/if}
        {/if}
      {:else if reset.loading}
        <p class="py-4 text-xs text-muted-foreground" role="status">
          {m.s6_reset_loading()}
        </p>
      {/if}
    {/if}
  </GitReviewBody>

  {#snippet footer()}
    {#if reset.result}
      <div class="flex flex-wrap items-center justify-end gap-2 pt-1">
        <Button
          variant={undo ? "outline" : "default"}
          onclick={() => reset.close()}
        >
          {m.s6_close()}
        </Button>
        {#if undo}
          <Button onclick={onOpenCommit} data-testid="git-undo-open-commit-btn">
            {m.s6_undo_open_commit()}
          </Button>
        {/if}
      </div>
    {:else}
      <GitDialogFooter
        submitting={reset.submitting}
        canConfirm={reset.canConfirm}
        wrap
        confirmLabel={undo
          ? m.s6_undo_confirm()
          : hard
            ? m.s6_reset_confirm_hard()
            : m.s6_reset_confirm()}
        submittingLabel={m.s6_executing_ellipsis()}
        confirmVariant={hard ? "destructive" : "default"}
        confirmTestId="git-reset-confirm-btn"
        onConfirm={() => void reset.confirm()}
        onClose={() => reset.close()}
      />
    {/if}
  {/snippet}
</ResponsiveDialog>
