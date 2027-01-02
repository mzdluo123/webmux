<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitResetResult } from "../../contracts/schemas";
  import GitRecoveryCommandBox from "./GitRecoveryCommandBox.svelte";
  import GitRecoveryDetails from "./GitRecoveryDetails.svelte";

  // What the reset did, where the undone commit's message went and exactly
  // how to return to the previous state.
  let { result }: { result: GitResetResult } = $props();

  const review = $derived(result.outcome === "needs_review");
  const draftText = $derived.by(() => {
    switch (result.draftOutcome) {
      case "restored":
        return m.s6_undo_draft_restored();
      case "replaced":
        return m.s6_undo_draft_replaced();
      case "merged":
        return m.s6_undo_draft_merged();
      case "kept":
        return m.s6_undo_draft_kept();
      case "failed":
        return m.s6_undo_draft_failed();
      case "unknown":
        return m.s6_undo_draft_unknown();
      default:
        return "";
    }
  });
  const messageOnlyHere = $derived(
    result.draftOutcome === "kept" ||
      result.draftOutcome === "failed" ||
      result.draftOutcome === "unknown",
  );
</script>

<InlineNotice tone={review ? "warning" : "success"}>
  {result.summary}
</InlineNotice>
{#if draftText}
  <InlineNotice
    tone={result.draftOutcome === "failed" || result.draftOutcome === "unknown"
      ? "warning"
      : "info"}
  >
    {draftText}
  </InlineNotice>
{/if}
{#if messageOnlyHere && result.commitMessage}
  <GitRecoveryCommandBox
    label={m.s6_undo_message_label()}
    copyLabel={m.s6_undo_copy_message()}
    command={result.commitMessage}
    testId="git-undo-original-message"
    bounded
  />
{/if}

<GitRecoveryDetails
  recoveryRef={result.recoveryRef}
  snapshotRef={result.snapshotRef}
  expiresAt={result.recoveryExpiresAt}
  command={result.recoveryCommand}
  testId="git-reset-recovery-cmd"
/>
