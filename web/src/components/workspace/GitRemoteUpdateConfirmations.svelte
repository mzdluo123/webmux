<script lang="ts">
  import type { SessionInfo } from "../../contracts/schemas";
  import type { GitRemoteUpdateController } from "../../hooks/workspace/git-remote-update-controller.svelte";
  import GitAcknowledgement from "./GitAcknowledgement.svelte";
  import GitOperationSessionAck from "./GitOperationSessionAck.svelte";

  // What has to be accepted before a remote branch is replaced or deleted.
  let {
    update,
    sessions,
    sessionLabel,
    lossLabel,
    label,
  }: {
    update: GitRemoteUpdateController;
    sessions: readonly SessionInfo[];
    sessionLabel: string;
    lossLabel: string;
    label: string;
  } = $props();
</script>

<GitOperationSessionAck
  {sessions}
  acknowledgeSessions={update.acknowledged.sessions}
  disabled={update.dialog.submitting}
  acknowledgementLabel={sessionLabel}
  onAcknowledgeSessionsChange={(checked) =>
    update.acknowledge("sessions", checked)}
/>
{#if update.losesCommits}
  <GitAcknowledgement
    checked={update.acknowledged.loss}
    label={lossLabel}
    disabled={update.dialog.submitting}
    testId="git-remote-update-ack-loss"
    onChange={(checked) => update.acknowledge("loss", checked)}
  />
{/if}
<GitAcknowledgement
  checked={update.acknowledged.update}
  {label}
  disabled={update.dialog.submitting}
  testId="git-remote-update-ack"
  onChange={(checked) => update.acknowledge("update", checked)}
/>
