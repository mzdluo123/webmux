<script lang="ts">
  import IconFileUpload from "~icons/tabler/file-upload";
  import IconRefresh from "~icons/tabler/refresh";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { Textarea } from "$lib/components/ui/textarea";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitPatchDialogController } from "../../hooks/workspace/git-patch-dialog.svelte";
  import GitDialogFooter from "./GitDialogFooter.svelte";
  import GitIssueList from "./GitIssueList.svelte";
  import GitOperationSessionAck from "./GitOperationSessionAck.svelte";
  import GitPatchFileSummary from "./GitPatchFileSummary.svelte";

  let { dialog }: { dialog: GitPatchDialogController } = $props();

  const form = $derived(dialog.state);
  const preview = $derived(form.preview);
  const copy = $derived(
    form.mode === "shelve"
      ? {
          title: m.s7_shelf_create_title(),
          description: m.s7_shelf_create_desc(),
          confirm: m.s7_shelf_create_confirm(),
          submitting: m.s7_shelf_create_running(),
        }
      : form.mode === "unshelve"
        ? {
            title: m.s7_shelf_apply_title({ name: form.entry?.name ?? "" }),
            description: m.s7_shelf_apply_desc(),
            confirm: m.s7_shelf_apply_confirm(),
            submitting: m.s7_shelf_apply_running(),
          }
        : {
            title: m.s7_patch_import_title(),
            description: m.s7_patch_import_desc(),
            confirm: m.s7_patch_import_confirm(),
            submitting: m.s7_patch_import_running(),
          },
  );
  let fileInput = $state<HTMLInputElement | null>(null);
</script>

<ResponsiveDialog
  title={copy.title}
  description={copy.description}
  drawerDescription={copy.description}
  busy={form.submitting}
  class="sm:max-w-xl"
  onclose={dialog.close}
>
  <div class="space-y-3" data-testid={`git-patch-dialog-${form.mode}`}>
    {#if form.mode === "shelve"}
      <div class="space-y-1.5">
        <Label for="git-shelf-name">{m.s7_shelf_name_label()}</Label>
        <Input
          id="git-shelf-name"
          value={form.name}
          maxlength={100}
          disabled={form.submitting}
          oninput={(event) => dialog.setName(event.currentTarget.value)}
        />
      </div>
    {:else if form.mode === "import"}
      <div class="space-y-2">
        <Input
          bind:ref={fileInput}
          type="file"
          accept=".patch,.diff,text/x-patch,text/x-diff,text/plain"
          class="hidden"
          aria-label={m.s7_patch_import_file_aria()}
          onchange={(event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (file) void dialog.importFile(file);
          }}
        />
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <Button
            variant="outline"
            disabled={form.submitting}
            onclick={() => fileInput?.click()}
          >
            <IconFileUpload aria-hidden="true" />
            {m.s7_patch_import_choose()}
          </Button>
          {#if form.fileName}
            <span
              class="min-w-0 flex-1 truncate font-mono text-xs"
              title={form.fileName}>{form.fileName}</span
            >
          {/if}
        </div>
        <Label for="git-patch-text">{m.s7_patch_import_paste_label()}</Label>
        <Textarea
          id="git-patch-text"
          class="max-h-40"
          rows={4}
          value={form.patchText}
          disabled={form.submitting}
          spellcheck={false}
          oninput={(event) => dialog.setPatchText(event.currentTarget.value)}
        />
        {#if form.patchText.trim() && !preview && !form.loading}
          <Button size="sm" variant="outline" onclick={dialog.importText}>
            {m.s7_patch_import_check()}
          </Button>
        {/if}
      </div>
    {/if}

    {#if form.loading}
      <p class="text-xs text-muted-foreground" role="status">
        {m.s7_patch_preview_loading()}
      </p>
    {:else if form.stale}
      <InlineNotice tone="warning">
        {form.error}
        {#snippet actions()}
          <Button
            size="sm"
            variant="outline"
            onclick={() => void dialog.previewAgain()}
          >
            <IconRefresh aria-hidden="true" />
            {m.s7_patch_preview_again()}
          </Button>
        {/snippet}
      </InlineNotice>
    {/if}

    {#if preview}
      <div class="space-y-2 surface-panel p-3 text-xs">
        <div class="flex min-w-0 flex-wrap items-center gap-1.5">
          <Badge variant="outline">
            {m.s7_file_count_badge({ count: preview.files.length })}
          </Badge>
          <span
            class="min-w-0 truncate font-mono text-muted-foreground"
            title={preview.worktreePath}>{preview.worktreePath}</span
          >
        </div>
        <div class="rounded-sm border bg-background">
          <ScrollArea viewportClasses="max-h-44">
            <ul class="space-y-1 p-2" aria-label={m.s7_patch_files_aria()}>
              {#each preview.files as file (file.path)}
                <li class="flex min-w-0 items-center gap-1.5">
                  <GitPatchFileSummary {file} />
                </li>
              {/each}
            </ul>
          </ScrollArea>
        </div>
      </div>

      {#if preview.stagedPaths.length > 0}
        <InlineNotice tone="info">
          {m.s7_shelf_staged_stays({ paths: preview.stagedPaths.join("、") })}
        </InlineNotice>
      {/if}
      <GitIssueList blockers={preview.blockers} warnings={preview.warnings} />
    {/if}

    {#if form.mode === "unshelve"}
      <Label class="items-start">
        <Checkbox
          checked={form.keepEntry}
          disabled={form.submitting}
          onCheckedChange={(value) => dialog.setKeepEntry(Boolean(value))}
          class="mt-0.5"
        />
        <span class="text-sm leading-snug">{m.s7_shelf_keep_entry()}</span>
      </Label>
    {:else if form.mode === "import"}
      <Label class="items-start">
        <Checkbox
          checked={form.updateIndex}
          disabled={form.submitting}
          onCheckedChange={(value) => dialog.setUpdateIndex(Boolean(value))}
          class="mt-0.5"
        />
        <span class="text-sm leading-snug">{m.s7_patch_update_index()}</span>
      </Label>
    {/if}

    {#if preview}
      <GitOperationSessionAck
        sessions={preview.sessions}
        acknowledgeSessions={form.acknowledgeSessions}
        disabled={form.submitting}
        acknowledgementLabel={m.s7_patch_session_ack()}
        onAcknowledgeSessionsChange={dialog.setAcknowledgeSessions}
      />
    {/if}

    <GitDialogFooter
      dialogError={form.stale ? "" : form.error}
      submitting={form.submitting}
      canConfirm={dialog.canConfirm}
      wrap
      confirmLabel={copy.confirm}
      submittingLabel={copy.submitting}
      confirmTestId="git-patch-dialog-confirm"
      onConfirm={() => void dialog.confirm()}
      onClose={dialog.close}
    />
  </div>
</ResponsiveDialog>
