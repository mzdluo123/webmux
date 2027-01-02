<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitShelfEntry } from "../../contracts/schemas";
  import GitDialogFooter from "./GitDialogFooter.svelte";

  let {
    entry,
    submitting = false,
    dialogError = "",
    onConfirm,
    onClose,
  }: {
    entry: GitShelfEntry;
    submitting?: boolean;
    dialogError?: string;
    onConfirm: () => void;
    onClose: () => void;
  } = $props();
</script>

<ResponsiveDialog
  title={m.s7_shelf_delete_title({ name: entry.name })}
  description={m.s7_shelf_delete_desc()}
  drawerDescription={m.s7_shelf_delete_desc()}
  busy={submitting}
  class="sm:max-w-lg"
  onclose={onClose}
>
  <div class="space-y-3" data-testid="git-shelf-delete-dialog">
    <InlineNotice tone="warning">
      {entry.state === "pending"
        ? m.s7_shelf_delete_pending_warning()
        : m.s7_shelf_delete_warning({ count: entry.fileCount })}
    </InlineNotice>
    <GitDialogFooter
      {dialogError}
      {submitting}
      confirmLabel={m.s7_shelf_delete_confirm()}
      submittingLabel={m.s7_shelf_delete_running()}
      confirmVariant="destructive"
      confirmTestId="git-shelf-delete-confirm"
      {onConfirm}
      {onClose}
    />
  </div>
</ResponsiveDialog>
