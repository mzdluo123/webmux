<script lang="ts">
  import { KeyValueSummary } from "$lib/components/ui/key-value-summary";
  import { locale } from "$lib/locale";
  import { m } from "$lib/paraglide/messages.js";
  import GitRecoveryCommandBox from "./GitRecoveryCommandBox.svelte";

  // Where the replaced commits stay reachable and how to return to them.
  let {
    refLabel,
    note,
    recoveryRef,
    snapshotRef,
    expiresAt,
    command,
    testId,
  }: {
    refLabel?: string;
    note?: string;
    recoveryRef: string;
    snapshotRef?: string;
    expiresAt: string;
    command: string;
    testId: string;
  } = $props();
</script>

<KeyValueSummary
  rows={[
    {
      label: refLabel ?? m.s6_reset_recovery_ref(),
      value: recoveryRef,
      mono: true,
    },
    ...(snapshotRef
      ? [{ label: m.s6_reset_snapshot_ref(), value: snapshotRef, mono: true }]
      : []),
    {
      label: m.s6_reset_recovery_until(),
      value: new Date(expiresAt).toLocaleString(locale.current),
    },
  ]}
/>
<GitRecoveryCommandBox
  label={m.s6_reset_recovery_command()}
  copyLabel={m.s6_reset_copy_recovery()}
  {command}
  {testId}
/>
<p class="text-xs text-muted-foreground">
  {note ?? m.s6_reset_recovery_note()}
</p>
