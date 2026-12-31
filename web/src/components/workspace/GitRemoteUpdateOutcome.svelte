<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitRemoteUpdateResult } from "../../contracts/schemas";
  import GitRecoveryDetails from "./GitRecoveryDetails.svelte";

  // What the remote did, and how to put the replaced commit back.
  let { result }: { result: GitRemoteUpdateResult } = $props();

  const tone = $derived.by(() => {
    switch (result.outcome) {
      case "completed":
        return "success";
      case "remote_moved":
      case "uncertain":
        return "warning";
      default:
        return "danger";
    }
  });
  const changed = $derived(
    result.outcome === "completed" || result.outcome === "uncertain",
  );
</script>

<div class="space-y-3" data-testid="git-remote-update-outcome">
  <InlineNotice {tone}>{result.summary}</InlineNotice>
  {#if !changed && result.remoteOid && !result.remoteOidKnown}
    <p class="text-sm">
      {m.s6_remote_update_remote_unknown({ oid: result.remoteOid.slice(0, 8) })}
    </p>
  {/if}
  {#if changed}
    {#if result.recoveryRef && result.recoveryCommand && result.recoveryExpiresAt}
      <GitRecoveryDetails
        refLabel={m.s6_remote_update_recovery_ref()}
        note={m.s6_remote_update_recovery_note()}
        recoveryRef={result.recoveryRef}
        expiresAt={result.recoveryExpiresAt}
        command={result.recoveryCommand}
        testId="git-remote-update-recovery-cmd"
      />
    {:else}
      <InlineNotice tone="warning">
        {m.s6_remote_update_not_recoverable({
          oid: result.previousOid.slice(0, 8),
        })}
      </InlineNotice>
    {/if}
  {/if}
</div>
